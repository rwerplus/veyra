package layout

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/command"

	"vthrone/internal/api"
	"vthrone/internal/storage"
	"vthrone/internal/store"
	vcomp "vthrone/internal/ui/components"
	"vthrone/internal/ui/pages/dashboard"
	"vthrone/internal/ui/pages/logs"
	"vthrone/internal/ui/pages/profiles"
	"vthrone/internal/ui/pages/routing"
	"vthrone/internal/ui/pages/settings"
	"vthrone/internal/ui/theme"
)

// PageID identifies the active workspace view.
type PageID string

const (
	PageDashboard PageID = "dashboard"
	PageProfiles  PageID = "profiles"
	PageRouting   PageID = "routing"
	PageLogs      PageID = "logs"
	PageSettings  PageID = "settings"
)

type cmdEntry struct {
	group    string
	label    string
	shortcut string
	run      func()
}

// Workbench is the root VThrone desktop UI controller and renderer.
type Workbench struct {
	Store         *store.Store
	ClipboardText func() (string, error)
	SystemDark    func() bool

	ActivePage       PageID
	SidebarCollapsed bool
	CommandOpen      bool
	CommandState     command.State
	cmdEntries       []cmdEntry

	Theme   ui.Theme
	Tokens  theme.Tokens
	Toaster ui.Toaster

	DashboardState dashboard.State
	ProfilesState  profiles.State
	LogsState      logs.State
	SettingsState  settings.State
}

// NewWorkbench initializes the VThrone 3-pane workbench bound to the Store.
func NewWorkbench(st *store.Store, clipboardFn func() (string, error), systemDarkFn func() bool) *Workbench {
	if systemDarkFn == nil {
		systemDarkFn = func() bool { return true }
	}
	wb := &Workbench{
		Store:         st,
		ClipboardText: clipboardFn,
		SystemDark:    systemDarkFn,
		ActivePage:    PageDashboard,
	}
	wb.syncTheme(st.Snapshot().Settings.ThemeMode)
	wb.CommandState.Options.Placeholder = "Jump to page, switch profile, toggle proxy or theme..."
	wb.CommandState.Filter = func(q string) {
		wb.rebuildCommandResults(q)
	}
	wb.CommandState.Choose = func(idx int) {
		if idx >= 0 && idx < len(wb.cmdEntries) {
			fn := wb.cmdEntries[idx].run
			wb.CommandOpen = false
			if fn != nil {
				fn()
			}
		}
	}
	return wb
}

func (wb *Workbench) syncTheme(mode string) {
	sysDark := true
	if wb.SystemDark != nil {
		sysDark = wb.SystemDark()
	}
	wb.Theme, wb.Tokens = theme.Resolve(mode, sysDark)
}

func (wb *Workbench) actionCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

// OpenCommandPalette opens the global Ctrl+K / Cmd+K Command Palette.
func (wb *Workbench) OpenCommandPalette() {
	wb.CommandState.Query = ""
	wb.rebuildCommandResults("")
	wb.CommandOpen = true
}

