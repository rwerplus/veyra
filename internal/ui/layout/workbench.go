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

	"veyra/internal/api"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/pages/connections"
	"veyra/internal/ui/pages/logs"
	"veyra/internal/ui/pages/policies"
	"veyra/internal/ui/pages/profiles"
	"veyra/internal/ui/pages/routing"
	"veyra/internal/ui/pages/settings"
	"veyra/internal/ui/pages/subscriptions"
	"veyra/internal/ui/pages/tools"
	"veyra/internal/ui/theme"
)

// PageID identifies one of the 7 prototype workspace pages.
type PageID string

const (
	PageProfiles      PageID = "profiles"
	PagePolicies      PageID = "policies"
	PageSubscriptions PageID = "subscriptions"
	PageRouting       PageID = "routing"
	PageConnections   PageID = "connections"
	PageLogs          PageID = "logs"
	PageTools         PageID = "tools"
	PageSettings      PageID = "settings"
)

type cmdEntry struct {
	group    string
	label    string
	shortcut string
	run      func()
}

// Workbench is the root Veyra desktop UI controller and renderer.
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

	ProfilesState      profiles.State
	SubscriptionsState subscriptions.State
	RoutingState       routing.State
	ConnectionsState   connections.State
	LogsState          logs.State
	ToolsState         tools.State
	SettingsState      settings.State
	PoliciesState      policies.State
	PolicyPending      bool
	policyResult       chan error
	ModePending        bool
	modeResult         chan error
	RequestRedraw      func()
}

// NewWorkbench initializes the frameless Chinese Veyra workbench bound to the Store.
func NewWorkbench(st *store.Store, clipboardFn func() (string, error), systemDarkFn func() bool) *Workbench {
	if systemDarkFn == nil {
		systemDarkFn = func() bool { return true }
	}
	wb := &Workbench{
		Store:         st,
		ClipboardText: clipboardFn,
		SystemDark:    systemDarkFn,
		ActivePage:    PageProfiles,
		policyResult:  make(chan error, 1),
		modeResult:    make(chan error, 1),
	}
	initSettings := st.Snapshot().Settings
	wb.syncTheme(initSettings.ThemeMode, initSettings.AccentColor)

	wb.CommandState.Options.Placeholder = "搜索节点、切换页面或执行快捷指令..."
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

func (wb *Workbench) syncTheme(mode, accent string) {
	sysDark := true
	if wb.SystemDark != nil {
		sysDark = wb.SystemDark()
	}
	wb.Theme, wb.Tokens = theme.Resolve(mode, accent, sysDark)
}

func (wb *Workbench) actionCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 15*time.Second)
}

// OpenCommandPalette opens the global Ctrl+K / Cmd+K Chinese Command Palette.
func (wb *Workbench) OpenCommandPalette() {
	wb.CommandState.Query = ""
	wb.rebuildCommandResults("")
	wb.CommandOpen = true
}

