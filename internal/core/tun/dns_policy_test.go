package tun

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
)

func testDNSDoc(t *testing.T, opts Options) map[string]any {
	t.Helper()
	doc := decode(t, []byte(embeddedFixture))
	route := doc["route"].(map[string]any)
	route["rules"] = append(route["rules"].([]any),
		map[string]any{"domain": "only.cn", "action": "route", "outbound": "proxy"},
		map[string]any{"domain_suffix": []string{"skip.cn"}, "action": "reject"},
		map[string]any{"domain_suffix": []string{"cn", "qq.com", "unrelated.example"}, "action": "route", "outbound": "direct"})
	in, _ := json.Marshal(doc)
	raw, err := Build(t.Context(), in, opts)
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, raw)["dns"].(map[string]any)
}

func TestManagedDNSModes(t *testing.T) {
	for mask := 0; mask < 8; mask++ {
		opts := DefaultOptions()
		opts.FakeIP, opts.SplitDNS, opts.ParallelDNS = mask&1 != 0, mask&2 != 0, mask&4 != 0
		config := testDNSDoc(t, opts)
		var tags []string
		for _, item := range config["servers"].([]any) {
			s := item.(map[string]any)
			tag := s["tag"].(string)
			tags = append(tags, tag)
			if tag == hostsTag || tag == localTag || tag == fakeTag {
				continue
			}
			if s["type"] != "https" || s["tls"].(map[string]any)["insecure"] != false {
				t.Fatal("unprotected resolver")
			}
			if (tag == DNSTag || tag == remoteAltTag) != (s["detour"] == "proxy") {
				t.Fatalf("wrong resolver path %s", tag)
			}
		}
		if slices.Contains(tags, chinaTag) != opts.SplitDNS || slices.Contains(tags, chinaAltTag) != (opts.SplitDNS && opts.ParallelDNS) ||
			slices.Contains(tags, remoteAltTag) != (opts.ParallelDNS && !opts.FakeIP) || slices.Contains(tags, fakeTag) != opts.FakeIP {
			t.Fatalf("mode %d unexpected tags: %v", mask, tags)
		}
		if mask == 0 && config["rules"] != nil {
			t.Fatal("changed default DNS")
		}
	}
	if domesticScope(nil, nil, false) != nil {
		t.Fatal("global proxy sent queries directly")
	}
	original := map[string]any{"final": DNSTag}
	if err := configureDNS(original, Options{SplitDNS: true}, nil, nil, "proxy"); err != nil || len(original) != 1 {
		t.Fatal("split without eligible direct names altered the original resolver")
	}
	if domesticScope([]any{
		map[string]any{"process_name": "protected.exe", "action": "route", "outbound": "proxy"},
		map[string]any{"domain_suffix": "cn", "action": "route", "outbound": "direct"},
	}, nil, false) != nil {
		t.Fatal("process policy was bypassed")
	}
}

// Replace only upstream servers with isolated, simultaneous UDP fixtures.
// The real sing-box router must classify names and select the winner.
func TestParallelDNSRouting(t *testing.T) {
	opts := DefaultOptions()
	opts.SplitDNS, opts.ParallelDNS = true, true
	config := testDNSDoc(t, opts)
	var crossed atomic.Bool
	var first, second sync.Once
	primaryStarted, altStarted := make(chan struct{}), make(chan struct{})
	servers := config["servers"].([]any)
	for i, item := range servers {
		s := item.(map[string]any)
		tag := s["tag"].(string)
		if tag == hostsTag {
			s["path"] = t.TempDir() + "/missing"
			continue
		}
		if tag == localTag {
			continue
		}
		pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		handler := dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
			name := q.Question[0].Name
			domestic := name == "news.cn." || name == "www.qq.com." || name == "failure.cn."
			if tag == BootstrapTag || domestic != (tag == chinaTag || tag == chinaAltTag) {
				crossed.Store(true)
			}
			msg := new(dns.Msg).SetReply(q)
			addr := "192.0.2.10"
			if tag == chinaTag || tag == chinaAltTag {
				addr = "192.0.2.20"
			}
			switch q.Question[0].Name {
			case "parallel.example.":
				switch tag {
				case DNSTag:
					first.Do(func() { close(primaryStarted) })
					select {
					case <-altStarted:
					case <-time.After(2 * time.Second):
						t.Error("second request not concurrent")
					}
					return // drop primary
				case remoteAltTag:
					second.Do(func() { close(altStarted) })
					select {
					case <-primaryStarted:
					case <-time.After(2 * time.Second):
						t.Error("primary not concurrent")
					}
				}
			case "negative.example.":
				msg.Rcode = dns.RcodeNameError
			case "partial.example.":
				if tag == DNSTag {
					msg.Rcode = dns.RcodeServerFailure
				}
			case "failure.cn.":
				msg.Rcode = dns.RcodeServerFailure
			}
			if msg.Rcode == dns.RcodeSuccess {
				msg.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 30}, A: net.ParseIP(addr)}}
			}
			_ = w.WriteMsg(msg)
		})
		srv := &dns.Server{PacketConn: pc, Handler: handler}
		go func() { _ = srv.ActivateAndServe() }()
		t.Cleanup(func() { _ = srv.Shutdown(); _ = pc.Close() })
		servers[i] = map[string]any{"type": "udp", "tag": tag, "server": "127.0.0.1", "server_port": pc.LocalAddr().(*net.UDPAddr).Port}
	}
	ctx := include.Context(t.Context())
	raw, _ := json.Marshal(map[string]any{"dns": config, "log": map[string]any{"disabled": true}})
	parsed, err := singjson.UnmarshalExtendedContext[option.Options](ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := box.New(box.Options{Context: ctx, Options: parsed})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	if err = instance.Start(); err != nil {
		t.Fatal(err)
	}
	router := service.FromContext[adapter.DNSRouter](ctx)
	query := func(name, want string, code int) {
		t.Helper()
		req, cancel := context.WithTimeout(adapter.WithContext(ctx, &adapter.InboundContext{Inbound: InboundTag}), 3*time.Second)
		defer cancel()
		msg, err := router.Exchange(req, new(dns.Msg).SetQuestion(dns.Fqdn(name), dns.TypeA), adapter.DNSQueryOptions{})
		if err != nil || msg == nil || msg.Rcode != code {
			t.Fatalf("%s: %v %v", name, msg, err)
		}
		if want != "" && (len(msg.Answer) != 1 || msg.Answer[0].(*dns.A).A.String() != want) {
			t.Fatalf("%s wrong provider: %v", name, msg)
		}
	}
	query("parallel.example", "192.0.2.10", 0)
	query("only.cn", "192.0.2.10", 0)
	query("sub.skip.cn", "192.0.2.10", 0)
	query("unrelated.example", "192.0.2.10", 0)
	query("notqq.com", "192.0.2.10", 0)
	query("negative.example", "", dns.RcodeNameError)
	query("partial.example", "192.0.2.10", 0)
	query("news.cn", "192.0.2.20", 0)
	query("www.qq.com", "192.0.2.20", 0)
	query("failure.cn", "", dns.RcodeServerFailure)
	if crossed.Load() {
		t.Fatal("unexpected fallback or bootstrap query")
	}
}
