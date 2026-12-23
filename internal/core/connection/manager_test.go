package connection

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestEvidenceInvalidatedByRuntimeGeneration(t *testing.T) {
	var m Manager
	m.Record("first", Evidence{State:"verified", LatencyMS:12})
	if m.Status("first").State!="verified" || m.Status("second").State!="untested" || m.Status("").State!="stopped" {
		t.Fatal("connectivity status leaked across runtime generations")
	}
}
func TestLocalCheckRejectsUnrelatedTCPListener(t *testing.T) {
	ln, err := net.Listen("tcp","127.0.0.1:0")
	if err != nil {t.Fatal(err)}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {return}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(time.Second))
		_, _ = c.Write([]byte("HTTP"))
	}()
	ep:=Endpoint{Host:"127.0.0.1",Port:ln.Addr().(*net.TCPAddr).Port}
	if VerifyListener(context.Background(),ep)==nil {t.Fatal("plain TCP listener incorrectly treated as proxy")}
}
