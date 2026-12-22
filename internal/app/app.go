package app

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"vthrone/internal/api"
	"vthrone/internal/store"
	"vthrone/internal/ui/layout"
)

// RunGUI launches the GPU-native Viva desktop application connected to the isolated
// Core Daemon over authenticated local IPC.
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

		// Native System Tray (Windows / macOS / Linux)
		statusItem, _ := application.AddStatusItem(vivaapp.StatusItemConfig{
			Tooltip: "VThrone — Pure-Go Sing-Box Workstation",
			Icon: vivaapp.StatusIcon{
				Size: 32,
				RGBA: trayIconOff,
			},
			OnClick: func(_ vivaapp.StatusClick) {
				showWindow()
			},
			Menu: func() []vivaapp.MenuItem {
				snap := st.Snapshot()
				connTitle := "Connect"
				if snap.Status.Running {
					connTitle = "Disconnect (" + snap.Status.ActiveName + ")"
				}
				return []vivaapp.MenuItem{
					{
						ID:       "header",
						Title:    "VThrone Core — " + trayStatusLine(snap),
						Disabled: true,
					},
					{Separator: true},
					{
						ID:       "show",
						Title:    "Show VThrone",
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
						Title:   "System Proxy",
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
						Title: "Quit VThrone",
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
				Title:       "VThrone",
				Width:       1180,
				Height:      760,
				MinWidth:    920,
				MinHeight:   620,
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
						statusItem.SetTooltip("VThrone — " + trayStatusLine(snap))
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
			return fmt.Errorf("open vthrone window: %w", err)
		}

		winMu.Lock()
		mainWin = w
		winMu.Unlock()
		return nil
	})
}

func trayStatusLine(snap store.Snapshot) string {
	if snap.Status.Running {
		return fmt.Sprintf("Connected (%s :%d)", snap.Status.ActiveName, snap.Status.MixedPort)
	}
	return "Standby"
}

// buildTrayIconRGBA procedurally renders a crisp 32x32 anti-aliased VThrone shield emblem
// in straight RGBA8 so Windows, macOS, and Linux tray bars look sharp at high DPI.
func buildTrayIconRGBA(connected bool) []byte {
	const size = 32
	buf := make([]byte, size*size*4)

	bgR, bgG, bgB := uint8(99), uint8(102), uint8(241) // Indigo-500 standby
	if connected {
		bgR, bgG, bgB = 16, 185, 129 // Emerald-500 connected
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

			// Draw clean white "V" chevron inside the circle
			r, g, b := bgR, bgG, bgB
			nx := (float64(x) - cx) / 7.5
			ny := (float64(y) - cy) / 7.5
			if ny >= -0.65 && ny <= 0.72 {
				targetX := math.Abs(nx)
				lineX := (0.72 - ny) * 0.58
				if math.Abs(targetX-lineX) < 0.24 {
					r, g, b = 255, 255, 255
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