func (wb *Workbench) rebuildCommandResults(query string) {
	snap := wb.Store.Snapshot()
	q := strings.ToLower(strings.TrimSpace(query))

	all := []cmdEntry{
		{
			group:    "Navigation",
			label:    "Go to Dashboard",
			shortcut: "1",
			run:      func() { wb.ActivePage = PageDashboard },
		},
		{
			group:    "Navigation",
			label:    "Go to Profiles",
			shortcut: "2",
			run:      func() { wb.ActivePage = PageProfiles },
		},
		{
			group:    "Navigation",
			label:    "Go to Settings",
			shortcut: "5",
			run:      func() { wb.ActivePage = PageSettings },
		},
		{
			group:    "Core Actions",
			label:    "Toggle Connection (Connect / Disconnect)",
			shortcut: "Enter",
			run:      wb.toggleConnection,
		},
		{
			group: "Core Actions",
			label: "Toggle System Proxy",
			run:   func() { wb.toggleSystemProxy(!snap.Status.SystemProxy) },
		},
		{
			group: "Appearance",
			label: "Switch Theme (Dark / Light)",
			run:   wb.toggleThemeQuick,
		},
		{
			group: "Appearance",
			label: "Toggle Simple / Advanced Workspace Mode",
			run:   func() { wb.toggleExpertMode(!snap.Settings.ExpertMode) },
		},
	}

	if snap.Settings.ExpertMode {
		all = append(all,
			cmdEntry{group: "Navigation", label: "Go to Routing & DNS", shortcut: "3", run: func() { wb.ActivePage = PageRouting }},
			cmdEntry{group: "Navigation", label: "Go to Live Logs", shortcut: "4", run: func() { wb.ActivePage = PageLogs }},
		)
	}

	for _, p := range snap.Profiles {
		pCopy := p
		all = append(all, cmdEntry{
			group: "Profiles",
			label: fmt.Sprintf("Connect: %s (%s)", pCopy.Name, strings.ToUpper(pCopy.Protocol)),
			run:   func() { wb.connectProfile(pCopy.ID) },
		})
	}

	wb.CommandState.Clear()
	wb.cmdEntries = wb.cmdEntries[:0]

	lastGroup := ""
	for _, entry := range all {
		if q != "" && !strings.Contains(strings.ToLower(entry.label+" "+entry.group), q) {
			continue
		}
		if entry.group != lastGroup {
			wb.CommandState.Group(entry.group)
			lastGroup = entry.group
		}
		wb.CommandState.Item(entry.label, entry.shortcut)
		wb.cmdEntries = append(wb.cmdEntries, entry)
	}
	if len(wb.cmdEntries) == 0 {
		wb.CommandState.Empty("No matching commands or profiles")
	}
}

// View renders the entire VThrone desktop window (called on every Viva frame).
func (wb *Workbench) View() {
	snap := wb.Store.Snapshot()
	wb.syncTheme(snap.Settings.ThemeMode)
	t := wb.Tokens

	// Global Ctrl+K / Cmd+K shortcut for Command Palette
	if ui.Shortcut(ui.Primary, "k") {
		if wb.CommandOpen {
			wb.CommandOpen = false
		} else {
			wb.OpenCommandPalette()
		}
	}

	// If Expert mode was turned off while viewing Routing or Logs, fall back cleanly
	if !snap.Settings.ExpertMode && (wb.ActivePage == PageRouting || wb.ActivePage == PageLogs) {
		wb.ActivePage = PageDashboard
	}

	ui.Column().Fill().Background(t.BgCanvas).Children(func() {
		// 1. Top 52px Command & Telemetry Bar
		wb.renderTopBar(snap, t)
		vcomp.HairlineH(t)

		// 2. Middle 2-Pane Split (CRITICAL: Height(0).Grow(1) constrains flex height to viewport)
		ui.Row().FillWidth().Height(0).Grow(1).Children(func() {
			wb.renderSidebar(snap, t)
			vcomp.HairlineV(t)

			ui.Column().Grow(1).FillHeight().Background(t.BgCanvas).Children(func() {
				ui.Scroll().Grow(1).FillWidth().Children(func() {
					ui.Column().FillWidth().PadY(22).PadX(26).Gap(18).Children(func() {
						wb.renderPageHeader(snap, t)
						wb.renderActivePage(snap, t)
					})
				})
			})
		})

		vcomp.HairlineH(t)
		// 3. Bottom 30px Micro Status Bar
		wb.renderStatusBar(snap, t)
	})

	// 4. Command Palette Modal (Ctrl+K / Cmd+K)
	cmdOpen := wb.CommandOpen
	ui.Modal(
		&cmdOpen,
		"Command Palette",
		ui.ModalSpec{
			Description: "Quickly jump between views, switch proxy nodes, or toggle system modes",
			Width:       540,
		},
		func() {
			command.View("Command Palette", &wb.CommandState).FillWidth().Height(310)
		},
		func() {
			if ui.Button("Close").Ghost().Clicked() {
				cmdOpen = false
			}
		},
	)
	wb.CommandOpen = cmdOpen

	// 5. Toast Notifications
	ui.Toasts(&wb.Toaster)
}

