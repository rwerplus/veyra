package reactshell

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only these package families may be passed to the Windows utility. WebView
// input never supplies an executable, command-line option or arbitrary SID.
var microsoftApps = []struct{ name, family string }{
	{"微软商店", "Microsoft.WindowsStore_8wekyb3d8bbwe"},
	{"商店购买体验", "Microsoft.StorePurchaseApp_8wekyb3d8bbwe"},
	{"Microsoft To Do", "Microsoft.Todos_8wekyb3d8bbwe"},
	{"便笺", "Microsoft.MicrosoftStickyNotes_8wekyb3d8bbwe"},
	{"MSN 天气", "Microsoft.BingWeather_8wekyb3d8bbwe"},
	{"Microsoft 资讯", "Microsoft.BingNews_8wekyb3d8bbwe"},
	{"照片", "Microsoft.Windows.Photos_8wekyb3d8bbwe"},
	{"手机连接", "Microsoft.YourPhone_8wekyb3d8bbwe"},
	{"Xbox", "Microsoft.GamingApp_8wekyb3d8bbwe"},
	{"Xbox Game Bar", "Microsoft.XboxGamingOverlay_8wekyb3d8bbwe"},
	{"Xbox 身份提供程序", "Microsoft.XboxIdentityProvider_8wekyb3d8bbwe"},
	{"OneNote", "Microsoft.Office.OneNote_8wekyb3d8bbwe"},
	{"Outlook", "Microsoft.OutlookForWindows_8wekyb3d8bbwe"},
}

type LoopbackApp struct {
	Name    string `json:"name"`
	Family  string `json:"family"`
	Allowed bool   `json:"allowed"`
}

type LoopbackStatus struct {
	CanPrompt bool          `json:"can_prompt"`
	Admin     bool          `json:"admin"`
	Apps      []LoopbackApp `json:"apps"`
}

// CheckNetIsolation localizes names and messages. Match whole package SIDs
// instead, including when a display name cannot be resolved.
var packageSID = regexp.MustCompile(`\bS-1-15-2-(?:[0-9]+-){6}[0-9]+\b`)

func loopbackApps(installed map[string]string, output []byte) []LoopbackApp {
	allowed := make(map[string]bool)
	for _, sid := range packageSID.FindAllString(string(output), -1) {
		allowed[sid] = true
	}
	apps := make([]LoopbackApp, 0)
	for _, app := range microsoftApps {
		if sid := installed[strings.ToLower(app.family)]; sid != "" {
			apps = append(apps, LoopbackApp{Name: app.name, Family: app.family, Allowed: allowed[sid]})
		}
	}
	return apps
}

func checkIsolation(ctx context.Context, args ...string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, errors.New("无法定位 Windows 系统目录")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "CheckNetIsolation.exe"), append([]string{"LoopbackExempt"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("Windows 无法完成回环权限操作，请检查管理员权限及系统策略")
	}
	return out, nil
}

func (b *Bridge) WindowsLoopbackStatus() (LoopbackStatus, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return LoopbackStatus{}, errors.New("无法读取 Windows 应用列表")
	}
	defer key.Close()
	sids, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return LoopbackStatus{}, errors.New("无法枚举 Windows 应用")
	}
	installed := make(map[string]string)
	for _, sid := range sids {
		if packageSID.FindString(sid) != sid {
			continue
		}
		sub, e := registry.OpenKey(key, sid, registry.QUERY_VALUE)
		if e != nil {
			continue
		}
		family, _, e := sub.GetStringValue("Moniker")
		sub.Close()
		if e == nil {
			installed[strings.ToLower(family)] = sid
		}
	}
	out, err := checkIsolation(b.ctx, "-s")
	if err != nil {
		return LoopbackStatus{}, err
	}
	return LoopbackStatus{CanPrompt: true, Admin: windows.GetCurrentProcessToken().IsElevated(), Apps: loopbackApps(installed, out)}, nil
}

func (b *Bridge) SetWindowsLoopback(family string, allow bool) (LoopbackStatus, error) {
	b.mutations.Lock()
	defer b.mutations.Unlock()
	return changeLoopback(family, allow, b.WindowsLoopbackStatus, func(op, name string) error {
		if !windows.GetCurrentProcessToken().IsElevated() {
			dir, err := windows.GetSystemDirectory()
			if err != nil {
				return errors.New("无法定位 Windows 系统目录")
			}
			// changeLoopback only provides a registered family from microsoftApps.
			err = requestElevation(filepath.Join(dir, "CheckNetIsolation.exe"), "LoopbackExempt "+op+" -n="+name)
			if errors.Is(err, windows.ERROR_CANCELLED) {
				return errors.New("已取消回环权限授权")
			}
			if err != nil {
				return errors.New("无法请求 Windows 回环权限")
			}
			// ShellExecute returns before the utility exits. Do not report success
			// until Windows returns the new state for this one package.
			ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
			defer cancel()
			for {
				select {
				case <-ctx.Done():
					return errors.New("未能确认回环权限，请刷新后核对")
				case <-time.After(250 * time.Millisecond):
				}
				latest, e := b.WindowsLoopbackStatus()
				if e != nil {
					return e
				}
				for _, app := range latest.Apps {
					if app.Family == name && app.Allowed == allow {
						return nil
					}
				}
			}
		}
		_, err := checkIsolation(b.ctx, op, "-n="+name)
		return err
	})
}

func changeLoopback(family string, allow bool, read func() (LoopbackStatus, error), change func(string, string) error) (LoopbackStatus, error) {
	before, err := read()
	if err != nil {
		return LoopbackStatus{}, err
	}
	if !before.Admin && !before.CanPrompt {
		return LoopbackStatus{}, errors.New("请以管理员身份运行 Velora 后修改回环权限")
	}
	for _, app := range before.Apps {
		if app.Family != family {
			continue
		}
		if app.Allowed == allow {
			return before, nil
		}
		op := "-d"
		if allow {
			op = "-a"
		}
		if err := change(op, app.Family); err != nil {
			return LoopbackStatus{}, err
		}
		after, err := read()
		if err == nil {
			for _, updated := range after.Apps {
				if updated.Family == family && updated.Allowed == allow {
					return after, nil
				}
			}
		}
		return LoopbackStatus{}, errors.New("未能确认 Windows 回环权限，请刷新后核对")
	}
	return LoopbackStatus{}, errors.New("应用未注册或不支持此操作")
}
