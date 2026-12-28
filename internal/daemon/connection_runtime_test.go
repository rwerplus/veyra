package daemon

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/connection"
	"veyra/internal/platform/sysproxy"
)

// Only the test server is trusted, and the synthetic upstream can connect
// solely to the test destination. An explicit tunnel count proves no direct
// or environment-proxy fallback could satisfy the test.
func testConnectionProbe(t *testing.T) (string, string, string, *atomic.Int64, func(context.Context, connection.Endpoint, string, time.Duration) (int, error)) {
	t.Helper()
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/generate_204" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(target.Close)
	roots := x509.NewCertPool()
	roots.AddCert(target.Certificate())
	addr := target.Listener.Addr().String()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { if r.URL.Path != "/wininet" {http.NotFound(w,r);return}; _, _ = io.WriteString(w, "VEYRA_NATIVE_SYSTEM_PROXY_OK") }))
	t.Cleanup(plain.Close)
	plainAddr := plain.Listener.Addr().String()
	_, plainPort, _ := net.SplitHostPort(plainAddr)
	markerHost := "veyra-fixture.invalid:"+plainPort
	count := &atomic.Int64{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destination := addr
		if r.Host == markerHost { destination = plainAddr }
		if r.Method != http.MethodConnect || (r.Host != addr && r.Host != markerHost) {
			http.Error(w, "fixture only", http.StatusForbidden)
			return
		}
		remote, err := net.DialTimeout("tcp", destination, 2*time.Second)
		if err != nil {
			http.Error(w, "fixture unavailable", http.StatusBadGateway)
			return
		}
		defer remote.Close()
		client, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer client.Close()
		_ = client.SetDeadline(time.Now().Add(10*time.Second))
		_ = remote.SetDeadline(time.Now().Add(10*time.Second))
		if _, err = buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || buf.Flush() != nil {
			return
		}
		count.Add(1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = io.Copy(remote, buf)
			_ = remote.Close()
		}()
		_, _ = io.Copy(client, remote)
		_ = client.Close()
		<-done
	}))
	t.Cleanup(upstream.Close)
	return target.URL + "/generate_204", upstream.URL, "http://"+markerHost+"/wininet", count, func(ctx context.Context, ep connection.Endpoint, url string, timeout time.Duration) (int, error) {
		return connection.ProbePath(ctx, ep, url, timeout, roots)
	}
}