func (wb *Workbench) renderTopBar(snap store.Snapshot, t theme.Tokens) {
	st := snap.Status
	primaryKey := "Ctrl"
	if runtime.GOOS == "darwin" {
		primaryKey = "Cmd"
	}

	ui.Row().FillWidth().Height(52).Shrink(0).PadX(16).Justify(ui.Between).Items(ui.Center).
		Background(t.BgTopBar).Children(func() {
		// Left: Brand + Active status
		ui.Row().Gap(12).Items(ui.Center).Children(func() {
			ui.Row().Size(30, 30).Radius(8).Center().
				Background(t.Accent).Children(func() {
				ui.Icon(theme.IconLogo).Size(17, 17).Color(t.TextOnAccent)
			})
			ui.Column().Gap(1).Children(func() {
				ui.Text("VThrone").FontSize(14).Weight(gfx.WeightBold).Color(t.TextPrimary)
				ui.Text("Pure-Go Sing-Box Workstation").FontSize(10).Color(t.TextMuted)
			})

			if st.Running {
				vcomp.StatusPill("Live: "+st.ActiveName, t.Success, t.SuccessSoft, true)
			} else {
				vcomp.StatusPill("Standby", t.TextSecondary, t.BgSubtle, true)
			}
		})

		// Right: Command Palette Trigger + Theme Quick Switch
		ui.Row().Gap(10).Items(ui.Center).Children(func() {
			cmdTrigger := ui.Row().Items(ui.Center).Gap(10).PadY(6).PadX(12).Radius(8).
				Background(t.BgSubtle).Border(1, t.Border)
			vcomp.Interactive(cmdTrigger, "Open Command Palette", t, wb.OpenCommandPalette).Children(func() {
				ui.Icon(theme.IconSearch).Size(14, 14).Color(t.TextMuted)
				ui.Text("Search commands & nodes...").FontSize(12).Color(t.TextSecondary)
				ui.Kbd(primaryKey, "K")
			})

			themeIcon := theme.IconSun
			themeLabel := "Switch to Light Theme"
			if !t.IsDark {
				themeIcon = theme.IconMoon
				themeLabel = "Switch to Dark Theme"
			}
			vcomp.IconButton(themeLabel, themeIcon, false, t, wb.toggleThemeQuick)
		})
	})
}

