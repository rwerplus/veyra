package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTokenGeneratedAndRotated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "ipc.token")
	first, err := GenerateAndWriteToken(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateAndWriteToken(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 || len(second) != 64 || ConstantTimeTokenMatch(first, second) {
		t.Fatal("token generation/rotation failed")
	}
	read, err := ReadToken(path)
	if err != nil || !ConstantTimeTokenMatch(read, second) {
		t.Fatalf("read rotated token failed: %v", err)
	}
	if err := os.WriteFile(path, []byte("short"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken(path); err == nil {
		t.Fatal("accepted malformed token")
	}
}