func (wb *Workbench) rebuildCommandResults(query string) {
	snap := wb.Store.Snapshot()
	q := strings.ToLower(strings.TrimSpace(query))

	all := []cmdEntry{
		{group: "页面导航", label: "前往 节点列表", shortcut: "1", run: func() { wb.ActivePage = PageProfiles }},
		{group: "页面导航", label: "前往 代理组与覆写", run: func() { wb.ActivePage = PagePolicies }},
		{group: "页面导航", label: "前往 订阅管理", shortcut: "2", run: func() { wb.ActivePage = PageSubscriptions }},
		{group: "页面导航", label: "前往 路由规则", shortcut: "3", run: func() { wb.ActivePage = PageRouting }},
		{group: "页面导航", label: "前往 连接监控", shortcut: "4", run: func() { wb.ActivePage = PageConnections; wb.refreshConnections() }},
		{group: "页面导航", label: "前往 运行日志", shortcut: "5", run: func() { wb.ActivePage = PageLogs }},
		{group: "页面导航", label: "前往 实用工具", shortcut: "6", run: func() { wb.ActivePage = PageTools }},
		{group: "页面导航", label: "前往 系统设置", shortcut: "7", run: func() { wb.ActivePage = PageSettings }},
		{group: "核心控制", label: "切换代理连接状态 (连接 / 断开)", shortcut: "Enter", run: wb.toggleConnection},
		{group: "核心控制", label: "切换 系统代理", run: func() { wb.toggleSystemProxy(!snap.Status.SystemProxy) }},
		{group: "核心控制", label: "切换 TUN 模式", run: func() { wb.toggleTUN(!snap.Status.TUNEnabled) }},
		{group: "核心控制", label: "切换 断网保护", run: func() { wb.toggleKillSwitch(!snap.Status.KillSwitch) }},
		{group: "核心控制", label: "切换 局域网共享", run: func() { wb.toggleAllowLAN(!snap.Status.AllowLAN) }},
		{group: "核心控制", label: "全部节点 TCP 测速", run: func() { wb.pingProfiles(nil) }},
		{group: "外观主题", label: "切换深色 / 浅色外观", run: wb.toggleThemeQuick},
		{group: "外观主题", label: "切换下一款主题强调色", run: wb.cycleAccentQuick},
	}

	for _, p := range snap.Profiles {
		pCopy := p
		all = append(all, cmdEntry{
			group: "快捷连接节点",
			label: fmt.Sprintf("连接：%s (%s)", pCopy.Name, strings.ToUpper(pCopy.Protocol)),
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
		wb.CommandState.Empty("未找到匹配的指令或节点")
	}
}

// View renders the entire frameless Veyra desktop window on every Viva frame.
func (wb *Workbench) View() {
	select {
	case err := <-wb.policyResult:
		wb.PolicyPending = false
		wb.PoliciesState.FinishSave(err)
		wb.ConnectionsState.FinishSave(err)
		if err != nil {
			wb.Toaster.Show("覆写应用失败", err.Error(), ui.ToastError)
		} else {
			wb.Toaster.Show("覆写已保存", "", ui.ToastSuccess)
		}
	default:
	}
	select {
	case err := <-wb.modeResult:
		wb.ModePending = false
		if err != nil {
			wb.Toaster.Show("模式切换失败", err.Error(), ui.ToastError)
		} else {
			wb.Toaster.Show("代理模式已切换", "", ui.ToastSuccess)
		}
	default:
	}
	snap := wb.Store.Snapshot()
	wb.syncTheme(snap.Settings.ThemeMode, snap.Settings.AccentColor)
	t := wb.Tokens

	// Global Ctrl+K / Cmd+K shortcut for Command Palette
	if ui.Shortcut(ui.Primary, "k") {
		if wb.CommandOpen {
			wb.CommandOpen = false
		} else {
			wb.OpenCommandPalette()
		}
	}

	ui.Column().Fill().Background(t.BgCanvas).Children(func() {
		// 1. Custom Frameless 38px Draggable Titlebar (zero native OS titlebar)
		wb.renderCustomTitlebar(snap, t)
		vcomp.HairlineH(t)

		// 2. Main 2-Pane Split (Height(0).Grow(1) constrains flex viewport cleanly)
		ui.Row().FillWidth().Height(0).Grow(1).Children(func() {
			wb.renderSidebar(snap, t)
			vcomp.HairlineV(t)

			// Right Column: Persistent 54px Top Action Bar + Scrollable Page Body
			ui.Column().Grow(1).FillHeight().Background(t.BgCanvas).Children(func() {
				wb.renderTopActionBar(snap, t)
				vcomp.HairlineH(t)

				ui.Scroll().Grow(1).FillWidth().Children(func() {
					ui.Column().FillWidth().PadY(20).PadX(24).Gap(16).Children(func() {
						wb.renderPageHeader(snap, t)
						wb.renderActivePage(snap, t)
					})
				})
			})
		})
	})

	// 3. Chinese Command Palette Modal (Ctrl+K / Cmd+K)
	cmdOpen := wb.CommandOpen
	ui.Modal(
		&cmdOpen,
		"快捷指令面板",
		ui.ModalSpec{
			Description: "快速跳转页面、切换代理节点、开关系统代理或更换主题强调色",
			Width:       540,
		},
		func() {
			command.View("快捷指令面板", &wb.CommandState).FillWidth().Height(320)
		},
		func() {
			if ui.Button("关闭").Ghost().Clicked() {
				cmdOpen = false
			}
		},
	)
	wb.CommandOpen = cmdOpen

	// 4. Toast Notifications
	ui.Toasts(&wb.Toaster)
}

func (wb *Workbench) renderCustomTitlebar(snap store.Snapshot, t theme.Tokens) {
	leading, trailing := ui.TitlebarInsets()
	st := snap.Status

	ui.Row().FillWidth().Height(38).Shrink(0).Background(t.BgTitlebar).
		Items(ui.Center).Justify(ui.Between).MovesWindow().Children(func() {
		// Left: macOS traffic light inset + compact Veyra brand badge
		ui.Row().Items(ui.Center).Gap(8).PadSides(0, 0, 0, leading+12).Children(func() {
			ui.Row().Size(20, 20).Radius(6).Center().Background(t.Accent).Children(func() {
				ui.Icon(theme.IconLogo).Size(12, 12).Color(t.TextOnAccent)
			})
			ui.Text("Veyra").FontSize(12).Weight(gfx.WeightBold).Color(t.TextPrimary)

		})

		// Center: Live mini status pill
		ui.Row().Items(ui.Center).Gap(8).Children(func() {
			if st.Running {
				vcomp.StatusPill("运行中 · "+st.ActiveName, t.Success, t.SuccessSoft, true)
			} else {
				vcomp.StatusPill("sing-box 核心待机", t.TextSecondary, t.BgSubtle, true)
			}
		})

		// Right: Quick theme mode toggle + reserved inset for Windows/Linux min/max/close buttons
		ui.Row().Items(ui.Center).Gap(6).PadSides(0, trailing+10, 0, 0).Children(func() {
			themeIcon := theme.IconSun
			themeLabel := "切换浅色模式"
			if !t.IsDark {
				themeIcon = theme.IconMoon
				themeLabel = "切换深色模式"
			}
			vcomp.IconButton(themeLabel, themeIcon, false, t, wb.toggleThemeQuick)
		})
	})
}

func (wb *Workbench) renderSidebar(snap store.Snapshot, t theme.Tokens) {
	width := float32(174)
	if wb.SidebarCollapsed {
		width = 66
	}
	st := snap.Status

	ui.Column().Width(width).FillHeight().Shrink(0).PadY(14).PadX(10).Justify(ui.Between).
		Background(t.BgSidebar).Children(func() {
		// Top: Brand Header + 7 Prototype Nav Sections
		ui.Column().FillWidth().Gap(4).Children(func() {
			if !wb.SidebarCollapsed {
				ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).PadY(6).PadX(10).Children(func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Text("工作台").FontSize(10).Weight(gfx.WeightSemibold).Color(t.TextMuted)
					})
					ui.Text("v1.0.0").FontSize(10).Mono().Color(t.TextMuted)
				})
			}

			vcomp.NavButton("节点列表", theme.IconProfiles, wb.ActivePage == PageProfiles, wb.SidebarCollapsed, len(snap.Profiles), t, func() {
				wb.ActivePage = PageProfiles
			})
			vcomp.NavButton("代理组 / 覆写", theme.IconRouting, wb.ActivePage == PagePolicies, wb.SidebarCollapsed, len(snap.Policy.Groups), t, func() {
				wb.ActivePage = PagePolicies
			})
			vcomp.NavButton("订阅管理", theme.IconSubscriptions, wb.ActivePage == PageSubscriptions, wb.SidebarCollapsed, len(snap.Groups), t, func() {
				wb.ActivePage = PageSubscriptions
			})
			vcomp.NavButton("路由规则", theme.IconRouting, wb.ActivePage == PageRouting, wb.SidebarCollapsed, len(snap.RoutingRules), t, func() {
				wb.ActivePage = PageRouting
			})
			vcomp.NavButton("连接监控", theme.IconConnections, wb.ActivePage == PageConnections, wb.SidebarCollapsed, int(st.ActiveConns), t, func() {
				wb.ActivePage = PageConnections
				wb.refreshConnections()
			})
			vcomp.NavButton("运行日志", theme.IconLogs, wb.ActivePage == PageLogs, wb.SidebarCollapsed, 0, t, func() {
				wb.ActivePage = PageLogs
			})
			vcomp.NavButton("实用工具", theme.IconTools, wb.ActivePage == PageTools, wb.SidebarCollapsed, 0, t, func() {
				wb.ActivePage = PageTools
			})
			vcomp.NavButton("系统设置", theme.IconSettings, wb.ActivePage == PageSettings, wb.SidebarCollapsed, 0, t, func() {
				wb.ActivePage = PageSettings
			})
		})

		// Bottom: Core Status Card + Collapse Toggle (always pinned in viewport)
		ui.Column().FillWidth().Gap(8).Children(func() {
			if !wb.SidebarCollapsed {
				dotColor := t.TextMuted
				coreLabel := "sing-box 核心 · 已待机"
				if st.Running {
					dotColor = t.Success
					coreLabel = "sing-box 核心 · 运行中"
				}
				ui.Column().FillWidth().Gap(6).PadY(10).PadX(11).Radius(10).
					Background(t.BgCard).Border(1, t.Border).Children(func() {
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						ui.Row().Size(7, 7).Radius(999).Background(dotColor).Shrink(0)
						ui.Text(coreLabel).FontSize(11).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
					})
					ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
						ui.Text("↓ " + theme.FormatRate(st.DownloadRateBps)).FontSize(10).Mono().Color(t.ChartDownload)
						ui.Text("↑ " + theme.FormatRate(st.UploadRateBps)).FontSize(10).Mono().Color(t.ChartUpload)
					})
					ui.Text(fmt.Sprintf("混合端口 :%d · 活跃 %d", st.MixedPort, st.ActiveConns)).FontSize(10).Mono().Color(t.TextMuted)
				})
			}

			collapseLabel := "收起侧栏"
			if wb.SidebarCollapsed {
				collapseLabel = "展开侧栏"
			}
			collapseBtn := ui.Row().FillWidth().Items(ui.Center).Gap(8).PadY(7).PadX(10).Radius(8)
			if wb.SidebarCollapsed {
				collapseBtn = collapseBtn.Justify(ui.Center)
			}
			vcomp.Interactive(collapseBtn, collapseLabel, t, func() {
				wb.SidebarCollapsed = !wb.SidebarCollapsed
			}).Children(func() {
				ui.Icon(theme.IconSidebar).Size(14, 14).Color(t.TextMuted).Shrink(0)
				if !wb.SidebarCollapsed {
					ui.Text(collapseLabel).FontSize(12).Color(t.TextSecondary)
				}
			})
		})
	})
}

