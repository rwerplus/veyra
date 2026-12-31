package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// RefreshSubscription preserves IDs for unambiguously identical nodes,
// including renames/reordering. It never guesses a replacement for a policy
// member when credentials or endpoints changed. All writes commit together.
func (r *Repository) RefreshSubscription(ctx context.Context, g Group, incoming []*Profile, protected map[int64]bool) (int, error) {
	if len(incoming) == 0 {
		return 0, fmt.Errorf("订阅没有可用节点")
	}
	old, err := r.ListProfiles(ctx, g.ID)
	if err != nil {
		return 0, err
	}
	identity := func(p Profile) string {
		// Local-only key; the config may contain credentials. Never log it.
		config := p.ConfigJSON
		var normalized map[string]any
		dec := json.NewDecoder(bytes.NewBufferString(config))
		dec.UseNumber()
		if dec.Decode(&normalized) == nil && normalized != nil {
			delete(normalized, "raw_uri")
			if b, e := json.Marshal(normalized); e == nil {
				config = string(b)
			}
		}
		core := p.CoreType
		if core == "" {
			core = "singbox"
		}
		return fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s", strings.ToLower(p.Protocol), strings.ToLower(p.Address), core, p.Port, config)
	}
	used := map[int64]bool{}
	matches := make([]int64, len(incoming))
	for i, p := range incoming {
		if p.CoreType == "" {
			p.CoreType = "singbox"
		}
		var candidates []Profile
		for _, prev := range old {
			if !used[prev.ID] && identity(prev) == identity(*p) && prev.Name == p.Name {
				candidates = append(candidates, prev)
			}
		}
		if len(candidates) == 1 {
			matches[i] = candidates[0].ID
			used[matches[i]] = true
		}
	}
	for i, p := range incoming {
		if matches[i] != 0 {
			continue
		}
		var candidates []Profile
		for _, prev := range old {
			if !used[prev.ID] && identity(prev) == identity(*p) {
				candidates = append(candidates, prev)
			}
		}
		if len(candidates) == 1 {
			matches[i] = candidates[0].ID
			used[matches[i]] = true
		}
	}
	for _, prev := range old {
		if !used[prev.ID] && protected[prev.ID] {
			return 0, fmt.Errorf("订阅更新会移除正在使用或被代理组引用的节点 #%d；原订阅已保留，请先处理引用", prev.ID)
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for i, p := range incoming {
		if matches[i] != 0 {
			res, err := tx.ExecContext(ctx, "UPDATE profiles SET name=?, config_json=?, sort_order=?, updated_at=? WHERE id=? AND group_id=?", p.Name, protectedValue(p.ConfigJSON), i, now, matches[i], g.ID)
			if err != nil {
				return 0, err
			}
			n, err := res.RowsAffected()
			if err != nil || n != 1 {
				return 0, fmt.Errorf("订阅节点已被其他操作修改")
			}
			continue
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO profiles (group_id,name,protocol,core_type,address,port,config_json,latency_ms,speed_dl_bps,speed_ul_bps,country_code,sort_order,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, g.ID, p.Name, p.Protocol, p.CoreType, p.Address, p.Port, protectedValue(p.ConfigJSON), -1, 0, 0, p.CountryCode, i, now, now)
		if err != nil {
			return 0, err
		}
	}
	for _, prev := range old {
		if !used[prev.ID] {
			if _, err := tx.ExecContext(ctx, "DELETE FROM profiles WHERE id=? AND group_id=?", prev.ID, g.ID); err != nil {
				return 0, err
			}
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE groups SET sub_userinfo_raw=?,sub_last_updated_at=?,updated_at=? WHERE id=?", g.SubUserinfoRaw, now, now, g.ID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return 0, fmt.Errorf("订阅分组不存在")
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return len(incoming), nil
}

// SetLatencyIfUnchanged writes only the sampled field. A delayed TCP test must
// never overwrite a reconciled subscription profile or a newly edited node.
func (r *Repository) SetLatencyIfUnchanged(ctx context.Context, sampled Profile, latency int) error {
	// Encryption is randomized. Compare plaintext, then condition the write on
	// the exact stored ciphertext to avoid races with refresh/edit.
	var raw string
	err := r.db.QueryRowContext(ctx, "SELECT config_json FROM profiles WHERE id=?", sampled.ID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var config secretText
	if err := config.Scan(raw); err != nil {
		return err
	}
	if string(config) != sampled.ConfigJSON {
		return nil
	}
	_, err = r.db.ExecContext(ctx, "UPDATE profiles SET latency_ms=? WHERE id=? AND address=? AND port=? AND config_json=?", latency, sampled.ID, sampled.Address, sampled.Port, raw)
	return err
}
