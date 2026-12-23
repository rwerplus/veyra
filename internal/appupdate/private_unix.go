//go:build !windows

package appupdate

import (
	"errors"
	"os"
	"syscall"
)

func validatePrivateFile(file string) error {
	st, err := os.Lstat(file)
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Getuid()) || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return errors.New("staged Velora file is not properly owned/private")
	}
	return nil
}