func (wb *Workbench) renderTopActionBar(snap store.Snapshot, t theme.Tokens) {
	st := snap.Status
	primaryKey := "Ctrl"
	if runtime.GOOS == "darwin" {
		primaryKey = "Cmd"
	}

	ui.Row().FillWidth().Height(62).Shrink(0).PadX(16).Justify(ui.Between).Items(ui.Center).Gap(9).
		Background(t.BgTopBar).Children(func() {
		// Left: Search / Command Palette trigger
		cmdTrigger := ui.Row().Items(ui.Center).Gap(10).PadY(7).PadX(12).Radius(8).
			Background(t.BgInput).Border(1, t.Border)
		vcomp.Interactive(cmdTrigger, "打开快捷指令面板", t, wb.OpenCommandPalette).Children(func() {
			ui.Icon(theme.IconSearch).Size(14, 14).Color(t.TextMuted)
			ui.Text("搜索").FontSize(12).Color(t.TextSecondary)
			ui.Kbd(primaryKey, "K")
		})

		// Routing mode is global: render the actual stored presets on every page.
		ui.Row().Items(ui.Center).Gap(6).Children(func() {
			ui.Text("代理模式").FontSize(12).Weight(gfx.WeightSemibold).Color(t.TextSecondary)
			ui.Row().Gap(3).Pad(3).Radius(8).Background(t.BgSubtle).Children(func() {
				for _, preset := range snap.RoutingProfiles {
					rp := preset
					label := rp.Name
					switch rp.Name {
					case "绕过中国大陆":
						label = "规则"
					case "全局代理":
						label = "全局"
					case "直连模式":
						label = "直连"
					default:
						continue
					}
					active := snap.Settings.ActiveRoutingID == rp.ID
					bg, fg := t.BgSubtle, t.TextSecondary
					if active {
						bg, fg = t.Accent, t.TextOnAccent
					}
					b := ui.Row().Items(ui.Center).PadY(8).PadX(14).Radius(5).Background(bg)
					vcomp.Interactive(b, fmt.Sprintf("mode-%d", rp.ID), t, func() {
						if !active {
							wb.selectRouting(rp.ID)
						}
					}).Children(func() {
						ui.Text(label).FontSize(13).Weight(gfx.WeightSemibold).Color(fg)
					})
				}
			})
		})

		// Quick system controls. Routing mode stays prominent on the same bar.
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			vcomp.TopTogglePill("系统代理", st.SystemProxy, false, t, func() {
				wb.toggleSystemProxy(!st.SystemProxy)
			})
			vcomp.TopTogglePill("TUN 模式", st.TUNEnabled, false, t, func() {
				wb.toggleTUN(!st.TUNEnabled)
			})

			vcomp.TopTogglePill("断网保护", st.KillSwitch, true, t, func() {
				wb.toggleKillSwitch(!st.KillSwitch)
			})
			vcomp.TopTogglePill("局域网共享", st.AllowLAN, false, t, func() {
				wb.toggleAllowLAN(!st.AllowLAN)
			})

			preset := theme.FindAccent(snap.Settings.AccentColor)
			accentBtn := ui.Row().Items(ui.Center).Gap(6).PadY(6).PadX(9).Radius(8).
				Background(t.BgSubtle).Border(1, t.Border).Shrink(0)
			vcomp.Interactive(accentBtn, "切换主题色", t, wb.cycleAccentQuick).Children(func() {
				ui.Row().Size(10, 10).Radius(999).Background(preset.Color).Shrink(0)
				ui.Icon(theme.IconPalette).Size(13, 13).Color(t.TextSecondary).Shrink(0)
			})
		})
	})
}

