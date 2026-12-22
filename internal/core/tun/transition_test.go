package tun

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// This fixture tests transaction orchestration only. It is intentionally not
// represented as a real TUN or operating system route test.
type runtimeFixture struct {
	active            bool
	raw               []byte
	reloadCalls       int
	rejectReloadAfter int
	rejectStop        bool
}

func (r *runtimeFixture) Running() bool         { return r.active }
func (r *runtimeFixture) CurrentConfig() []byte { return r.raw }
func (r *runtimeFixture) Reload(_ context.Context, raw []byte) error {
	r.reloadCalls++
	r.raw = append([]byte{}, raw...)
	if r.rejectReloadAfter > 0 && r.reloadCalls >= r.rejectReloadAfter {
		r.active = false
		return errors.New("fixture reload failure")
	}
	r.active = true
	return nil
}
func (r *runtimeFixture) Stop() error {
	r.active = false
	r.raw = nil
	if r.rejectStop {
		return errors.New("stop failure")
	}
	return nil
}
func TestReplaceRollsBackAfterReadbackFailure(t *testing.T) {
	r := &runtimeFixture{active: true, raw: []byte("old")}
	priorChecks := 0
	checks := Checks{
		Next:     func(context.Context) error { return errors.New("route mismatch") },
		Previous: func(context.Context) error { priorChecks++; return nil },
		Stopped:  func(context.Context) error { t.Fatal("unexpected stop"); return nil },
	}
	err := Replace(context.Background(), r, []byte("next"), checks)
	var failure *TransitionError
	if !errors.As(err, &failure) || !failure.PreviousRestored || !bytes.Equal(r.raw, []byte("old")) || !r.Running() || priorChecks != 1 {
		t.Fatalf("rollback not verified: %v %+v", err, r)
	}
}
func TestReplaceStopsWhenRollbackCannotBeVerified(t *testing.T) {
	r := &runtimeFixture{active: true, raw: []byte("old"), rejectReloadAfter: 2}
	stopChecks := 0
	err := Replace(context.Background(), r, []byte("next"), Checks{
		Next:     func(context.Context) error { return errors.New("route mismatch") },
		Previous: func(context.Context) error { return nil },
		Stopped:  func(context.Context) error { stopChecks++; return nil },
	})
	var failure *TransitionError
	if !errors.As(err, &failure) || failure.PreviousRestored || !failure.StoppedAndRestored || r.Running() || stopChecks != 1 {
		t.Fatalf("stop fallback not verified: %v %+v", err, r)
	}
}
func TestReplaceNeverClaimsSuccessWithoutChecks(t *testing.T) {
	r := &runtimeFixture{active: true, raw: []byte("old")}
	if err := Replace(context.Background(), r, []byte("next"), Checks{}); err == nil || r.reloadCalls != 0 {
		t.Fatal("missing readbacks accepted")
	}
}
