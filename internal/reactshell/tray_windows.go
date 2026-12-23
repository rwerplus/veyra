//go:build reactui && windows

package reactshell

import (
	"bytes"
	"context"
	"embed"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"veyra/internal/api"
	"veyra/internal/store"
)

// Existing owner-approved colorful and monochrome artwork, copied as static
// local PNG data. No markup or code from the artwork is executed.
//
//go:embed trayassets/*.png
var trayImages embed.FS

type windowsTray struct {
	ctx         context.Context
	cancel      context.CancelFunc
	callbacks   trayCallbacks
	updates     chan store.Snapshot
	ready       atomic.Bool
	available   atomic.Bool
	thread      atomic.Uint32
	done        chan struct{}
	once        sync.Once
	tempRestore func()
}

var (
	trayUser32       = windows.NewLazySystemDLL("user32.dll")
	trayShell32      = windows.NewLazySystemDLL("shell32.dll")
	trayKernel32     = windows.NewLazySystemDLL("kernel32.dll")
	trayFindWindowEx = trayUser32.NewProc("FindWindowExW")
	trayWindowPID    = trayUser32.NewProc("GetWindowThreadProcessId")
	trayRect         = trayShell32.NewProc("Shell_NotifyIconGetRect")
	trayThreadID     = trayKernel32.NewProc("GetCurrentThreadId")
	trayPostThread   = trayUser32.NewProc("PostThreadMessageW")
)

type notifyIdentifier struct {
	Size   uint32
	Window uintptr
	ID     uint32
	GUID   windows.GUID
}
type trayRectangle struct{ Left, Top, Right, Bottom int32 }

