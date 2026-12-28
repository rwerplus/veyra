//go:build linux && tun_integration

// Command testfixture is a deliberately closed SOCKS5 and HTTPS DNS fixture
// for the disposable TUN integration namespaces. It never dials arbitrary
// addresses. It is excluded from ordinary application builds.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	proxyAddress  = "192.0.2.10:41080"
	dohAddress    = "192.0.2.11:443"
	markerAddress = "192.0.2.12:41081"
	clientAddress = "192.0.2.1"
)

type counts struct {
	Accepted          int `json:"accepted"`
	MarkerConnections int `json:"marker_connections"`
	MarkerReplies     int `json:"marker_replies"`
	DoHTunnels        int `json:"doh_tunnels"`
	DoHQueries        int `json:"doh_queries"`
	BootstrapQueries  int `json:"bootstrap_queries"`
	BootstrapA        int `json:"bootstrap_a"`
	DirectDoH         int `json:"direct_doh"`
	Denied            int `json:"denied"`
}
type fixture struct {
	mu     sync.Mutex
	stats  counts
	report string
}

func (f *fixture) update(fn func(*counts)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.stats)
	data, err := json.Marshal(f.stats)
	if err != nil {
		log.Fatal("fixture stats encoding failed")
	}
	tmp := f.report + ".tmp"
	if err = os.WriteFile(tmp, data, 0644); err != nil {
		log.Fatal("fixture stats write failed")
	}
	if err = os.Rename(tmp, f.report); err != nil {
		log.Fatal("fixture stats atomic replacement failed")
	}
}
func (f *fixture) socks(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(12 * time.Second))
	f.update(func(s *counts) { s.Accepted++ })
	head := make([]byte, 2)
	if _, err := io.ReadFull(c, head); err != nil || head[0] != 5 || head[1] == 0 {
		return
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	if !bytes.Contains(methods, []byte{0}) {
		_, _ = c.Write([]byte{5, 255})
		return
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil {
		return
	}
	// Accept only CONNECT to IPv4 fixture IPs, never a DNS name or other
	// address family that could escape the controlled environment.
	if req[0] != 5 || req[1] != 1 || req[2] != 0 || req[3] != 1 {
		f.update(func(s *counts) { s.Denied++ })
		_, _ = c.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	addr := make([]byte, 6)
	if _, err := io.ReadFull(c, addr); err != nil {
		return
	}
	dst := net.JoinHostPort(net.IP(addr[:4]).String(), fmt.Sprint(binary.BigEndian.Uint16(addr[4:])))
	replyOK := []byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}
	switch dst {
	case markerAddress:
		f.update(func(s *counts) { s.MarkerConnections++ })
		if _, err := c.Write(replyOK); err != nil {
			return
		}
		payload := make([]byte, len("tun-probe"))
		if _, err := io.ReadFull(c, payload); err != nil {
			return
		}
		if string(payload) == "tun-bench" {
			// One fixed, bounded MiB. Never dial or forward an arbitrary target.
			var block [32768]byte
			block[0] = 0x56
			for range 32 {
				if _, err := c.Write(block[:]); err != nil {
					return
				}
			}
			return
		}
		if string(payload) != "tun-probe" {
			return
		}
		if _, err := c.Write([]byte("tun-marker")); err == nil {
			f.update(func(s *counts) { s.MarkerReplies++ })
		}
	case dohAddress:
		up, err := net.DialTimeout("tcp4", dohAddress, 2*time.Second)
		if err != nil {
			_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
			return
		}
		defer up.Close()
		_ = up.SetDeadline(time.Now().Add(12 * time.Second))
		f.update(func(s *counts) { s.DoHTunnels++ })
		if _, err = c.Write(replyOK); err != nil {
			return
		}
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(up, c)
			if tcp, ok := up.(*net.TCPConn); ok {
				_ = tcp.CloseWrite()
			}
			close(done)
		}()
		_, _ = io.Copy(c, up)
		_ = c.Close()
		_ = up.Close()
		<-done
	default:
		f.update(func(s *counts) { s.Denied++ })
		_, _ = c.Write([]byte{5, 2, 0, 1, 0, 0, 0, 0, 0, 0})
	}
}

type dnsQuestion struct {
	name  string
	qtype uint16
	end   int
}

