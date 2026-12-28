//go:build windows && reactui && production

package reactshell

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"testing/fstest"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	win32 "golang.org/x/sys/windows"
)

func TestWebViewIdleMissingHost(t *testing.T) {
	installWebViewIdle(context.Background())
	installWebViewIdle(context.WithValue(context.Background(), "frontend", &struct{}{}))
}

func testWebViewProfile(t *testing.T) string {
	// WebView2 can finish writing its profile after the Wails loop returns.
	// Only retry cleanup of this test's disposable subdirectory.
	dir := filepath.Join(t.TempDir(), "webview")
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		for {
			if err := os.RemoveAll(dir); err == nil {
				return
			} else if time.Now().After(deadline) {
				t.Errorf("WebView2 profile cleanup: %v", err)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}

// Run separately with VELORA_WEBVIEW_TEST=1 on a desktop with WebView2.
// This off-screen window owns a disposable browser profile, no IPC or daemon.
func TestWebViewIdleNative(t *testing.T) {
	if os.Getenv("VELORA_WEBVIEW_TEST") != "1" {
		t.Skip("requires the Windows WebView2 runtime")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Go's test runner uses a different thread from Wails' package init.
	if err := win32.CoInitializeEx(0, win32.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		t.Fatal(err)
	}
	defer win32.CoUninitialize()
	dir := testWebViewProfile(t)
	err := wails.Run(&options.App{
		Title: "Velora WebView lifecycle test", StartHidden: true, Frameless: true,
		Windows: &windows.Options{WebviewUserDataPath: dir, WindowClassName: "VeloraIdleTest"},
		AssetServer: &assetserver.Options{Assets: fstest.MapFS{
			"index.html": {Data: []byte("<!doctype html><html><body><input id='draft'></body></html>")},
		}},
		OnDomReady: func(ctx context.Context) {
			defer wruntime.Quit(ctx)
			win, web := wailsWebView(ctx)
			if win == nil || web == nil {
				t.Error("unsupported Wails window layout")
				return
			}
			installWebViewIdle(ctx)
			// Read back the actual COM state without executing JS in a sleeping page.
			suspended := func() bool {
				ch := make(chan bool, 1)
				win.Invoke(func() {
					view := web.GetICoreWebView2_3()
					if view == nil {
						ch <- false
						return
					}
					defer view.Release()
					var v int32
					vt := *(**webView3Methods)(unsafe.Pointer(view))
					hr, _, _ := syscall.SyscallN(vt.isSuspended, uintptr(unsafe.Pointer(view)), uintptr(unsafe.Pointer(&v)))
					ch <- hr == 0 && v != 0
				})
				select {
				case result := <-ch:
					return result
				case <-time.After(2 * time.Second):
					t.Error("window thread blocked")
					return false
				}
			}
			ack := make(chan bool, 1)
			defer wruntime.EventsOn(ctx, "idle-test", func(args ...any) {
				ack <- len(args) == 1 && args[0] == true
			})()
			show := func(first bool) {
				start := time.Now()
				win.Invoke(func() {
					// SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE | SWP_SHOWWINDOW
					x := -30000
					viewUser32.NewProc("SetWindowPos").Call(win.Handle(), 0, uintptr(x), uintptr(x), 0, 0, 0x55)
				})
				if first {
					wruntime.WindowExecJS(ctx, "document.getElementById('draft').value = 'pending'")
				}
				wruntime.WindowExecJS(ctx, "window.runtime.EventsEmit('idle-test', document.getElementById('draft').value === 'pending')")
				select {
				case ok := <-ack:
					t.Logf("visible JS round trip: %v", time.Since(start))
					if !ok || suspended() {
						t.Error("renderer did not resume with draft intact")
					}
				case <-time.After(3 * time.Second):
					t.Error("renderer did not respond")
				}
			}
			show(true)
			wruntime.WindowHide(ctx)
			show(false)
			time.Sleep(suspendDelay + 100*time.Millisecond)
			if suspended() {
				t.Error("stale timer suspended a restored window")
			}
			wruntime.WindowHide(ctx)
			deadline := time.Now().Add(suspendDelay + 4*time.Second)
			for !suspended() {
				if time.Now().After(deadline) {
					t.Error("WebView2 never suspended")
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
			show(false)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}
