package external

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"encoding/base64"
	"os/exec"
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
	"veyra/internal/core/drivers/xray"
	"veyra/internal/parser"

	"veyra/internal/api"
	"veyra/internal/core/connection"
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
	if !versionMatches("Xray 26.12.22 (arch)", "v26.12.22") || versionMatches("Xray 26.12.220", "v26.12.22") {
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
		{"xray", "v26.12.22", `{"outbounds":[{"protocol":"freedom","tag":"direct"}],"routing":{"rules":[{"type":"field","network":"tcp","outboundTag":"direct"}]}}`},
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
	// Official Xray's packet-up over plaintext VLESS timed out on the
	// first CI run even though the server accepted the destination.
	// Public VLESS/XHTTP profiles now require TLS/REALITY. Exercise actual
	// authenticated TLS + h2 transport and HTTPS 204, with no network or
	// certificate-verification bypass, then native REALITY config check.
	t.Run("xhttp-tls",func(t *testing.T){
		ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second)
		defer cancel()
		v,err:=m.Resolve("xray","v26.12.22");if err!=nil{t.Fatal(err)}
		var delivered atomic.Int64
		targetTLS:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			if r.URL.Path!="/probe204"{http.NotFound(w,r);return}
			delivered.Add(1);w.WriteHeader(http.StatusNoContent)
		}))
		defer targetTLS.Close()
		// The transport certificate and destination CA are test fixtures
		// only; no trust store is modified and no allowInsecure is used.
		cert:=targetTLS.Certificate()
		private,err:=x509.MarshalPKCS8PrivateKey(targetTLS.TLS.Certificates[0].PrivateKey);if err!=nil{t.Fatal(err)}
		certPEM:=string(pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:cert.Raw}))
		keyPEM:=string(pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:private}))
		pin:=sha256.Sum256(cert.Raw)
		roots:=x509.NewCertPool();roots.AddCert(cert)
		serverPort,err:=freePort();if err!=nil{t.Fatal(err)}
		clientPort,err:=freePort();if err!=nil||serverPort==clientPort{t.Fatal("independent fixture ports unavailable")}
		dir:=filepath.Join(root,"xhttp-server")
		if err=api.PreparePrivateDir(dir);err!=nil{t.Fatal(err)}
		const uuid="11111111-1111-1111-1111-111111111111"
		cfg:=fmt.Sprintf(`{"log":{"loglevel":"info"},"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"vless","settings":{"clients":[{"id":"%s"}],"decryption":"none"},"streamSettings":{"network":"xhttp","security":"tls","tlsSettings":{"alpn":["h2"],"certificates":[{"certificate":%s,"key":%s}]},"xhttpSettings":{"path":"/fixture","mode":"auto"}}}],"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"firewall":[{"action":"allow","ip":["127.0.0.0/8"]}]}}]}`,serverPort,uuid,mustJSONLines(certPEM),mustJSONLines(keyPEM))
		path:=filepath.Join(dir,"config.json")
		if err=os.WriteFile(path,[]byte(cfg),0600);err!=nil{t.Fatal(err)}
		cmd:=exec.CommandContext(ctx,v.Path,xray.RunArgs(path,dir)...)
		configureCommand(cmd);cmd.Dir=dir;cmd.Env=childEnv(dir,v);cmd.Stdout=os.Stderr;cmd.Stderr=os.Stderr
		if err=cmd.Start();err!=nil{t.Fatal(err)}
		defer func(){_ = cmd.Process.Kill();_ = cmd.Wait()}()
		ready:=false
		deadline:=time.Now().Add(4*time.Second)
		for time.Now().Before(deadline){
			c,e:=net.DialTimeout("tcp",fmt.Sprintf("127.0.0.1:%d",serverPort),100*time.Millisecond)
			if e==nil{_ = c.Close();ready=true;break};time.Sleep(50*time.Millisecond)
		}
		if !ready{t.Fatal("XHTTP TLS test server not listening")}
		p,err:=parser.ParseLink(fmt.Sprintf("vless://%s@127.0.0.1:%d?type=xhttp&security=tls&sni=example.com&alpn=h2&path=%%2Ffixture&mode=auto&encryption=none#fixture",uuid,serverPort));if err!=nil{t.Fatal(err)}
		raw,err:=xray.BuildXHTTPProfile(*p);if err!=nil{t.Fatal(err)}
		var doc map[string]any
		if err=json.Unmarshal(raw,&doc);err!=nil{t.Fatal(err)}
		tls:=doc["outbounds"].([]any)[0].(map[string]any)["streamSettings"].(map[string]any)["tlsSettings"].(map[string]any)
		tls["pinnedPeerCertSha256"]=hex.EncodeToString(pin[:])
		raw,err=json.Marshal(doc);if err!=nil{t.Fatal(err)}
		if err=s.Start(ctx,v,raw,clientPort);err!=nil{t.Fatal(err)}
		defer func(){if t.Failed(){s.dumpSyntheticDiagnostic()};_ = s.Stop()}()
		ms,err:=connection.ProbePath(ctx,connection.Endpoint{Host:"127.0.0.1",Port:clientPort},targetTLS.URL+"/probe204",10*time.Second,roots)
		if err!=nil||ms<1||delivered.Load()!=1{t.Fatalf("actual XHTTP TLS mixed HTTPS failed: latency=%d delivered=%d error=%v",ms,delivered.Load(),err)}
		k,err:=ecdh.X25519().GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		real,err:=parser.ParseLink(fmt.Sprintf("vless://%s@127.0.0.1:%d?type=xhttp&security=reality&path=%%2Ffixture&mode=auto&fp=chrome&sni=example.com&sid=abcd&pbk=%s#fixture",uuid,serverPort,base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())));if err!=nil{t.Fatal(err)}
		raw,err=xray.BuildXHTTPProfile(*real);if err!=nil{t.Fatal(err)}
		if err=s.Check(ctx,v,raw,clientPort);err!=nil{t.Fatalf("official Xray rejected generated Reality profile: %v",err)}
	})
}

func mustJSONLines(pemString string) string {
 data,err:=json.Marshal(strings.Split(strings.TrimSpace(pemString),"\n"))
 if err!=nil{panic(err)}
 return string(data)
}
