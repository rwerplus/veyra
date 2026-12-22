//go:build windows

package manager

import (
	"errors"
	"os"

	"veyra/internal/api"
)

func validatePrivateFile(name string, _ bool) error {
	st, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("installed core file is not a regular file")
	}
	// Existing security helper rejects non-user ownership/symlinks and
	// verifies that only the current SID and SYSTEM are allowed.
	return api.SecurePrivateFile(name)
}
