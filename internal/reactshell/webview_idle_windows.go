//go:build reactui && windows

package reactshell

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// Avoid suspending on a quick hide/show. Keep the document (including pending
// edits) alive. Only the window's STA thread may touch its WebView2 controller.
const suspendDelay = 1500 * time.Millisecond

type desktopWindow interface {
	Handle() uintptr
	Invoke(func()) bool
}

// Wails v2.17.4 doesn't export the window or the controller. Isolate that
// dependency here. Check the concrete types by name, never assume Go field
// offsets, and leave the normal Wails lifecycle intact if the host changes.
func wailsWebView(ctx context.Context) (desktopWindow, *edge.Chromium) {
	const pkg = "github.com/wailsapp/wails/v2/internal/frontend/desktop/windows"
	f := reflect.ValueOf(ctx.Value("frontend"))
	if f.Kind() != reflect.Pointer || f.IsNil() || f.Elem().Kind() != reflect.Struct ||
		f.Elem().Type().PkgPath() != pkg || f.Elem().Type().Name() != "Frontend" {
		return nil, nil
	}
	w, c := f.Elem().FieldByName("mainWindow"), f.Elem().FieldByName("chromium")
	if w.Kind() != reflect.Pointer || w.IsNil() || w.Type().Elem().PkgPath() != pkg ||
		w.Type().Elem().Name() != "Window" || !c.IsValid() || c.Type() != reflect.TypeFor[*edge.Chromium]() || c.IsNil() {
		return nil, nil
	}
	window, ok := reflect.NewAt(w.Type().Elem(), w.UnsafePointer()).Interface().(desktopWindow)
	if !ok {
		return nil, nil
	}
	return window, (*edge.Chromium)(c.UnsafePointer())
}

var (
	controlsDLL   = windows.NewLazySystemDLL("comctl32.dll")
	addSubclass   = controlsDLL.NewProc("SetWindowSubclass")
	delSubclass   = controlsDLL.NewProc("RemoveWindowSubclass")
	nextSubclass  = controlsDLL.NewProc("DefSubclassProc")
	viewUser32    = windows.NewLazySystemDLL("user32.dll")
	viewKernel32  = windows.NewLazySystemDLL("kernel32.dll")
	viewVisible   = viewUser32.NewProc("IsWindowVisible")
	viewIconic    = viewUser32.NewProc("IsIconic")
	setViewTimer  = viewUser32.NewProc("SetTimer")
	killViewTimer = viewUser32.NewProc("KillTimer")
	loadImageW    = viewUser32.NewProc("LoadImageW")
	getSysMetric  = viewUser32.NewProc("GetSystemMetrics")
	sendMsgW      = viewUser32.NewProc("SendMessageW")
	getModHandle  = viewKernel32.NewProc("GetModuleHandleW")
	viewProc      = windows.NewCallback(webViewWindowProc)
	viewWindows   sync.Map // HWND -> *idleView, owned by the window thread
)

type idleView struct {
	browser *edge.Chromium
	hidden  bool
}

func installWebViewIdle(ctx context.Context) {
	window, browser := wailsWebView(ctx)
	if window == nil || addSubclass.Find() != nil || delSubclass.Find() != nil || nextSubclass.Find() != nil {
		return
	}
	window.Invoke(func() {
		hwnd := window.Handle()
		if hwnd == 0 || browser.GetController() == nil {
			return
		}
		// Use the process-wide callback address as a unique per-window ID.
		if ok, _, _ := addSubclass.Call(hwnd, viewProc, viewProc, 0); ok != 0 {
			v := &idleView{browser: browser}
			viewWindows.Store(hwnd, v)
			applyWindowIcon(hwnd)
			v.update(hwnd, viewProc)
		}
	})
}

// WM_WINDOWPOSCHANGED covers tray hide/show, normal taskbar minimisation
// and restore. Resume synchronously before the first repaint, without waiting
// for the store's one-second visibility poll or any network operation.
func webViewWindowProc(hwnd, msg, wp, lp, id, _ uintptr) uintptr {
	const (
		wmWindowPosChanged = 0x0047
		wmNCDestroy        = 0x0082
		wmTimer            = 0x0113
		wmDPIChanged       = 0x02E0
	)
	switch msg {
	case wmDPIChanged:
		applyWindowIcon(hwnd)
	case wmWindowPosChanged:
		if val, ok := viewWindows.Load(hwnd); ok {
			val.(*idleView).update(hwnd, id)
		}
	case wmTimer:
		if wp == id {
			killViewTimer.Call(hwnd, id)
			if val, ok := viewWindows.Load(hwnd); ok {
				v := val.(*idleView)
				if v.hidden && windowInactive(hwnd) {
					suspendRenderer(v.browser)
				}
			}
			return 0
		}
	case wmNCDestroy:
		killViewTimer.Call(hwnd, id)
		viewWindows.Delete(hwnd)
		delSubclass.Call(hwnd, id, id)
	}
	result, _, _ := nextSubclass.Call(hwnd, msg, wp, lp)
	return result
}

func windowInactive(hwnd uintptr) bool {
	visible, _, _ := viewVisible.Call(hwnd)
	iconic, _, _ := viewIconic.Call(hwnd)
	return visible == 0 || iconic != 0
}

func (v *idleView) update(hwnd, id uintptr) {
	hidden := windowInactive(hwnd)
	if v.hidden == hidden {
		return
	}
	v.hidden = hidden
	if hidden {
		if err := v.browser.Hide(); err == nil {
			setViewTimer.Call(hwnd, id, uintptr(suspendDelay.Milliseconds()), 0)
		}
		return
	}
	killViewTimer.Call(hwnd, id)
	// put_IsVisible(TRUE) also resumes a suspended WebView and resets its
	// memory target, even if TrySuspend was still in flight when restored.
	_ = v.browser.Show()
}

// applyWindowIcon binds the embedded #1 group icon at exact big/small shell
// metrics so Wails' default #3 lookup does not leave a blurry or missing icon.
func applyWindowIcon(hwnd uintptr) {
	const (
		wmSetIcon  = 0x0080
		iconSmall  = 0
		iconBig    = 1
		imageIcon  = 1
		lrShared   = 0x8000
		smCXIcon   = 11
		smCYIcon   = 12
		smCXSmIcon = 49
		smCYSmIcon = 50
	)
	if loadImageW.Find() != nil || getSysMetric.Find() != nil || sendMsgW.Find() != nil || getModHandle.Find() != nil {
		return
	}
	hInst, _, _ := getModHandle.Call(0)
	if hInst == 0 {
		return
	}
	cxBig, _, _ := getSysMetric.Call(smCXIcon)
	cyBig, _, _ := getSysMetric.Call(smCYIcon)
	if hBig, _, _ := loadImageW.Call(hInst, 1, imageIcon, cxBig, cyBig, lrShared); hBig != 0 {
		sendMsgW.Call(hwnd, wmSetIcon, iconBig, hBig)
	}
	cxSm, _, _ := getSysMetric.Call(smCXSmIcon)
	cySm, _, _ := getSysMetric.Call(smCYSmIcon)
	if hSm, _, _ := loadImageW.Call(hInst, 1, imageIcon, cxSm, cySm, lrShared); hSm != 0 {
		sendMsgW.Call(hwnd, wmSetIcon, iconSmall, hSm)
	}
}
