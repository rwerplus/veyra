package reactshell

import (
	"net"
	"testing"
)

func TestLocalNetworkOptions(t *testing.T) {
	b := &Bridge{}
	for _, h := range []string{"192.0.2.1", "0.0.0.0", "example.com", "::"} {
		if _, err := b.LocalNetworkOptions(h, 2080, 2081); err == nil {
			t.Fatal("nonlocal port check accepted")
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	opt, err := b.LocalNetworkOptions("127.0.0.1", port, port+1)
	if err != nil || opt.SuggestedPort == port || opt.SuggestedPort == port+1 || opt.SuggestedPort < 1024 {
		t.Fatalf("port selection: %d %v", opt.SuggestedPort, err)
	}
}