func (wb *Workbench) renderPageHeader(snap store.Snapshot, t theme.Tokens) {
	title := "代理"
	switch wb.ActivePage {
	case PagePolicies:
		title = "代理组与覆写"
	case PageSubscriptions:
		title = "订阅"
	case PageRouting:
		title = "规则"
	case PageConnections:
		title = "连接"
	case PageLogs:
		title = "日志"
	case PageTools:
		title = "工具"
	case PageSettings:
		title = "设置"
	}
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
		ui.Text(title).FontSize(21).Weight(gfx.WeightBold).Color(t.TextPrimary)
		if wb.PolicyPending {
			vcomp.StatusPill("正在校验并应用覆写", t.AccentStrong, t.AccentSoft, true)
		} else if wb.ModePending {
			vcomp.StatusPill("正在切换模式", t.AccentStrong, t.AccentSoft, true)
		} else if snap.LastError != "" {
			vcomp.StatusPill("提示: "+snap.LastError, t.Danger, t.DangerSoft, true)
		}
	})
}

func (wb *Workbench) renderActivePage(snap store.Snapshot, t theme.Tokens) {
	switch wb.ActivePage {
	case PageProfiles:
		profiles.View(&wb.ProfilesState, snap, t, profiles.Actions{
			OnToggleConnect:   wb.toggleConnection,
			OnImport:          wb.importContent,
			OnImportClipboard: wb.importFromClipboard,
			OnConnect:         wb.connectProfile,
			OnDisconnect:      wb.disconnectCore,
			OnPingAll:         wb.pingProfiles,
			OnSave:            wb.saveProfile,
			OnDelete:          wb.deleteProfile,
			OnPreviewJSON:     wb.previewProfileJSON,
		})
	case PagePolicies:
		policies.View(&wb.PoliciesState, snap, t, policies.Actions{OnSave: wb.applyPolicy, Pending: wb.PolicyPending})
	case PageSubscriptions:
		subscriptions.View(&wb.SubscriptionsState, snap, t, subscriptions.Actions{
			OnSaveGroup:   wb.saveGroup,
			OnDeleteGroup: wb.deleteGroup,
			OnUpdateSub:   wb.updateSubscription,
			OnUpdateAll:   wb.updateAllSubscriptions,
		})
	case PageRouting:
		routing.View(&wb.RoutingState, snap, t, routing.Actions{
			OnSelectRouting: wb.selectRouting,
			OnToggleAdBlock: wb.toggleAdBlock,
			OnSaveRule:      wb.saveRoutingRule,
			OnDeleteRule:    wb.deleteRoutingRule,
			OnTestRule:      wb.testRule,
		})
	case PageConnections:
		connections.View(&wb.ConnectionsState, snap, t, connections.Actions{
			OnRefresh:      wb.refreshConnections,
			OnCloseConn:    wb.closeConnection,
			OnOpenLogsTab:  func() { wb.ActivePage = PageLogs },
			OnSavePolicy:   wb.applyPolicy,
			OnOpenPolicies: func() { wb.ActivePage = PagePolicies },
			PolicyPending:  wb.PolicyPending,
		})
	case PageLogs:
		logs.View(&wb.LogsState, snap, t, logs.Actions{
			OnClear: wb.Store.ClearLocalLogs,
		})
	case PageTools:
		tools.View(&wb.ToolsState, snap, t, tools.Actions{
			OnScanWARP:      wb.scanWARP,
			OnCheckServices: wb.checkServices,
			OnRunAllChecks:  wb.runAllToolsChecks,
			OnSaveSettings:  wb.saveSettings,
		})
	case PageSettings:
		settings.View(&wb.SettingsState, snap, t, settings.Actions{
			OnSaveSettings: wb.saveSettings,
			OnSetTheme:     wb.setThemeMode,
			OnSetAccent:    wb.setAccentColor,
		})
	}
}

