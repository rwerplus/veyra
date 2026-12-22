package storage

import (
	"net/url"
	"strings"
	"unicode"
)

func ValidTestURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && len(raw) <= 2048
}
func ValidSubscriptionAgent(s string) bool {
	if len(s) == 0 || len(s) > 256 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r > 126 {
			return false
		}
	}
	return true
}
func NormalizeClientTestSettings(s *GlobalSettings) {
	defaults := DefaultSettings()
	if s.TestMode != "tcp" && s.TestMode != "url" {
		s.TestMode = defaults.TestMode
	}
	if !ValidTestURL(s.TestURL) {
		s.TestURL = defaults.TestURL
	}
	if s.TestConcurrency < 1 || s.TestConcurrency > 16 {
		s.TestConcurrency = defaults.TestConcurrency
	}
	if s.TestTimeoutSec < 3 || s.TestTimeoutSec > 20 {
		s.TestTimeoutSec = defaults.TestTimeoutSec
	}
	if !ValidSubscriptionAgent(strings.TrimSpace(s.SubscriptionUserAgent)) {
		s.SubscriptionUserAgent = defaults.SubscriptionUserAgent
	}
	if s.SubscriptionTimeoutSec < 5 || s.SubscriptionTimeoutSec > 60 {
		s.SubscriptionTimeoutSec = defaults.SubscriptionTimeoutSec
	}
}
