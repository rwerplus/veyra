package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"veyra/internal/localdns"
	"veyra/internal/tunname"

	_ "modernc.org/sqlite"
)

const globalSettingsKey = "global_settings"

// ErrNotFound is returned when a requested entity does not exist.
var ErrNotFound = errors.New("storage: record not found")

// Repository provides pure-Go SQLite persistence with WAL mode and foreign keys.
type Repository struct {
	db *sql.DB
}

// Open initializes the SQLite database at path (or ":memory:" for tests),
// enables WAL mode and foreign keys, runs schema migrations, and seeds defaults.
func Open(ctx context.Context, path string) (*Repository, error) {
	if path != ":memory:" && path != "" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := path
	if path == "" {
		dsn = ":memory:"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite works best with a single writer connection in WAL mode to avoid SQLITE_BUSY under races.
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA secure_delete = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	if dsn != ":memory:" {
		pragmas = append([]string{"PRAGMA journal_mode = WAL;", "PRAGMA synchronous = NORMAL;"}, pragmas...)
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}

	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	if err := migrateSecrets(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("保护本地配置失败: %w", err)
	}
	repo := &Repository{db: db}
	if err := repo.seedDefaults(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("seed defaults: %w", err)
	}
	return repo, nil
}

// Close releases the underlying database handle.
func (r *Repository) Close() error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Close()
}

// JournalMode returns the active SQLite journal mode (useful for verification).
func (r *Repository) JournalMode(ctx context.Context) (string, error) {
	var mode string
	err := r.db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&mode)
	return mode, err
}

// ForeignKeysEnabled returns true if SQLite foreign_keys pragma is active.
func (r *Repository) ForeignKeysEnabled(ctx context.Context) (bool, error) {
	var v int
	err := r.db.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&v)
	return v == 1, err
}

// Older databases and offline, library-free backends retain their bootstrap
// rules. Never delete or rewrite an edited rule during a preset upgrade.
func legacyRoutingSeeds(rid int64) []*RoutingRule {
	return []*RoutingRule{
		{
			RoutingProfileID: rid,
			Name:             "局域网与私有地址直连",
			Enabled:          true,
			SortOrder:        0,
			ConditionsJSON:   `{"ip_cidrs":["127.0.0.0/8","10.0.0.0/8","172.16.0.0/12","192.168.0.0/16"]}`,
			Action:           "direct",
		},
		{
			RoutingProfileID: rid,
			Name:             "广告与追踪域名拦截",
			Enabled:          true,
			SortOrder:        1,
			ConditionsJSON:   `{"domain_suffixes":["doubleclick.net","googlesyndication.com","adservice.google.com"]}`,
			Action:           "block",
		},
		{
			RoutingProfileID: rid,
			Name:             "AI 与海外开发服务代理",
			Enabled:          true,
			SortOrder:        2,
			ConditionsJSON:   `{"domain_suffixes":["openai.com","chatgpt.com","claude.ai","google.com","github.com"]}`,
			Action:           "proxy",
		},
		{
			RoutingProfileID: rid,
			Name:             "国内常见服务直连",
			Enabled:          true,
			SortOrder:        3,
			ConditionsJSON:   `{"domain_suffixes":["cn","qq.com","baidu.com","bilibili.com","aliyun.com"]}`,
			Action:           "direct",
		},
	}

}

func UserRoutingRules(rules []RoutingRule) []RoutingRule {
	user, _ := SplitRoutingRules(rules)
	return user
}

// SplitRoutingRules separates unedited legacy presets so that built-in service
// rules can precede broad suffixes (such as .cn) even without a rule library.
func SplitRoutingRules(rules []RoutingRule) (user, legacy []RoutingRule) {
	user = make([]RoutingRule, 0, len(rules))
	seeds := legacyRoutingSeeds(0)
	for _, r := range rules {
		if r.ID >= 1 && r.ID <= int64(len(seeds)) && r.RoutingProfileID == 1 {
			seed := *seeds[r.ID-1]
			seed.ID = r.ID
			seed.RoutingProfileID = r.RoutingProfileID
			if r == seed {
				legacy = append(legacy, r)
				continue
			}
		}
		user = append(user, r)
	}
	return user, legacy
}

