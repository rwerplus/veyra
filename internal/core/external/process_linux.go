//go:build linux

package external

import (
	"os/exec"
	"syscall"
)

func configureCommand(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	return nil
}
