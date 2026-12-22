package external

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"veyra/internal/core/drivers/mihomo"

	"veyra/internal/api"
	"veyra/internal/core/manager"
)

func TestNativeSingSafeConfig(t *testing.T) {
	ok := []byte(`{"inbounds":[{"type":"mixed","tag":"original","listen":"0.0.0.0","listen_port":1080}],"outbounds":[{"type":"direct","tag":"direct"}],"route":{"final":"direct"}}`)
	b, e := prepareSing(ok, 2080, 9090, "private")
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{`"tag": "original"`, `"listen": "127.0.0.1"`, `"external_controller": "127.0.0.1:9090"`} {
		if !strings.Contains(string(b), s) {
			t.Fatal("managed fields not enforced")
		}
	}
	for _, bad := range []string{`{"inbounds":[{"type":"tun"}]}`, `{"outbounds":[],"OUTBOUNDS":[]}`, `{"experimental":{"clash_api":{"external_controller":"0.0.0.0:1"}}}`, `{"inbounds":[{"type":"mixed","users":[{}]}]}`, `{"outbounds":[{"type":"direct","path":{}}]}`} {
		if _, e := prepareSing([]byte(bad), 2080, 9090, "private"); e == nil {
			t.Fatal("unsafe config accepted")
		}
	}
}
func TestNativeChildEnvironmentAndVersion(t *testing.T) {
	t.Setenv("CLASH_POST_UP", "unsafe")
	t.Setenv("XRAY_LOCATION_CONFDIR", "unsafe")
	t.Setenv("HTTP_PROXY", "unsafe")
	env := strings.Join(childEnv("/private", manager.Installed{Kind: "xray", Path: "/verified/xray"}), "\n")
	if strings.Contains(env, "unsafe") || !strings.Contains(env, "XRAY_LOCATION_ASSET=") {
		t.Fatal("unexpected environment")
	}
	if !versionMatches("Xray 26.11.9 (arch)", "v26.11.9") || versionMatches("Xray 26.11.90", "v26.11.9") {
		t.Fatal("version mismatch")
	}
}

func exchangeViaProxy(t *testing.T, proxyPort int, target string, socks bool) {
	t.Helper()
	c, e := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(proxyPort)), 2*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	b := bufio.NewReader(c)
	if socks {
		host, p, _ := net.SplitHostPort(target)
		port, _ := strconv.Atoi(p)
		ip := net.ParseIP(host).To4()
		if _, e = c.Write([]byte{5, 1, 0}); e != nil {
			t.Fatal(e)
		}
		reply := make([]byte, 2)
		if _, e = io.ReadFull(b, reply); e != nil || reply[1] != 0 {
			t.Fatalf("SOCKS negotiation failed: %v", e)
		}
		req := []byte{5, 1, 0, 1}
		req = append(req, ip...)
		var pb [2]byte
		binary.BigEndian.PutUint16(pb[:], uint16(port))
		req = append(req, pb[:]...)
		if _, e = c.Write(req); e != nil {
			t.Fatal(e)
		}
		head := make([]byte, 4)
		if _, e = io.ReadFull(b, head); e != nil || head[1] != 0 {
			t.Fatalf("SOCKS connect failed: %v status=%d", e, head[1])
		}
		var n int
		switch head[3] {
		case 1:
			n = 4
		case 4:
			n = 16
		case 3:
			size, e := b.ReadByte()
			if e != nil {
				t.Fatal(e)
			}
			n = int(size)
		default:
			t.Fatal("unexpected SOCKS reply")
		}
		if _, e = io.CopyN(io.Discard, b, int64(n+2)); e != nil {
			t.Fatal(e)
		}
	} else {
		if _, e = fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target); e != nil {
			t.Fatal(e)
		}
		resp, e := http.ReadResponse(b, &http.Request{Method: "CONNECT"})
		if e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("HTTP CONNECT returned %d", resp.StatusCode)
		}
	}
	if _, e = fmt.Fprintf(c, "GET /probe HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target); e != nil {
		t.Fatal(e)
	}
	resp, e := http.ReadResponse(b, &http.Request{Method: "GET"})
	if e != nil {
		t.Fatalf("proxy target HTTP response failed after tunnel setup (SOCKS=%v): %v", socks, e)
	}
	defer resp.Body.Close()
	body, e := io.ReadAll(io.LimitReader(resp.Body, 100))
	if e != nil || string(body) != "veyra-real-core-probe" {
		t.Fatal("real payload did not traverse core")
	}
}

