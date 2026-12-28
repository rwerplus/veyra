package tun

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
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

func TestFakeIPConfig(t *testing.T) {
	opts := DefaultOptions()
	opts.FakeIP = true
	raw, err := Build(t.Context(), []byte(embeddedFixture), opts)
	if err != nil {
		t.Fatal(err)
	}
	doc := decode(t, raw)
	servers := doc["dns"].(map[string]any)["servers"].([]any)
	if len(servers) != 5 || servers[3].(map[string]any)["type"] != "local" || servers[4].(map[string]any)["type"] != "fakeip" {
		t.Fatal("DNS servers")
	}
	if doc["route"].(map[string]any)["default_domain_resolver"].(map[string]any)["server"] != DNSTag ||
		doc["outbounds"].([]any)[0].(map[string]any)["domain_resolver"].(map[string]any)["server"] != BootstrapTag {
		t.Fatal("must keep real, encrypted outbound and proxy bootstrap resolution")
	}
	opts.Spec.IPv4 = netip.MustParsePrefix("198.18.0.1/30")
	if _, err = Build(t.Context(), []byte(embeddedFixture), opts); err == nil {
		t.Fatal("conflicting TUN subnet accepted")
	}
}

// Drive the pinned sing-box router and Fake-IP store, without creating a
// virtual adapter or contacting real resolvers. Only upstream DNS responses
// and the system hosts file are replaced by deterministic fixtures.
func TestFakeIPDNSExchange(t *testing.T) {
	ctx := include.Context(t.Context())
	opts := DefaultOptions()
	opts.FakeIP = true
	opts.LocalDomains = []string{"staff.example.org"}
	raw, err := Build(ctx, []byte(embeddedFixture), opts)
	if err != nil {
		t.Fatal(err)
	}
	config := decode(t, raw)["dns"].(map[string]any)
	dir := t.TempDir()
	file := func(name, data string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	hosts := file("hosts", "192.0.2.27 host.example.net Alias.Example.net intranet.staff.example.org # aliases\n2001:db8::27 host.example.net\n")
	lan := file("local", "10.2.3.4 printer nas.lan pc.local dev.corp dev.internal svc.home.arpa git.staff.example.org staff.example.org\n")
	real := file("real", "192.0.2.21 www.public.example msftconnecttest.com\n")
	servers := config["servers"].([]any)
	for i, item := range servers {
		s := item.(map[string]any)
		tag := s["tag"].(string)
		switch tag {
		case hostsTag:
			s["path"] = hosts
		case localTag:
			servers[i] = map[string]any{"type": "hosts", "tag": tag, "path": lan}
		case DNSTag, BootstrapTag:
			servers[i] = map[string]any{"type": "hosts", "tag": tag, "path": real}
		}
	}
	content, err := json.Marshal(map[string]any{"dns": config, "log": map[string]any{"disabled": true}})
	if err != nil {
		t.Fatal(err)
	}
	options, err := singjson.UnmarshalExtendedContext[option.Options](ctx, content)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	if err = instance.Start(); err != nil {
		t.Fatal(err)
	}
	router := service.FromContext[adapter.DNSRouter](ctx)
	manager := service.FromContext[adapter.DNSTransportManager](ctx)
	if router == nil || manager == nil || manager.FakeIP() == nil {
		t.Fatal("missing DNS router or mapping store")
	}
	query := func(inbound, name string, qtype uint16) netip.Addr {
		t.Helper()
		req, cancel := context.WithTimeout(adapter.WithContext(ctx, &adapter.InboundContext{Inbound: inbound}), 2*time.Second)
		defer cancel()
		response, err := router.Exchange(req, new(dns.Msg).SetQuestion(dns.Fqdn(name), qtype), adapter.DNSQueryOptions{})
		if err != nil || response == nil || response.Rcode != dns.RcodeSuccess {
			t.Fatalf("%s type %d: %v %v", name, qtype, response, err)
		}
		if len(response.Answer) == 0 {
			return netip.Addr{}
		}
		switch record := response.Answer[0].(type) {
		case *dns.A:
			return netip.MustParseAddr(record.A.String())
		case *dns.AAAA:
			return netip.MustParseAddr(record.AAAA.String())
		}
		t.Fatalf("unexpected answer to %s", name)
		return netip.Addr{}
	}
	check := func(name, expected string, qtype uint16) {
		t.Helper()
		if ip := query(InboundTag, name, qtype); ip.String() != expected {
			t.Fatalf("%s got %s, want %s", name, ip, expected)
		}
	}
	for _, name := range []string{"printer", "nas.lan", "pc.local", "dev.corp", "dev.internal", "svc.home.arpa", "git.staff.example.org", "staff.example.org"} {
		check(name, "10.2.3.4", dns.TypeA)
	}
	for _, name := range []string{"host.example.net", "alias.example.net", "intranet.staff.example.org"} {
		check(name, "192.0.2.27", dns.TypeA)
	}
	check("host.example.net", "2001:db8::27", dns.TypeAAAA)
	check("localhost", "127.0.0.1", dns.TypeA)
	check("msftconnecttest.com", "192.0.2.21", dns.TypeA)
	for _, tt := range []struct {
		name, pool string
		kind       uint16
	}{
		{"www.public.example", fakeIPv4, dns.TypeA}, {"www.public.example", fakeIPv6, dns.TypeAAAA},
		{"notstaff.example.org", fakeIPv4, dns.TypeA}, {"nas.lan.example", fakeIPv4, dns.TypeA},
	} {
		ip := query(InboundTag, tt.name, tt.kind)
		if !netip.MustParsePrefix(tt.pool).Contains(ip) {
			t.Fatalf("%s outside %s: %s", tt.name, tt.pool, ip)
		}
		if name, ok := manager.FakeIP().Store().Lookup(ip); !ok || name != tt.name {
			t.Fatal("missing reverse mapping")
		}
	}
	if ip := query("mixed-in", "www.public.example", dns.TypeA); ip.String() != "192.0.2.21" {
		t.Fatalf("unrelated inbound used %v", ip)
	}
	for _, name := range []string{"www.public.example", "host.example.net"} {
		if query(InboundTag, name, dns.TypeHTTPS).IsValid() {
			t.Fatal("unexpected HTTPS address hint")
		}
	}
}
