//go:build windows

package api

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsTokenACLRejectsPublicRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "ipc.token")
	if _, err := GenerateAndWriteToken(path); err != nil {
		t.Fatal(err)
	}
	if err := verifyPrivateACL(path); err != nil {
		t.Fatal(err)
	}
	sddl, err := privateSDDL(false)
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString(sddl + "(A;;GR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken(path); err == nil {
		t.Fatal("publicly readable IPC token accepted")
	}
}

func TestWindowsNewPrivateStorageOwnedByTokenUser(t *testing.T) {
	// In an elevated runner the default creation owner can be Administrators.
	// Do not prepare an already-existing test directory: the app must create
	// a new current-user-owned path without taking ownership of existing data.
	dir := filepath.Join(t.TempDir(), "private")
	if err := PreparePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := checkOwner(dir); err != nil {
		t.Fatal(err)
	}
	if err := verifyPrivateACL(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"veyra.db", "veyra.db-wal", "veyra.db-shm"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkOwner(path); err != nil {
			t.Fatalf("new SQLite-style file not owned by token user: %v", err)
		}
		if err := SecurePrivateFile(path); err != nil {
			t.Fatal(err)
		}
		if err := verifyPrivateACL(path); err != nil {
			t.Fatal(err)
		}
	}
}
