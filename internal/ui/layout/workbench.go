package layout

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/api"
	"veyra/internal/brand"
	"veyra/internal/storage"
	"veyra/internal/store"
	vcomp "veyra/internal/ui/components"
	backuppage "veyra/internal/ui/pages/backup"
	"veyra/internal/ui/pages/connections"
	"veyra/internal/ui/pages/cores"
	"veyra/internal/ui/pages/logs"
	"veyra/internal/ui/pages/policies"
	"veyra/internal/ui/pages/profiles"
	"veyra/internal/ui/pages/routing"
	"veyra/internal/ui/pages/settings"
	"veyra/internal/ui/pages/subscriptions"
	"veyra/internal/ui/pages/tools"
	"veyra/internal/ui/pages/update"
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
	PageCores         PageID = "cores"
)

// Workbench is the root Veyra desktop UI controller and renderer.
type Workbench struct {
	Store          *store.Store
	ClipboardText  func() (string, error)
	SystemDark     func() bool
	MaterialActive func() bool

	ActivePage       PageID
	SidebarCollapsed bool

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
	CoresState         cores.State
	AppUpdateState     update.State
	BackupState        backuppage.State
	AppUpdateBackend   update.Backend
	PoliciesState      policies.State
	PolicyPending      bool
	policyResult       chan error
	ModePending        bool
	modeResult         chan error
	NativeRulePending  bool
	nativeRuleResult   chan error
	RequestRedraw      func()
	ApplyInterfaceFont func(mode string)
	fontModeApplied    string
	TUNConfirmOpen     bool
	tunPreselect       bool
	TUNPending         bool
	tunResult          chan error
	DeleteNodeConfirm  int64
}

// NewWorkbench initializes the Chinese Veyra workbench bound to the Store.
func NewWorkbench(st *store.Store, clipboardFn func() (string, error), systemDarkFn func() bool) *Workbench {
	if systemDarkFn == nil {
		systemDarkFn = func() bool { return true }
	}
	wb := &Workbench{
		Store:            st,
		ClipboardText:    clipboardFn,
		SystemDark:       systemDarkFn,
		ActivePage:       PageProfiles,
		policyResult:     make(chan error, 1),
		modeResult:       make(chan error, 1),
		nativeRuleResult: make(chan error, 1),
	}
	wb.BackupState.OnRestored = wb.resetConfigurationForms
	initSettings := st.Snapshot().Settings
	wb.syncTheme(initSettings)

	return wb
}

// A restore replaces persisted configuration. Old unsaved form state
// cannot be allowed to overwrite restored entries or native core drafts.
func (wb *Workbench) resetConfigurationForms() {
	wb.ProfilesState = profiles.State{}
	wb.SubscriptionsState = subscriptions.State{}
	wb.RoutingState = routing.State{}
	wb.ConnectionsState = connections.State{}
	wb.PoliciesState = policies.State{}
	wb.CoresState = cores.State{}
	wb.SettingsState = settings.State{Tab: "backup"}
}
func (wb *Workbench) syncTheme(settings storage.GlobalSettings) {
	sysDark := true
	if wb.SystemDark != nil {
		sysDark = wb.SystemDark()
	}
	active := wb.MaterialActive != nil && wb.MaterialActive()
	wb.Theme, wb.Tokens = theme.ResolveStyled(settings.ThemeMode, settings.AccentColor, settings.VisualStyle, sysDark, active, settings.ReduceMotion)
	percent := storage.NormalizeTextScale(settings.TextScalePercent)
	wb.Theme = wb.Theme.WithTextScale(float32(percent) / 100)
	wb.Theme.Metrics.ControlHeight = wb.Theme.Metrics.ScaledText(32)
	family := ""
	if settings.UIFontMode == "custom" {
		family = settings.UIFontFamily
	}
	if wb.ApplyInterfaceFont != nil && wb.fontModeApplied != family {
		wb.ApplyInterfaceFont(family)
		wb.fontModeApplied = family
	}
}

func (wb *Workbench) actionCtx() (context.Context, context.CancelFunc) {
	if wb.Store.Snapshot().Status.TUNEnabled {
		return context.WithTimeout(context.Background(), 45*time.Second)
	}
	return context.WithTimeout(context.Background(), 15*time.Second)
}

