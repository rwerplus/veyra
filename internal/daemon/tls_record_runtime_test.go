package daemon

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"veyra/internal/core/builder"
	"veyra/internal/core/singbox"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

type tlsReadTap struct {
	net.Listener
	mu    sync.Mutex
	conns []*tlsTapConn
}
type tlsTapConn struct {
	net.Conn
	mu    sync.Mutex
	first []byte
}

func (t *tlsReadTap) Accept() (net.Conn, error) {
	c, e := t.Listener.Accept()
	if e != nil {
		return nil, e
	}
	tc := &tlsTapConn{Conn: c}
	t.mu.Lock()
	t.conns = append(t.conns, tc)
	t.mu.Unlock()
	return tc, nil
}
func (c *tlsTapConn) Read(p []byte) (int, error) {
	n, e := c.Conn.Read(p)
	c.mu.Lock()
	if n > 0 && len(c.first) < 48<<10 {
		c.first = append(c.first, p[:n]...)
	}
	c.mu.Unlock()
	return n, e
}
func (t *tlsReadTap) helloRecords(index int) int {
	t.mu.Lock()
	if index >= len(t.conns) {
		t.mu.Unlock()
		return 0
	}
	c := t.conns[index]
	t.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	raw := c.first
	count, bodyLen, received := 0, 0, 0
	for len(raw) >= 5 && raw[0] == 22 {
		n := int(binary.BigEndian.Uint16(raw[3:5]))
		if len(raw) < 5+n || n == 0 {
			return 0
		}
		r := raw[5 : 5+n]
		if count == 0 {
			if len(r) < 4 || r[0] != 1 {
				return 0
			}
			bodyLen = 4 + (int(r[1]) << 16) + (int(r[2]) << 8) + int(r[3])
		}
		count++
		received += n
		if received >= bodyLen {
			return count
		}
		raw = raw[5+n:]
	}
	return 0
}

func TestTLSRecordFragmentActualTLSHandshakeAndTraffic(t *testing.T) {
	// A real TLS-enabled HTTP CONNECT proxy fixture. It never resolves or
	// reaches the destination, only answers a known synthetic application marker.
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "connect required", 400)
			return
		}
		c, b, e := w.(http.Hijacker).Hijack()
		if e != nil {
			return
		}
		defer c.Close()
		_, _ = b.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
		_ = b.Flush()
		p := make([]byte, len(markerPayload))
		if _, e = io.ReadFull(b, p); e == nil && string(p) == markerPayload {
			_, _ = c.Write([]byte{'F'})
		}
	}))
	tap := &tlsReadTap{Listener: srv.Listener}
	srv.Listener = tap
	srv.StartTLS()
	defer srv.Close()
	cert := srv.Certificate()
	var sni string
	for _, name := range cert.DNSNames {
		if strings.Contains(name, ".") && !strings.Contains(name, "*") {
			sni = name
			break
		}
	}
	if sni == "" {
		t.Fatal("local TLS fixture certificate lacks a DNS name")
	}
	certificate := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	p, e := parser.ParseLink(fmt.Sprintf("https://%s#tls-fixture", tap.Addr()))
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := parser.DecodeNodeConfig(p.ConfigJSON)
	if e != nil {
		t.Fatal(e)
	}
	cfg.SNI = sni
	settings := storage.DefaultSettings()
	settings.MixedPort = pickFreePort(t)
	build := func(fragment, trust bool) []byte {
		cfg.TLSRecordFragment = fragment
		p.ConfigJSON, _ = cfg.Marshal()
		raw, e := builder.Build(builder.BuildInput{Profile: p, Settings: settings})
		if e != nil {
			t.Fatal(e)
		}
		var doc map[string]any
		if e = json.Unmarshal(raw, &doc); e != nil {
			t.Fatal(e)
		}
		o := doc["outbounds"].([]any)[0].(map[string]any)
		tls := o["tls"].(map[string]any)
		if (tls["record_fragment"] == true) != fragment {
			t.Fatal("record fragment configuration not passed to native core")
		}
		if trust {
			tls["certificate"] = []string{certificate}
		}
		raw, e = json.Marshal(doc)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = builder.ParseAndValidate(context.Background(), raw); e != nil {
			t.Fatal(e)
		}
		return raw
	}
	engine := singbox.NewEngine(nil)
	defer engine.Stop()
	if e = engine.Start(context.Background(), build(false, true)); e != nil {
		t.Fatal(e)
	}
	c := routedMarker(t, settings.MixedPort, "fixture-target.invalid", 443, 'F')
	_ = c.Close()
	base := tap.helloRecords(0)
	if base != 1 {
		t.Fatalf("unexpected baseline ClientHello records %d", base)
	}
	if e = engine.Reload(context.Background(), build(true, true)); e != nil {
		t.Fatal(e)
	}
	c = routedMarker(t, settings.MixedPort, "fixture-target.invalid", 443, 'F')
	_ = c.Close()
	if records := tap.helloRecords(1); records < 2 {
		t.Fatalf("real ClientHello was not record-fragmented: %d", records)
	}
	if e = engine.Reload(context.Background(), build(true, false)); e != nil {
		t.Fatal(e)
	}
	expectSocksRejected(t, settings.MixedPort, "fixture-target.invalid")
}
