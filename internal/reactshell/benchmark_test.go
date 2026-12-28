package reactshell

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
)

func TestClientBenchmarkGuardrails(t *testing.T) {
	own := connection.Endpoint{Host: "127.0.0.1", Port: 2080}
	for _, p := range [][2]int{{0, 0}, {2080, 0}, {-1, 0}, {0, 65536}, {2081, 2081}} {
		if _, err := benchmarkPeers(own, p[0], p[1], nil); err == nil {
			t.Fatal("invalid or duplicate port accepted")
		}
	}
	if _, err := benchmarkPeers(connection.Endpoint{Host: "192.0.2.1", Port: 8080}, 8801, 0, nil); err == nil {
		t.Fatal("nonlocal proxy accepted")
	}
	s := &api.RuntimeStatus{Running: true, ActiveProfileID: 1}
	if !validBenchSession(s) {
		t.Fatal("running session rejected")
	}
	s.TUNEnabled = true
	if validBenchSession(s) {
		t.Fatal("TUN accepted")
	}
	s.TUNEnabled = false
	s.TUNState = "restore_failed"
	if validBenchSession(s) {
		t.Fatal("unconfirmed route accepted")
	}
	if percentile([]float64{4, 2, 1, 3, 10}, .5) != 3 || percentile([]float64{4, 2, 1, 3, 10}, .95) != 10 {
		t.Fatal("percentiles")
	}
}

// All requests must go through one of three real loopback CONNECT listeners.
// Each accepts only the same local TLS fixture. No external client or node.
func TestClientBenchmarkLoopback(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "*")
	var traces, downloads atomic.Int32
	var mismatch atomic.Bool
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cdn-cgi/trace":
			n := traces.Add(1)
			if mismatch.Load() && n%2 == 0 {
				fmt.Fprint(w, "ip=192.0.2.100\ncolo=AAA\n")
				return
			}
			fmt.Fprint(w, "ip=192.0.2.99\ncolo=AAA\n")
		case "/__down":
			if r.URL.Query().Get("bytes") != "1048576" {
				t.Error("unexpected benchmark size")
			}
			if downloads.Add(1) == 2 {
				w.WriteHeader(503)
				return
			}
			w.Header().Set("CF-Ray", "1234-AAA")
			_, _ = w.Write(make([]byte, benchBytes))
		default:
			http.NotFound(w, r)
		}
	}))
	defer target.Close()
	addr := target.Listener.Addr().String()
	roots := x509.NewCertPool()
	roots.AddCert(target.Certificate())
	var order []int
	var lock sync.Mutex
	var ports []int
	for i := range 3 {
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodConnect || r.Host != addr {
				http.Error(w, "fixture", 403)
				return
			}
			lock.Lock()
			order = append(order, i)
			lock.Unlock()
			up, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				http.Error(w, "fixture", 502)
				return
			}
			defer up.Close()
			client, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer client.Close()
			_ = client.SetDeadline(time.Now().Add(8 * time.Second))
			_ = up.SetDeadline(time.Now().Add(8 * time.Second))
			if _, err = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || rw.Flush() != nil {
				return
			}
			done := make(chan struct{})
			go func() { defer close(done); _, _ = io.Copy(up, rw); _ = up.Close() }()
			_, _ = io.Copy(client, up)
			_ = client.Close()
			<-done
		}))
		defer proxy.Close()
		ports = append(ports, proxy.Listener.Addr().(*net.TCPAddr).Port)
	}
	peers, err := benchmarkPeers(connection.Endpoint{Host: "127.0.0.1", Port: ports[0]}, ports[1], ports[2], roots)
	if err != nil {
		t.Fatal(err)
	}
	check := func() error { return nil }
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	last := 0
	rows, err := compare(ctx, peers, target.URL, check, func(n int) {
		if n <= last {
			t.Error("progress regressed")
		}
		last = n
	})
	if err != nil || len(rows) != 3 || last != 100 || traces.Load() != 6 || downloads.Load() != 15 {
		t.Fatalf("run failed: %v", err)
	}
	if rows[0].Success != 5 || rows[1].Success != 4 || rows[2].Success != 5 || rows[1].Mbps <= 0 {
		t.Fatal("error not counted correctly")
	}
	encoded, _ := json.Marshal(rows)
	if strings.Contains(string(encoded), "192.0.2.") {
		t.Fatal("trace retained")
	}
	lock.Lock()
	actual := fmt.Sprint(order)
	lock.Unlock()
	if actual != "[0 1 2 0 1 2 1 2 0 2 0 1 0 1 2 1 2 0 0 1 2]" {
		t.Fatalf("unexpected order: %s", actual)
	}
	mismatch.Store(true)
	if _, err := compare(ctx, peers, target.URL, check, func(int) {}); err == nil || downloads.Load() != 15 {
		t.Fatal("mismatched exits accepted")
	}
}
