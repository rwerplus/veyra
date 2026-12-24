package storage

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenWALAndForeignKeys(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "veyra.db")

	repo, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer repo.Close()

	mode, err := repo.JournalMode(ctx)
	if err != nil {
		t.Fatalf("JournalMode failed: %v", err)
	}
	if strings.ToLower(mode) != "wal" {
		t.Fatalf("expected WAL journal mode, got %q", mode)
	}

	fk, err := repo.ForeignKeysEnabled(ctx)
	if err != nil || !fk {
		t.Fatalf("expected foreign_keys enabled, got %v (err=%v)", fk, err)
	}
}

func TestGroupsProfilesCascadeAndCRUD(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer repo.Close()

	groups, err := repo.ListGroups(ctx)
	if err != nil || len(groups) != 1 {
		t.Fatalf("expected 1 default group, got %d (err=%v)", len(groups), err)
	}

	subGroup, err := repo.CreateGroup(ctx, &Group{
		Name:   "HK Airport",
		Type:   "subscription",
		SubURL: "https://example.com/sub",
	})
	if err != nil {
		t.Fatalf("CreateGroup failed: %v", err)
	}

	prof, err := repo.CreateProfile(ctx, &Profile{
		GroupID:     subGroup.ID,
		Name:        "HK-IEPL-01",
		Protocol:    "vless",
		Address:     "hk.example.com",
		Port:        443,
		ConfigJSON:  `{"uuid":"11111111-1111-1111-1111-111111111111"}`,
		CountryCode: "HK",
	})
	if err != nil {
		t.Fatalf("CreateProfile failed: %v", err)
	}

	got, err := repo.GetProfile(ctx, prof.ID)
	if err != nil || got.Name != "HK-IEPL-01" || got.LatencyMs != -1 {
		t.Fatalf("GetProfile mismatch: %+v, err=%v", got, err)
	}

	got.LatencyMs = 42
	got.Name = "HK-IEPL-01-Updated"
	if err := repo.UpdateProfile(ctx, got); err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}

	list, err := repo.ListProfiles(ctx, subGroup.ID)
	if err != nil || len(list) != 1 || list[0].LatencyMs != 42 {
		t.Fatalf("ListProfiles mismatch: %+v, err=%v", list, err)
	}

	// Deleting the group must cascade delete its profiles via foreign key constraint.
	if err := repo.DeleteGroup(ctx, subGroup.ID); err != nil {
		t.Fatalf("DeleteGroup failed: %v", err)
	}
	if _, err := repo.GetProfile(ctx, prof.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after cascade delete, got %v", err)
	}
}

func TestRoutingSettingsAndIPLists(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer repo.Close()

	rps, err := repo.ListRoutingProfiles(ctx)
	if err != nil || len(rps) < 3 {
		t.Fatalf("expected seeded routing profiles, got %d (err=%v)", len(rps), err)
	}
	rules, err := repo.ListRoutingRules(ctx, rps[0].ID)
	if err != nil || len(rules) == 0 {
		t.Fatalf("expected seeded rules on default routing profile, got %d (err=%v)", len(rules), err)
	}

	s, err := repo.LoadSettings(ctx)
	if err != nil || s.MixedPort != 2080 {
		t.Fatalf("LoadSettings mismatch: %+v, err=%v", s, err)
	}
	s.MixedPort = 7890
	s.TextScalePercent = 140
	s.ThemeMode = "light"
	s.ExpertMode = true
	if err := repo.SaveSettings(ctx, s); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	reloaded, err := repo.LoadSettings(ctx)
	if err != nil || reloaded.TextScalePercent != 140 || reloaded.MixedPort != 7890 || reloaded.ThemeMode != "light" || !reloaded.ExpertMode {
		t.Fatalf("reloaded settings mismatch: %+v, err=%v", reloaded, err)
	}

	lists, err := repo.ListIPLists(ctx)
	if err != nil || len(lists) == 0 {
		t.Fatalf("expected seeded IP lists, got %d (err=%v)", len(lists), err)
	}
}

func TestLegacyUnsafeSettingsMigration(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.SetSettingRaw(ctx, globalSettingsKey, `{"allow_lan":true,"mixed_listen_addr":"0.0.0.0","dns_leak_protect":true,"strict_route":true,"tls_fragment_enabled":true}`); err != nil {
		t.Fatal(err)
	}
	s, err := r.LoadSettings(ctx)
	if err != nil || s.AllowLAN || s.MixedListenAddr != "127.0.0.1" || s.DNSLeakProtect || s.StrictRoute || s.TLSFragmentEnabled || s.TextScalePercent != 100 {
		t.Fatalf("legacy settings not safely normalized: %+v %v", s, err)
	}
}

func TestTUNNameLegacyAndBackup(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, filepath.Join(t.TempDir(), "veyra.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if err = repo.SetSettingRaw(ctx, globalSettingsKey, `{"mixed_port":3333,"tun_stack":"system"}`); err != nil {
		t.Fatal(err)
	}
	s, err := repo.LoadSettings(ctx)
	if err != nil || s.TUNInterfaceName != "velora-tun" || s.TUNStack != "system" || s.MixedPort != 3333 {
		t.Fatal("legacy preferences not preserved")
	}
	s.TUNInterfaceName = "Office_2-VPN"
	if err = repo.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	b, err := repo.SnapshotBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := b.Settings()
	if err != nil || restored.TUNInterfaceName != s.TUNInterfaceName {
		t.Fatal("backup lost adapter name")
	}
	if err = ValidateBackup(b); err != nil {
		t.Fatal(err)
	}
	b.SettingsJSON = strings.Replace(b.SettingsJSON, s.TUNInterfaceName, "bad/name", 1)
	if ValidateBackup(b) == nil {
		t.Fatal("accepted invalid adapter from backup")
	}
}

func TestPhysicalAdapterIsDeviceLocal(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, filepath.Join(t.TempDir(), "veyra.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	s := DefaultSettings()
	s.XrayInterface = "Ethernet"
	if err = repo.SaveSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.LoadSettings(ctx)
	if err != nil || loaded.XrayInterface != s.XrayInterface {
		t.Fatal("lost explicit adapter")
	}
	b, err := repo.SnapshotBackup(ctx)
	if err != nil || strings.Contains(b.SettingsJSON, "xray_interface") || ValidateBackup(b) != nil {
		t.Fatal("exported local adapter selection")
	}
	b.SettingsJSON = strings.Replace(b.SettingsJSON, "{", `{"xray_interface":"Ethernet",`, 1)
	if ValidateBackup(b) == nil {
		t.Fatal("imported local adapter selection")
	}
}
