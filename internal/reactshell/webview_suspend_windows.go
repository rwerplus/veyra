//go:build reactui && windows

package reactshell

import (
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// The pinned edge wrapper exposes QueryInterface for ICoreWebView2_3 but
// not TrySuspend. WebView2.h, ICoreWebView2_3Vtbl: 3 IUnknown methods,
// 58 ICoreWebView2 methods and 7 ICoreWebView2_2 methods precede TrySuspend.
type webView3Methods struct {
	base                            [68]uintptr
	trySuspend, resume, isSuspended uintptr
}

// A single stateless completion handler lives for the process lifetime.
// Completion must never change visibility: a restore may have won the race.
// No window or Go closure is retained by a pending suspension.
var (
	unknownID        = windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	suspendHandlerID = windows.GUID{Data1: 0x00f206a7, Data2: 0x9d17, Data3: 0x4605, Data4: [8]byte{0x91, 0xf6, 0x4e, 0x8e, 0x4d, 0xe1, 0x92, 0xe3}}
	suspendCallbacks = [...]uintptr{
		windows.NewCallback(func(self uintptr, iid *windows.GUID, out *uintptr) uintptr {
			if out == nil || iid == nil {
				return 0x80004003 // E_POINTER
			}
			*out = 0
			if *iid != unknownID && *iid != suspendHandlerID {
				return 0x80004002 // E_NOINTERFACE
			}
			*out = self
			return 0
		}),
		windows.NewCallback(func(uintptr) uintptr { return 2 }),                   // AddRef
		windows.NewCallback(func(uintptr) uintptr { return 1 }),                   // Release
		windows.NewCallback(func(uintptr, uintptr, uintptr) uintptr { return 0 }), // Invoke
	}
	suspendHandler = &suspendCallbacks[0]
)

func suspendRenderer(browser *edge.Chromium) {
	view := browser.GetICoreWebView2_3()
	if view == nil {
		return // Older runtime: the controller is still hidden.
	}
	defer view.Release()
	methods := *(**webView3Methods)(unsafe.Pointer(view))
	// Best effort only. The engine may decline; do not block the UI thread
	// or attempt to terminate/recreate any processes.
	syscall.SyscallN(methods.trySuspend, uintptr(unsafe.Pointer(view)), uintptr(unsafe.Pointer(&suspendHandler)))
}
