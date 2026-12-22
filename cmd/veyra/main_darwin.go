//go:build darwin

package main

import "runtime"

// AppKit must run on the process's original main thread, even when
// authentication and the daemon handoff happen before the GUI opens.
func init() {
	runtime.LockOSThread()
}
