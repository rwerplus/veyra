package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"time"
	"unicode/utf8"

	"veyra/internal/api"
	"veyra/internal/backup"
	"veyra/internal/core/builder"
	"veyra/internal/core/external"
	"veyra/internal/storage"
)

var backupKinds = []string{"sing-box", "mihomo", "xray"}

func (d *Daemon) backupDir() string { return filepath.Join(d.opts.Endpoint.DataDir, "backups") }
func (d *Daemon) snapshotBackup(ctx context.Context) (backup.Archive, error) {
	a := backup.Archive{Version: backup.Version, CreatedAt: time.Now().Unix(), Native: map[string]string{}}
	var e error
	a.DB, e = d.repo.SnapshotBackup(ctx)
	if e != nil {
		return a, errors.New("读取本地配置快照失败")
	}
	for _, kind := range backupKinds {
		raw, e := d.readNativeConfig(kind)
		if e != nil {
			return a, errors.New("读取原生内核配置失败")
		}
		a.Native[kind] = raw
	}
	return a, nil
}
func validateRestore(a backup.Archive) error {
	if e := backup.Validate(a); e != nil {
		return e
	}
	settings, e := a.DB.Settings()
	if e != nil {
		return e
	}
	settings.AllowLAN = false
	settings.AutoSetSystemProxy = false
	if _, e := storage.NormalizeAdBlockDomains(settings.AdBlockDomains); e != nil {
		return errors.New("备份自定义拦截域名无效")
	}
	if _, e = builder.SafeListenAddr(settings); e != nil {
		return errors.New("备份监听设置不安全")
	}
	policy, e := a.DB.Policy()
	if e != nil {
		return e
	}
	if _, e = builder.ValidatePolicy(policy, a.DB.Profiles); e != nil {
		return errors.New("备份代理规则或引用无效")
	}
	for _, kind := range backupKinds {
		if e = external.ValidateBackupConfig(kind, a.Native[kind]); e != nil {
			return errors.New("备份含当前版本无法安全还原的 " + kind + " 原生配置")
		}
	}
	return nil
}
func (d *Daemon) allBackupStopped() bool {
	if d.engine.Running() || d.external.State().Kind != "" || d.tunSession != nil || d.tunVerified() || d.sysproxy.Current().Enabled {
		return false
	}
	return true
}
func (d *Daemon) readBackupRequest(w http.ResponseWriter, r *http.Request) (api.BackupRequest, bool) {
	var req api.BackupRequest
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return req, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&req); e != nil {
		writeError(w, 400, "无效备份请求")
		return req, false
	}
	if e := dec.Decode(new(any)); e != io.EOF {
		writeError(w, 400, "无效备份请求")
		return req, false
	}
	if utf8.RuneCountInString(req.Passphrase) < 12 || len(req.Passphrase) > 1024 {
		writeError(w, 400, "请输入至少 12 字符的备份口令")
		return req, false
	}
	return req, true
}
func (d *Daemon) handleBackupList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	items, e := backup.List(d.backupDir())
	if e != nil {
		writeError(w, 500, "读取本地备份目录失败")
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Modified > items[j].Modified })
	out := api.BackupListResp{Directory: d.backupDir(), Items: []api.BackupEntry{}}
	for _, item := range items {
		out.Items = append(out.Items, api.BackupEntry(item))
	}
	writeJSON(w, 200, out)
}
func (d *Daemon) handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	req, ok := d.readBackupRequest(w, r)
	if !ok {
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if e := d.ensureBackupRecovered(r.Context()); e != nil {
		writeError(w, 409, e.Error())
		return
	}
	a, e := d.snapshotBackup(r.Context())
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	if e = validateRestore(a); e != nil {
		writeError(w, 400, "当前配置存在不能安全恢复的项目："+e.Error())
		return
	}
	entry, e := backup.Create(d.backupDir(), a, req.Passphrase, false)
	if e != nil {
		writeError(w, 500, "创建加密备份失败")
		return
	}
	d.appendLog("info", "backup", "已创建本地加密配置备份")
	writeJSON(w, 200, api.BackupEntry(entry))
}
func (d *Daemon) handleBackupPreview(w http.ResponseWriter, r *http.Request) {
	req, ok := d.readBackupRequest(w, r)
	if !ok {
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if e := d.ensureBackupRecovered(r.Context()); e != nil {
		writeError(w, 409, e.Error())
		return
	}
	a, digest, e := backup.Read(d.backupDir(), req.Name, req.Passphrase)
	if e != nil {
		writeError(w, 400, "备份口令错误、文件无效或不存在")
		return
	}
	if e = validateRestore(a); e != nil {
		writeError(w, 400, e.Error())
		return
	}
	current, e := d.snapshotBackup(r.Context())
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	stateDigest, e := backup.Fingerprint(current)
	if e != nil {
		writeError(w, 500, "配置指纹生成失败")
		return
	}
	writeJSON(w, 200, api.BackupPreviewResp{Name: req.Name, CreatedAt: a.CreatedAt, Backup: api.BackupCounts(a.Counts()), Current: api.BackupCounts(current.Counts()), BackupDigest: digest, StateDigest: stateDigest, Stopped: d.allBackupStopped()})
}
func (d *Daemon) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	req, ok := d.readBackupRequest(w, r)
	if !ok {
		return
	}
	if req.BackupDigest == "" || req.StateDigest == "" {
		writeError(w, 400, "请先预览备份，再明确确认替换")
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if e := d.ensureBackupRecovered(r.Context()); e != nil {
		writeError(w, 409, e.Error())
		return
	}
	if !d.allBackupStopped() {
		writeError(w, 409, "请先停止全部内核并确认系统代理和 TUN 已恢复")
		return
	}
	if e := d.sysproxy.Restore(); e != nil {
		writeError(w, 409, "系统代理恢复未确认，无法恢复备份")
		return
	}
	d.subRefreshMu.Lock()
	defer d.subRefreshMu.Unlock()
	if len(d.subInFlight) > 0 {
		writeError(w, 409, "订阅正在更新，请等待完成后重新预览")
		return
	}
	ctx := r.Context()
	a, digest, e := backup.Read(d.backupDir(), req.Name, req.Passphrase)
	if e != nil || digest != req.BackupDigest {
		writeError(w, 409, "备份已变化或文件/口令无效，请重新预览")
		return
	}
	if e = validateRestore(a); e != nil {
		writeError(w, 400, e.Error())
		return
	}
	previous, e := d.snapshotBackup(ctx)
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	stateDigest, e := backup.Fingerprint(previous)
	if e != nil || stateDigest != req.StateDigest {
		writeError(w, 409, "当前配置已变化，请重新预览")
		return
	}
	if e = validateRestore(previous); e != nil {
		writeError(w, 400, "当前配置无法生成可恢复的回滚备份："+e.Error())
		return
	}
	rollback, e := backup.Create(d.backupDir(), previous, req.Passphrase, true)
	if e != nil {
		writeError(w, 500, "无法事先创建回滚备份，未修改任何配置")
		return
	}
	marker, e := backup.NewMarker()
	if e != nil {
		writeError(w, 500, "恢复标记生成失败")
		return
	}
	if e = backup.WriteJournal(d.backupDir(), backup.Journal{Marker: marker, Before: previous.Native, After: a.Native}); e != nil {
		writeError(w, 500, "无法写入原生配置恢复事务，旧配置未变更")
		return
	}
	if e = disableBackupListeners(&a); e != nil {
		writeError(w, 500, "恢复设置无效，旧配置未变更")
		_ = backup.RemoveJournal(d.backupDir())
		return
	}
	e = d.repo.RestoreBackup(ctx, a.DB, marker, func() error { return d.writeBackupNative(a.Native) })
	// SQLite commit decides which side of the journal wins, including an
	// ambiguous commit error or process restart. Do not guess from HTTP status.
	recoverCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if re := d.recoverBackupRestore(recoverCtx); re != nil {
		d.appendLog("error", "backup", "备份恢复事务尚未完成，必须恢复后才可启动")
		writeError(w, 500, "恢复事务尚未完成；旧配置回滚备份已保留，必须完成恢复后才能启动内核")
		return
	}
	mark, me := d.repo.BackupMarker(recoverCtx)
	if me != nil || mark != marker {
		writeError(w, 500, "恢复失败，旧配置已保留，回滚备份已创建")
		return
	}
	// Marker confirmed new transaction, even if context cancellation returned
	// an ambiguous commit result. The durable database is authoritative.
	_ = e
	d.mu.Lock()
	d.activeProfile = nil
	d.activeRouting = nil
	d.lastUpBytes = 0
	d.lastDownBytes = 0
	d.upRateBps = 0
	d.downRateBps = 0
	d.mu.Unlock()
	d.subAttempt = map[int64]time.Time{}
	d.appendLog("info", "backup", "已恢复本地配置，回滚备份已保留；未启动任何内核")
	d.emitStatus(recoverCtx)
	writeJSON(w, 200, api.BackupRestoreResp{RollbackName: rollback.Name})
}
func (d *Daemon) writeBackupNative(native map[string]string) error {
	for _, kind := range backupKinds {
		v, ok := native[kind]
		if !ok {
			return errors.New("原生配置缺失")
		}
		if e := d.writeNativeConfig(kind, v); e != nil {
			return errors.New("原生配置写入失败")
		}
		read, e := d.readNativeConfig(kind)
		if e != nil || read != v {
			return errors.New("原生配置读回校验失败")
		}
	}
	return nil
}

// recoverBackupRestore must run only after the daemon owns its IPC endpoint,
// before serving requests, and under policyMu for a live daemon. Never restart
// a core while a failed recovery journal remains unresolved.
func (d *Daemon) recoverBackupRestore(ctx context.Context) error {
	j, e := backup.ReadJournal(d.backupDir())
	if e != nil {
		return e
	}
	if j == nil {
		return nil
	}
	mark, e := d.repo.BackupMarker(ctx)
	if e != nil {
		return e
	}
	native := j.Before
	if mark == j.Marker {
		native = j.After
	}
	// Refuse overwriting unrelated manual edits. Each observed file must be
	// exactly one of the old/new values the journal explicitly owns.
	for _, kind := range backupKinds {
		now, e := d.readNativeConfig(kind)
		if e != nil {
			return errors.New("原生配置恢复读回失败")
		}
		if now != j.Before[kind] && now != j.After[kind] {
			return errors.New("原生配置在恢复期间被外部修改；请保留事务记录并人工检查")
		}
	}
	if e = d.writeBackupNative(native); e != nil {
		return e
	}
	return backup.RemoveJournal(d.backupDir())
}
func (d *Daemon) ensureBackupRecovered(ctx context.Context) error {
	j, e := backup.ReadJournal(d.backupDir())
	if e != nil {
		return errors.New("备份恢复记录无效，请先恢复")
	}
	if j == nil {
		return nil
	}
	if !d.allBackupStopped() {
		return errors.New("存在未完成备份恢复，必须先停止核心与恢复网络")
	}
	if e = d.recoverBackupRestore(ctx); e != nil {
		return errors.New("存在未完成的备份恢复，无法继续操作")
	}
	return nil
}

// Runtime activation flags are intentionally never restored enabled. Secrets
// and all other native fields remain in the encrypted backup and restored DB.
func disableBackupListeners(a *backup.Archive) error {
	var fields map[string]json.RawMessage
	if e := json.Unmarshal([]byte(a.DB.SettingsJSON), &fields); e != nil || fields == nil {
		return errors.New("无效备份设置")
	}
	fields["allow_lan"] = json.RawMessage("false")
	fields["auto_set_system_proxy"] = json.RawMessage("false")
	fields["tun_on_connect"] = json.RawMessage("false")
	settings, e := a.DB.Settings()
	if e != nil {
		return e
	}
	domains, e := storage.NormalizeAdBlockDomains(settings.AdBlockDomains)
	if e != nil {
		return errors.New("备份自定义拦截域名无效")
	}
	if len(domains) == 0 {
		fields["ad_block_enabled"] = json.RawMessage("false")
	} else {
		v, err := json.Marshal(domains)
		if err != nil {
			return err
		}
		fields["ad_block_domains"] = v
	}
	raw, e := json.Marshal(fields)
	if e != nil {
		return e
	}
	a.DB.SettingsJSON = string(raw)
	return nil
}
