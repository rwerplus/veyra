//go:build linux && tun_integration

package tun

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"veyra/internal/core/builder"
	"veyra/internal/core/singbox"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

// Runs only inside the disposable CI namespace. The private alias is created
// there, never on the host; all application traffic terminates at our fixture.
func TestIsolatedAuthenticatedLAN(t *testing.T) {
	if os.Getenv("RUN_ISOLATED_TUN_TEST") != "1" {
		t.Skip("isolated CI namespace required")
	}
	ns, e := os.Readlink("/proc/self/ns/net")
	if e != nil {
		t.Fatal(e)
	}
	hostNS, e := os.Readlink("/proc/1/ns/net")
	if e != nil || ns == hostNS {
		t.Fatal("refusing host network")
	}
	s := storage.DefaultSettings()
	s.MixedPort = 42080
	s.AllowLAN = true
	s.LANPort = 42081
	s.LANListenAddr = "10.77.0.1"
	s.LANUsername = "fixture"
	s.LANPassword = "FixtureOnly20261222SecretA"
	p, e := parser.ParseLink("socks5://192.0.2.10:41080#isolated-lan")
	if e != nil {
		t.Fatal(e)
	}
	raw, e := builder.Build(builder.BuildInput{Profile: p, Settings: s})
	if e != nil {
		t.Fatal(e)
	}
	engine := singbox.NewEngine(func(_, message string) {
		if strings.Contains(message, s.LANPassword) {
			t.Error("credential exposed in diagnostic log")
		}
	})
	if e = engine.Start(context.Background(), raw); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := engine.Stop(); e != nil {
			t.Error(e)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if e = singbox.VerifyLANListener(ctx, s); e != nil {
		t.Fatal(e)
	}
	dial := func() net.Conn {
		c, e := net.DialTimeout("tcp", "10.77.0.1:42081", 2*time.Second)
		if e != nil {
			t.Fatal(e)
		}
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		return c
	}
	checkMarker := func(r io.Reader, w io.Writer) {
		if _, e := w.Write([]byte("tun-probe")); e != nil {
			t.Fatal(e)
		}
		b := make([]byte, len("tun-marker"))
		if _, e := io.ReadFull(r, b); e != nil || string(b) != "tun-marker" {
			t.Fatal("authenticated proxy did not deliver fixture marker")
		}
	}
	// SOCKS4 has no password. A matching known username alone must be rejected.
	c := dial()
	if _, e := c.Write(append([]byte{4, 1, 160, 121, 192, 0, 2, 12}, []byte(s.LANUsername+"\x00")...)); e != nil {
		t.Fatal(e)
	}
	// The pinned sing library writes a four-byte SOCKS4 rejection when the
	// rejected response's destination is zero (Addr.AsSlice is nil), not
	// the usual eight bytes. Require the actual rejection code plus EOF;
	// verify fixture counters after this test, not just a transport close.
	b := make([]byte, 2)
	if _, e := io.ReadFull(c, b); e != nil || b[0] != 0 || b[1] != 91 {
		t.Fatalf("SOCKS4 username-only authentication was not explicitly rejected: response=%v err=%v", b, e)
	}
	tail, e := io.ReadAll(c)
	if (e != nil && !errors.Is(e, syscall.ECONNRESET)) || (len(tail) != 2 && len(tail) != 6) {
		t.Fatalf("rejected SOCKS4 stream did not close with expected reply: tail=%v err=%v", tail, e)
	}
	for _, v := range tail {
		if v != 0 {
			t.Fatal("SOCKS4 rejection contained unexpected payload")
		}
	}
	_ = c.Close()
	httpProbe := func(password string, sendAuth bool, want int) {
		c := dial()
		defer c.Close()
		header := ""
		if sendAuth {
			header = "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(s.LANUsername+":"+password)) + "\r\n"
		}
		if _, e := fmt.Fprintf(c, "CONNECT 192.0.2.12:41081 HTTP/1.1\r\nHost: 192.0.2.12:41081\r\n%s\r\n", header); e != nil {
			t.Fatal(e)
		}
		br := bufio.NewReader(c)
		res, e := http.ReadResponse(br, &http.Request{Method: "CONNECT"})
		if e != nil || res.StatusCode != want {
			t.Fatalf("HTTP proxy response expected %d", want)
		}
		if want == 200 {
			checkMarker(br, c)
		}
	}
	httpProbe("", false, 407)
	httpProbe("not-the-password", true, 407)
	httpProbe(s.LANPassword, true, 200)
	c = dial()
	defer c.Close()
	writeRead := func(req []byte, want []byte) {
		if _, e := c.Write(req); e != nil {
			t.Fatal(e)
		}
		r := make([]byte, len(want))
		if _, e := io.ReadFull(c, r); e != nil || string(r) != string(want) {
			t.Fatal("unexpected SOCKS5 handshake")
		}
	}
	writeRead([]byte{5, 1, 2}, []byte{5, 2})
	auth := append([]byte{1, byte(len(s.LANUsername))}, []byte(s.LANUsername)...)
	auth = append(auth, byte(len(s.LANPassword)))
	auth = append(auth, []byte(s.LANPassword)...)
	writeRead(auth, []byte{1, 0})
	if _, e := c.Write([]byte{5, 1, 0, 1, 192, 0, 2, 12, 160, 121}); e != nil {
		t.Fatal(e)
	}
	reply := make([]byte, 4)
	if _, e := io.ReadFull(c, reply); e != nil || reply[0] != 5 || reply[1] != 0 || reply[3] != 1 {
		t.Fatal("SOCKS5 target not connected")
	}
	pad := make([]byte, 6)
	if _, e := io.ReadFull(c, pad); e != nil {
		t.Fatal(e)
	}
	checkMarker(c, c)
	_ = c.Close()
	if e = engine.Stop(); e != nil {
		t.Fatal(e)
	}
	if conn, e := net.DialTimeout("tcp", "10.77.0.1:42081", 150*time.Millisecond); e == nil {
		_ = conn.Close()
		t.Fatal("shared listener remained open after stop")
	}
}
