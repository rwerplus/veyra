//go:build !windows

package api

import (
	"fmt"
	"os"
	"syscall"
)

// PreparePrivateDir never weakens permissions or takes over a shared directory.
func PreparePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !st.IsDir() || !ok || owner.Uid != uint32(os.Getuid()) || st.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("private directory must be owned by the current user and inaccessible to other users: %s", path)
	}
	return nil
}
func checkPrivateRegular(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || !ok || owner.Uid != uint32(os.Getuid()) || st.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("private file must be regular and owned by the current user with private permissions: %s", path)
	}
	return nil
}

// SecurePrivateFile is used for existing credential databases and sidecars.
// Never follow symbolic links or change another user's file.
func SecurePrivateFile(path string) error {
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || !ok || owner.Uid != uint32(os.Getuid()) {
		return fmt.Errorf("unsafe credential file: %s", path)
	}
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	return checkPrivateRegular(path)
}
