//go:build linux

package tun

import "testing"

func TestEffectiveNetAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		status   string
		expected bool
	}{
		{"CapPrm: 0000000000001000\nCapEff: 0000000000000000", false},
		{"CapEff:\t0000000000001000", true},
		{"CapEff:\t0000000000001001", true},
		{"CapEff:\tinvalid", false},
		{"CapPrm:\t0000000000001000", false},
	} {
		if got := hasNetAdmin(tc.status); got != tc.expected {
			t.Fatalf("effective capabilities parsed incorrectly: %v", got)
		}
	}
}
