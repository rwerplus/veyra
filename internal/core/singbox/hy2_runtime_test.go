//go:build with_quic

package singbox

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"veyra/internal/core/builder"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

func hy2FixtureCertificate(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Veyra HY2 CI fixture"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: priv}))
}

func TestRealHysteria2TrafficAndFailureDiagnostics(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cert, key := hy2FixtureCertificate(t)
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := udp.LocalAddr().(*net.UDPAddr).Port
	udp.Close()
	const password = "synthetic-fixture-password"
	const obfs = "synthetic-fixture-obfs"
	doc := map[string]any{"log": map[string]any{"level": "error"}, "inbounds": []any{
		map[string]any{"type": "hysteria2", "tag": "server", "listen": "127.0.0.1", "listen_port": port,
			"users": []any{map[string]any{"name": "fixture", "password": password}},
			"obfs":  map[string]any{"type": "salamander", "password": obfs},
			"tls":   map[string]any{"enabled": true, "certificate": []string{cert}, "key": []string{key}}},
	}, "outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}}, "route": map[string]any{"final": "direct"}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	serverCtx := include.Context(ctx)
	opts, err := builder.ParseAndValidate(serverCtx, raw)
	if err != nil {
		t.Fatalf("fixture options: %v", err)
	}
	server, err := box.New(box.Options{Context: serverCtx, Options: opts})
	if err != nil {
		t.Fatal(err)
	}
	if err = server.Start(); err != nil {
		server.Close()
		t.Fatal(err)
	}
	defer server.Close()
	var delivered atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delivered.Add(1)
		if r.URL.Path == "/probe" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		io.WriteString(w, "verified-hy2-loopback")
	}))
	defer target.Close()
	var mu sync.Mutex
	var messages []string
	engine := NewEngine(func(level, msg string) { mu.Lock(); defer mu.Unlock(); messages = append(messages, level+":"+msg) })
	defer engine.Stop()
	settings := storage.DefaultSettings()
	settings.MixedPort = pickFreePort(t)
	run := func(auth string, trustCertificate bool, useMPort bool) []byte {
		t.Helper()
		uri := fmt.Sprintf("hysteria2://%s@127.0.0.1:%d/?obfs=salamander&obfs-password=%s#Fixture", auth, port, obfs)
		if useMPort {
			// The display port is deliberately different from the live endpoint.
			// Traffic must reach the port in the query, with TLS still verified.
			uri = fmt.Sprintf("hysteria2://%s@127.0.0.1:1?mport=%d-%d&insecure=0&obfs=salamander&obfs-password=%s#Fixture", auth, port, port, obfs)
		}
		p, err := parser.ParseLink(uri)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := builder.Build(builder.BuildInput{Profile: p, Settings: settings})
		if err != nil {
			t.Fatal(err)
		}
		if trustCertificate {
			// This generated test-only CA is the only additional trust anchor.
			// The production URI does not bypass validation, and this test never
			// changes the OS trust store.
			var compiled map[string]any
			if err = json.Unmarshal(raw, &compiled); err != nil {
				t.Fatal(err)
			}
			tlsOptions := compiled["outbounds"].([]any)[0].(map[string]any)["tls"].(map[string]any)
			tlsOptions["certificate"] = []string{cert}
			raw, err = json.Marshal(compiled)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err = engine.Start(ctx, raw); err != nil {
			t.Fatalf("embedded HY2 startup: %v", err)
		}
		return raw
	}
	request := func() (string, error) {
		proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", settings.MixedPort))
		tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr, Timeout: 8 * time.Second}
		resp, e := client.Get(target.URL)
		if e != nil {
			return "", e
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(io.LimitReader(resp.Body, 1024))
		if e != nil {
			return "", e
		}
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("HTTP status %d", resp.StatusCode)
		}
		return string(b), nil
	}
	rawClient := run(password, true, false)
	got, err := request()
	if err != nil || got != "verified-hy2-loopback" || delivered.Load() != 1 {
		t.Fatalf("real QUIC tunnel did not relay fixture: %q %v count %d", got, err, delivered.Load())
	}
	probe := ProbeOptions{URL: target.URL + "/probe", Timeout: 7 * time.Second}
	if ms, e := probeConfig(ctx, rawClient, probe); e != nil || ms < 1 || delivered.Load() != 2 {
		t.Fatalf("protocol-aware probe failed: %d %v", ms, e)
	}
	// A wrong password must not silently fall back to direct.
	run("wrong-authentication", true, false)
	if _, err = request(); err == nil || delivered.Load() != 2 {
		t.Fatal("wrong authentication unexpectedly delivered data")
	}
	// Untrusted certificate must fail, not quietly disable verification.
	run(password, false, false)
	if _, err = request(); err == nil || delivered.Load() != 2 {
		t.Fatal("untrusted certificate unexpectedly delivered data")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		log := strings.Join(messages, "\n")
		mu.Unlock()
		if strings.Contains(log, "error:") && strings.Contains(log, "证书") {
			if strings.Contains(log, password) || strings.Contains(log, obfs) || strings.Contains(log, "wrong-authentication") {
				t.Fatal("secret leaked into classified log")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("actual Core TLS/connection error was not surfaced: %s", log)
		}
		time.Sleep(20 * time.Millisecond)
	}
	run(password, true, true)
	if got, err = request(); err != nil || got != "verified-hy2-loopback" || delivered.Load() != 3 {
		t.Fatalf("HY2 mport did not reach the local fixture: %v, count %d", err, delivered.Load())
	}

	fm := url.QueryEscape(fmt.Sprintf(`{"udp":[{"type":"salamander","settings":{"password":"%s"}},{"type":"udphop","settings":{"remotePorts":"%d-%d","interval":"15-30"}}]}`, obfs, port, port))
	extURI := fmt.Sprintf("hysteria2://%s@127.0.0.1:1?security=tls&fp=chrome&fastopen=1&upmbps=0&downmbps=100&hop-interval=15-30&disable_mtu_discovery=1&fm=%s#ExtFixture", password, fm)
	extProfile, err := parser.ParseLink(extURI)
	if err != nil {
		t.Fatalf("extended HY2 URI parse: %v", err)
	}
	extRaw, err := builder.Build(builder.BuildInput{Profile: extProfile, Settings: settings})
	if err != nil {
		t.Fatalf("extended HY2 build: %v", err)
	}
	var compiled map[string]any
	if err = json.Unmarshal(extRaw, &compiled); err != nil {
		t.Fatal(err)
	}
	compiled["outbounds"].([]any)[0].(map[string]any)["tls"].(map[string]any)["certificate"] = []string{cert}
	extRaw, err = json.Marshal(compiled)
	if err != nil {
		t.Fatal(err)
	}
	if err = engine.Start(ctx, extRaw); err != nil {
		t.Fatalf("extended HY2 startup: %v", err)
	}
	if got, err = request(); err != nil || got != "verified-hy2-loopback" || delivered.Load() != 4 {
		t.Fatalf("extended HY2 URI did not relay fixture: %q %v count %d", got, err, delivered.Load())
	}
}