func connectionRuntimeFixture(t *testing.T, proxy sysproxy.Manager, assertApplied func(int, string), assertRestored func()) {
	t.Helper()
	target, upstream, markerURL, count, probe := testConnectionProbe(t)
	// A bogus environment proxy and wildcard bypass must not participate.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "*")
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "private")
	ep := api.DefaultEndpoint(dir)
	if runtime.GOOS != "windows" {
		short, err := os.MkdirTemp("/tmp", "veyra-connect-")
		if err != nil { t.Fatal(err) }
		t.Cleanup(func() { _ = os.RemoveAll(short) })
		ep.Address = filepath.Join(short, "ipc.sock")
	} else {
		ep.Address = fmt.Sprintf(`\\.\pipe\veyra-connection-%d-%d`, os.Getpid(), time.Now().UnixNano())
	}
	d, err := New(ctx, Options{Endpoint: ep, SysProxy: proxy, connectionProbe: probe})
	if err != nil { t.Fatal(err) }
	if err = d.Start(ctx); err != nil { t.Fatal(err) }
	defer func() {
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := d.Shutdown(shut); err != nil { t.Errorf("cleanup: %v", err) }
	}()
	client := api.NewClient(d.Address(), d.Token())
	defer client.Close()
	settings, err := client.GetSettings(ctx)
	if err != nil { t.Fatal(err) }
	settings.MixedPort = pickFreePort(t)
	settings.TestURL = target
	settings.TestTimeoutSec = 3
	settings.AutoSetSystemProxy = true
	if err = client.UpdateSettings(ctx, settings); err != nil { t.Fatal(err) }
	routes, err := client.ListRoutingProfiles(ctx)
	if err != nil { t.Fatal(err) }
	var route int64
	for _, r := range routes {
		if r.Name == "全局代理" { route = r.ID }
	}
	if route == 0 { t.Fatal("missing global mode") }
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	deadPort := dead.Addr().(*net.TCPAddr).Port
	// Keep a bound listener that rejects connections, eliminating a free-port
	// race and positively ensuring that it is not a working upstream.
	defer dead.Close()
	go func() {
		for {
			c, e := dead.Accept()
			if e != nil { return }
			_ = c.Close()
		}
	}()
	res, err := client.ImportContent(ctx, api.ImportReq{
		GroupID: 1, Content: upstream+"#good\nhttp://127.0.0.1:"+strconv.Itoa(deadPort)+"#dead",
	})
	if err != nil || len(res.Imported) != 2 { t.Fatalf("import count=%d error=%v", len(res.Imported), err) }
	ids := map[string]int64{}
	for _, p := range res.Imported { ids[p.Name] = p.ID }
	if ids["good"] == 0 || ids["dead"] == 0 { t.Fatal("imported node identity missing") }
	start := func(id int64) (*api.RuntimeStatus, error) {
		return client.StartProfile(ctx, api.StartProfileReq{ProfileID: id, RoutingProfileID: route})
	}

	// Failed initial upstream must not take over system proxy, even if the
	// core's local SOCKS handshake succeeds.
	if _, err = start(ids["dead"]); err == nil { t.Fatal("dead node accepted") }
	st, err := client.GetStatus(ctx)
	if err != nil || st.Running || st.SystemProxy || count.Load() != 0 { t.Fatalf("failed startup changed runtime: %+v %v", st, err) }
	if assertRestored != nil { assertRestored() }

	// A competing listener must remain unchanged and no system proxy enabled.
	conflict, err := net.Listen("tcp", net.JoinHostPort(settings.MixedListenAddr, strconv.Itoa(settings.MixedPort)))
	if err != nil { t.Fatal(err) }
	if _, err = start(ids["good"]); err == nil { _ = conflict.Close(); t.Fatal("port collision accepted") }
	if assertRestored != nil { assertRestored() }
	_ = conflict.Close()

	st, err = start(ids["good"])
	if err != nil || !st.Running || !st.SystemProxy || st.ConnectivityState != "verified" || count.Load() != 1 {
		t.Fatalf("working node not verified: %+v %v, tunnels=%d", st, err, count.Load())
	}
	if assertApplied != nil { assertApplied(settings.MixedPort, markerURL) }

	// A second click must keep the same listener and established streams,
	// yet perform a fresh HTTPS path check through the real mixed endpoint.
	started, beforeRepeat := d.engine.StartedAt(), count.Load()
	if st, err = start(ids["good"]); err != nil || !st.SystemProxy || st.ConnectivityState != "verified" ||
		!started.Equal(d.engine.StartedAt()) || count.Load() != beforeRepeat+1 {
		t.Fatalf("repeat selection restarted the core or missed a check: %v", err)
	}

	// Detect TLS failure with real traffic; no insecure cert bypass.
	epProbe := connection.Endpoint{Host: settings.MixedListenAddr, Port: settings.MixedPort}
	if _, err = connection.ProbePath(ctx, epProbe, target, 3*time.Second, x509.NewCertPool()); err == nil {
		t.Fatal("untrusted certificate accepted")
	}
	beforeSwitch := count.Load()
	// A new node with an unavailable upstream must roll back to the first
	// profile, verify it again, and only then reapply the OS proxy.
	if _, err = start(ids["dead"]); err == nil { t.Fatal("bad switch accepted") }
	st, err = client.GetStatus(ctx)
	if err != nil || !st.Running || st.ActiveProfileID != ids["good"] || !st.SystemProxy || st.ConnectivityState != "verified" || count.Load() <= beforeSwitch {
		t.Fatalf("failed switch did not restore previous verified path: %+v %v", st, err)
	}
	if assertApplied != nil { assertApplied(settings.MixedPort, markerURL) }

	if st, err = client.CheckConnection(ctx); err != nil || st.ConnectivityState != "verified" {
		t.Fatalf("explicit connectivity: %+v %v", st, err)
	}
	if err = client.StopCore(ctx); err != nil { t.Fatal(err) }
	st, err = client.GetStatus(ctx)
	if err != nil || st.Running || st.SystemProxy || st.ActiveProfileID != 0 || st.ConnectivityState != "stopped" {
		t.Fatalf("stop not restored: %+v %v", st, err)
	}
	if assertRestored != nil { assertRestored() }

	// The local-only mode must not pretend that the remote path was tested.
	settings, err = client.GetSettings(ctx)
	if err != nil { t.Fatal(err) }
	settings.AutoSetSystemProxy = false
	if err = client.UpdateSettings(ctx, settings); err != nil { t.Fatal(err) }
	st, err = start(ids["dead"])
	if err != nil || !st.Running || st.SystemProxy || st.ConnectivityState != "untested" {
		t.Fatalf("local core readiness conflated with remote: %+v %v", st, err)
	}
	on := true
	if _, err = client.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &on}); err == nil || !strings.Contains(err.Error(), "未接管系统代理") {
		t.Fatalf("manual takeover of dead path not blocked: %v", err)
	}
	st, _ = client.GetStatus(ctx)
	if st == nil || st.SystemProxy || st.ConnectivityState != "failed" { t.Fatalf("failure not visible: %+v", st) }
	if err = client.StopCore(ctx); err != nil { t.Fatal(err) }
	if assertRestored != nil { assertRestored() }
}
func TestConnectionManagerRealMixedHTTPS(t *testing.T) {
	connectionRuntimeFixture(t, sysproxy.NewMemoryManager(), nil, nil)
}
