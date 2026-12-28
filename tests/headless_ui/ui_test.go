package headless_ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"veyra/internal/api"
	"veyra/internal/daemon"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/store"
	"veyra/internal/ui/layout"
	"veyra/internal/ui/theme"
)

type testHarness struct {
	daemon *daemon.Daemon
	client *api.Client
	store  *store.Store
	wb     *layout.Workbench
	driver *vivaapp.Driver
	cancel context.CancelFunc
	clip   string
}

func newHarness(t *testing.T) *testHarness {
	t.Helper()

	tmpDir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(tmpDir, 0700); err != nil {
		t.Fatal(err)
	}
	ep := api.Endpoint{
		Address:   filepath.Join(tmpDir, "veyra-ui.sock"),
		TokenPath: filepath.Join(tmpDir, "ipc.token"),
		DataDir:   tmpDir,
	}

	if runtime.GOOS == "windows" {
		ep.Address = fmt.Sprintf(`\\.\pipe\veyra-ui-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	} else if runtime.GOOS == "darwin" {
		// Keep the Unix socket within Darwin's address limit even when
		// the runner's per-test temporary directory has a long path.
		socketDir, err := os.MkdirTemp("/tmp", "veyra-ui-")
		if err != nil {
			t.Fatalf("create short IPC directory: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
		ep.Address = filepath.Join(socketDir, "veyra-ui.sock")
	}
	ctx, cancel := context.WithCancel(context.Background())
	d, err := daemon.New(ctx, daemon.Options{
		Endpoint:  ep,
		DBPath:    filepath.Join(tmpDir, "veyra.db"),
		SysProxy:  sysproxy.NewMemoryManager(),
		StatsTick: 120 * time.Millisecond,
	})
	if err != nil {
		cancel()
		t.Fatalf("daemon.New: %v", err)
	}
	if err := d.Start(ctx); err != nil {
		cancel()
		t.Fatalf("daemon.Start: %v", err)
	}

	client := api.NewClient(d.Address(), d.Token())
	st := store.New(client, nil)
	if err := st.RefreshAll(ctx); err != nil {
		cancel()
		t.Fatalf("store.RefreshAll: %v", err)
	}
	st.StartStream(ctx)

	h := &testHarness{
		daemon: d,
		client: client,
		store:  st,
		cancel: cancel,
	}
	wb := layout.NewWorkbench(
		st,
		func() (string, error) { return h.clip, nil },
		func() bool { return true },
	)
	h.wb = wb

	page := ui.NewPage(ui.PageConfig{
		View:  wb.View,
		Theme: &wb.Theme,
	})
	cfg := desktop.Configure(page, vivaapp.Config{
		Title:      "Velora Headless Test",
		Width:      1220,
		Height:     780,
		WindowMode: vivaapp.WindowTitled,
		OnMinimize: func(minimized bool) {
			st.SetVisible(!minimized)
		},
		OnShow: func() {
			st.SetVisible(true)
		},
	})
	driver, err := vivaapp.NewDriver(cfg, nil)
	if err != nil {
		cancel()
		t.Fatalf("app.NewDriver: %v", err)
	}
	if err := driver.Paint(); err != nil {
		driver.Close()
		cancel()
		t.Fatalf("initial Paint: %v", err)
	}
	h.driver = driver

	t.Cleanup(func() {
		driver.Close()
		st.Close()
		client.Close()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = d.Shutdown(shutCtx)
		cancel()
	})
	return h
}

func (h *testHarness) findHit(t *testing.T, label string) (gfx.Hit, bool) {
	t.Helper()
	snap := h.driver.Snapshot()
	for _, hit := range snap.Hits {
		if hit.Label == label {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func (h *testHarness) clickLabel(t *testing.T, label string) {
	t.Helper()
	hit, ok := h.findHit(t, label)
	if !ok {
		snap := h.driver.Snapshot()
		var available []string
		for _, item := range snap.Hits {
			if item.Label != "" {
				available = append(available, item.Label)
			}
		}
		t.Fatalf("hit label %q not found; available hits: %v", label, available)
	}
	cx := hit.Bounds.X + hit.Bounds.Width/2
	cy := hit.Bounds.Y + hit.Bounds.Height/2
	if cy < 0 || cy > 780 {
		t.Fatalf("hit label %q rendered off-screen at y=%.1f (window height 780)", label, cy)
	}
	if err := h.driver.Click(cx, cy); err != nil {
		t.Fatalf("click %q at (%.1f, %.1f): %v", label, cx, cy, err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatalf("paint after clicking %q: %v", label, err)
	}
}

func (h *testHarness) hasText(substr string) bool {
	snap := h.driver.Snapshot()
	for _, lbl := range snap.Labels {
		if strings.Contains(lbl.Value, substr) {
			return true
		}
	}
	return false
}

func TestNativeStartupThemeAndAccentSwitch(t *testing.T) {
	h := newHarness(t)

	if !h.hasText("Velora") || !h.hasText("节点列表") {
		t.Fatalf("expected Velora Chinese header and 节点列表 page")
	}
	if h.wb.Tokens.IsDark || h.wb.Tokens.AccentID != "violet" || h.store.Snapshot().Settings.VisualStyle != "aurora" {
		t.Fatalf("expected default light theme with violet accent, got dark=%v accent=%q", h.wb.Tokens.IsDark, h.wb.Tokens.AccentID)
	}

	// Cycle accent via top bar palette button (violet -> amber)
	h.clickLabel(t, "切换主题色")
	if got := h.store.Snapshot().Settings.AccentColor; got != "amber" {
		t.Fatalf("expected persisted AccentColor=amber, got %q", got)
	}

	// Switch Light -> Dark via top action bar theme button
	h.clickLabel(t, "切换深色模式")
	if !h.wb.Tokens.IsDark {
		t.Fatalf("expected theme tokens to switch to dark")
	}
	if got := h.store.Snapshot().Settings.ThemeMode; got != "dark" {
		t.Fatalf("expected persisted ThemeMode=dark, got %q", got)
	}
}

func TestViewStyleAndReduceMotionPersistence(t *testing.T) {
	h := newHarness(t)
	h.clickLabel(t, "系统设置")
	for _, choice := range []struct{ label, id string }{{"经典清晰", "classic"}, {"柔和现代", "modern"}, {"通透玻璃", "glass"}} {
		h.clickLabel(t, choice.label)
		if h.store.Snapshot().Settings.VisualStyle != choice.id || h.wb.Tokens.Style != theme.Style(choice.id) || h.wb.Tokens.AccentID != "violet" {
			t.Fatalf("visual style did not persist independently of accent: %s", choice.id)
		}
		if h.wb.Tokens.MaterialActive {
			t.Fatal("headless client must never claim native material")
		}
	}
	h.clickLabel(t, "减少动效")
	if !h.store.Snapshot().Settings.ReduceMotion || !h.wb.Tokens.ReduceMotion {
		t.Fatal("reduce motion did not persist")
	}
	if err := h.store.RefreshAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.store.Snapshot().Settings.VisualStyle != "glass" || !h.store.Snapshot().Settings.ReduceMotion {
		t.Fatal("theme preferences lost after reload")
	}
}

func TestImportShareLinksAndInspectorDrawer(t *testing.T) {
	h := newHarness(t)

	// Simulate multi-protocol clipboard payload (VLESS + Shadowsocks + Trojan)
	h.clip = strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@hk.example.com:443?security=tls&sni=hk.example.com#HK-VLESS-01",
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@jp.example.com:8388#JP-SS-02",
		"trojan://mypassword@sg.example.com:443?sni=sg.example.com#SG-Trojan-03",
	}, "\n")

	h.clickLabel(t, "剪贴板导入")

	if got := len(h.store.Snapshot().Profiles); got != 3 {
		t.Fatalf("expected 3 imported profiles, got %d", got)
	}
	if !h.hasText("HK-VLESS-01") || !h.hasText("JP-SS-02") || !h.hasText("SG-Trojan-03") {
		t.Fatalf("expected all 3 imported profiles to render in table view")
	}

	// Switch to Card Grid view
	h.clickLabel(t, "卡片视图")
	if !h.wb.ProfilesState.CardView {
		t.Fatalf("expected CardView=true after clicking 卡片视图")
	}

	// Switch back to Table view and open Inspector Drawer
	h.clickLabel(t, "列表视图")
	h.clickLabel(t, "详情")
	if !h.wb.ProfilesState.InspectorOpen {
		t.Fatalf("expected Inspector drawer to open")
	}
	h.clickLabel(t, "sing-box JSON")
	if !strings.Contains(h.wb.ProfilesState.PreviewJSON, `"outbounds"`) {
		t.Fatalf("expected compiled sing-box JSON preview to contain outbounds, got %q", h.wb.ProfilesState.PreviewJSON)
	}
}

func TestHY2ImportFailureShowsPersistentReasonAndLog(t *testing.T) {
	h := newHarness(t)
	h.clip = "hy2://secret-not-for-logs@fixture.invalid:443?insecure=1#Rejected"
	h.clickLabel(t, "剪贴板导入")
	snap := h.store.Snapshot()
	if len(snap.Profiles) != 0 || !strings.Contains(snap.LastError, "TLS 证书验证") || strings.Contains(snap.LastError, "secret-not-for-logs") {
		t.Fatalf("HY2 rejected link must surface a safe failure, got profiles=%d error=%q", len(snap.Profiles), snap.LastError)
	}
	if !h.hasText("TLS 证书验证") {
		t.Fatal("actual UI did not render durable import error")
	}
	h.clickLabel(t, "查看日志")
	if h.wb.ActivePage != layout.PageLogs {
		t.Fatal("cannot navigate from error to logs")
	}
	found := false
	for _, entry := range h.store.Snapshot().Logs {
		if strings.Contains(entry.Message, "secret-not-for-logs") {
			t.Fatal("credential leaked into log")
		}
		if entry.Level == "error" && entry.Source == "import" && strings.Contains(entry.Message, "TLS 证书验证") {
			found = true
		}
	}
	if !found {
		t.Fatal("import failure absent from daemon log history")
	}
	h.clickLabel(t, "关闭提示")
	h.clickLabel(t, "节点列表")
	h.clip = "hy2://fixture@fixture.invalid:443,5000-5001?sni=fixture.invalid#HY2-range"
	h.clickLabel(t, "剪贴板导入")
	if len(h.store.Snapshot().Profiles) != 1 || !h.hasText("HY2-range") {
		t.Fatal("valid HY2 link was not imported and rendered")
	}
}
func TestTUNPreselectWithoutStartingCore(t *testing.T) {
	h := newHarness(t)
	waitChoice := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if err := h.driver.Paint(); err != nil {
				t.Fatal(err)
			}
			hit, ok := h.findHit(t, "预选 TUN")
			if ok && !h.wb.TUNPending && hit.Checked == want {
				st, err := h.client.GetStatus(t.Context())
				if err != nil || st.TUNOnConnect != want || st.TUNEnabled || st.Running || st.SystemProxy {
					t.Fatalf("unexpected preselection: %+v, %v", st, err)
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("TUN selection did not become %v", want)
	}
	h.clickLabel(t, "预选 TUN")
	h.clickLabel(t, "确认预选")
	waitChoice(true)
	h.clickLabel(t, "预选 TUN")
	waitChoice(false)
}

func TestNavigationAndTopBar(t *testing.T) {
	h := newHarness(t)

	pages := []struct {
		nav      string
		expected layout.PageID
		marker   string
	}{
		{"代理组 / 覆写", layout.PagePolicies, "自定义覆写"},
		{"订阅管理", layout.PageSubscriptions, "订阅与节点分组"},
		{"路由规则", layout.PageRouting, "实时规则测试器"},
		{"连接监控", layout.PageConnections, "活跃连接"},
		{"运行日志", layout.PageLogs, "核心与守护进程实时日志"},
		{"实用工具", layout.PageTools, "WARP 端点优选"},
		{"系统设置", layout.PageSettings, "外观与主题强调色"},
		{"节点列表", layout.PageProfiles, "全部节点"},
	}

	for _, tc := range pages {
		h.clickLabel(t, tc.nav)
		if h.wb.ActivePage != tc.expected {
			t.Fatalf("after clicking %q: expected ActivePage=%s, got %s", tc.nav, tc.expected, h.wb.ActivePage)
		}
		if h.hasText("实时吞吐") || h.hasText("B/s") || h.hasText("实时下载速率") || h.hasText("实时上传速率") {
			t.Fatalf("unexpected transfer speed on %s", tc.nav)
		}
		if !h.hasText(tc.marker) {
			t.Fatalf("after clicking %q: expected page marker %q", tc.nav, tc.marker)
		}
	}

	// Verify pinned sidebar bottom collapse toggle is inside viewport
	h.clickLabel(t, "收起侧栏")
	if !h.wb.SidebarCollapsed {
		t.Fatalf("expected SidebarCollapsed=true")
	}
	h.clickLabel(t, "展开侧栏")
	if h.wb.SidebarCollapsed {
		t.Fatalf("expected SidebarCollapsed=false")
	}

	// Unsupported controls are not actionable and there is no global search.
	for _, label := range []string{"TUN 模式", "断网保护", "打开快捷指令面板"} {
		if _, ok := h.findHit(t, label); ok {
			t.Fatalf("unexpected top action %q", label)
		}
	}
	// Both a custom navigation row and a regular native button expose a hand.
	for _, label := range []string{"节点列表", "全局"} {
		hit, ok := h.findHit(t, label)
		if !ok || hit.Cursor != gfx.PointerCursorHand {
			t.Fatalf("missing hand cursor on %q: %+v", label, hit)
		}
		if err := h.driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if h.driver.Snapshot().Cursor != vivaapp.CursorHand {
			t.Fatalf("pointer did not change over %q", label)
		}
	}
	for _, label := range []string{"规则", "全局", "直连"} {
		hit, ok := h.findHit(t, label)
		if !ok || hit.Role != gfx.RoleRadio || hit.Checked != (label == "规则") {
			t.Fatalf("incorrect initial routing mode semantics for %q: %+v", label, hit)
		}
	}
	h.clickLabel(t, "全局")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if h.store.Snapshot().Status.RoutingName == "全局代理" && !h.wb.ModePending {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := h.store.Snapshot().Status.RoutingName; got != "全局代理" {
		t.Fatalf("mode not applied: %q", got)
	}
	for _, label := range []string{"规则", "全局", "直连"} {
		hit, ok := h.findHit(t, label)
		if !ok || hit.Checked != (label == "全局") {
			t.Fatalf("incorrect confirmed routing mode for %q: %+v", label, hit)
		}
	}
}

func TestTextScalePersistsAndChangesNativeLabels(t *testing.T) {
	h := newHarness(t)
	h.clickLabel(t, "系统设置")
	labelSize := func() float32 {
		for _, label := range h.driver.Snapshot().Labels {
			if label.Value == "界面字号" {
				return label.FontSize
			}
		}
		t.Fatal("font setting label not rendered")
		return 0
	}
	before := labelSize()
	if before < 13 {
		t.Fatalf("default font too small: %v", before)
	}
	h.clickLabel(t, "放大字号")
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := labelSize(); got <= before {
		t.Fatalf("rendered font did not grow: before=%v after=%v", before, got)
	}
	saved, err := h.client.GetSettings(context.Background())
	if err != nil || saved.TextScalePercent != 110 {
		t.Fatalf("font setting not persisted: %+v %v", saved, err)
	}
	h.clickLabel(t, "恢复默认")
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	saved, err = h.client.GetSettings(context.Background())
	if err != nil || saved.TextScalePercent != 100 {
		t.Fatalf("default scale not restored: %+v %v", saved, err)
	}
}

func TestColorfulLogoSwitchPersists(t *testing.T) {
	h := newHarness(t)
	h.clickLabel(t, "系统设置")
	if !h.store.Snapshot().Settings.ColorfulLogo {
		t.Fatal("default colorful logo not enabled")
	}
	h.clickLabel(t, "炫彩 Logo")
	saved, err := h.client.GetSettings(context.Background())
	if err != nil || saved.ColorfulLogo {
		t.Fatalf("logo toggle not persisted: %+v %v", saved, err)
	}
	h.clickLabel(t, "炫彩 Logo")
	saved, err = h.client.GetSettings(context.Background())
	if err != nil || !saved.ColorfulLogo {
		t.Fatalf("logo toggle restore failed: %+v %v", saved, err)
	}
}

func TestLargeTextTopControlsFitMinimumWindow(t *testing.T) {
	h := newHarness(t)
	// Minimum supported content window, at maximum user-adjustable text size.
	next := h.store.Snapshot().Settings
	next.TextScalePercent = 150
	if err := h.store.UpdateSettings(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Resize(960, 640); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}

	for _, label := range []string{"规则", "全局", "直连", "系统代理", "切换深色模式", "切换主题色", "节点列表", "代理组 / 覆写", "连接监控", "系统设置", "收起侧栏", "导入节点", "剪贴板导入"} {
		hit, ok := h.findHit(t, label)
		if !ok {
			t.Fatalf("control %q not rendered at maximum UI text scale", label)
		}
		r := hit.Bounds
		if r.Width <= 0 || r.Height <= 0 || r.X < -1 || r.Y < -1 || r.X+r.Width > 961 || r.Y+r.Height > 641 {
			t.Fatalf("control %q outside the 960x640 viewport: %+v", label, r)
		}
	}
	// A clean startup is not a fake usable connection. Hide duplicate
	// actions and the unneeded filter/view controls until nodes are imported.
	for _, label := range []string{"一键连接", "手动粘贴链接", "从剪贴板导入", "全部测速", "卡片视图", "筛选节点"} {
		if _, ok := h.findHit(t, label); ok {
			t.Fatalf("unexpected empty-list action %q", label)
		}
	}
	if hit, ok := h.findHit(t, "连接"); !ok || !hit.Disabled {
		t.Fatalf("connect must be disabled when no nodes exist: %+v", hit)
	}
	for _, wanted := range []string{"暂无代理节点", "导入节点或添加订阅"} {
		found := false
		for _, label := range h.driver.Snapshot().Labels {
			if label.Value != wanted {
				continue
			}
			found = true
			if label.Bounds.X < 260 || label.Bounds.X+label.Bounds.Width > 960 ||
				label.Bounds.Y < 0 || label.Bounds.Y+label.Bounds.Height > 640 {
				t.Fatalf("empty-state text clipped at maximum scale: %q %+v", wanted, label.Bounds)
			}
		}
		if !found {
			t.Fatalf("empty-state label not rendered: %q", wanted)
		}
	}
}

func TestManagedCorePageDoesNotFakeInstalledCore(t *testing.T) {
	h := newHarness(t)
	if err := h.driver.Resize(960, 640); err != nil {
		t.Fatal(err)
	}
	h.clickLabel(t, "内核管理")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if h.hasText("尚无独立安装版本") && h.wb.CoresState.Pending == "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !h.hasText("尚无独立安装版本") {
		t.Fatal("missing verified empty catalog")
	}
	for _, name := range []string{"mihomo", "sing-box", "xray", "检查官方版本", "可视化代理组", "校验并保存", "启动 / 切换版本"} {
		hit, ok := h.findHit(t, name)
		if !ok {
			t.Fatalf("missing actual core control %s", name)
		}
		r := hit.Bounds
		if r.Width <= 0 || r.Height <= 0 || r.X < -1 || r.Y < -1 || r.X+r.Width > 961 || r.Y+r.Height > 641 {
			t.Fatalf("core control %q outside 960x640 viewport: %+v", name, r)
		}
	}
	if hit, ok := h.findHit(t, "启动 / 切换版本"); !ok || !hit.Disabled {
		t.Fatalf("uninstalled core must expose a disabled start action: found=%v disabled=%v bounds=%+v", ok, hit.Disabled, hit.Bounds)
	}
	if h.store.Snapshot().Status.CoreVersion == "" {
		t.Fatal("embedded version metadata missing")
	}
	h.clickLabel(t, "表单编辑")
	if _, ok := h.findHit(t, "写回配置草稿"); !ok {
		t.Fatal("native visual form is not accessible")
	}
	h.clickLabel(t, "取消")
	h.clickLabel(t, "可视化代理组")
	for _, name := range []string{"新建代理组", "导入 JSON", "导出 JSON", "写回原生配置草稿"} {
		hit, ok := h.findHit(t, name)
		r := hit.Bounds
		if !ok || r.Width <= 0 || r.Height <= 0 || r.X < -1 || r.Y < -1 || r.X+r.Width > 961 || r.Y+r.Height > 641 {
			t.Fatalf("group control %q missing or clipped: %+v", name, r)
		}
	}
	h.clickLabel(t, "新建代理组")
	for _, name := range []string{"select", "新增参数", "确认代理组"} {
		hit, ok := h.findHit(t, name)
		r := hit.Bounds
		if !ok || r.Width <= 0 || r.Height <= 0 || r.X < -1 || r.Y < -1 || r.X+r.Width > 961 || r.Y+r.Height > 641 {
			t.Fatalf("group editor control %q missing or clipped: %+v", name, r)
		}
	}
	h.clickLabel(t, "取消编辑")
	h.clickLabel(t, "取消")
	h.clickLabel(t, "xray")
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if h.wb.CoresState.Pending == "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !h.hasText("无 Clash 策略组") {
		t.Fatal("Xray must expose its actual capability difference")
	}
}

func TestVisibilityAwareIdleSubscription(t *testing.T) {
	h := newHarness(t)

	snap := h.store.Snapshot()
	if !snap.Visible || !snap.LastSubReq.IncludeTrafficStats || !snap.LastSubReq.IncludeLogs {
		t.Fatalf("expected foreground stream to include traffic & logs, got %+v", snap.LastSubReq)
	}

	if err := h.driver.SetMinimized(true); err != nil {
		t.Fatalf("SetMinimized(true): %v", err)
	}
	snapHidden := h.store.Snapshot()
	if snapHidden.Visible {
		t.Fatalf("expected store Visible=false when minimized")
	}
	if snapHidden.LastSubReq.IncludeTrafficStats || snapHidden.LastSubReq.IncludeLogs {
		t.Fatalf("expected high-frequency traffic & log subscriptions to be disabled when minimized, got %+v", snapHidden.LastSubReq)
	}

	if err := h.driver.SetMinimized(false); err != nil {
		t.Fatalf("SetMinimized(false): %v", err)
	}
	snapRestored := h.store.Snapshot()
	if !snapRestored.Visible || !snapRestored.LastSubReq.IncludeTrafficStats || !snapRestored.LastSubReq.IncludeLogs {
		t.Fatalf("expected foreground telemetry stream to resume on restore, got %+v", snapRestored.LastSubReq)
	}
}

func TestBackupEntryRequiresExplicitPassphrase(t *testing.T) {
	h := newHarness(t)
	h.clickLabel(t, "系统设置")
	h.clickLabel(t, "备份")
	h.clickLabel(t, "备份与恢复")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if hit, ok := h.findHit(t, "新建加密备份"); ok && !hit.Disabled {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.clickLabel(t, "新建加密备份")
	if hit, ok := h.findHit(t, "创建备份"); !ok || !hit.Disabled {
		t.Fatal("backup must require explicit matching passphrase")
	}
	h.clickLabel(t, "返回")
	h.clickLabel(t, "关闭")
}
