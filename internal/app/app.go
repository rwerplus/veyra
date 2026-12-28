package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"veyra/internal/api"
	"veyra/internal/appupdate"
	"veyra/internal/brand"
	"veyra/internal/diagnostics"
	"veyra/internal/store"
	"veyra/internal/ui/layout"
	"veyra/internal/ui/theme"
)

// RunGUI launches the GPU-native Viva desktop application connected to the
// isolated Core Daemon over authenticated local IPC.
func RunGUI(ctx context.Context, client *api.Client, version, dataDir string) error {
	inv := &vivaapp.Invalidator{}
	st := store.New(client, func() {
		inv.Invalidate()
	})

	initCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	_ = st.RefreshAll(initCtx)
	cancel()

	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	st.StartStream(streamCtx)
	defer st.Close()

	wb := layout.NewWorkbench(
		st,
		vivaapp.ClipboardText,
		func() bool {
			return vivaapp.SystemAppearance() != vivaapp.AppearanceLight
		},
	)

	var nativeMaterial atomic.Bool
	wb.MaterialActive = nativeMaterial.Load
	wb.RequestRedraw = func() { inv.Invalidate() }
	wb.LogsState.Init(diagnostics.New(client, dataDir, version), wb.RequestRedraw)
	wb.AppUpdateBackend = appupdate.New(filepath.Join(dataDir, "updates"), version)
	wb.AppUpdateState.Init(version)

	var (
		winMu    sync.Mutex
		mainWin  *vivaapp.Window
		quitting bool
	)

	return vivaapp.RunApplication(func(application *vivaapp.Application) error {
		initial := st.Snapshot()
		families := vivaapp.FontFamilies()
		wb.ApplyInterfaceFont = func(family string) {
			if family != "" {
				found := false
				for _, name := range families {
					if name == family {
						found = true
						break
					}
				}
				if !found {
					family = ""
				}
			}
			vivaapp.SetInterfaceFontFamily(family)
			inv.Invalidate()
		}
		lastTray := brand.FromConnection(initial.Status.Running, initial.Status.ActiveLatencyMs)
		lastDark := vivaapp.SystemAppearance() != vivaapp.AppearanceLight
		lastColorful := initial.Settings.ColorfulLogo
		showWindow := func() {
			winMu.Lock()
			w := mainWin
			winMu.Unlock()
			if w != nil {
				st.SetVisible(true)
				w.Show()
				inv.Invalidate()
			}
		}

		// Native System Tray (Windows / macOS / Linux) with Chinese menu
		var statusItem *vivaapp.StatusItem
		if !initial.Settings.DisableTray {
			statusItem, _ = application.AddStatusItem(vivaapp.StatusItemConfig{
				Tooltip: "Velora — 跨平台代理工作台",
				Icon:    brand.TrayIconFor(lastTray, lastDark, lastColorful),
				OnClick: func(_ vivaapp.StatusClick) {
					showWindow()
				},
				Menu: func() []vivaapp.MenuItem {
					snap := st.Snapshot()
					connTitle := "一键连接"
					if snap.Status.Running {
						connTitle = "断开连接 (" + snap.Status.ActiveName + ")"
					}
					return []vivaapp.MenuItem{
						{
							ID:       "header",
							Title:    "Velora 核心 — " + trayStatusLine(snap),
							Disabled: true,
						},
						{Separator: true},
						{
							ID:       "show",
							Title:    "显示主窗口",
							OnSelect: showWindow,
						},
						{
							ID:    "toggle_conn",
							Title: connTitle,
							OnSelect: func() {
								go func() {
									c, cancel := context.WithTimeout(context.Background(), st.ConnectionTimeout(10*time.Second))
									defer cancel()
									_, _, _ = st.ToggleConnection(c)
								}()
							},
						},
						{
							ID:      "sysproxy",
							Title:   "系统代理",
							Checked: snap.Status.SystemProxy,
							OnSelect: func() {
								next := !snap.Status.SystemProxy
								go func() {
									c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
									defer cancel()
									_ = st.SetProxyMode(c, api.ProxyModeReq{SystemProxy: &next})
								}()
							},
						},
						{Separator: true},
						{
							ID:    "quit",
							Title: "退出 Velora",
							OnSelect: func() {
								winMu.Lock()
								quitting = true
								w := mainWin
								winMu.Unlock()
								st.Close()
								if w != nil {
									w.Close()
								}
								application.Quit()
							},
						},
					}
				},
			})
		}

		w, err := desktop.OpenWindow(
			application,
			vivaapp.Config{
				Title:     "Velora",
				Width:     1220,
				Height:    780,
				MinWidth:  960,
				MinHeight: 640,
				// Use native system chrome instead of the custom shadow/frame.
				WindowMode: vivaapp.WindowTitled,
				Icon:       brand.AppIconFor(lastTray, lastColorful),
				Class:      "veyra",
				ClearColor: vivaapp.Color{
					Red: float64(wb.Tokens.BgCanvas.Red), Green: float64(wb.Tokens.BgCanvas.Green),
					Blue: float64(wb.Tokens.BgCanvas.Blue), Alpha: 1,
				},
				Invalidator: inv,
				WindowBackdrop: func() vivaapp.BackdropStyle {
					settings := st.Snapshot().Settings
					dark := settings.ThemeMode != "light"
					if settings.ThemeMode == "system" {
						dark = vivaapp.SystemAppearance() != vivaapp.AppearanceLight
					}
					return theme.BackdropForStyle(settings.VisualStyle, dark)
				},
				OnBackdropChange: func(active bool) { nativeMaterial.Store(active); inv.Invalidate() },
				OnMinimize: func(minimized bool) {
					// Zero-idle-CPU invariant: pause high-frequency traffic & log streams when minimized.
					st.SetVisible(!minimized)
				},
				OnShow: func() {
					st.SetVisible(true)
				},
				OnWake: func() {
					snap := st.Snapshot()
					tray := brand.FromConnection(snap.Status.Running, snap.Status.ActiveLatencyMs)
					dark := vivaapp.SystemAppearance() != vivaapp.AppearanceLight
					colorful := snap.Settings.ColorfulLogo
					if tray != lastTray || colorful != lastColorful {
						winMu.Lock()
						win := mainWin
						winMu.Unlock()
						if win != nil {
							_ = win.SetIcon(brand.AppIconFor(tray, colorful))
						}
					}
					if statusItem != nil {
						if tray != lastTray || dark != lastDark || colorful != lastColorful {
							statusItem.SetIcon(brand.TrayIconFor(tray, dark, colorful))
						}
						statusItem.SetTooltip("Velora — " + trayStatusLine(snap))
					}
					lastTray, lastDark, lastColorful = tray, dark, colorful
				},
				OnCloseRequest: func(allow func()) {
					winMu.Lock()
					forceQuit := quitting
					winMu.Unlock()
					if forceQuit || !st.Snapshot().Settings.MinimizeToTrayOnClose || statusItem == nil {
						st.Close()
						allow()
						return
					}
					// Hide to tray and drop high-frequency IPC streams (~0% idle GUI CPU).
					st.SetVisible(false)
					winMu.Lock()
					win := mainWin
					winMu.Unlock()
					if win != nil {
						win.Hide()
					}
				},
				OnClosed: func() {
					st.Close()
					application.Quit()
				},
			},
			ui.PageConfig{
				View:       wb.View,
				Theme:      &wb.Theme,
				Background: &gfx.Color{},
			},
		)
		if err != nil {
			return fmt.Errorf("open veyra window: %w", err)
		}

		winMu.Lock()
		mainWin = w
		winMu.Unlock()
		if initial.Settings.StartHidden && statusItem != nil {
			st.SetVisible(false)
			w.Hide()
		}
		return nil
	})
}

func trayStatusLine(snap store.Snapshot) string {
	if snap.Status.Running {
		return fmt.Sprintf("核心运行 (%s :%d)", snap.Status.ActiveName, snap.Status.MixedPort)
	}
	return "待机中"
}
