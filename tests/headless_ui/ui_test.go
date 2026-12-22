package headless_ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"vthrone/internal/api"
	"vthrone/internal/daemon"
	"vthrone/internal/platform/sysproxy"
	"vthrone/internal/store"
	"vthrone/internal/ui/layout"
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

	tmpDir := t.TempDir()
	ep := api.Endpoint{
		Address:   filepath.Join(tmpDir, "vthrone-ui.sock"),
		TokenPath: filepath.Join(tmpDir, "ipc.token"),
		DataDir:   tmpDir,
	}

	ctx, cancel := context.WithCancel(context.Background())
	d, err := daemon.New(ctx, daemon.Options{
		Endpoint:  ep,
		DBPath:    filepath.Join(tmpDir, "vthrone.db"),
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
		Title:  "VThrone Headless Test",
		Width:  1180,
		Height: 760,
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
	if cy < 0 || cy > 760 {
		t.Fatalf("hit label %q rendered off-screen at y=%.1f (window height 760)", label, cy)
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

func TestDashboardStartupAndThemeSwitch(t *testing.T) {
	h := newHarness(t)

	if !h.hasText("VThrone") {
		t.Fatalf("expected VThrone brand header on dashboard")
	}
	if !h.hasText("Live Throughput") {
		t.Fatalf("expected Live Throughput chart section on dashboard")
	}
	if !h.wb.Tokens.IsDark {
		t.Fatalf("expected default theme to be dark")
	}

	// Click top-bar quick theme toggle to switch Dark -> Light
	h.clickLabel(t, "Switch to Light Theme")

	if h.wb.Tokens.IsDark {
		t.Fatalf("expected theme tokens to switch to light")
	}
	if got := h.store.Snapshot().Settings.ThemeMode; got != "light" {
		t.Fatalf("expected persisted ThemeMode=light, got %q", got)
	}
}

func TestImportShareLinksAndProfilesUI(t *testing.T) {
	h := newHarness(t)

	// Navigate to Profiles via Sidebar
	h.clickLabel(t, "Profiles")
	if h.wb.ActivePage != layout.PageProfiles {
		t.Fatalf("expected ActivePage=profiles, got %s", h.wb.ActivePage)
	}

	// Simulate multi-protocol clipboard payload (VLESS + Shadowsocks + Trojan)
	h.clip = strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@hk.example.com:443?security=tls&sni=hk.example.com#HK-VLESS-01",
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@jp.example.com:8388#JP-SS-02",
		"trojan://mypassword@sg.example.com:443?sni=sg.example.com#SG-Trojan-03",
	}, "\n")

	h.clickLabel(t, "Paste Clipboard")

	if got := len(h.store.Snapshot().Profiles); got != 3 {
		t.Fatalf("expected 3 imported profiles, got %d", got)
	}
	if !h.hasText("HK-VLESS-01") || !h.hasText("JP-SS-02") || !h.hasText("SG-Trojan-03") {
		t.Fatalf("expected all 3 imported profiles to render in Card Grid view")
	}

	// Switch to dense Table view
	h.clickLabel(t, "Table")
	if !h.wb.ProfilesState.TableMode {
		t.Fatalf("expected TableMode=true after clicking Table")
	}
	if !h.hasText("ENDPOINT") {
		t.Fatalf("expected table header ENDPOINT to render in Table view")
	}

	// Open slide-out Inspector Drawer and preview compiled sing-box JSON
	h.clickLabel(t, "Inspect")
	if !h.wb.ProfilesState.DrawerOpen {
		t.Fatalf("expected Profile Inspector drawer to open")
	}
	h.clickLabel(t, "sing-box JSON")
	if !strings.Contains(h.wb.ProfilesState.PreviewJSON, `"outbounds"`) {
		t.Fatalf("expected compiled sing-box JSON preview to contain outbounds, got %q", h.wb.ProfilesState.PreviewJSON)
	}
}

func TestSimpleAdvancedModeAndCommandPalette(t *testing.T) {
	h := newHarness(t)

	// Simple mode by default: Routing & Live Logs must be hidden from sidebar
	if _, ok := h.findHit(t, "Routing & DNS"); ok {
		t.Fatalf("Routing & DNS should be hidden in Simple mode")
	}
	if _, ok := h.findHit(t, "Live Logs"); ok {
		t.Fatalf("Live Logs should be hidden in Simple mode")
	}

	// Click pinned sidebar bottom button (verifies viewport layout fix: button is inside 760px!)
	h.clickLabel(t, "Toggle Workspace Mode")

	if !h.store.Snapshot().Settings.ExpertMode {
		t.Fatalf("expected ExpertMode=true after toggling workspace mode")
	}
	if _, ok := h.findHit(t, "Routing & DNS"); !ok {
		t.Fatalf("expected Routing & DNS nav item in Advanced mode")
	}
	if _, ok := h.findHit(t, "Live Logs"); !ok {
		t.Fatalf("expected Live Logs nav item in Advanced mode")
	}

	// Navigate to Routing & DNS and Live Logs
	h.clickLabel(t, "Routing & DNS")
	if !h.hasText("Packet Routing Pipeline") {
		t.Fatalf("expected Routing page content to render")
	}
	h.clickLabel(t, "Live Logs")
	if !h.hasText("Core & Daemon Logs") {
		t.Fatalf("expected Logs page content to render")
	}

	// Trigger cross-platform Ctrl+K / Cmd+K Command Palette via ShortcutChord
	handled, err := h.driver.ShortcutChord(ui.Primary, 'k')
	if err != nil {
		t.Fatalf("ShortcutChord(Primary, 'k'): %v", err)
	}
	if !handled {
		t.Fatalf("expected Primary+K shortcut to be handled")
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatalf("paint after Primary+K: %v", err)
	}
	if !h.wb.CommandOpen {
		t.Fatalf("expected Command Palette modal to open on Primary+K")
	}
}

func TestVisibilityAwareIdleSubscription(t *testing.T) {
	h := newHarness(t)

	// Foreground initial state: high-frequency stats & logs enabled
	snap := h.store.Snapshot()
	if !snap.Visible || !snap.LastSubReq.IncludeTrafficStats || !snap.LastSubReq.IncludeLogs {
		t.Fatalf("expected foreground stream to include traffic & logs, got %+v", snap.LastSubReq)
	}

	// Minimize window -> triggers OnMinimize(true) -> unsubscribes high-frequency telemetry
	if err := h.driver.SetMinimized(true); err != nil {
		t.Fatalf("SetMinimized(true): %v", err)
	}
	snapHidden := h.store.Snapshot()
	if snapHidden.Visible {
		t.Fatalf("expected store Visible=false when minimized")
	}
	if snapHidden.LastSubReq.IncludeTrafficStats || snapHidden.LastSubReq.IncludeLogs {
		t.Fatalf("expected high-frequency traffic & log subscriptions to be disabled when minimized (0%% idle CPU invariant), got %+v", snapHidden.LastSubReq)
	}

	// Restore window -> resumes foreground telemetry streaming
	if err := h.driver.SetMinimized(false); err != nil {
		t.Fatalf("SetMinimized(false): %v", err)
	}
	snapRestored := h.store.Snapshot()
	if !snapRestored.Visible || !snapRestored.LastSubReq.IncludeTrafficStats || !snapRestored.LastSubReq.IncludeLogs {
		t.Fatalf("expected foreground telemetry stream to resume on restore, got %+v", snapRestored.LastSubReq)
	}
}