// Opt-in only on GitHub host CI. Fetches official, pinned packages and verifies
// both socket protocols against a synthetic loopback endpoint. No production
// subscription, system proxy, TUN, remote traffic or user data.
func TestOfficialCoreRuntime(t *testing.T) {
	if os.Getenv("VEYRA_TEST_EXTERNAL_CORE") != "1" {
		t.Skip("official binary integration is CI opt-in")
	}
	root := filepath.Join(t.TempDir(), "private")
	if err := api.PreparePrivateDir(root); err != nil {
		t.Fatal(err)
	}
	m := manager.New(filepath.Join(root, "cores"))
	s := New(filepath.Join(root, "sessions"), nil)
	s.diagnostic = os.Stderr
	defer s.Stop()
	var hits atomic.Int64
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/probe" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_, _ = io.WriteString(w, "veyra-real-core-probe")
	}))
	defer h.Close()
	target := strings.TrimPrefix(h.URL, "http://")
	tests := []struct{ kind, version, raw string }{
		{"mihomo", "v1.19.35", "mode: rule\nproxies: []\nproxy-groups: []\nrules: [\"MATCH,DIRECT\"]\n"},
		{"xray", "v26.11.9", `{"outbounds":[{"protocol":"freedom","tag":"direct"}],"routing":{"rules":[{"type":"field","network":"tcp","outboundTag":"direct"}]}}`},
		{"sing-box", "v1.14.10", `{"outbounds":[{"type":"direct","tag":"direct"}],"route":{"final":"direct"}}`},
	}
	for _, row := range tests {
		t.Run(row.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			v, e := m.Install(ctx, row.kind, row.version)
			if e != nil {
				t.Fatal(e)
			}
			v, e = m.Resolve(row.kind, row.version)
			if e != nil {
				t.Fatal(e)
			}
			port, e := freePort()
			if e != nil {
				t.Fatal(e)
			}
			if e = s.Start(ctx, v, []byte(row.raw), port); e != nil {
				t.Fatal(e)
			}
			defer func() {
				if t.Failed() {
					s.dumpSyntheticDiagnostic()
				}
				_ = s.Stop()
			}()
			state := s.State()
			if !state.Running || state.Kind != row.kind || state.Version != row.version {
				t.Fatalf("state %+v", state)
			}
			exchangeViaProxy(t, port, target, true)
			exchangeViaProxy(t, port, target, false)
			if row.kind == "mihomo" {
				if e = s.Mode(ctx, "direct"); e != nil {
					t.Fatal(e)
				}
				if s.State().Mode != "direct" {
					t.Fatal("mode not confirmed")
				}
				if _, e = s.Stats(ctx); e != nil {
					t.Fatal(e)
				}
				if e = s.Mode(ctx, "rule"); e != nil {
					t.Fatal(e)
				}
				// Exercise native group publishing without silently converting
				// the rest of the configuration.
				groups, e := mihomo.ImportGroupsJSON([]byte(`[{"name":"FixtureGroup","type":"select","proxies":["DIRECT"]}]`))
				if e != nil {
					t.Fatal(e)
				}
				groupRaw, e := mihomo.ReplaceGroups([]byte(row.raw), groups)
				if e != nil {
					t.Fatal(e)
				}
				ip, _, _ := net.SplitHostPort(target)
				directRaw, e := mihomo.AssignRule(groupRaw, "ip_cidr", ip+"/32", "FixtureGroup")
				if e != nil {
					t.Fatal(e)
				}
				if e = s.Start(ctx, v, directRaw, port); e != nil {
					t.Fatal(e)
				}
				exchangeViaProxy(t, port, target, false)
				blockRaw, e := mihomo.AssignRule(directRaw, "ip_cidr", ip+"/32", "REJECT")
				if e != nil {
					t.Fatal(e)
				}
				if e = s.Start(ctx, v, blockRaw, port); e != nil {
					t.Fatal(e)
				}
				before := hits.Load()
				proxyURL := fmt.Sprintf("http://127.0.0.1:%d", port)
				proxyReq, e := http.NewRequestWithContext(ctx, "GET", h.URL+"/probe", nil)
				if e != nil {
					t.Fatal(e)
				}
				trans := &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return url.Parse(proxyURL) }}
				client := &http.Client{Transport: trans, Timeout: 2 * time.Second}
				resp, e := client.Do(proxyReq)
				if resp != nil {
					resp.Body.Close()
				}
				trans.CloseIdleConnections()
				if hits.Load() != before {
					t.Fatal("REJECT native rule leaked traffic to fixture")
				}
				if e == nil && resp != nil && resp.StatusCode == 200 {
					t.Fatal("rejected rule reported HTTP success")
				}
				if e = s.Start(ctx, v, directRaw, port); e != nil {
					t.Fatal(e)
				}
				exchangeViaProxy(t, port, target, true)
			}
			if row.kind == "xray" {
				if state.StatsAvailable || state.ModesAvailable {
					t.Fatal("Xray capability falsely advertised")
				}
			}
			if err := s.Start(ctx, v, []byte("bad config"), port); err == nil || !s.State().Running {
				t.Fatal("invalid config disrupted current core")
			}
			occupied, e := net.Listen("tcp", "127.0.0.1:0")
			if e != nil {
				t.Fatal(e)
			}
			conflict := occupied.Addr().(*net.TCPAddr).Port
			e = s.Start(ctx, v, []byte(row.raw), conflict)
			occupied.Close()
			if e == nil || !s.State().Running || s.State().Port != port {
				t.Fatal("port conflict did not preserve or restore prior core")
			}
			exchangeViaProxy(t, port, target, false)
			if err := s.Stop(); err != nil || s.State().Running {
				t.Fatal("core not stopped")
			}
		})
	}
}
