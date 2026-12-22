//go:build !windows

package api

import (
	"os"
	"path/filepath"
	"testing"
)

func shortPrivateDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "v-ipc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}
func TestPrivateIPCExistingFileAndDoubleListener(t *testing.T) {
	dir := shortPrivateDir(t)
	path := filepath.Join(dir, "a.sock")
	if err := os.WriteFile(path, []byte("do not remove"), 0600); err != nil {
		t.Fatal(err)
	}
	if ln, err := Listen(path); err == nil {
		ln.Close()
		t.Fatal("removed ordinary file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "do not remove" {
		t.Fatal("ordinary file modified")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("socket mode not 0600")
	}
	if other, err := Listen(path); err == nil {
		other.Close()
		t.Fatal("second listener acquired same endpoint")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("live socket lost")
	}
}
func TestTokenPermissionAndSymlink(t *testing.T) {
	dir := shortPrivateDir(t)
	path := filepath.Join(dir, "ipc.token")
	if _, err := GenerateAndWriteToken(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("token permissions")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken(path); err == nil {
		t.Fatal("read public token")
	}
	if _, err := GenerateAndWriteToken(path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "other")
	if err := os.WriteFile(target, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken(path); err == nil {
		t.Fatal("followed token symlink")
	}
	if _, err := GenerateAndWriteToken(path); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "unchanged" {
		t.Fatal("symlink target overwritten")
	}
}
