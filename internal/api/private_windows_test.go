//go:build windows

package api

import (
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
