package backup

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"veyra/internal/storage"
)

const testPass = "synthetic-password-123"

func fixtureArchive(t *testing.T) Archive {
	t.Helper()
	ctx := context.Background()
	r, e := storage.Open(ctx, ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	_, e = r.CreateProfile(ctx, &storage.Profile{GroupID: 1, Name: "Synthetic", Protocol: "socks", Address: "example.invalid", Port: 1080, ConfigJSON: `{"password":"unique-synthetic-secret"}`})
	if e != nil {
		t.Fatal(e)
	}
	db, e := r.SnapshotBackup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	return Archive{Version: Version, CreatedAt: time.Now().Unix(), DB: db, Native: map[string]string{"sing-box": "", "mihomo": "proxy-groups: []", "xray": ""}}
}
func TestArchiveEncryptionAndTamper(t *testing.T) {
	a := fixtureArchive(t)
	cipher, e := Seal(a, testPass)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(cipher, []byte("unique-synthetic-secret")) {
		t.Fatal("plaintext credential leaked")
	}
	restored, e := Open(cipher, testPass)
	if e != nil || !reflect.DeepEqual(a, restored) {
		t.Fatal("encrypted roundtrip failed")
	}
	if _, e = Open(cipher, "wrong-synthetic-password"); e == nil {
		t.Fatal("wrong password accepted")
	}
	damaged := append([]byte(nil), cipher...)
	damaged[len(damaged)-1] ^= 0x80
	if _, e = Open(damaged, testPass); e == nil {
		t.Fatal("tampered backup accepted")
	}
	if _, e = Open(cipher[:len(cipher)-1], testPass); e == nil {
		t.Fatal("truncated backup accepted")
	}
	second, e := Seal(a, testPass)
	if e != nil || bytes.Equal(cipher, second) {
		t.Fatal("salt or nonce was not fresh")
	}
}
func TestPrivateArchiveAndJournal(t *testing.T) {
	a := fixtureArchive(t)
	dir := filepath.Join(t.TempDir(), "private")
	entry, e := Create(dir, a, testPass, false)
	if e != nil {
		t.Fatal(e)
	}
	items, e := List(dir)
	if e != nil || len(items) != 1 || items[0].Name != entry.Name {
		t.Fatal("missing backup file")
	}
	got, digest, e := Read(dir, entry.Name, testPass)
	if e != nil || digest == "" || !reflect.DeepEqual(a, got) {
		t.Fatal("backup read mismatch")
	}
	if _, _, e = Read(dir, "../outside.enc", testPass); e == nil {
		t.Fatal("path traversal accepted")
	}
	marker, e := NewMarker()
	if e != nil {
		t.Fatal(e)
	}
	j := Journal{Marker: marker, Before: a.Native, After: map[string]string{"sing-box": "", "mihomo": "", "xray": ""}}
	if e = WriteJournal(dir, j); e != nil {
		t.Fatal(e)
	}
	if e = WriteJournal(dir, j); e == nil {
		t.Fatal("existing journal overwritten")
	}
	restored, e := ReadJournal(dir)
	if e != nil || restored == nil || !reflect.DeepEqual(j, *restored) {
		t.Fatal("journal mismatch")
	}
	if e = RemoveJournal(dir); e != nil {
		t.Fatal(e)
	}
	if got, e := ReadJournal(dir); e != nil || got != nil {
		t.Fatal("journal persisted")
	}
}
