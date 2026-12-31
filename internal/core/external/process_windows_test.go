//go:build windows

package external

import (
	"os"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRestrictedCoreToken(t *testing.T) {
	const child = "VELORA_TEST_RESTRICTED_CHILD"
	if os.Getenv(child) == "1" {
		current := windows.GetCurrentProcessToken()
		if err := checkLimitedToken(current, current); err != nil {
			t.Fatal(err)
		}
		return
	}
	limited, err := standardToken()
	if err != nil {
		t.Fatal(err)
	}
	defer limited.Close()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRestrictedCoreToken$")
	cmd.Env = append(os.Environ(), child+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(limited), CreationFlags: windows.CREATE_NO_WINDOW}
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("restricted child: %v %s", err, b)
	}
}