func (wb *Workbench) connectionCtx() (context.Context, context.CancelFunc) {
	if wb.Store.Snapshot().Status.TUNEnabled {
		return context.WithTimeout(context.Background(), 45*time.Second)
	}
	return context.WithTimeout(context.Background(), wb.Store.ConnectionTimeout(15*time.Second))
}

// View renders the Veyra desktop window on every Viva frame.
func (wb *Workbench) View() {
	select {
	case err := <-wb.tunResult:
		wb.TUNPending = false
		if err != nil {
			wb.Toaster.Show("TUN 切换失败", err.Error(), ui.ToastError)
		} else if wb.tunPreselect {
			wb.Toaster.Show("已保存 TUN 选择", "下次连接节点时生效", ui.ToastSuccess)
		} else {
			wb.Toaster.Show("TUN 状态已核实", "网卡地址与探测路由读回通过", ui.ToastSuccess)
		}
	default:
	}

	select {
	case err := <-wb.nativeRuleResult:
		wb.NativeRulePending = false
		wb.ConnectionsState.FinishNativeAssignment(err)
		if wb.CoresState.Draft == wb.CoresState.Saved && wb.CoresState.Pending == "" {
			wb.CoresState.Loaded = false
		}
		if err != nil {
			wb.Toaster.Show("原生分流结果", err.Error(), ui.ToastError)
		} else {
			wb.Toaster.Show("Mihomo 原生分流已应用", "", ui.ToastSuccess)
			wb.refreshConnections()
		}
	default:
	}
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
	wb.syncTheme(snap.Settings)
	t := wb.Tokens

	ui.Column().Fill().Background(t.BgRoot).Children(func() {
		// 2. Main 2-Pane Split (Height(0).Grow(1) constrains flex viewport cleanly)
		ui.Row().FillWidth().Height(0).Grow(1).Pad(t.SidebarInset).Gap(t.SidebarGap).Children(func() {
			wb.renderSidebar(snap, t)
			if t.Style == theme.StyleClassic {
				vcomp.HairlineV(t)
			}

			// Right Column: Persistent 54px Top Action Bar + Scrollable Page Body
			ui.Column().Grow(1).FillHeight().Background(t.BgCanvas).Radius(t.SidebarRadius).Children(func() {
				wb.renderTopActionBar(snap, t)
				vcomp.HairlineH(t)

				ui.Scroll().Grow(1).FillWidth().Children(func() {
					ui.Column().FillWidth().PadY(14).PadX(24).Gap(12).Children(func() {
						wb.renderPageHeader(snap, t)
						wb.renderActivePage(snap, t)
					})
				})
			})
		})
	})

	if wb.TUNConfirmOpen {
		open := true
		title, confirm := "启用 TUN 网络接管", "确认启用 TUN"
		if wb.tunPreselect {
			title, confirm = "预选 TUN 模式", "确认预选"
		}
		ui.Modal(&open, title, ui.ModalSpec{Width: 480}, func() {
			if wb.tunPreselect {
				ui.Wrap("现在只保存选择，连接节点时才会启用 TUN。").FillWidth().Color(t.TextPrimary)
			}
			ui.Wrap("以后连接节点时也会启用 TUN，关闭开关即可取消。").FillWidth().Color(t.TextPrimary)
			ui.Wrap("实验性 TUN 会修改本机路由及 DNS，需已有系统权限。仅支持内嵌核心，尚不提供系统断网保护。请勿在生产网络使用未经实体端验收的测试构建。").FillWidth().Color(t.TextPrimary)
		}, func() {
			if vcomp.Button("取消").Secondary().Clicked() {
				open = false
			}
			if vcomp.Button(confirm).Clicked() {
				open = false
				wb.toggleTUN(true)
			}
		})
		wb.TUNConfirmOpen = open
	}
	if wb.DeleteNodeConfirm > 0 {
		open := true
		ui.Modal(&open, "确认删除节点", ui.ModalSpec{Width: 410, Description: "运行中或被代理组引用的节点不会被强制删除。"}, func() {}, func() {
			if vcomp.Button("取消").Secondary().Clicked() {
				open = false
			}
			if vcomp.Button("确认删除").Danger().Clicked() {
				wb.deleteProfile(wb.DeleteNodeConfirm)
				open = false
			}
		})
		if !open {
			wb.DeleteNodeConfirm = 0
		}
	}
	// 4. Toast Notifications
	ui.Toasts(&wb.Toaster)
}

