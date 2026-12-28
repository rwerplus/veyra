//go:build !windows && !linux

package external

import "os/exec"

func configureCommand(_ *exec.Cmd) error { return nil }