// --- Store Action Handlers ---

func (wb *Workbench) toggleConnection() {
	if wb.PolicyPending || wb.ModePending {
		wb.Toaster.Show("正在应用配置", "请稍后再操作", ui.ToastInfo)
		return
	}
	ctx, cancel := wb.actionCtx()
	defer cancel()
	connected, name, err := wb.Store.ToggleConnection(ctx)
	if err != nil {
		wb.Toaster.Show("连接失败", err.Error(), ui.ToastError)
		return
	}
	if connected {
		wb.Toaster.Show("代理已连接", "当前活跃节点："+name, ui.ToastSuccess)
	} else {
		wb.Toaster.Show("已断开连接", "核心已停止并恢复系统代理", ui.ToastSuccess)
	}
}

func (wb *Workbench) connectProfile(id int64) {
	if wb.PolicyPending || wb.ModePending {
		wb.Toaster.Show("正在应用配置", "请稍后再操作", ui.ToastInfo)
		return
	}
	ctx, cancel := wb.actionCtx()
	defer cancel()
	st, err := wb.Store.StartProfile(ctx, id)
	if err != nil {
		wb.Toaster.Show("节点启动失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("已连接节点", fmt.Sprintf("%s (%s) · 本地端口 :%d", st.ActiveName, strings.ToUpper(st.ActiveProtocol), st.MixedPort), ui.ToastSuccess)
}

func (wb *Workbench) disconnectCore() {
	if wb.PolicyPending || wb.ModePending {
		wb.Toaster.Show("正在应用配置", "请稍后再操作", ui.ToastInfo)
		return
	}
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.StopCore(ctx); err != nil {
		wb.Toaster.Show("断开失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("已断开代理", "sing-box 核心已停止", ui.ToastSuccess)
}

func (wb *Workbench) toggleSystemProxy(on bool) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &on}); err != nil {
		wb.Toaster.Show("系统代理设置失败", err.Error(), ui.ToastError)
		return
	}
	if on {
		wb.Toaster.Show("系统代理已开启", "系统流量已指向本地混合代理端口", ui.ToastSuccess)
	} else {
		wb.Toaster.Show("系统代理已关闭", "已还原原始系统代理设置", ui.ToastSuccess)
	}
}

func (wb *Workbench) toggleTUN(on bool) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SetProxyMode(ctx, api.ProxyModeReq{TUNEnabled: &on}); err != nil {
		wb.Toaster.Show("TUN 模式切换失败", err.Error(), ui.ToastError)
		return
	}
	if on {
		wb.Toaster.Show("TUN 模式已开启", "虚拟网卡接管状态已激活", ui.ToastSuccess)
	} else {
		wb.Toaster.Show("TUN 模式已关闭", "已切换回标准系统代理模式", ui.ToastSuccess)
	}
}

