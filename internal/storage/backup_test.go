package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestBackupSnapshotRestoreTransaction(t *testing.T) {
	ctx := context.Background()
	r, e := Open(ctx, ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	initial, e := r.SnapshotBackup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	g, e := r.CreateGroup(ctx, &Group{Name: "synthetic-restore", Type: "normal"})
	if e != nil {
		t.Fatal(e)
	}
	p, e := r.CreateProfile(ctx, &Profile{GroupID: g.ID, Name: "synthetic-node", Protocol: "socks", Address: "example.invalid", Port: 1080, ConfigJSON: `{"password":"synthetic-secret"}`})
	if e != nil {
		t.Fatal(e)
	}
	if e = r.SetSettingRaw(ctx, "unrelated_private_key", `{"keep":1}`); e != nil {
		t.Fatal(e)
	}
	desired, e := r.SnapshotBackup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.RestoreBackup(ctx, initial, "failed", func() error { return errors.New("synthetic native failure") }); e == nil {
		t.Fatal("failure did not roll back")
	}
	actual, e := r.SnapshotBackup(ctx)
	if e != nil || !reflect.DeepEqual(actual, desired) {
		t.Fatal("partial DB mutation")
	}
	if mark, e := r.BackupMarker(ctx); e != nil || mark != "" {
		t.Fatal("failed restore committed marker")
	}
	if e = r.RestoreBackup(ctx, initial, "success", nil); e != nil {
		t.Fatal(e)
	}
	if _, e = r.GetProfile(ctx, p.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("unexpected node remained")
	}
	restored, e := r.SnapshotBackup(ctx)
	if e != nil || !reflect.DeepEqual(restored, initial) {
		t.Fatal("restore differs from snapshot")
	}
	if v, e := r.GetSettingRaw(ctx, "unrelated_private_key"); e != nil || v != `{"keep":1}` {
		t.Fatal("unrelated settings lost")
	}
	if mark, e := r.BackupMarker(ctx); e != nil || mark != "success" {
		t.Fatal("commit marker missing")
	}
}
func TestBackupRejectsDanglingReference(t *testing.T) {
	ctx := context.Background()
	r, e := Open(ctx, ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	initial, _ := r.SnapshotBackup(ctx)
	bad := initial
	bad.Profiles = []Profile{{ID: 12, GroupID: 999, Name: "bad", Protocol: "socks", ConfigJSON: "{}"}}
	if e = r.RestoreBackup(ctx, bad, "bad", nil); e == nil {
		t.Fatal("invalid foreign reference accepted")
	}
	actual, _ := r.SnapshotBackup(ctx)
	if !reflect.DeepEqual(actual, initial) {
		t.Fatal("invalid archive mutated existing state")
	}
}