func (wb *Workbench) renderSidebar(snap store.Snapshot, t theme.Tokens) {
	width := float32(226)
	if wb.SidebarCollapsed {
		width = 68
	}

	ui.Column().Width(width).FillHeight().Shrink(0).PadY(14).PadX(10).Justify(ui.Between).
		Background(t.BgSidebar).Children(func() {
		// Top Nav Items
		ui.Column().FillWidth().Gap(4).Children(func() {
			if !wb.SidebarCollapsed {
				ui.Text("WORKSPACE").FontSize(10).Weight(gfx.WeightSemibold).Color(t.TextMuted).PadY(4).PadX(10)
			}

			vcomp.NavButton("Dashboard", theme.IconDashboard, wb.ActivePage == PageDashboard, wb.SidebarCollapsed, t, func() {
				wb.ActivePage = PageDashboard
			})
			vcomp.NavButton("Profiles", theme.IconProfiles, wb.ActivePage == PageProfiles, wb.SidebarCollapsed, t, func() {
				wb.ActivePage = PageProfiles
			})

			if snap.Settings.ExpertMode {
				if !wb.SidebarCollapsed {
					ui.Text("ADVANCED").FontSize(10).Weight(gfx.WeightSemibold).Color(t.TextMuted).PadY(10).PadX(10)
				}
				vcomp.NavButton("Routing & DNS", theme.IconRouting, wb.ActivePage == PageRouting, wb.SidebarCollapsed, t, func() {
					wb.ActivePage = PageRouting
				})
				vcomp.NavButton("Live Logs", theme.IconLogs, wb.ActivePage == PageLogs, wb.SidebarCollapsed, t, func() {
					wb.ActivePage = PageLogs
				})
			}

			vcomp.NavButton("Settings", theme.IconSettings, wb.ActivePage == PageSettings, wb.SidebarCollapsed, t, func() {
				wb.ActivePage = PageSettings
			})
		})

		// Bottom Controls (Always pinned inside viewport!)
		ui.Column().FillWidth().Gap(8).Children(func() {
			vcomp.HairlineH(t)

			modeLabel := "Simple Mode"
			modeAccent := t.TextSecondary
			modeBg := t.BgSubtle
			if snap.Settings.ExpertMode {
				modeLabel = "Advanced Mode"
				modeAccent = t.AccentStrong
				modeBg = t.AccentSoft
			}
			modeBtn := ui.Row().FillWidth().Items(ui.Center).Gap(8).PadY(8).PadX(10).Radius(9).Background(modeBg)
			if wb.SidebarCollapsed {
				modeBtn = modeBtn.Justify(ui.Center)
			}
			vcomp.Interactive(modeBtn, "Toggle Workspace Mode", t, func() {
				wb.toggleExpertMode(!snap.Settings.ExpertMode)
			}).Children(func() {
				ui.Icon(theme.IconSpark).Size(15, 15).Color(modeAccent).Shrink(0)
				if !wb.SidebarCollapsed {
					ui.Text(modeLabel).FontSize(12).Weight(gfx.WeightSemibold).Color(modeAccent)
				}
			})

			collapseLabel := "Collapse"
			if wb.SidebarCollapsed {
				collapseLabel = "Expand"
			}
			collapseBtn := ui.Row().FillWidth().Items(ui.Center).Gap(8).PadY(7).PadX(10).Radius(9)
			if wb.SidebarCollapsed {
				collapseBtn = collapseBtn.Justify(ui.Center)
			}
			vcomp.Interactive(collapseBtn, collapseLabel, t, func() {
				wb.SidebarCollapsed = !wb.SidebarCollapsed
			}).Children(func() {
				ui.Icon(theme.IconSidebar).Size(15, 15).Color(t.TextMuted).Shrink(0)
				if !wb.SidebarCollapsed {
					ui.Text(collapseLabel).FontSize(12).Color(t.TextSecondary)
				}
			})
		})
	})
}

func (wb *Workbench) renderPageHeader(snap store.Snapshot, t theme.Tokens) {
	title := "Dashboard"
	subtitle := "Connection telemetry, quick routing switch, and active profile status"
	switch wb.ActivePage {
	case PageProfiles:
		title = "Profiles"
		subtitle = fmt.Sprintf("%d saved proxy profiles across %d groups", len(snap.Profiles), len(snap.Groups))
	case PageRouting:
		title = "Routing & DNS"
		subtitle = "Rule-based outbound routing presets compiled directly into sing-box"
	case PageLogs:
		title = "Live Logs"
		subtitle = "Real-time sing-box & daemon diagnostic events"
	case PageSettings:
		title = "Settings"
		subtitle = "Appearance, local inbound ports, system proxy, and tray preferences"
	}

	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
		ui.Column().Gap(3).Children(func() {
			ui.Text(title).FontSize(20).Weight(gfx.WeightBold).Color(t.TextPrimary)
			ui.Text(subtitle).FontSize(12).Color(t.TextSecondary)
		})
		if snap.LastError != "" {
			vcomp.StatusPill("Error: "+snap.LastError, t.Danger, t.DangerSoft, true)
		}
	})
}