func (wb *Workbench) renderSidebar(snap store.Snapshot, t theme.Tokens) {
	// Preserve every navigable control at the minimum window size while
	// keeping the user-selected text size. Compact only vertical whitespace.
	compact := storage.NormalizeTextScale(snap.Settings.TextScalePercent) >= 140
	if compact {
		t.NavPaddingY = min(t.NavPaddingY, 6)
	}
	width := max(float32(190), ui.PageTheme().Metrics.ScaledText(174))
	if wb.SidebarCollapsed {
		width = 66
	}
	st := snap.Status

	vcomp.SidebarSurface(ui.Column().Width(width).FillHeight().Shrink(0).PadY(10).PadX(10).Justify(ui.Between), t).Children(func() {
		// Top: Brand Header + 7 Prototype Nav Sections
		ui.Column().FillWidth().Gap(4).Children(func() {
			brandRow := ui.Row().FillWidth().Items(ui.Center).Gap(9).PadY(4).PadX(6)
			if wb.SidebarCollapsed {
				brandRow = brandRow.Justify(ui.Center)
			}
			brandRow.Children(func() {
				ui.Image(brand.SidebarFor(brand.FromConnection(st.Running, st.ActiveLatencyMs), snap.Settings.ColorfulLogo)).Size(32, 32).Shrink(0)
				if !wb.SidebarCollapsed {
					ui.Text("Velora").FontSize(ui.PageTheme().Metrics.ScaledText(15)).Weight(gfx.WeightBold).Color(t.TextPrimary)
				}
			})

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
				wb.openLogs()
			})
			vcomp.NavButton("实用工具", theme.IconTools, wb.ActivePage == PageTools, wb.SidebarCollapsed, 0, t, func() {
				wb.ActivePage = PageTools
			})
			vcomp.NavButton("系统设置", theme.IconSettings, wb.ActivePage == PageSettings, wb.SidebarCollapsed, 0, t, func() {
				wb.ActivePage = PageSettings
			})
			vcomp.NavButton("内核管理", theme.IconTools, wb.ActivePage == PageCores, wb.SidebarCollapsed, 0, t, func() { wb.ActivePage = PageCores })
		})

		// Bottom: Core Status Card + Collapse Toggle (always pinned in viewport)
		ui.Column().FillWidth().Gap(8).Children(func() {
			if !wb.SidebarCollapsed {
				dotColor := t.TextMuted
				coreName := st.CoreType
				if coreName == "" {
					coreName = "sing-box"
				}
				coreLabel := coreName + " 核心 · 已待机"
				if st.Running {
					dotColor = t.Success
					coreLabel = coreName + " 核心 · 运行中"
				}
				ui.Column().FillWidth().Gap(6).PadY(10).PadX(11).Radius(10).
					Background(t.BgCard).Border(1, t.Border).Children(func() {
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						ui.Row().Size(7, 7).Radius(999).Background(dotColor).Shrink(0)
						ui.Text(coreLabel).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
					})
					if st.CoreExternal && !st.CoreStatsAvailable {
						ui.Text("统计：此内核未提供").Color(t.TextMuted)
					} else {
						ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
							vcomp.AnimatedMetric("sidebar-download", st.DownloadRateBps, t, func(v int64) string { return "↓ " + theme.FormatRate(v) }).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Mono().Color(t.ChartDownload)
							vcomp.AnimatedMetric("sidebar-upload", st.UploadRateBps, t, func(v int64) string { return "↑ " + theme.FormatRate(v) }).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Mono().Color(t.ChartUpload)
						})
					}
					portLabel := fmt.Sprintf("混合端口 :%d", st.MixedPort)
					if !st.CoreExternal || st.CoreStatsAvailable {
						portLabel += fmt.Sprintf(" · 活跃 %d", st.ActiveConns)
					}
					ui.Text(portLabel).FontSize(ui.PageTheme().Metrics.ScaledText(10)).Mono().Color(t.TextMuted)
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
					ui.Text(collapseLabel).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
				}
			})
		})
	})
}

