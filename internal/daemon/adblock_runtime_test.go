package daemon

import (
	"context"
	"fmt"
	"testing"

	"veyra/internal/core/builder"
	"veyra/internal/core/singbox"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestEmbeddedAdBlockActuallyRejectsDomainRatherThanHidingIt(t *testing.T) {
	upstream := markerEndpoint(t, 'A', true)
	p, e := parser.ParseLink(fmt.Sprintf("socks5://%s#local-fixture", upstream.Addr()))
	if e != nil {
		t.Fatal(e)
	}
	s := storage.DefaultSettings()
	s.MixedPort = pickFreePort(t)
	s.AdBlockEnabled = true
	s.AdBlockDomains = []string{"ads.runtime-test.invalid"}
	rp := &storage.RoutingProfile{Name: "全局代理", FinalOutbound: "proxy"}
	raw, e := builder.Build(builder.BuildInput{Profile: p, RoutingProfile: rp, Settings: s})
	if e != nil {
		t.Fatal(e)
	}
	engine := singbox.NewEngine(nil)
	defer engine.Stop()
	if e = engine.Start(context.Background(), raw); e != nil {
		t.Fatal(e)
	}
	expectSocksRejected(t, s.MixedPort, "ads.runtime-test.invalid", upstream)
	expectSocksRejected(t, s.MixedPort, "sub.ads.runtime-test.invalid", upstream)
	c := routedMarker(t, s.MixedPort, "notads.runtime-test.invalid", 443, 'A')
	_ = c.Close()
	// Turning the feature off changes the actual emitted rule set; the
	// previously blocked host must reach the local synthetic outbound.
	s.AdBlockEnabled = false
	raw, e = builder.Build(builder.BuildInput{Profile: p, RoutingProfile: rp, Settings: s})
	if e != nil {
		t.Fatal(e)
	}
	if e = engine.Reload(context.Background(), raw); e != nil {
		t.Fatal(e)
	}
	c = routedMarker(t, s.MixedPort, "ads.runtime-test.invalid", 443, 'A')
	_ = c.Close()
}