func (wb *Workbench) renderActivePage(snap store.Snapshot, t theme.Tokens) {
	switch wb.ActivePage {
	case PageDashboard:
		dashboard.View(&wb.DashboardState, snap, t, dashboard.Actions{
			OnToggleConnect:     wb.toggleConnection,
			OnToggleSystemProxy: wb.toggleSystemProxy,
			OnToggleAllowLAN:    wb.toggleAllowLAN,
			OnSelectProfile:     wb.connectProfile,
			OnSelectRouting:     wb.selectRouting,
			OnGoToProfiles:      func() { wb.ActivePage = PageProfiles },
			OnOpenCommand:       wb.OpenCommandPalette,
		})
	case PageProfiles:
		profiles.View(&wb.ProfilesState, snap, t, profiles.Actions{
			OnImport:          wb.importContent,
			OnImportClipboard: wb.importFromClipboard,
			OnConnect:         wb.connectProfile,
			OnDisconnect:      wb.disconnectCore,
			OnSave:            wb.saveProfile,
			OnDelete:          wb.deleteProfile,
			OnPreviewJSON:     wb.previewProfileJSON,
		})
	case PageRouting:
		routing.View(snap, t, routing.Actions{
			OnSelectRouting: wb.selectRouting,
		})
	case PageLogs:
		logs.View(&wb.LogsState, snap, t, logs.Actions{
			OnClear: wb.Store.ClearLocalLogs,
		})
	case PageSettings:
		settings.View(&wb.SettingsState, snap, t, settings.Actions{
			OnSaveSettings: wb.saveSettings,
			OnSetTheme:     wb.setThemeMode,
			OnToggleExpert: wb.toggleExpertMode,
		})
	}
}

func (wb *Workbench) renderStatusBar(snap store.Snapshot, t theme.Tokens) {
	st := snap.Status
	ui.Row().FillWidth().Height(30).Shrink(0).PadX(14).Justify(ui.Between).Items(ui.Center).
		Background(t.BgStatusBar).Children(func() {
		ui.Row().Gap(14).Items(ui.Center).Children(func() {
			dotColor := t.TextMuted
			stateText := "Core Idle"
			if st.Running {
				dotColor = t.Success
				stateText = "sing-box Running"
			}
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				ui.Row().Size(6, 6).Radius(999).Background(dotColor)
				ui.Text(stateText).FontSize(11).Weight(gfx.WeightMedium).Color(t.TextSecondary)
			})
			ui.Text(fmt.Sprintf("Mixed :%d", st.MixedPort)).FontSize(11).Mono().Color(t.TextMuted)
			proxyText := "SysProxy Off"
			if st.SystemProxy {
				proxyText = "SysProxy On"
			}
			ui.Text(proxyText).FontSize(11).Color(t.TextMuted)
		})

		ui.Row().Gap(14).Items(ui.Center).Children(func() {
			ui.Text("↓ "+theme.FormatRate(st.DownloadRateBps)).FontSize(11).Mono().Color(t.ChartDownload)
			ui.Text("↑ "+theme.FormatRate(st.UploadRateBps)).FontSize(11).Mono().Color(t.ChartUpload)
			modeName := "Simple"
			if snap.Settings.ExpertMode {
				modeName = "Advanced"
			}
			ui.Text(modeName+" • "+strings.ToUpper(snap.Settings.ThemeMode)).FontSize(11).Color(t.TextMuted)
		})
	})
}

// --- Store Action Handlers ---

func (wb *Workbench) toggleConnection() {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	connected, name, err := wb.Store.ToggleConnection(ctx)
	if err != nil {
		wb.Toaster.Show("Connection Failed", err.Error(), ui.ToastError)
		return
	}
	if connected {
		wb.Toaster.Show("Connected", "Active profile: "+name, ui.ToastSuccess)
	} else {
		wb.Toaster.Show("Disconnected", "Core stopped and system proxy restored", ui.ToastSuccess)
	}
}

