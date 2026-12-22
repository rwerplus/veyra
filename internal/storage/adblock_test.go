package storage

import "testing"

func TestDomainFilterValidationAndBoundary(t *testing.T) {
	d, e := NormalizeAdBlockDomains([]string{" .Ads.Example.com. ", "ads.example.com", "track.example.net"})
	if e != nil || len(d) != 2 {
		t.Fatalf("normalization failed: %v", e)
	}
	s := DefaultSettings()
	s.AdBlockEnabled = true
	s.AdBlockDomains = d
	for _, host := range []string{"ADS.EXAMPLE.COM.", "sub.ads.example.com", "https://sub.ads.example.com/path", "ads.example.com:443"} {
		if MatchAdBlock(s, host) != "ads.example.com" {
			t.Fatalf("did not match %s", host)
		}
	}
	for _, host := range []string{"badads.example.com", "ads.example.com.evil", "example.com", "127.0.0.1"} {
		if MatchAdBlock(s, host) != "" {
			t.Fatalf("unexpected match %s", host)
		}
	}
	for _, bad := range []string{"https://ads.example.com", "*.ads.example.com", "1.2.3.4", "foo", "foo..com", "foo.com:443"} {
		if _, e := NormalizeAdBlockDomains([]string{bad}); e == nil {
			t.Fatalf("accepted invalid domain %s", bad)
		}
	}
}