func parseQuestion(query []byte) (dnsQuestion, error) {
	var q dnsQuestion
	if len(query) < 17 || query[2]&0x80 != 0 || binary.BigEndian.Uint16(query[4:6]) != 1 {
		return q, errors.New("invalid fixture DNS request")
	}
	off := 12
	var labels []string
	for {
		if off >= len(query) {
			return q, io.ErrUnexpectedEOF
		}
		n := int(query[off])
		off++
		if n == 0 {
			break
		}
		if n > 63 || off+n > len(query) {
			return q, errors.New("invalid fixture DNS label")
		}
		labels = append(labels, string(query[off:off+n]))
		off += n
	}
	if off+4 > len(query) || binary.BigEndian.Uint16(query[off+2:off+4]) != 1 {
		return q, errors.New("fixture only supports IN queries")
	}
	q.name = strings.ToLower(strings.Join(labels, "."))
	q.qtype = binary.BigEndian.Uint16(query[off : off+2])
	q.end = off + 4
	return q, nil
}
func dnsAnswer(query []byte, q dnsQuestion, ip4 []byte) []byte {
	// Preserve the original question. An AAAA lookup for the IPv4-only
	// fixture node receives a deterministic NOERROR/NODATA response.
	answers := byte(0)
	if len(ip4) == 4 {
		answers = 1
	}
	answer := []byte{query[0], query[1], 0x81, 0x80, 0, 1, 0, answers, 0, 0, 0, 0}
	answer = append(answer, query[12:q.end]...)
	if answers != 0 {
		answer = append(answer, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		answer = append(answer, ip4...)
	}
	return answer
}
func (f *fixture) doh(w http.ResponseWriter, r *http.Request) {
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		http.Error(w, "bad peer", 400)
		return
	}
	if r.URL.Path != "/dns-query" {
		http.NotFound(w, r)
		return
	}
	var query []byte
	switch r.Method {
	case http.MethodPost:
		query, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	case http.MethodGet:
		query, err = base64.RawURLEncoding.DecodeString(r.URL.Query().Get("dns"))
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err != nil || len(query) > 4096 {
		http.Error(w, "bad request", 400)
		return
	}
	q, err := parseQuestion(query)
	if err != nil {
		http.Error(w, "bad question", 400)
		return
	}
	bootstrap := remote == clientAddress && q.name == "node.fixture.test" && (q.qtype == 1 || q.qtype == 28)
	if remote == clientAddress && !bootstrap {
		f.update(func(s *counts) { s.DirectDoH++ })
		http.Error(w, "ordinary direct DNS forbidden", http.StatusForbidden)
		return
	}
	var ip4 []byte
	switch {
	case bootstrap:
		if q.qtype == 1 {
			ip4 = []byte{192, 0, 2, 10}
		}
	case q.name == "probe.test" && q.qtype == 1:
		ip4 = []byte{192, 0, 2, 123}
	default:
		f.update(func(s *counts) { s.Denied++ })
		http.Error(w, "unexpected fixture DNS query", 400)
		return
	}
	answer := dnsAnswer(query, q, ip4)
	w.Header().Set("Content-Type", "application/dns-message")
	w.Header().Set("Cache-Control", "no-store")
	if _, err = w.Write(answer); err == nil {
		f.update(func(s *counts) {
			if bootstrap {
				s.BootstrapQueries++
				if q.qtype == 1 {
					s.BootstrapA++
				}
			} else {
				s.DoHQueries++
			}
		})
	}
}

func main() {
	cert := flag.String("cert", "", "test-only TLS certificate")
	key := flag.String("key", "", "test-only TLS private key")
	report := flag.String("report", "", "fixture counters JSON")
	ready := flag.String("ready", "", "fixture readiness file")
	flag.Parse()
	if *cert == "" || *key == "" || *report == "" || *ready == "" {
		log.Fatal("required fixture options missing")
	}
	// A hosted CI script starts this exclusively in its separate fixture namespace.
	self, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		log.Fatal(err)
	}
	initNS, err := os.Readlink("/proc/1/ns/net")
	if err != nil || self == initNS {
		log.Fatal("refusing to listen outside disposable namespace")
	}
	pair, err := tls.LoadX509KeyPair(*cert, *key)
	if err != nil {
		log.Fatal("fixture TLS keypair invalid")
	}
	socks, err := net.Listen("tcp4", proxyAddress)
	if err != nil {
		log.Fatal(err)
	}
	defer socks.Close()
	doh, err := net.Listen("tcp4", dohAddress)
	if err != nil {
		log.Fatal(err)
	}
	defer doh.Close()
	f := &fixture{report: *report}
	f.update(func(*counts) {})
	server := &http.Server{
		Handler:           http.HandlerFunc(f.doh),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}},
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       6 * time.Second,
		WriteTimeout:      6 * time.Second,
	}
	errCh := make(chan error, 2)
	go func() {
		for {
			c, err := socks.Accept()
			if err != nil {
				errCh <- err
				return
			}
			go f.socks(c)
		}
	}()
	go func() { errCh <- server.ServeTLS(doh, "", "") }()
	if err = os.WriteFile(*ready, []byte("ready\n"), 0644); err != nil {
		log.Fatal("fixture readiness write failed")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-ctx.Done():
	case err := <-errCh:
		log.Fatalf("fixture listener stopped: %v", err)
	}
	_ = socks.Close()
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(sctx)
	f.update(func(*counts) {})
}
