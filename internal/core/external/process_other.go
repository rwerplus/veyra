//go:build !windows

package external

import "os/exec"

func configureCommand(_ *exec.Cmd) {}
