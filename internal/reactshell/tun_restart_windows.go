package reactshell

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"

	"veyra/internal/api"
)

const tunRestartArg = "--tun-daemon"

// The two local events exist only during this restart. A different Windows
// account, data directory or executable must not take over the user's session.
func restartEvents(pid uint32, nonce string, id int64, create bool) (ready, proceed windows.Handle, err error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return 0, 0, err
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, 0, err
	}
	name := fmt.Sprintf("%s|%s|%s|%d|%s|%d", user.User.Sid, strings.ToLower(exe), api.DefaultEndpoint("").Address, pid, nonce, id)
	event := func(suffix string, access uint32) (windows.Handle, error) {
		key, err := windows.UTF16PtrFromString(fmt.Sprintf("Local\\Velora-TUN-%x-%s", sha256.Sum256([]byte(name)), suffix))
		if err != nil {
			return 0, err
		}
		if !create {
			return windows.OpenEvent(access, false, key)
		}
		h, err := windows.CreateEvent(nil, 0, 0, key)
		if err != nil && h != 0 {
			windows.CloseHandle(h)
		}
		return h, err
	}
	ready, err = event("ready", windows.EVENT_MODIFY_STATE)
	if err != nil {
		return 0, 0, err
	}
	proceed, err = event("proceed", windows.SYNCHRONIZE)
	if err != nil {
		windows.CloseHandle(ready)
		return 0, 0, err
	}
	return ready, proceed, nil
}

func runSelfAsAdmin(params string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return requestElevation(exe, params)
}

// Called only for Velora's own worker or the system CheckNetIsolation binary.
// Neither executable paths nor arbitrary arguments come from WebView input.
func requestElevation(exe, params string) error {
	// UAC owns the consent prompt. No shell, password handling or saved task.
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	args, _ := windows.UTF16PtrFromString(params)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || errors.Is(err, windows.Errno(windows.S_FALSE)) {
		defer windows.CoUninitialize()
	} else {
		return err
	}
	return windows.ShellExecute(0, verb, file, args, dir, windows.SW_HIDE)
}

func requestTUNRestart(id int64, prepare func() error) error {
	if windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("窗口已有管理员权限，请先退出其他普通权限的 Velora 后台")
	}
	return launchTUNRestart(id, runSelfAsAdmin, prepare)
}

func launchTUNRestart(id int64, launch func(string) error, prepare func() error) error {
	pid, nonce := uint32(os.Getpid()), rand.Text()
	ready, proceed, err := restartEvents(pid, nonce, id, true)
	if err != nil {
		return errors.New("无法准备管理员重启")
	}
	defer windows.CloseHandle(ready)
	defer windows.CloseHandle(proceed)
	if err := launch(fmt.Sprintf("%s %d %s %d", tunRestartArg, pid, nonce, id)); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("已取消管理员授权，当前连接未更改")
		}
		return fmt.Errorf("未能以管理员身份启动，当前连接未更改：%w", err)
	}
	if result, err := windows.WaitForSingleObject(ready, 15000); err != nil || result != windows.WAIT_OBJECT_0 {
		return errors.New("管理员进程未就绪，请使用当前 Windows 账户授权。当前连接未更改")
	}
	if err := prepare(); err != nil {
		return err
	}
	if err := windows.SetEvent(proceed); err != nil {
		return errors.New("未能通知管理员进程继续，已取消重启")
	}
	return nil
}

// AwaitTUNRestart runs before touching the IPC token or opening WebView2.
// A zero profile only preselects TUN. Normal launches never reconnect here.
func AwaitTUNRestart(args []string) (<-chan struct{}, error) {
	if len(args) > 0 && args[0] == "--restart-for-tun" {
		return nil, errors.New("旧版授权请求已失效")
	}
	if len(args) == 0 || args[0] != tunRestartArg {
		return nil, nil
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return nil, errors.New("管理员重启请求无效")
	}
	done := make(chan struct{})
	_, err := acceptTUNParent(args, func(parent windows.Handle) {
		go func() {
			defer windows.CloseHandle(parent)
			// Keep the process handle, not its reusable PID.
			windows.WaitForSingleObject(parent, windows.INFINITE)
			close(done)
		}()
	})
	if err != nil {
		return nil, err
	}
	return done, nil
}

func waitForTUNParent(args []string) (*int64, error) { return acceptTUNParent(args, nil) }
func acceptTUNParent(args []string, watch func(windows.Handle)) (*int64, error) {
	if len(args) != 4 || args[0] != tunRestartArg {
		return nil, errors.New("管理员重启参数无效")
	}
	pid, err := strconv.ParseUint(args[1], 10, 32)
	id, parseErr := strconv.ParseInt(args[3], 10, 64)
	if err != nil || pid == 0 || pid == uint64(os.Getpid()) || parseErr != nil || id < 0 || len(args[2]) < 20 || len(args[2]) > 64 {
		return nil, errors.New("管理员重启参数无效")
	}
	parent, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil, err
	}
	defer func() {
		if parent != 0 {
			windows.CloseHandle(parent)
		}
	}()
	exe, err := os.Executable()
	path := make([]uint16, 32768)
	size := uint32(len(path))
	if err != nil || windows.QueryFullProcessImageName(parent, 0, &path[0], &size) != nil ||
		!strings.EqualFold(windows.UTF16ToString(path[:size]), exe) {
		return nil, errors.New("无法验证原 Velora 进程")
	}
	ready, proceed, err := restartEvents(uint32(pid), args[2], id, false)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(ready)
	defer windows.CloseHandle(proceed)
	if err := windows.SetEvent(ready); err != nil {
		return nil, err
	}
	// The ordinary desktop remains alive and keeps its WebView. Never
	// proceed solely because the parent exited.
	result, err := windows.WaitForMultipleObjects([]windows.Handle{proceed, parent}, false, 75000)
	if err != nil || result != windows.WAIT_OBJECT_0 {
		return nil, errors.New("未收到普通窗口的交接确认")
	}
	if watch != nil {
		watch(parent)
		parent = 0
	}
	return &id, nil
}
