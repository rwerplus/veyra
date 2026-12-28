//go:build windows

package external

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Join once, before CreateProcess, so even a crash during Start cannot leave
// an unassigned child. Only the isolated daemon starts these cores. Its one
// non-inheritable job handle must live until Windows tears down the daemon.
var daemonJob struct {
	sync.Mutex
	handle windows.Handle
}

func configureCommand(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	daemonJob.Lock()
	defer daemonJob.Unlock()
	if daemonJob.handle != 0 {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create external core job: %w", err)
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, windows.CurrentProcess())
	}
	if err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("bind external core lifetime to daemon: %w", err)
	}
	daemonJob.handle = job
	return nil
}