// Check the real registered notification icon from the pinned systray backend,
// including HWND process ownership and the known private icon id (100).
// Never hide the main window based merely on a successful goroutine start.
func nativeTrayRegistered() bool {
	if trayRect.Find() != nil {
		return false
	}
	class, _ := windows.UTF16PtrFromString("SystrayClass")
	var prior uintptr
	for {
		window, _, _ := trayFindWindowEx.Call(0, prior, uintptr(unsafe.Pointer(class)), 0)
		if window == 0 {
			return false
		}
		prior = window
		var pid uint32
		trayWindowPID.Call(window, uintptr(unsafe.Pointer(&pid)))
		if pid != uint32(os.Getpid()) {
			continue
		}
		id := notifyIdentifier{Window: window, ID: 100}
		id.Size = uint32(unsafe.Sizeof(id))
		var rect trayRectangle
		hr, _, _ := trayRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&rect)))
		return int32(hr) == 0 && rect.Right > rect.Left && rect.Bottom > rect.Top
	}
}
func trayState(s store.Snapshot) string {
	if !s.Status.Running {
		return "disconnected"
	}
	if !s.Status.CoreStatsAvailable || s.Status.ActiveLatencyMs <= 0 {
		return "normal"
	}
	if s.Status.ActiveLatencyMs < 120 {
		return "fast"
	}
	if s.Status.ActiveLatencyMs >= 260 {
		return "slow"
	}
	return "normal"
}
func darkSystemTaskbar() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer key.Close()
	value, _, err := key.GetIntegerValue("SystemUsesLightTheme")
	return err != nil || value == 0
}
func trayArtwork(state string, colorful, dark bool) ([]byte, error) {
	name := "tray-" + state + "-light"
	if dark {
		name = "tray-" + state + "-dark"
	}
	if colorful {
		name = "app-" + state
		if state == "fast" {
			name = "app-512"
		}
	}
	raw, err := trayImages.ReadFile("trayassets/" + name + ".png")
	if err != nil {
		return nil, err
	}
	source, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	// ICO embeds a real PNG image, resized to 64x64 for high-DPI taskbars.
	// Resampling retains the supplied artwork's alpha and color.
	const size = 64
	bounds := source.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			sx := bounds.Min.X + (2*x+1)*bounds.Dx()/(2*size)
			sy := bounds.Min.Y + (2*y+1)*bounds.Dy()/(2*size)
			img.Set(x, y, source.At(sx, sy))
		}
	}
	var pngData bytes.Buffer
	if err = png.Encode(&pngData, img); err != nil {
		return nil, err
	}
	data := make([]byte, 22+pngData.Len())
	binary.LittleEndian.PutUint16(data[2:4], 1) // icon
	binary.LittleEndian.PutUint16(data[4:6], 1)
	data[6], data[7] = size, size
	binary.LittleEndian.PutUint16(data[10:12], 1)
	binary.LittleEndian.PutUint16(data[12:14], 32)
	binary.LittleEndian.PutUint32(data[14:18], uint32(pngData.Len()))
	binary.LittleEndian.PutUint32(data[18:22], 22)
	copy(data[22:], pngData.Bytes())
	return data, nil
}
func privateIconTemp(dataDir string) (func(), error) {
	// The pinned tray library writes predictable hash-named icon temporary
	// files. Restrict them to this user's protected application directory,
	// especially if the desktop is explicitly launched as administrator.
	dir := filepath.Join(dataDir, "tray-cache")
	if err := api.PreparePrivateDir(dir); err != nil {
		return nil, err
	}
	restore := func() {}
	for _, key := range []string{"TMP", "TEMP"} {
		old, had := os.LookupEnv(key)
		prior := restore
		restore = func() {
			if had {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
			prior()
		}
		if err := os.Setenv(key, dir); err != nil {
			restore()
			return nil, err
		}
	}
	return restore, nil
}
func (t *windowsTray) setAvailable(v bool) {
	if old := t.available.Swap(v); old != v {
		t.callbacks.Changed(v)
	}
}
func startDesktopTray(parent context.Context, dataDir string, callbacks trayCallbacks, initial store.Snapshot) desktopTray {
	restore, err := privateIconTemp(dataDir)
	if err != nil {
		callbacks.Changed(false)
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	t := &windowsTray{ctx: ctx, cancel: cancel, callbacks: callbacks, updates: make(chan store.Snapshot, 1), done: make(chan struct{}), tempRestore: restore}
	// Windows tray has its own hidden Win32 window and message loop.
	// Keep creation and GetMessage on one locked, separate OS thread.
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(t.done)
		thread, _, _ := trayThreadID.Call()
		t.thread.Store(uint32(thread))
		systray.Run(func() { t.onReady(initial) }, func() { t.setAvailable(false) })
		t.setAvailable(false)
	}()
	return t
}
func (t *windowsTray) onReady(initial store.Snapshot) {
	if t.ctx.Err() != nil {
		systray.Quit()
		return
	}
	t.ready.Store(true)
	header := systray.AddMenuItem("Velora", "代理状态")
	header.Disable()
	show := systray.AddMenuItem("显示主窗口", "打开 Velora")
	connect := systray.AddMenuItem("一键连接", "启动或停止核心")
	system := systray.AddMenuItemCheckbox("系统代理", "切换系统代理", false)
	tun := systray.AddMenuItemCheckbox("TUN 模式", "切换 TUN 模式", false)
	systray.AddSeparator()
	quit := systray.AddMenuItem("退出 Velora", "退出桌面客户端")
	lastKey := ""
	s := initial
	update := func() {
		state := trayState(s)
		key := state + strconv.FormatBool(s.Settings.ColorfulLogo) + strconv.FormatBool(darkSystemTaskbar())
		if key != lastKey || !nativeTrayRegistered() {
			if icon, err := trayArtwork(state, s.Settings.ColorfulLogo, darkSystemTaskbar()); err == nil {
				systray.SetIcon(icon)
				lastKey = key
			}
		}
		t.setAvailable(nativeTrayRegistered())
		if s.Status.Running {
			header.SetTitle("Velora · 已连接")
			connect.SetTitle("断开连接")
		} else {
			header.SetTitle("Velora · 未连接")
			connect.SetTitle("一键连接")
		}
		systray.SetTooltip("Velora · " + map[bool]string{true: "已连接", false: "未连接"}[s.Status.Running])
		if s.Status.SystemProxy {
			system.Check()
		} else {
			system.Uncheck()
		}
		if s.Status.TUNEnabled {
			tun.Check()
		} else {
			tun.Uncheck()
		}
		if s.Status.Running {
			system.Enable()
		} else {
			system.Disable()
		}
		if s.Status.Running && !s.Status.CoreExternal {
			tun.Enable()
		} else {
			tun.Disable()
		}
	}
	update()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.ctx.Done():
			return
		case s = <-t.updates:
			update()
		case <-tick.C:
			// Explorer may restart. Restore a vanished icon while ensuring
			// a hidden application is shown if its recovery affordance fails.
			if !nativeTrayRegistered() {
				update()
			}
		case <-show.ClickedCh:
			go t.callbacks.Show()
		case <-connect.ClickedCh:
			go t.callbacks.Toggle()
		case <-system.ClickedCh:
			go t.callbacks.SystemProxy()
		case <-tun.ClickedCh:
			go t.callbacks.TUN()
		case <-quit.ClickedCh:
			go t.callbacks.Quit()
		}
	}
}
func (t *windowsTray) Update(s store.Snapshot) {
	select {
	case t.updates <- s:
		return
	default:
	}
	select {
	case <-t.updates:
	default:
	}
	select {
	case t.updates <- s:
	default:
	}
}
func (t *windowsTray) Available() bool { return t.available.Load() && nativeTrayRegistered() }
func (t *windowsTray) Close() {
	t.once.Do(func() {
		t.cancel()
		if t.ready.Load() {
			systray.Quit()
		} else if thread := t.thread.Load(); thread != 0 {
			trayPostThread.Call(uintptr(thread), 0x0012, 0, 0)
		} // WM_QUIT
		select {
		case <-t.done:
		case <-time.After(2 * time.Second):
		}
		t.tempRestore()
	})
}
