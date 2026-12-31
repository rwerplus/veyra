//go:build reactui

package reactshell

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"veyra/frontend"
	"veyra/internal/api"
	"veyra/internal/store"
)

// strictAssets serves only the embedded production UI. No development server,
// remote assets, arbitrary HTTP handlers, or extra binding origins are enabled.
func strictAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'; navigate-to 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type trayCallbacks struct {
	Show        func()
	Quit        func()
	Toggle      func()
	SystemProxy func()
	TUN         func()
	Changed     func(bool)
}
type desktopTray interface {
	Update(store.Snapshot)
	Available() bool
	Close()
}

func RunGUI(ctx context.Context, client *api.Client, version, dataDir string, owned bool) error {
	if client == nil {
		return errors.New("本机 IPC 客户端未初始化")
	}
	if err := api.PreparePrivateDir(dataDir); err != nil {
		return err
	}
	webviewData := filepath.Join(dataDir, "webview")
	if err := api.PreparePrivateDir(webviewData); err != nil {
		return err
	}
	b := newBridge(ctx, client, version, dataDir)
	if owned {
		b.restartTUN = requestTUNRestart

	}
	b.start()
	var closeOnce sync.Once
	closeBridge := func() { closeOnce.Do(b.close) }
	defer closeBridge()
	var trayMu sync.Mutex
	var tray desktopTray
	var hidden, quitting atomic.Bool
	closeTray := func() {
		trayMu.Lock()
		t := tray
		tray = nil
		trayMu.Unlock()
		if t != nil {
			t.Close()
		}
	}
	defer closeTray()
	availableTray := func() bool {
		trayMu.Lock()
		t := tray
		trayMu.Unlock()
		return t != nil && t.Available()
	}
	initial := b.store.Snapshot()
	var domOnce sync.Once
	closeToTray := func(wctx context.Context) bool {
		if quitting.Load() {
			return false
		}
		s := b.store.Snapshot()
		if s.Settings.MinimizeToTrayOnClose && !s.Settings.DisableTray && availableTray() {
			hidden.Store(true)
			b.store.SetVisible(false)
			wruntime.WindowHide(wctx)
			return true
		}
		quitting.Store(true)
		return false
	}
	return wails.Run(&options.App{
		Title: "Velora", Width: 1280, Height: 820, MinWidth: 960, MinHeight: 640,
		Frameless:                true,
		BackgroundColour:         options.NewRGB(18, 23, 34),
		AssetServer:              &assetserver.Options{Assets: frontend.Assets, Middleware: strictAssets},
		Bind:                     []interface{}{b},
		BindingsAllowedOrigins:   "", // Wails default is its own local asset origin only.
		EnableDefaultContextMenu: false,
		DragAndDrop:              &options.DragAndDrop{DisableWebViewDrop: true},
		Windows:                  &windows.Options{WebviewUserDataPath: webviewData, DisablePinchZoom: true},
		OnStartup: func(wctx context.Context) {
			quit := func() { quitting.Store(true); wruntime.Quit(wctx) }
			b.hostMu.Lock()
			b.quit = quit
			b.closeWindow = func() {
				if !closeToTray(wctx) {
					quit()
				}
			}
			b.emit = func(name string, value any) {
				if name == "veyra:state" {
					// Keep the native tray live without waking a hidden renderer.
					snapshot := b.store.Snapshot()
					trayMu.Lock()
					t := tray
					trayMu.Unlock()
					if t != nil {
						t.Update(snapshot)
					}
					if !snapshot.Visible {
						return
					}
				}
				if value == nil {
					wruntime.EventsEmit(wctx, name)
				} else {
					wruntime.EventsEmit(wctx, name, value)
				}
			}
			b.clipboard = func() (string, error) { return wruntime.ClipboardGetText(wctx) }
			b.copyText = func(text string) error { return wruntime.ClipboardSetText(wctx, text) }
			b.openJSON = func() (string, error) { return openJSONDialog(wctx) }
			b.saveJSON = func(name, text string) (string, error) { return saveJSONDialog(wctx, name, text) }
			b.hostMu.Unlock()
			go func() {
				<-b.ctx.Done()
				if !quitting.Swap(true) {
					wruntime.Quit(wctx)
				}
			}()
		},
		OnDomReady: func(wctx context.Context) {
			domOnce.Do(func() {
				installWebViewIdle(wctx)
				show := func() {
					hidden.Store(false)
					wruntime.WindowShow(wctx)
					wruntime.WindowUnminimise(wctx)
					b.store.SetVisible(true)
				}
				report := func(err error) {
					if err != nil {
						show()
						_, _ = wruntime.MessageDialog(wctx, wruntime.MessageDialogOptions{Type: wruntime.ErrorDialog, Title: "Velora", Message: err.Error()})
					}
				}
				askRestart := func(action string, id int64) {
					message := "重启后将连接所选节点并启用 TUN。"
					if action == "preselect" {
						message = "重启后只预选 TUN，连接节点时生效。"
					} else if action == "enable" {
						message = "重启会短暂断开网络，随后将重连当前节点并启用 TUN。"
					}
					show()
					answer, err := wruntime.MessageDialog(wctx, wruntime.MessageDialogOptions{
						Type: wruntime.QuestionDialog, Title: "以管理员身份重启 Velora 后台？",
						Message: "仅网络后台申请管理员权限，窗口保持普通权限。" + message + "TUN 会接管系统路由和 DNS。是否继续？",
						Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No",
					})
					if err != nil {
						report(err)
					} else if answer == "Yes" {
						report(b.RestartForTUN(action, id))
					}
				}
				if !initial.Settings.DisableTray {
					t := startDesktopTray(b.ctx, dataDir, trayCallbacks{
						Show: show, Quit: func() { quitting.Store(true); wruntime.Quit(wctx) },
						Toggle: func() {
							s, err := b.GetStatus()
							if err != nil {
								report(err)
								return
							}
							if checked, idle := s.TUNSelection(); idle && checked && s.WindowsTUNAccess == "standard" {
								snap := b.store.Snapshot()
								id := snap.Settings.ActiveProfileID
								if id <= 0 && len(snap.Profiles) > 0 {
									id = snap.Profiles[0].ID
								}
								if id <= 0 {
									report(errors.New("当前没有可用节点"))
									return
								}
								askRestart("connect", id)
								return
							}
							_, err = b.ToggleConnection()
							report(err)
						},
						SystemProxy: func() {
							s, err := b.GetStatus()
							if err != nil {
								report(err)
								return
							}
							next := !s.SystemProxy
							req := api.ProxyModeReq{SystemProxy: &next}
							if next && s.TUNState == "restore_failed" {
								report(errors.New("请先完成 TUN 路由恢复"))
								return
							}
							if next && s.TUNEnabled && s.WindowsTUNAccess != "" {
								show()
								answer, err := wruntime.MessageDialog(wctx, wruntime.MessageDialogOptions{
									Type: wruntime.QuestionDialog, Title: "仍要开启系统代理？",
									Message: "TUN 已接管网络。再开启系统代理可能导致微软商店等应用无法连接本机代理。是否继续？",
									Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No",
								})
								if err != nil {
									report(err)
									return
								}
								if answer != "Yes" {
									return
								}
								req.ConfirmTUNProxy = true
							}
							report(b.SetProxyMode(req))
						},
						TUN: func() {
							s, err := b.GetStatus()
							if err != nil {
								report(err)
								return
							}
							checked, preselect := s.TUNSelection()
							next := !checked && s.TUNState != "restore_failed"
							if next {
								if s.WindowsTUNAccess == "standard" {
									if preselect {
										askRestart("preselect", 0)
									} else {
										askRestart("enable", s.ActiveProfileID)
									}
									return
								}
								message := "TUN 将接管本机路由和 DNS，需要系统网络权限，切换可能暂时中断网络。以后连接节点时也会启用 TUN。"
								if preselect {
									message = "现在只保存选择。以后连接节点时，TUN 将接管本机路由和 DNS，需要系统网络权限。"
								}
								answer, dialogErr := wruntime.MessageDialog(wctx, wruntime.MessageDialogOptions{
									Type: wruntime.QuestionDialog, Title: "启用 TUN 模式",
									Message: message + "不提供系统断网保护。确定启用？",
									Buttons: []string{"Yes", "No"}, DefaultButton: "No", CancelButton: "No",
								})
								if dialogErr != nil {
									report(dialogErr)
									return
								}
								if answer != "Yes" {
									return
								}
							}
							if preselect {
								report(b.SetProxyMode(api.ProxyModeReq{TUNOnConnect: &next}))
							} else {
								report(b.SetProxyMode(api.ProxyModeReq{TUNEnabled: &next}))
							}
						},
						Changed: func(available bool) {
							b.hostMu.Lock()
							b.caps.Tray = available
							b.hostMu.Unlock()
							b.event("veyra:state", nil)
							if !available && hidden.Load() && !quitting.Load() {
								show()
							}
						},
					}, initial)
					trayMu.Lock()
					tray = t
					trayMu.Unlock()
				}
				// Wails does not expose a tray-independent minimise callback.
				// Poll the actual window state at low frequency, pausing streams
				// while hidden/minimised and refreshing on return.
				go func() {
					tick := time.NewTicker(time.Second)
					defer tick.Stop()
					startHiddenPending := initial.Settings.StartHidden
					last := true
					for {
						select {
						case <-b.ctx.Done():
							return
						case <-tick.C:
							if quitting.Load() {
								return
							}
							if startHiddenPending && availableTray() {
								startHiddenPending = false
								hidden.Store(true)
								b.store.SetVisible(false)
								wruntime.WindowHide(wctx)
							}
							v := !hidden.Load() && !wruntime.WindowIsMinimised(wctx)
							if v != last {
								b.store.SetVisible(v)
								last = v
							}
						}
					}
				}()
			})
		},
		OnBeforeClose: closeToTray,
		OnShutdown: func(_ context.Context) {
			quitting.Store(true)
			closeTray()
			closeBridge()
		},
	})
}
func openJSONDialog(ctx context.Context) (string, error) {
	path, err := wruntime.OpenFileDialog(ctx, wruntime.OpenDialogOptions{Title: "导入原生配置 / JSON", Filters: []wruntime.FileFilter{{DisplayName: "JSON / YAML", Pattern: "*.json;*.yaml;*.yml"}}})
	if err != nil || path == "" {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return "", errors.New("只能读取普通文本文件，最大 2 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", errors.New("所选文件已变化")
	}
	raw, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil || len(raw) > 2<<20 || !utf8.Valid(raw) {
		return "", errors.New("文件内容无效或超过 2 MiB")
	}
	return string(raw), nil
}
func saveJSONDialog(ctx context.Context, name, text string) (string, error) {
	path, err := wruntime.SaveFileDialog(ctx, wruntime.SaveDialogOptions{Title: "导出配置", DefaultFilename: name, Filters: []wruntime.FileFilter{{DisplayName: "JSON / YAML", Pattern: "*.json;*.yaml;*.yml"}}})
	if err != nil || path == "" {
		return "", err
	}
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return "", errors.New("不能覆盖非普通文件")
	} else if e != nil && !os.IsNotExist(e) {
		return "", e
	}
	// Write to a secured temporary file in the explicitly chosen directory
	// and atomically rename; never follow an existing destination symlink.
	f, err := os.CreateTemp(filepath.Dir(path), ".veyra-export-*")
	if err != nil {
		return "", err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if err = api.SecurePrivateFile(temp); err != nil {
		_ = f.Close()
		return "", err
	}
	if _, err = f.WriteString(text); err != nil {
		_ = f.Close()
		return "", err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(temp, path); err != nil {
		return "", err
	}
	return path, nil
}
