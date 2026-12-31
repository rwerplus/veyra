package storage

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestProtectedWindowsUpgrade(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	r, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	// A pre-upgrade subscription and one new profile.
	const sub = "https://example.invalid/SENSITIVE"
	if _, err = r.db.ExecContext(ctx, "UPDATE groups SET sub_url=? WHERE id=1", sub); err != nil {
		t.Fatal(err)
	}
	p, err := r.CreateProfile(ctx, &Profile{GroupID: 1, Name: "fixture", Address: "127.0.0.1", Port: 1080, Protocol: "socks", ConfigJSON: `{"password":"SENSITIVE"}`})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, query := range []string{"SELECT config_json FROM profiles", "SELECT sub_url FROM groups", "SELECT value_json FROM settings WHERE key='global_settings'"} {
		var raw string
		if err = r.db.QueryRowContext(ctx, query).Scan(&raw); err != nil || !strings.HasPrefix(raw, secretPrefix) || strings.Contains(raw, "SENSITIVE") {
			t.Fatal("unprotected value", query, err)
		}
	}
	backup, err := r.SnapshotBackup(ctx)
	if err != nil || backup.Groups[0].SubURL != sub || backup.Profiles[0].ConfigJSON != p.ConfigJSON {
		t.Fatal("backup not portable", err)
	}
	if err = r.SetLatencyIfUnchanged(ctx, *p, 44); err != nil {
		t.Fatal(err)
	}
	reloaded, err := r.GetProfile(ctx, p.ID)
	if err != nil || reloaded.LatencyMs != 44 {
		t.Fatal("latency update lost", err)
	}
}