func (r *Repository) seedDefaults(ctx context.Context) error {
	now := time.Now().Unix()

	var groupCount int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM groups").Scan(&groupCount); err != nil {
		return err
	}
	if groupCount == 0 {
		if _, err := r.CreateGroup(ctx, &Group{
			Name:      "默认分组",
			Type:      "normal",
			SortOrder: 0,
		}); err != nil {
			return err
		}
	}

	var routeCount int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM routing_profiles").Scan(&routeCount); err != nil {
		return err
	}
	if routeCount == 0 {
		bypassCN, err := r.CreateRoutingProfile(ctx, &RoutingProfile{
			Name:          "绕过中国大陆",
			IsPreset:      true,
			FinalOutbound: "proxy",
			DNSConfigJSON: `{"remote":"https://1.1.1.1/dns-query","direct":"223.5.5.5"}`,
		})
		if err != nil {
			return err
		}
		seedRules := legacyRoutingSeeds(bypassCN.ID)
		for _, rule := range seedRules {
			if _, err := r.CreateRoutingRule(ctx, rule); err != nil {
				return err
			}
		}
		if _, err := r.CreateRoutingProfile(ctx, &RoutingProfile{
			Name:          "全局代理",
			IsPreset:      true,
			FinalOutbound: "proxy",
			DNSConfigJSON: `{"remote":"https://1.1.1.1/dns-query","direct":"1.1.1.1"}`,
		}); err != nil {
			return err
		}
		if _, err := r.CreateRoutingProfile(ctx, &RoutingProfile{
			Name:          "直连模式",
			IsPreset:      true,
			FinalOutbound: "direct",
			DNSConfigJSON: `{"remote":"1.1.1.1","direct":"223.5.5.5"}`,
		}); err != nil {
			return err
		}
	}

	var settingsCount int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM settings WHERE key = ?", globalSettingsKey).Scan(&settingsCount); err != nil {
		return err
	}
	if settingsCount == 0 {
		if err := r.SaveSettings(ctx, DefaultSettings()); err != nil {
			return err
		}
	}

	var ipListCount int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ip_lists").Scan(&ipListCount); err != nil {
		return err
	}
	if ipListCount == 0 {
		_, err := r.CreateIPList(ctx, &IPList{
			Name:            "Public DNS Resolvers",
			SourceType:      "manual",
			AutoUpdateHours: 24,
			EntriesText:     "1.1.1.1\n8.8.8.8\n9.9.9.9\n223.5.5.5\n",
			LastUpdatedAt:   now,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// --- Groups ---

func (r *Repository) CreateGroup(ctx context.Context, g *Group) (*Group, error) {
	now := time.Now().Unix()
	if g.Type == "" {
		g.Type = "normal"
	}
	g.CreatedAt = now
	g.UpdatedAt = now
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO groups (name, type, sort_order, sub_url, sub_auto_update_min, sub_use_proxy, sub_userinfo_raw, sub_last_updated_at, routing_profile_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.Name, g.Type, g.SortOrder, protectedValue(g.SubURL), g.SubAutoUpdateMin, boolToInt(g.SubUseProxy),
		g.SubUserinfoRaw, g.SubLastUpdatedAt, g.RoutingProfileID, g.CreatedAt, g.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	g.ID = id
	return g, nil
}

func (r *Repository) ListGroups(ctx context.Context) ([]Group, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, type, sort_order, sub_url, sub_auto_update_min, sub_use_proxy, sub_userinfo_raw, sub_last_updated_at, routing_profile_id, created_at, updated_at
		FROM groups ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Group
	for rows.Next() {
		var g Group
		var useProxy int
		var routingID sql.NullInt64
		if err := rows.Scan(
			&g.ID, &g.Name, &g.Type, &g.SortOrder, (*secretText)(&g.SubURL), &g.SubAutoUpdateMin,
			&useProxy, &g.SubUserinfoRaw, &g.SubLastUpdatedAt, &routingID, &g.CreatedAt, &g.UpdatedAt,
		); err != nil {
			return nil, err
		}
		g.SubUseProxy = useProxy != 0
		if routingID.Valid {
			v := routingID.Int64
			g.RoutingProfileID = &v
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *Repository) GetGroup(ctx context.Context, id int64) (*Group, error) {
	var g Group
	var useProxy int
	var routingID sql.NullInt64
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, type, sort_order, sub_url, sub_auto_update_min, sub_use_proxy, sub_userinfo_raw, sub_last_updated_at, routing_profile_id, created_at, updated_at
		FROM groups WHERE id = ?`, id,
	).Scan(
		&g.ID, &g.Name, &g.Type, &g.SortOrder, (*secretText)(&g.SubURL), &g.SubAutoUpdateMin,
		&useProxy, &g.SubUserinfoRaw, &g.SubLastUpdatedAt, &routingID, &g.CreatedAt, &g.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	g.SubUseProxy = useProxy != 0
	if routingID.Valid {
		v := routingID.Int64
		g.RoutingProfileID = &v
	}
	return &g, nil
}

func (r *Repository) UpdateGroup(ctx context.Context, g *Group) error {
	g.UpdatedAt = time.Now().Unix()
	res, err := r.db.ExecContext(ctx, `
		UPDATE groups SET name=?, type=?, sort_order=?, sub_url=?, sub_auto_update_min=?, sub_use_proxy=?, sub_userinfo_raw=?, sub_last_updated_at=?, routing_profile_id=?, updated_at=?
		WHERE id=?`,
		g.Name, g.Type, g.SortOrder, protectedValue(g.SubURL), g.SubAutoUpdateMin, boolToInt(g.SubUseProxy),
		g.SubUserinfoRaw, g.SubLastUpdatedAt, g.RoutingProfileID, g.UpdatedAt, g.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteGroup(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM groups WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Profiles ---

func (r *Repository) CreateProfile(ctx context.Context, p *Profile) (*Profile, error) {
	now := time.Now().Unix()
	if p.CoreType == "" {
		p.CoreType = "singbox"
	}
	if p.LatencyMs == 0 {
		p.LatencyMs = -1
	}
	p.CreatedAt = now
	p.UpdatedAt = now
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO profiles (group_id, name, protocol, core_type, address, port, config_json, latency_ms, speed_dl_bps, speed_ul_bps, country_code, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.GroupID, p.Name, p.Protocol, p.CoreType, p.Address, p.Port, protectedValue(p.ConfigJSON),
		p.LatencyMs, p.SpeedDLBps, p.SpeedULBps, p.CountryCode, p.SortOrder, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	p.ID = id
	return p, nil
}

func (r *Repository) GetProfile(ctx context.Context, id int64) (*Profile, error) {
	var p Profile
	err := r.db.QueryRowContext(ctx, `
		SELECT id, group_id, name, protocol, core_type, address, port, config_json, latency_ms, speed_dl_bps, speed_ul_bps, country_code, sort_order, created_at, updated_at
		FROM profiles WHERE id = ?`, id,
	).Scan(
		&p.ID, &p.GroupID, &p.Name, &p.Protocol, &p.CoreType, &p.Address, &p.Port, (*secretText)(&p.ConfigJSON),
		&p.LatencyMs, &p.SpeedDLBps, &p.SpeedULBps, &p.CountryCode, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ListProfiles returns profiles in groupID, or all profiles when groupID <= 0.
func (r *Repository) ListProfiles(ctx context.Context, groupID int64) ([]Profile, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if groupID > 0 {
		rows, err = r.db.QueryContext(ctx, `
			SELECT id, group_id, name, protocol, core_type, address, port, config_json, latency_ms, speed_dl_bps, speed_ul_bps, country_code, sort_order, created_at, updated_at
			FROM profiles WHERE group_id = ? ORDER BY sort_order ASC, id ASC`, groupID)
	} else {
		rows, err = r.db.QueryContext(ctx, `
			SELECT id, group_id, name, protocol, core_type, address, port, config_json, latency_ms, speed_dl_bps, speed_ul_bps, country_code, sort_order, created_at, updated_at
			FROM profiles ORDER BY group_id ASC, sort_order ASC, id ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Profile
	for rows.Next() {
		var p Profile
		if err := rows.Scan(
			&p.ID, &p.GroupID, &p.Name, &p.Protocol, &p.CoreType, &p.Address, &p.Port, (*secretText)(&p.ConfigJSON),
			&p.LatencyMs, &p.SpeedDLBps, &p.SpeedULBps, &p.CountryCode, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateProfile(ctx context.Context, p *Profile) error {
	p.UpdatedAt = time.Now().Unix()
	res, err := r.db.ExecContext(ctx, `
		UPDATE profiles SET group_id=?, name=?, protocol=?, core_type=?, address=?, port=?, config_json=?, latency_ms=?, speed_dl_bps=?, speed_ul_bps=?, country_code=?, sort_order=?, updated_at=?
		WHERE id=?`,
		p.GroupID, p.Name, p.Protocol, p.CoreType, p.Address, p.Port, protectedValue(p.ConfigJSON),
		p.LatencyMs, p.SpeedDLBps, p.SpeedULBps, p.CountryCode, p.SortOrder, p.UpdatedAt, p.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteProfile(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM profiles WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteProfilesByGroup(ctx context.Context, groupID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM profiles WHERE group_id = ?", groupID)
	return err
}

// --- Routing Profiles & Rules ---

func (r *Repository) CreateRoutingProfile(ctx context.Context, rp *RoutingProfile) (*RoutingProfile, error) {
	now := time.Now().Unix()
	if rp.FinalOutbound == "" {
		rp.FinalOutbound = "proxy"
	}
	if rp.DNSConfigJSON == "" {
		rp.DNSConfigJSON = "{}"
	}
	rp.CreatedAt = now
	rp.UpdatedAt = now
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO routing_profiles (name, is_preset, preset_source_url, final_outbound, dns_config_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rp.Name, boolToInt(rp.IsPreset), rp.PresetSourceURL, rp.FinalOutbound, rp.DNSConfigJSON, rp.CreatedAt, rp.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	rp.ID = id
	return rp, nil
}

func (r *Repository) ListRoutingProfiles(ctx context.Context) ([]RoutingProfile, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, is_preset, preset_source_url, final_outbound, dns_config_json, created_at, updated_at
		FROM routing_profiles ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RoutingProfile
	for rows.Next() {
		var rp RoutingProfile
		var isPreset int
		if err := rows.Scan(
			&rp.ID, &rp.Name, &isPreset, &rp.PresetSourceURL, &rp.FinalOutbound, &rp.DNSConfigJSON, &rp.CreatedAt, &rp.UpdatedAt,
		); err != nil {
			return nil, err
		}
		rp.IsPreset = isPreset != 0
		out = append(out, rp)
	}
	return out, rows.Err()
}

func (r *Repository) GetRoutingProfile(ctx context.Context, id int64) (*RoutingProfile, error) {
	var rp RoutingProfile
	var isPreset int
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, is_preset, preset_source_url, final_outbound, dns_config_json, created_at, updated_at
		FROM routing_profiles WHERE id = ?`, id,
	).Scan(
		&rp.ID, &rp.Name, &isPreset, &rp.PresetSourceURL, &rp.FinalOutbound, &rp.DNSConfigJSON, &rp.CreatedAt, &rp.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rp.IsPreset = isPreset != 0
	return &rp, nil
}

func (r *Repository) DeleteRoutingProfile(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM routing_profiles WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) CreateRoutingRule(ctx context.Context, rule *RoutingRule) (*RoutingRule, error) {
	if rule.ConditionsJSON == "" {
		rule.ConditionsJSON = "{}"
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO routing_rules (routing_profile_id, name, enabled, invert, sort_order, conditions_json, action)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rule.RoutingProfileID, rule.Name, boolToInt(rule.Enabled), boolToInt(rule.Invert),
		rule.SortOrder, rule.ConditionsJSON, rule.Action,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	rule.ID = id
	return rule, nil
}

func (r *Repository) ListRoutingRules(ctx context.Context, routingProfileID int64) ([]RoutingRule, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, routing_profile_id, name, enabled, invert, sort_order, conditions_json, action
		FROM routing_rules WHERE routing_profile_id = ? ORDER BY sort_order ASC, id ASC`, routingProfileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RoutingRule
	for rows.Next() {
		var rule RoutingRule
		var enabled, invert int
		if err := rows.Scan(
			&rule.ID, &rule.RoutingProfileID, &rule.Name, &enabled, &invert,
			&rule.SortOrder, &rule.ConditionsJSON, &rule.Action,
		); err != nil {
			return nil, err
		}
		rule.Enabled = enabled != 0
		rule.Invert = invert != 0
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateRoutingRule(ctx context.Context, rule *RoutingRule) error {
	if rule.ConditionsJSON == "" {
		rule.ConditionsJSON = "{}"
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE routing_rules SET routing_profile_id=?, name=?, enabled=?, invert=?, sort_order=?, conditions_json=?, action=?
		WHERE id=?`,
		rule.RoutingProfileID, rule.Name, boolToInt(rule.Enabled), boolToInt(rule.Invert),
		rule.SortOrder, rule.ConditionsJSON, rule.Action, rule.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteRoutingRule(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM routing_rules WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- IP Lists ---

func (r *Repository) CreateIPList(ctx context.Context, list *IPList) (*IPList, error) {
	if list.SourceType == "" {
		list.SourceType = "manual"
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO ip_lists (name, source_type, source_url, auto_update_hours, entries_text, last_updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		list.Name, list.SourceType, list.SourceURL, list.AutoUpdateHours, list.EntriesText, list.LastUpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	list.ID = id
	return list, nil
}

func (r *Repository) ListIPLists(ctx context.Context) ([]IPList, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, source_type, source_url, auto_update_hours, entries_text, last_updated_at
		FROM ip_lists ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []IPList
	for rows.Next() {
		var l IPList
		if err := rows.Scan(&l.ID, &l.Name, &l.SourceType, &l.SourceURL, &l.AutoUpdateHours, &l.EntriesText, &l.LastUpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// --- Settings ---

func (r *Repository) SetSettingRaw(ctx context.Context, key, valueJSON string) error {
	now := time.Now().Unix()
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json, updated_at=excluded.updated_at`,
		key, settingInput(key, valueJSON), now,
	)
	return err
}

func (r *Repository) GetSettingRaw(ctx context.Context, key string) (string, error) {
	var raw string
	err := r.db.QueryRowContext(ctx, "SELECT value_json FROM settings WHERE key = ?", key).Scan(settingOutput(key, &raw))
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return raw, err
}

func (r *Repository) LoadSettings(ctx context.Context) (GlobalSettings, error) {
	s := DefaultSettings()
	raw, err := r.GetSettingRaw(ctx, globalSettingsKey)
	if errors.Is(err, ErrNotFound) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return s, fmt.Errorf("decode settings: %w", err)
	}
	if domains, err := localdns.Normalize(s.TUNFakeIPExclude); err == nil {
		s.TUNFakeIPExclude = domains
	} else {
		// Corrupt exceptions must not silently expose internal names to Fake-IP.
		s.TUNFakeIP, s.TUNFakeIPExclude = false, nil
	}
	if s.TUNInterfaceName == "" {
		s.TUNInterfaceName = tunname.Default
	}
	s.TextScalePercent = NormalizeTextScale(s.TextScalePercent)
	NormalizeClientTestSettings(&s)
	if s.VisualStyle != "classic" && s.VisualStyle != "glass" && s.VisualStyle != "modern" && s.VisualStyle != "aurora" {
		s.VisualStyle = "modern"
	}
	NormalizeInterfaceFont(&s)
	// These features are not implemented by the current engine. Never expose
	// legacy preference flags as effective security protections.
	s.DNSLeakProtect, s.StrictRoute, s.TLSFragmentEnabled = false, false, false
	NormalizeLAN(&s)
	if domains, err := NormalizeAdBlockDomains(s.AdBlockDomains); err == nil {
		s.AdBlockDomains = domains
		if len(domains) == 0 {
			s.AdBlockEnabled = false
		}
	} else {
		s.AdBlockDomains = nil
		s.AdBlockEnabled = false
	}
	if ip, err := netip.ParseAddr(s.MixedListenAddr); err != nil || !ip.IsLoopback() || ip.Zone() != "" {
		s.MixedListenAddr = "127.0.0.1"
	}
	return s, nil
}

func (r *Repository) SaveSettings(ctx context.Context, s GlobalSettings) error {
	excluded, err := localdns.Normalize(s.TUNFakeIPExclude)
	if err != nil {
		return err
	}
	s.TUNFakeIPExclude = excluded
	if s.TUNInterfaceName == "" {
		s.TUNInterfaceName = tunname.Default
	}
	if err := tunname.Validate(s.TUNInterfaceName); err != nil {
		return err
	}
	if err := ValidateInterfaceFont(s); err != nil {
		return err
	}
	if err := ValidateLAN(s); err != nil {
		return err
	}
	domains, err := NormalizeAdBlockDomains(s.AdBlockDomains)
	if err != nil {
		return err
	}
	if s.AdBlockEnabled && len(domains) == 0 {
		return fmt.Errorf("启用广告域名过滤前至少添加一个域名")
	}
	s.AdBlockDomains = domains
	s.TextScalePercent = NormalizeTextScale(s.TextScalePercent)
	NormalizeClientTestSettings(&s)
	if s.VisualStyle != "classic" && s.VisualStyle != "glass" && s.VisualStyle != "modern" && s.VisualStyle != "aurora" {
		s.VisualStyle = "modern"
	}
	NormalizeInterfaceFont(&s)
	// These features are not implemented by the current engine. Never expose
	// legacy preference flags as effective security protections.
	s.DNSLeakProtect, s.StrictRoute, s.TLSFragmentEnabled = false, false, false
	NormalizeLAN(&s)
	if ip, err := netip.ParseAddr(s.MixedListenAddr); err != nil || !ip.IsLoopback() || ip.Zone() != "" {
		s.MixedListenAddr = "127.0.0.1"
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return r.SetSettingRaw(ctx, globalSettingsKey, string(data))
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r *Repository) RoutingRuleOwner(ctx context.Context, id int64) (int64, error) {
	var rid int64
	err := r.db.QueryRowContext(ctx, "SELECT routing_profile_id FROM routing_rules WHERE id=?", id).Scan(&rid)
	return rid, err
}
func (r *Repository) ReorderRoutingRules(ctx context.Context, rid int64, ids []int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for order, id := range ids {
		res, err := tx.ExecContext(ctx, "UPDATE routing_rules SET sort_order=? WHERE routing_profile_id=? AND id=?", order, rid, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}