func (wb *Workbench) renderTopActionBar(snap store.Snapshot, t theme.Tokens) {
	st := snap.Status
	busy := wb.ModePending || wb.PolicyPending || wb.CoresState.Pending != "" || wb.NativeRulePending || wb.TUNPending
	ui.Row().FillWidth().Shrink(0).PadY(10).PadX(14).Justify(ui.Between).Items(ui.Center).Gap(8).
		Background(t.BgTopBar).Children(func() {
		ui.Row().Items(ui.Center).Gap(5).Children(func() {
			if st.CoreExternal {
				if st.CoreModesAvailable && st.Running {
					for _, m := range []struct{ id, label string }{{"rule", "规则"}, {"global", "全局"}, {"direct", "直连"}} {
						mode := m
						vcomp.ModeChoice(mode.label, st.CoreMode == mode.id, busy, t, func() {
							if mode.id != st.CoreMode {
								wb.selectNativeMode(mode.id)
							}
						})
					}
				} else {
					ui.Text(st.CoreType + " · 原生规则").Color(t.TextSecondary)
				}
			} else {
				for _, name := range []string{"绕过中国大陆", "全局代理", "直连模式"} {
					for _, rp := range snap.RoutingProfiles {
						if rp.Name != name {
							continue
						}
						label := map[string]string{"绕过中国大陆": "规则", "全局代理": "全局", "直连模式": "直连"}[name]
						active := snap.Settings.ActiveRoutingID == rp.ID
						vcomp.ModeChoice(label, active, busy, t, func() {
							if !active {
								wb.selectRouting(rp.ID)
							}
						})
						break
					}
				}
			}
			if busy {
				ui.Text("应用中").Color(t.TextMuted)
			}
		})
		ui.Row().Gap(6).Items(ui.Center).Children(func() {
			if st.Running {
				vcomp.StatusPill("核心运行", t.Success, t.SuccessSoft, true)
			} else {
				vcomp.StatusPill("未连接", t.TextSecondary, t.BgSubtle, true)
			}
			vcomp.TogglePill("系统代理", st.SystemProxy, false, !busy && (st.Running || st.SystemProxy), t, func() {
				if !busy {
					wb.toggleSystemProxy(!st.SystemProxy)
				}
			})
			label := "连接"
			if st.Running || st.CoreExternal {
				label = "断开"
			}
			b := vcomp.Button(label).Small().Disabled(busy || (!st.Running && !st.CoreExternal && len(snap.Profiles) == 0))
			if st.Running || st.CoreExternal {
				b = b.Danger()
			}
			if b.Clicked() {
				if st.CoreExternal {
					wb.disconnectCore()
				} else {
					wb.toggleConnection()
				}
			}
			themeIcon, themeLabel := theme.IconSun, "切换浅色模式"
			if !t.IsDark {
				themeIcon, themeLabel = theme.IconMoon, "切换深色模式"
			}
			vcomp.IconButton(themeLabel, themeIcon, false, t, wb.toggleThemeQuick)
			vcomp.IconButton("切换主题色", theme.IconPalette, false, t, wb.cycleAccentQuick)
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
	case PageCores:
		title = "内核管理"
	}
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
		ui.Text(title).FontSize(ui.PageTheme().Metrics.ScaledText(21)).Weight(gfx.WeightBold).Color(t.TextPrimary)
		if wb.PolicyPending {
			vcomp.StatusPill("正在校验并应用覆写", t.AccentStrong, t.AccentSoft, true)
		} else if wb.ModePending {
			vcomp.StatusPill("正在切换模式", t.AccentStrong, t.AccentSoft, true)
		}
	})
	if snap.LastError != "" {
		ui.Row().FillWidth().Background(t.DangerSoft).Border(1, t.Danger).Radius(8).PadX(10).PadY(8).Gap(8).Items(ui.Center).Children(func() {
			ui.Wrap(snap.LastError).Grow(1).Color(t.TextPrimary)
			if vcomp.Button("查看日志").Small().Secondary().Clicked() {
				wb.openLogs()
			}
			if vcomp.Button("关闭提示").Small().Ghost().Clicked() {
				wb.Store.DismissError()
			}
		})
	}
}

func (wb *Workbench) renderActivePage(snap store.Snapshot, t theme.Tokens) {
	if snap.Status.CoreExternal && (wb.ActivePage == PageProfiles || wb.ActivePage == PagePolicies || wb.ActivePage == PageRouting || wb.ActivePage == PageSubscriptions) {
		vcomp.SectionCard(snap.Status.CoreType+" 独立内核", "内嵌 sing-box 的节点、代理组和规则不会作用于独立内核。请使用对应的原生配置。", t, nil, func() {
			if vcomp.Button("打开内核管理").Clicked() {
				wb.ActivePage = PageCores
			}
		})
		return
	}
	switch wb.ActivePage {
	case PageCores:
		cores.View(&wb.CoresState, wb.Store, snap, t, wb.RequestRedraw)
	case PageProfiles:
		profiles.View(&wb.ProfilesState, snap, t, profiles.Actions{
			OnImport:          wb.importContent,
			OnImportClipboard: wb.importFromClipboard,
			OnConnect:         wb.connectProfile,
			OnDisconnect:      wb.disconnectCore,
			OnToggleTUN:       wb.requestTUN,
			TUNPending:        wb.TUNPending,
			OnPingAll:         wb.pingProfiles,
			OnSave:            wb.saveProfile,
			OnDelete:          wb.requestDeleteProfile,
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
			OnRefresh:       wb.refreshConnections,
			OnCloseConn:     wb.closeConnection,
			OnOpenLogsTab:   wb.openLogs,
			OnSavePolicy:    wb.applyPolicy,
			OnOpenPolicies:  func() { wb.ActivePage = PagePolicies },
			PolicyPending:   wb.PolicyPending,
			OnNativeTargets: wb.nativeTargets, OnNativeAssign: wb.assignNativeRule, NativePending: wb.NativeRulePending,
		})
	case PageLogs:
		logs.View(&wb.LogsState, snap, t, logs.Actions{
			OnClear:   wb.Store.ClearLocalLogs,
			OnRefresh: wb.refreshLogs,
		})
	case PageTools:
		tools.View(&wb.ToolsState, snap, t, tools.Actions{
			OnScanWARP:      wb.scanWARP,
			OnCheckServices: wb.checkServices,
			OnRunAllChecks:  wb.runAllToolsChecks,
		})
	case PageSettings:
		settings.View(&wb.SettingsState, snap, t, settings.Actions{
			OnSaveSettings: wb.saveSettings,
			OnSetTheme:     wb.setThemeMode,
			OnSetAccent:    wb.setAccentColor,
			OnUpdatePage:   func() { update.View(&wb.AppUpdateState, wb.AppUpdateBackend, t, wb.RequestRedraw) },
			OnBackupPage:   func() { backuppage.View(&wb.BackupState, wb.Store, snap, t, wb.RequestRedraw) },
			OnToggleTUN:    wb.requestTUN,
			TUNPending:     wb.TUNPending,
		})
	}
}

// --- Store Action Handlers ---

func (wb *Workbench) toggleConnection() {
	if wb.PolicyPending || wb.ModePending || wb.TUNPending {
		wb.Toaster.Show("正在应用配置", "请稍后再操作", ui.ToastInfo)
		return
	}
	ctx, cancel := wb.connectionCtx()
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
	if wb.PolicyPending || wb.ModePending || wb.TUNPending {
		wb.Toaster.Show("正在应用配置", "请稍后再操作", ui.ToastInfo)
		return
	}
	ctx, cancel := wb.connectionCtx()
	defer cancel()
	st, err := wb.Store.StartProfile(ctx, id)
	if err != nil {
		wb.Toaster.Show("节点启动失败", err.Error(), ui.ToastError)
		return
	}
	wb.Toaster.Show("本地代理已启动", fmt.Sprintf("%s (%s) · 端口 :%d，远端需实际验证", st.ActiveName, strings.ToUpper(st.ActiveProtocol), st.MixedPort), ui.ToastInfo)
}

func (wb *Workbench) disconnectCore() {
	if wb.PolicyPending || wb.ModePending || wb.TUNPending {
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

func (wb *Workbench) requestTUN(on bool) {
	if wb.TUNPending {
		return
	}
	_, wb.tunPreselect = wb.Store.Snapshot().Status.TUNSelection()
	if on {
		wb.TUNConfirmOpen = true
		return
	}
	wb.toggleTUN(false)
}
func (wb *Workbench) toggleTUN(on bool) {
	if wb.TUNPending {
		return
	}
	if wb.tunResult == nil {
		wb.tunResult = make(chan error, 1)
	}
	wb.TUNPending = true
	req := api.ProxyModeReq{TUNEnabled: &on}
	if wb.tunPreselect {
		req = api.ProxyModeReq{TUNOnConnect: &on}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		e := wb.Store.SetProxyMode(ctx, req)
		wb.tunResult <- e
		if wb.RequestRedraw != nil {
			wb.RequestRedraw()
		}
	}()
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

func (wb *Workbench) importContent(groupID int64, raw string) bool {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	res, err := wb.Store.ImportContent(ctx, groupID, raw)
	if err != nil {
		wb.Toaster.Show("导入失败", err.Error(), ui.ToastError)
		return false
	}
	if len(res.Errors) > 0 {
		wb.Toaster.Show("部分节点导入失败", fmt.Sprintf("已导入 %d 个，%d 条失败；查看运行日志", len(res.Imported), len(res.Errors)), ui.ToastError)
	} else {
		wb.Toaster.Show("导入完成", fmt.Sprintf("成功导入 %d 个节点", len(res.Imported)), ui.ToastSuccess)
	}
	return true
}
func (wb *Workbench) openLogs() {
	wb.ActivePage = PageLogs
	wb.LogsState.Paused = false
	wb.LogsState.LevelFilter = "all"
	wb.LogsState.SearchQuery = ""
	wb.refreshLogs()
}
func (wb *Workbench) refreshLogs() {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if err := wb.Store.RefreshRecentLogs(ctx); err != nil {
		wb.Toaster.Show("日志读取失败", "请检查守护进程是否运行", ui.ToastError)
	}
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
	mode := wb.Store.Snapshot().Settings.TestMode
	label := "实际代理 URL 测试"
	if mode == "tcp" {
		label = "TCP 端口握手（不代表协议可用）"
	}
	wb.Toaster.Show("正在测速", label, ui.ToastInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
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
		if okCount != len(res) {
			wb.Toaster.Show("部分或全部节点测速失败", fmt.Sprintf("%d/%d 个节点响应；查看运行日志", okCount, len(res)), ui.ToastError)
		} else {
			wb.Toaster.Show("测速完成", fmt.Sprintf("%d/%d 个节点响应", okCount, len(res)), ui.ToastSuccess)
		}
	}()
}

func (wb *Workbench) saveProfile(p storage.Profile) bool {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	if _, err := wb.Store.SaveProfile(ctx, p); err != nil {
		wb.Toaster.Show("保存节点失败", err.Error(), ui.ToastError)
		return false
	}
	wb.Toaster.Show("节点已保存", p.Name, ui.ToastSuccess)
	return true
}

func (wb *Workbench) requestDeleteProfile(id int64) {
	if wb.Store.Snapshot().Settings.SkipDeleteConfirm {
		wb.deleteProfile(id)
		return
	}
	wb.DeleteNodeConfirm = id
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

func (wb *Workbench) saveGroup(g storage.Group) bool {
	ctx, cancel := wb.actionCtx()
	defer cancel()
	saved, err := wb.Store.SaveGroup(ctx, g)
	if err != nil {
		wb.Toaster.Show("保存分组失败", err.Error(), ui.ToastError)
		return false
	}
	wb.Toaster.Show("分组已保存", saved.Name, ui.ToastSuccess)
	if saved.SubURL != "" && g.ID == 0 {
		wb.updateSubscription(saved.ID)
	}
	return true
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
		ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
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

func (wb *Workbench) selectNativeMode(mode string) {
	if wb.ModePending || wb.PolicyPending || wb.CoresState.Pending != "" {
		return
	}
	wb.ModePending = true
	go func() {
		ctx, cancel := wb.actionCtx()
		defer cancel()
		wb.modeResult <- wb.Store.SetNativeCoreMode(ctx, mode)
		if wb.RequestRedraw != nil {
			wb.RequestRedraw()
		}
	}()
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
	wb.syncTheme(next)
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
	if wb.PolicyPending || wb.ModePending || wb.TUNPending {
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

func (wb *Workbench) nativeTargets() (api.NativeRuleTargets, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return wb.Store.NativeRuleTargets(ctx)
}
func (wb *Workbench) assignNativeRule(req api.NativeRuleRequest) bool {
	if wb.NativeRulePending || wb.PolicyPending || wb.ModePending || wb.CoresState.Pending != "" {
		return false
	}
	wb.NativeRulePending = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		wb.nativeRuleResult <- wb.Store.AssignNativeRule(ctx, req)
		if wb.RequestRedraw != nil {
			wb.RequestRedraw()
		}
	}()
	return true
}