func (wb *Workbench) connectProfile(id int64) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	st, err := wb.Store.StartProfile(ctx, id)
	if err != nil {
		wb.Toaster.Show("Connect Failed", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Connected", fmt.Sprintf("%s (%s) on :%d", st.ActiveName, strings.ToUpper(st.ActiveProtocol), st.MixedPort), ui.ToastSuccess)
}

func (wb *Workbench) disconnectCore() {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.StopCore(ctx); err != nil {
		wb.Toaster.Show("Disconnect Failed", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Disconnected", "Core stopped cleanly", ui.ToastSuccess)
}

func (wb *Workbench) toggleSystemProxy(on bool) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &on}); err != nil {
		wb.Toaster.Show("System Proxy Error", err.Error(), ui.ToastError)
		return
	}
	if on {
		wb.Toaster.Show("System Proxy Enabled", "OS traffic routed to local mixed port", ui.ToastSuccess)
	} else {
		wb.Toaster.Show("System Proxy Disabled", "Restored original OS proxy settings", ui.ToastSuccess)
	}
}

func (wb *Workbench) toggleAllowLAN(on bool) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SetProxyMode(ctx, api.ProxyModeReq{AllowLAN: &on}); err != nil {
		wb.Toaster.Show("Allow LAN Error", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Allow LAN Updated", fmt.Sprintf("Allow LAN set to %v", on), ui.ToastSuccess)
}

func (wb *Workbench) importContent(groupID int64, raw string) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	res, err := wb.Store.ImportContent(ctx, groupID, raw)
	if err != nil {
		wb.Toaster.Show("Import Failed", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Profiles Imported", fmt.Sprintf("Added %d profile(s) (%d warnings)", len(res.Imported), len(res.Errors)), ui.ToastSuccess)
}

func (wb *Workbench) importFromClipboard(groupID int64) {
	if wb.ClipboardText == nil {
		wb.Toaster.Show("Clipboard Unavailable", "Paste the share link directly into the input box", ui.ToastError)
		return
	}
	raw, err := wb.ClipboardText()
	if err != nil || strings.TrimSpace(raw) == "" {
		wb.Toaster.Show("Clipboard Empty", "Copy a VLESS/VMess/SS/Trojan/HY2 link first", ui.ToastError)
		return
	}
	wb.importContent(groupID, raw)
}

func (wb *Workbench) saveProfile(p storage.Profile) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if _, err := wb.Store.SaveProfile(ctx, p); err != nil {
		wb.Toaster.Show("Save Failed", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Profile Saved", p.Name, ui.ToastSuccess)
}

func (wb *Workbench) deleteProfile(id int64) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.DeleteProfile(ctx, id); err != nil {
		wb.Toaster.Show("Delete Failed", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Profile Deleted", fmt.Sprintf("Removed profile #%d", id), ui.ToastSuccess)
}

func (wb *Workbench) previewProfileJSON(id int64) (string, error) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	return wb.Store.PreviewRoutingJSON(ctx, id)
}

func (wb *Workbench) selectRouting(id int64) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SelectRouting(ctx, id); err != nil {
		wb.Toaster.Show("Routing Error", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("Routing Updated", "Active routing preset applied", ui.ToastSuccess)
}

func (wb *Workbench) saveSettings(next storage.GlobalSettings) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.UpdateSettings(ctx, next); err != nil {
		wb.Toaster.Show("Settings Error", err.Error(), ui.ToastError)
		return
	}
	wb.syncTheme(next.ThemeMode)
	wb.Toaster.Show("Settings Saved", "Preferences synced with Core Daemon", ui.ToastSuccess)
}

func (wb *Workbench) setThemeMode(mode string) {
	next := wb.Store.Snapshot().Settings
	next.ThemeMode = mode
	wb.saveSettings(next)
}

func (wb *Workbench) toggleThemeQuick() {
	if wb.Tokens.IsDark {
		wb.setThemeMode("light")
	} else {
		wb.setThemeMode("dark")
	}
}

func (wb *Workbench) toggleExpertMode(on bool) {
	next := wb.Store.Snapshot().Settings
	next.ExpertMode = on
	wb.saveSettings(next)
}
