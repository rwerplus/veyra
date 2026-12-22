package daemon

import (
	"testing"
	"time"
	"veyra/internal/storage"
)

func TestSubscriptionScheduleUsesExplicitIntervalAndBackoff(t *testing.T) {
	now := time.Now()
	g := storage.Group{SubURL: "https://example.invalid/sub", SubAutoUpdateMin: 5, SubLastUpdatedAt: now.Add(-6 * time.Minute).Unix()}
	if !subscriptionDue(g, now, time.Time{}) {
		t.Fatal("due subscription not scheduled")
	}
	if subscriptionDue(g, now, now.Add(-time.Minute)) {
		t.Fatal("recent failed attempt was immediately retried")
	}
	g.SubAutoUpdateMin = 0
	if subscriptionDue(g, now, time.Time{}) {
		t.Fatal("manual subscription scheduled")
	}
}
