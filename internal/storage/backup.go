package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"veyra/internal/localdns"
	"veyra/internal/tunname"
)

const backupMarkerKey = "local_backup_restore_epoch"

// BackupSnapshot contains only explicit app configuration tables, not
// arbitrary settings, IPC keys, logs, OS credentials or other database files.
type BackupSnapshot struct {
	Groups          []Group          `json:"groups"`
	Profiles        []Profile        `json:"profiles"`
	RoutingProfiles []RoutingProfile `json:"routing_profiles"`
	RoutingRules    []RoutingRule    `json:"routing_rules"`
	IPLists         []IPList         `json:"ip_lists"`
	SettingsJSON    string           `json:"settings_json"`
	PolicyJSON      string           `json:"policy_json"`
}
type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readBackupRows[T any](ctx context.Context, q queryer, statement string, scan func(*sql.Rows, *T) error) ([]T, error) {
	rows, e := q.QueryContext(ctx, statement)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		if len(out) >= 100000 {
			return nil, errors.New("备份记录数量过多")
		}
		var item T
		if e = scan(rows, &item); e != nil {
			return nil, e
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func settingTx(ctx context.Context, tx *sql.Tx, key string) (string, error) {
	var value string
	e := tx.QueryRowContext(ctx, "SELECT value_json FROM settings WHERE key=?", key).Scan(settingOutput(key, &value))
	if errors.Is(e, sql.ErrNoRows) {
		return "", nil
	}
	return value, e
}
func (r *Repository) SnapshotBackup(ctx context.Context) (BackupSnapshot, error) {
	var b BackupSnapshot
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return b, e
	}
	defer tx.Rollback()
	b.Groups, e = readBackupRows(ctx, tx, "SELECT id,name,type,sort_order,sub_url,sub_auto_update_min,sub_use_proxy,sub_userinfo_raw,sub_last_updated_at,routing_profile_id,created_at,updated_at FROM groups ORDER BY id", func(rows *sql.Rows, g *Group) error {
		var routing sql.NullInt64
		e := rows.Scan(&g.ID, &g.Name, &g.Type, &g.SortOrder, (*secretText)(&g.SubURL), &g.SubAutoUpdateMin, &g.SubUseProxy, &g.SubUserinfoRaw, &g.SubLastUpdatedAt, &routing, &g.CreatedAt, &g.UpdatedAt)
		if routing.Valid {
			v := routing.Int64
			g.RoutingProfileID = &v
		}
		return e
	})
	if e != nil {
		return b, e
	}
	b.Profiles, e = readBackupRows(ctx, tx, "SELECT id,group_id,name,protocol,core_type,address,port,config_json,latency_ms,speed_dl_bps,speed_ul_bps,country_code,sort_order,created_at,updated_at FROM profiles ORDER BY id", func(rows *sql.Rows, p *Profile) error {
		return rows.Scan(&p.ID, &p.GroupID, &p.Name, &p.Protocol, &p.CoreType, &p.Address, &p.Port, (*secretText)(&p.ConfigJSON), &p.LatencyMs, &p.SpeedDLBps, &p.SpeedULBps, &p.CountryCode, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt)
	})
	if e != nil {
		return b, e
	}
	b.RoutingProfiles, e = readBackupRows(ctx, tx, "SELECT id,name,is_preset,preset_source_url,final_outbound,dns_config_json,created_at,updated_at FROM routing_profiles ORDER BY id", func(rows *sql.Rows, p *RoutingProfile) error {
		return rows.Scan(&p.ID, &p.Name, &p.IsPreset, &p.PresetSourceURL, &p.FinalOutbound, &p.DNSConfigJSON, &p.CreatedAt, &p.UpdatedAt)
	})
	if e != nil {
		return b, e
	}
	b.RoutingRules, e = readBackupRows(ctx, tx, "SELECT id,routing_profile_id,name,enabled,invert,sort_order,conditions_json,action FROM routing_rules ORDER BY id", func(rows *sql.Rows, p *RoutingRule) error {
		return rows.Scan(&p.ID, &p.RoutingProfileID, &p.Name, &p.Enabled, &p.Invert, &p.SortOrder, &p.ConditionsJSON, &p.Action)
	})
	if e != nil {
		return b, e
	}
	b.IPLists, e = readBackupRows(ctx, tx, "SELECT id,name,source_type,source_url,auto_update_hours,entries_text,last_updated_at FROM ip_lists ORDER BY id", func(rows *sql.Rows, p *IPList) error {
		return rows.Scan(&p.ID, &p.Name, &p.SourceType, &p.SourceURL, &p.AutoUpdateHours, &p.EntriesText, &p.LastUpdatedAt)
	})
	if e != nil {
		return b, e
	}
	b.SettingsJSON, e = settingTx(ctx, tx, globalSettingsKey)
	if e != nil {
		return b, e
	}
	// An adapter selection can bypass a VPN. Only this device's user may opt in.
	var local map[string]json.RawMessage
	if json.Unmarshal([]byte(b.SettingsJSON), &local) == nil && local["xray_interface"] != nil {
		delete(local, "xray_interface")
		data, err := json.Marshal(local)
		if err != nil {
			return b, err
		}
		b.SettingsJSON = string(data)
	}
	b.PolicyJSON, e = settingTx(ctx, tx, policySettingsKey)
	if e != nil {
		return b, e
	}
	return b, tx.Commit()
}

func backupObject(raw string) bool {
	raw = strings.TrimSpace(raw)
	return len(raw) > 0 && len(raw) <= 4<<20 && raw[0] == '{' && json.Valid([]byte(raw))
}
func validBackupID(ids map[int64]bool, id int64) bool {
	if id <= 0 || ids[id] {
		return false
	}
	ids[id] = true
	return true
}
func strictBackupJSON(raw string, dst any) error {
	if !backupObject(raw) {
		return errors.New("备份 JSON 配置无效")
	}
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	dec.DisallowUnknownFields()
	if e := dec.Decode(dst); e != nil {
		return errors.New("备份 JSON 配置包含无效或未知字段")
	}
	if e := dec.Decode(new(any)); e != io.EOF {
		return errors.New("备份 JSON 含额外内容")
	}
	return nil
}
func (b BackupSnapshot) Settings() (GlobalSettings, error) {
	s := DefaultSettings()
	e := strictBackupJSON(b.SettingsJSON, &s)
	return s, e
}
func (b BackupSnapshot) Policy() (PolicyDocument, error) {
	p := PolicyDocument{Groups: []PolicyGroup{}, Rules: []PolicyRule{}}
	if b.PolicyJSON == "" {
		return p, nil
	}
	e := strictBackupJSON(b.PolicyJSON, &p)
	return p, e
}

// ValidateBackup checks structural schema and foreign references before any
// mutation. The daemon additionally validates native configs and policy logic.
func ValidateBackup(b BackupSnapshot) error {
	if len(b.Groups) == 0 || len(b.RoutingProfiles) == 0 || len(b.Groups)+len(b.Profiles)+len(b.RoutingProfiles)+len(b.RoutingRules)+len(b.IPLists) > 100000 {
		return errors.New("备份缺少分组/路由或记录数量超限")
	}
	gs, ps, rs, rr, is := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	for _, v := range b.RoutingProfiles {
		if !validBackupID(rs, v.ID) || strings.TrimSpace(v.Name) == "" || !backupObject(v.DNSConfigJSON) {
			return errors.New("备份路由配置无效")
		}
	}
	for _, v := range b.Groups {
		if !validBackupID(gs, v.ID) || strings.TrimSpace(v.Name) == "" || (v.Type != "normal" && v.Type != "subscription") || (v.RoutingProfileID != nil && !rs[*v.RoutingProfileID]) {
			return errors.New("备份分组无效")
		}
	}
	for _, v := range b.Profiles {
		if !validBackupID(ps, v.ID) || !gs[v.GroupID] || strings.TrimSpace(v.Name) == "" || v.Port < 0 || v.Port > 65535 || !backupObject(v.ConfigJSON) {
			return errors.New("备份节点无效")
		}
	}
	for _, v := range b.RoutingRules {
		if !validBackupID(rr, v.ID) || !rs[v.RoutingProfileID] || !backupObject(v.ConditionsJSON) || strings.TrimSpace(v.Action) == "" {
			return errors.New("备份路由规则无效")
		}
	}
	names := map[string]bool{}
	for _, v := range b.IPLists {
		if !validBackupID(is, v.ID) || strings.TrimSpace(v.Name) == "" || names[v.Name] {
			return errors.New("备份 IP 列表无效")
		}
		names[v.Name] = true
	}
	s, e := b.Settings()
	if e != nil {
		return e
	}
	if s.XrayInterface != "" {
		return errors.New("请在本机单独选择出口网卡，不能从备份指定")
	}
	if e := tunname.Validate(s.TUNInterfaceName); e != nil {
		return e
	}
	if _, e := localdns.Normalize(s.TUNFakeIPExclude); e != nil {
		return e
	}
	if s.ActiveProfileID != 0 && !ps[s.ActiveProfileID] || s.ActiveGroupID != 0 && !gs[s.ActiveGroupID] || s.ActiveRoutingID != 0 && !rs[s.ActiveRoutingID] {
		return errors.New("备份设置引用不存在的分组、节点或路由")
	}
	if _, e = b.Policy(); e != nil {
		return e
	}
	return nil
}
func (r *Repository) BackupMarker(ctx context.Context) (string, error) {
	s, e := r.GetSettingRaw(ctx, backupMarkerKey)
	if errors.Is(e, ErrNotFound) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	var mark string
	if json.Unmarshal([]byte(s), &mark) != nil {
		return "", errors.New("备份恢复标记损坏")
	}
	return mark, nil
}

// RestoreBackup writes all explicit DB tables in one SQLite transaction. The
// optional beforeCommit callback is for coordinated native-file changes; it
// must never call repository methods or SQL. The marker is committed within
// the same transaction, allowing crash recovery to decide old vs new files.
func (r *Repository) RestoreBackup(ctx context.Context, b BackupSnapshot, marker string, beforeCommit func() error) error {
	if e := ValidateBackup(b); e != nil {
		return e
	}
	if marker == "" || len(marker) > 128 {
		return errors.New("备份恢复标记无效")
	}
	tx, e := r.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	run := func(query string, args ...any) error {
		_, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return errors.New("写入备份事务失败")
		}
		return nil
	}
	for _, table := range []string{"profiles", "routing_rules", "groups", "routing_profiles", "ip_lists"} {
		if e = run("DELETE FROM " + table); e != nil {
			return e
		}
	}
	for _, v := range b.RoutingProfiles {
		if e = run("INSERT INTO routing_profiles(id,name,is_preset,preset_source_url,final_outbound,dns_config_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)", v.ID, v.Name, boolToInt(v.IsPreset), v.PresetSourceURL, v.FinalOutbound, v.DNSConfigJSON, v.CreatedAt, v.UpdatedAt); e != nil {
			return e
		}
	}
	for _, v := range b.Groups {
		if e = run("INSERT INTO groups(id,name,type,sort_order,sub_url,sub_auto_update_min,sub_use_proxy,sub_userinfo_raw,sub_last_updated_at,routing_profile_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", v.ID, v.Name, v.Type, v.SortOrder, protectedValue(v.SubURL), v.SubAutoUpdateMin, boolToInt(v.SubUseProxy), v.SubUserinfoRaw, v.SubLastUpdatedAt, v.RoutingProfileID, v.CreatedAt, v.UpdatedAt); e != nil {
			return e
		}
	}
	for _, v := range b.Profiles {
		if e = run("INSERT INTO profiles(id,group_id,name,protocol,core_type,address,port,config_json,latency_ms,speed_dl_bps,speed_ul_bps,country_code,sort_order,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", v.ID, v.GroupID, v.Name, v.Protocol, v.CoreType, v.Address, v.Port, protectedValue(v.ConfigJSON), v.LatencyMs, v.SpeedDLBps, v.SpeedULBps, v.CountryCode, v.SortOrder, v.CreatedAt, v.UpdatedAt); e != nil {
			return e
		}
	}
	for _, v := range b.RoutingRules {
		if e = run("INSERT INTO routing_rules(id,routing_profile_id,name,enabled,invert,sort_order,conditions_json,action) VALUES(?,?,?,?,?,?,?,?)", v.ID, v.RoutingProfileID, v.Name, boolToInt(v.Enabled), boolToInt(v.Invert), v.SortOrder, v.ConditionsJSON, v.Action); e != nil {
			return e
		}
	}
	for _, v := range b.IPLists {
		if e = run("INSERT INTO ip_lists(id,name,source_type,source_url,auto_update_hours,entries_text,last_updated_at) VALUES(?,?,?,?,?,?,?)", v.ID, v.Name, v.SourceType, v.SourceURL, v.AutoUpdateHours, v.EntriesText, v.LastUpdatedAt); e != nil {
			return e
		}
	}
	if e = run("DELETE FROM settings WHERE key IN (?,?)", globalSettingsKey, policySettingsKey); e != nil {
		return e
	}
	now := time.Now().Unix()
	if e = run("INSERT INTO settings(key,value_json,updated_at) VALUES(?,?,?)", globalSettingsKey, protectedValue(b.SettingsJSON), now); e != nil {
		return e
	}
	if b.PolicyJSON != "" {
		if e = run("INSERT INTO settings(key,value_json,updated_at) VALUES(?,?,?)", policySettingsKey, b.PolicyJSON, now); e != nil {
			return e
		}
	}
	mark, _ := json.Marshal(marker)
	if e = run("INSERT INTO settings(key,value_json,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,updated_at=excluded.updated_at", backupMarkerKey, string(mark), now); e != nil {
		return e
	}
	var table string
	var row any
	var parent string
	var fk int
	rows, e := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if e != nil {
		return errors.New("无法验证备份数据库引用")
	}
	violation := rows.Next()
	if violation {
		_ = rows.Scan(&table, &row, &parent, &fk)
	}
	rowErr := rows.Err()
	_ = rows.Close()
	if violation || rowErr != nil {
		return fmt.Errorf("备份数据库存在无效外键")
	}
	if beforeCommit != nil {
		if e = beforeCommit(); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return errors.New("提交备份事务失败")
	}
	return nil
}
