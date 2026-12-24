package mihomo

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const startupRaw = `mode: rule
proxies: []
proxy-groups:
  - {name: FixtureGroup, type: select, proxies: [DIRECT]}
rules:
  - IP-CIDR,127.0.0.1/32,FixtureGroup,no-resolve
  - MATCH,DIRECT
`
const nativeConfigFixture = `{"mode":"rule","mixed-port":18080,"port":0,"socks-port":0,"redir-port":0,"tproxy-port":0,"allow-lan":false,"bind-address":"127.0.0.1","tun":{"enable":false}}`
const nativeRulesFixture = `{"rules":[{"index":0,"type":"IPCIDR","payload":"127.0.0.1/32","proxy":"FixtureGroup","size":-1,"extra":{"disabled":false,"hitCount":0}},{"index":1,"type":"Match","payload":"","proxy":"DIRECT","size":-1,"extra":{"disabled":false,"hitCount":0}}]}`

func TestMihomoStartupReadbackAndSingleSynchronousBarrier(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+fixtureSecret {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/configs":
			fmt.Fprint(w, nativeConfigFixture)
		case r.Method == "GET" && r.URL.Path == "/rules":
			fmt.Fprint(w, nativeRulesFixture)
		case r.Method == "PUT" && r.URL.Path == "/configs":
			calls.Add(1)
			if r.URL.RawQuery != "force=false" || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected barrier request path/header")
			}
			b, err := io.ReadAll(r.Body)
			if err != nil || string(b) != "{}" {
				t.Errorf("barrier sent arbitrary config payload: %v", err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := NewClient(server.Listener.Addr().(*net.TCPAddr).Port, fixtureSecret)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.CheckMihomoReadback(ctx, []byte(startupRaw), 18080); err != nil {
		t.Fatal(err)
	}
	if err := c.MihomoStartupBarrier(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckMihomoReadback(ctx, []byte(startupRaw), 18080); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("native reload count=%d", calls.Load())
	}
}
func TestMihomoStartupRejectsStaleRulesAndListeners(t *testing.T) {
	scenarios := []struct {
		config, rules string
		port          int
	}{
		{nativeConfigFixture, nativeRulesFixture, 18081},
		{nativeConfigFixture, `{"rules":[{"index":0,"type":"IPCIDR","payload":"127.0.0.1/32","proxy":"REJECT","extra":{"disabled":false}},{"index":1,"type":"Match","payload":"","proxy":"DIRECT","extra":{"disabled":false}}]}`, 18080},
		{nativeConfigFixture, `{"rules":[{"index":0,"type":"IPCIDR","payload":"127.0.0.1/32","proxy":"FixtureGroup","extra":{"disabled":true}},{"index":1,"type":"Match","payload":"","proxy":"DIRECT","extra":{"disabled":false}}]}`, 18080},
		{nativeConfigFixture, `{"rules":[]}`, 18080},
		{nativeConfigFixture, `{}`, 18080},
		{`{"mode":"rule","mixed-port":18080}`, nativeRulesFixture, 18080},
	}
	for i, sc := range scenarios {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/configs":
				fmt.Fprint(w, sc.config)
			case "/rules":
				fmt.Fprint(w, sc.rules)
			default:
				w.WriteHeader(404)
			}
		}))
		c := NewClient(server.Listener.Addr().(*net.TCPAddr).Port, fixtureSecret)
		if err := c.CheckMihomoReadback(context.Background(), []byte(startupRaw), sc.port); err == nil {
			t.Errorf("stale/missing scenario %d was accepted", i)
		}
		server.Close()
	}
}
func TestMihomoStartupBarrierDoesNotRetryOrAcceptWrongStatus(t *testing.T) {
	for _, status := range []int{200, 401, 500, 302} {
		var calls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if status == 302 {
				w.Header().Set("Location", "/version")
			}
			w.WriteHeader(status)
		}))
		c := NewClient(server.Listener.Addr().(*net.TCPAddr).Port, fixtureSecret)
		if err := c.MihomoStartupBarrier(context.Background()); err == nil {
			t.Errorf("status %d incorrectly treated as synchronous success", status)
		}
		if calls.Load() != 1 {
			t.Errorf("status %d retried/redirected: %d", status, calls.Load())
		}
		server.Close()
	}
}
func TestMihomoStartupBarrierHonorsDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read the body so the closed client connection cancels r.Context.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	c := NewClient(server.Listener.Addr().(*net.TCPAddr).Port, fixtureSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := c.MihomoStartupBarrier(ctx); err == nil {
		t.Fatal("deadline should not confirm native startup")
	}
	if time.Since(start) > time.Second {
		t.Fatal("native barrier ignored request deadline")
	}
}

func TestBuiltinProvidersRequireLoadedRules(t *testing.T) {
	const raw = `mode: rule
rule-providers:
  apple:
    type: http
    format: yaml
    proxy: DIRECT
    behavior: domain
    interval: 86400
    url: https://fastly.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/apple.txt
    path: ./rulesets/loyalsoldier/apple.yaml
rules: ["RULE-SET,apple,DIRECT", "MATCH,DIRECT"]
`
	var count atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/providers/rules" || r.Header.Get("Authorization") != "Bearer "+fixtureSecret {
			http.Error(w, "denied", 403)
			return
		}
		fmt.Fprintf(w, `{"providers":{"apple":{"ruleCount":%d},"unrelated":{"ruleCount":900}}}`, count.Load())
	}))
	defer server.Close()
	client := NewClient(server.Listener.Addr().(*net.TCPAddr).Port, fixtureSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := client.WaitBuiltinProviders(ctx, []byte(raw)); err == nil {
		t.Fatal("accepted empty rule collection")
	}
	count.Store(12)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if err := client.WaitBuiltinProviders(ctx2, []byte(raw)); err != nil {
		t.Fatal(err)
	}
}
