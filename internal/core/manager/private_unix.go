//go:build !windows

package manager

import (
	"errors"
	"os"
	"syscall"
)

func validatePrivateFile(name string, executable bool) error {
	st, err := os.Lstat(name)
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Getuid()) || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 ||
		(executable && st.Mode().Perm()&0100 == 0) {
		return errors.New("installed core file is not private and properly owned")
	}
	return nil
}