func (wb *Workbench) toggleKillSwitch(on bool) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SetProxyMode(ctx, api.ProxyModeReq{KillSwitch: &on}); err != nil {
		wb.Toaster.Show("断网保护切换失败", err.Error(), ui.ToastError)
		return
	}
	if on {
		wb.Toaster.Show("断网保护已开启", "代理异常断开时将拦截非加密直连流量", ui.ToastSuccess)
	} else {
		wb.Toaster.Show("断网保护已关闭", "已恢复常规网络放行策略", ui.ToastSuccess)
	}
}

func (wb *Workbench) toggleAllowLAN(on bool) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.SetProxyMode(ctx, api.ProxyModeReq{AllowLAN: &on}); err != nil {
		wb.Toaster.Show("局域网共享切换失败", err.Error(), ui.ToastError)
		return
	}
	if on {
		wb.Toaster.Show("局域网共享已开启", "已允许局域网设备接入本地代理", ui.ToastSuccess)
	} else {
		wb.Toaster.Show("局域网共享已关闭", "仅允许本机 127.0.0.1 访问", ui.ToastSuccess)
	}
}

func (wb *Workbench) importContent(groupID int64, raw string) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	res, err := wb.Store.ImportContent(ctx, groupID, raw)
	if err != nil {
		wb.Toaster.Show("导入失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("导入完成", fmt.Sprintf("成功导入 %d 个节点（%d 条忽略）", len(res.Imported), len(res.Errors)), ui.ToastSuccess)
}

func (wb *Workbench) importFromClipboard(groupID int64) {
	if wb.ClipboardText == nil {
		wb.Toaster.Show("无法读取剪贴板", "请点击「导入节点」直接粘贴分享链接", ui.ToastError)
		return
	}
	raw, err := wb.ClipboardText()
	if err != nil || strings.TrimSpace(raw) == "" {
		wb.Toaster.Show("剪贴板为空", "请先复制 VLESS / VMess / Trojan / SS / HY2 分享链接", ui.ToastError)
		return
	}
	wb.importContent(groupID, raw)
}

func (wb *Workbench) pingProfiles(ids []int64) {
	wb.Toaster.Show("正在测速", "并发 TCP 握手测试已启动...", ui.ToastInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := wb.Store.PingProfiles(ctx, ids)
		if err != nil {
			wb.Toaster.Show("测速失败", err.Error(), ui.ToastError)
			return
		}
		okCount := 0
		for _, r := range res {
			if r.LatencyMs > 0 {
				okCount++
			}
		}
		wb.Toaster.Show("测速完成", fmt.Sprintf("%d / %d 个节点响应成功", okCount, len(res)), ui.ToastSuccess)
	}()
}

func (wb *Workbench) saveProfile(p storage.Profile) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if _, err := wb.Store.SaveProfile(ctx, p); err != nil {
		wb.Toaster.Show("保存节点失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("节点已保存", p.Name, ui.ToastSuccess)
}

func (wb *Workbench) deleteProfile(id int64) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.DeleteProfile(ctx, id); err != nil {
		wb.Toaster.Show("删除节点失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("已删除节点", fmt.Sprintf("节点 #%d 已移除", id), ui.ToastSuccess)
}

func (wb *Workbench) previewProfileJSON(id int64) (string, error) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	return wb.Store.PreviewRoutingJSON(ctx, id)
}

func (wb *Workbench) saveGroup(g storage.Group) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	saved, err := wb.Store.SaveGroup(ctx, g)
	if err != nil {
		wb.Toaster.Show("保存分组失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("分组已保存", saved.Name, ui.ToastSuccess)
	if saved.SubURL != "" {
		wb.updateSubscription(saved.ID)
	}
}

func (wb *Workbench) deleteGroup(id int64) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.DeleteGroup(ctx, id); err != nil {
		wb.Toaster.Show("删除分组失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("分组已删除", "该分组及下属节点已清理", ui.ToastSuccess)
}

func (wb *Workbench) updateSubscription(groupID int64) {
	wb.Toaster.Show("正在拉取订阅", "正在从远程服务器同步节点列表...", ui.ToastInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := wb.Store.UpdateSubscription(ctx, groupID)
		if err != nil {
			wb.Toaster.Show("订阅更新失败", err.Error(), ui.ToastError)
			return
		}
		wb.Toaster.Show("订阅已更新", fmt.Sprintf("「%s」共同步 %d 个节点", resp.Group.Name, resp.Imported), ui.ToastSuccess)
	}()
}

func (wb *Workbench) updateAllSubscriptions() {
	groups := wb.Store.Snapshot().Groups
	count := 0
	for _, g := range groups {
		if strings.TrimSpace(g.SubURL) != "" {
			wb.updateSubscription(g.ID)
			count++
		}
	}
	if count == 0 {
		wb.Toaster.Show("无远程订阅", "请先点击「添加订阅 / 分组」配置订阅 URL", ui.ToastInfo)
	}
}

func (wb *Workbench) selectRouting(id int64) {
	if wb.ModePending || wb.PolicyPending {
		return
	}
	wb.ModePending = true
	go func() {
		ctx, cancel := wb.actionCtx()
		defer cancel()
		err := wb.Store.SelectRouting(ctx, id)
		wb.modeResult <- err
		if wb.RequestRedraw != nil {
			wb.RequestRedraw()
		}
	}()
}

func (wb *Workbench) toggleAdBlock(on bool) {
	next := wb.Store.Snapshot().Settings
	next.AdBlockEnabled = on
	wb.saveSettings(next)
}

func (wb *Workbench) saveRoutingRule(rule storage.RoutingRule) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if _, err := wb.Store.SaveRoutingRule(ctx, rule); err != nil {
		wb.Toaster.Show("保存规则失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("规则已保存", rule.Name, ui.ToastSuccess)
}

func (wb *Workbench) deleteRoutingRule(id int64) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.DeleteRoutingRule(ctx, id); err != nil {
		wb.Toaster.Show("删除规则失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("规则已删除", fmt.Sprintf("规则 #%d 已移除", id), ui.ToastSuccess)
}

func (wb *Workbench) testRule(target string) (*api.TestRuleResp, error) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	return wb.Store.TestRule(ctx, target)
}

func (wb *Workbench) refreshConnections() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = wb.Store.RefreshConnections(ctx)
	}()
}

func (wb *Workbench) closeConnection(id string) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.CloseConnection(ctx, id); err != nil {
		wb.Toaster.Show("断开连接失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("连接已断开", "已强制关闭连接 "+id, ui.ToastSuccess)
}

func (wb *Workbench) scanWARP() {
	wb.Toaster.Show("正在优选 WARP 端点", "并发探测 Cloudflare 边缘节点延迟...", ui.ToastInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := wb.Store.ScanWARP(ctx)
		if err != nil {
			wb.Toaster.Show("WARP 优选失败", err.Error(), ui.ToastError)
			return
		}
		reachable := 0
		for _, r := range res {
			if r.Reachable {
				reachable++
			}
		}
		wb.Toaster.Show("WARP 优选完成", fmt.Sprintf("%d / %d 个端点可用", reachable, len(res)), ui.ToastSuccess)
	}()
}

func (wb *Workbench) checkServices() {
	wb.Toaster.Show("正在检测服务连通性", "并发探测 AI、流媒体与 DNS 节点...", ui.ToastInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := wb.Store.CheckServices(ctx)
		if err != nil {
			wb.Toaster.Show("连通性检测失败", err.Error(), ui.ToastError)
			return
		}
		okCount := 0
		for _, r := range res {
			if r.Status == "ok" {
				okCount++
			}
		}
		wb.Toaster.Show("连通性检测完成", fmt.Sprintf("%d / %d 项服务响应正常", okCount, len(res)), ui.ToastSuccess)
	}()
}

func (wb *Workbench) runAllToolsChecks() {
	wb.scanWARP()
	wb.checkServices()
}

func (wb *Workbench) saveSettings(next storage.GlobalSettings) {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.UpdateSettings(ctx, next); err != nil {
		wb.Toaster.Show("保存设置失败", err.Error(), ui.ToastError)
		return
	}
	wb.syncTheme(next.ThemeMode, next.AccentColor)
	wb.Toaster.Show("设置已保存", "配置已同步至核心守护进程", ui.ToastSuccess)
}

func (wb *Workbench) setThemeMode(mode string) {
	next := wb.Store.Snapshot().Settings
	next.ThemeMode = mode
	wb.saveSettings(next)
}

func (wb *Workbench) setAccentColor(accentID string) {
	next := wb.Store.Snapshot().Settings
	next.AccentColor = accentID
	wb.saveSettings(next)
}

func (wb *Workbench) toggleThemeQuick() {
	if wb.Tokens.IsDark {
		wb.setThemeMode("light")
	} else {
		wb.setThemeMode("dark")
	}
}

func (wb *Workbench) cycleAccentQuick() {
	cur := wb.Store.Snapshot().Settings.AccentColor
	wb.setAccentColor(theme.NextAccentID(cur))
}

// Apply policy off the render thread. Completion is handled on the UI frame,
// rather than mutating the toaster from a worker goroutine.
func (wb *Workbench) applyPolicy(next storage.PolicyDocument) bool {
	if wb.PolicyPending || wb.ModePending {
		return false
	}
	wb.PolicyPending = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		err := wb.Store.SavePolicy(ctx, next)
		wb.policyResult <- err
		if wb.RequestRedraw != nil {
			wb.RequestRedraw()
		}
	}()
	return true
}
