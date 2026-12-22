package tun

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWaitDoesNotClaimUnverifiedReadback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	wanted := errors.New("fixture route mismatch")
	err := wait(ctx, func(context.Context) error { cancel(); return wanted })
	if !errors.Is(err, wanted) {
		t.Fatalf("route failure lost: %v", err)
	}
}
func TestWaitStopsAfterSuccessfulReadback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	err := wait(ctx, func(context.Context) error { calls++; return nil })
	if err != nil || calls != 1 {
		t.Fatalf("unexpected readback: %d %v", calls, err)
	}
}
