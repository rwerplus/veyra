package app

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"veyra/internal/api"
	"veyra/internal/store"
	"veyra/internal/ui/layout"
)

// RunGUI launches the GPU-native frameless Viva desktop application connected to the
// isolated Core Daemon over authenticated local IPC.
func RunGUI(ctx context.Context, client *api.Client) error {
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

	wb.RequestRedraw = func() { inv.Invalidate() }

	var (
		winMu       sync.Mutex
		mainWin     *vivaapp.Window
		quitting    bool
		trayIconRun = buildTrayIconRGBA(true)
		trayIconOff = buildTrayIconRGBA(false)
	)

	return vivaapp.RunApplication(func(application *vivaapp.Application) error {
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
		statusItem, _ := application.AddStatusItem(vivaapp.StatusItemConfig{
			Tooltip: "Veyra — 跨平台代理工作台",
			Icon: vivaapp.StatusIcon{
				Size: 32,
				RGBA: trayIconOff,
			},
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
						Title:    "Veyra 核心 — " + trayStatusLine(snap),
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
								c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
						Title: "退出 Veyra",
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

		w, err := desktop.OpenWindow(
			application,
			vivaapp.Config{
				Title:          "Veyra",
				Width:          1220,
				Height:         780,
				MinWidth:       960,
				MinHeight:      640,
				WindowMode:     vivaapp.WindowCustomTitlebar,
				TitlebarHeight: 38,
				ClearColor: vivaapp.Color{
					Red:   14.0 / 255.0,
					Green: 16.0 / 255.0,
					Blue:  21.0 / 255.0,
					Alpha: 1.0,
				},
				WindowControls: func() vivaapp.WindowControlsStyle {
					t := wb.Tokens
					return vivaapp.WindowControlsStyle{
						Foreground:      t.TextSecondary,
						Hover:           t.Hover,
						Pressed:         t.Pressed,
						Close:           t.Danger,
						CloseForeground: gfx.RGB(255, 255, 255),
						Minimize:        "最小化",
						Maximize:        "最大化",
						Restore:         "还原",
						CloseName:       "关闭",
					}
				},
				Invalidator: inv,
				OnMinimize: func(minimized bool) {
					// Zero-idle-CPU invariant: pause high-frequency traffic & log streams when minimized.
					st.SetVisible(!minimized)
				},
				OnShow: func() {
					st.SetVisible(true)
				},
				OnWake: func() {
					if statusItem != nil {
						snap := st.Snapshot()
						iconBytes := trayIconOff
						if snap.Status.Running {
							iconBytes = trayIconRun
						}
						statusItem.SetIcon(vivaapp.StatusIcon{Size: 32, RGBA: iconBytes})
						statusItem.SetTooltip("Veyra — " + trayStatusLine(snap))
					}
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
				View:  wb.View,
				Theme: &wb.Theme,
			},
		)
		if err != nil {
			return fmt.Errorf("open veyra window: %w", err)
		}

		winMu.Lock()
		mainWin = w
		winMu.Unlock()
		return nil
	})
}

func trayStatusLine(snap store.Snapshot) string {
	if snap.Status.Running {
		return fmt.Sprintf("已连接 (%s :%d)", snap.Status.ActiveName, snap.Status.MixedPort)
	}
	return "待机中"
}

// buildTrayIconRGBA procedurally renders a crisp 32x32 anti-aliased Veyra emblem
// in straight RGBA8 so Windows, macOS, and Linux tray bars look sharp at high DPI.
func buildTrayIconRGBA(connected bool) []byte {
	const size = 32
	buf := make([]byte, size*size*4)

	bgR, bgG, bgB := uint8(34), uint8(211), uint8(238) // Cyber Cyan standby
	if connected {
		bgR, bgG, bgB = 16, 185, 129 // Emerald connected
	}

	cx, cy := 15.5, 15.5
	radius := 13.0

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			idx := (y*size + x) * 4

			if dist > radius+1.0 {
				continue
			}

			alpha := 1.0
			if dist > radius {
				alpha = math.Max(0, 1.0-(dist-radius))
			}

			r, g, b := bgR, bgG, bgB
			nx := (float64(x) - cx) / 7.5
			ny := (float64(y) - cy) / 7.5
			if ny >= -0.65 && ny <= 0.72 {
				targetX := math.Abs(nx)
				lineX := (0.72 - ny) * 0.58
				if math.Abs(targetX-lineX) < 0.24 {
					r, g, b = 11, 15, 22
				}
			}

			buf[idx+0] = r
			buf[idx+1] = g
			buf[idx+2] = b
			buf[idx+3] = uint8(alpha * 255)
		}
	}
	return buf
}
