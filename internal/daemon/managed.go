package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/manager"
)

func EmbeddedVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/sagernet/sing-box" {
				if dep.Replace != nil {
					return dep.Replace.Version
				}
				return dep.Version
			}
		}
	}
	return "unknown"
}
func configRevision(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func managedKind(k string) bool        { return k == "sing-box" || k == "mihomo" || k == "xray" }
func versionInfo(i manager.Installed) api.ManagedCoreVersion {
	return api.ManagedCoreVersion{Kind: i.Kind, Version: i.Version, Path: i.Path, SHA256: i.SHA256}
}
func managedReq(w http.ResponseWriter, r *http.Request) (api.ManagedCoreRequest, bool) {
	var req api.ManagedCoreRequest
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return req, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || !managedKind(req.Kind) {
		writeError(w, http.StatusBadRequest, "无效内核或配置请求")
		return req, false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeError(w, http.StatusBadRequest, "无效的额外数据")
		return req, false
	}
	return req, true
}
func (d *Daemon) handleManagedCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	out := api.ManagedCoreCatalog{EmbeddedVersion: EmbeddedVersion(), Versions: make([]api.ManagedCoreVersion, 0)}
	for _, kind := range []string{"sing-box", "mihomo", "xray"} {
		items, err := d.cores.List(kind)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		for _, i := range items {
			out.Versions = append(out.Versions, versionInfo(i))
		}
	}
	writeJSON(w, 200, out)
}
func (d *Daemon) handleManagedCheck(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if r.Method != http.MethodGet || !managedKind(kind) {
		writeError(w, 400, "无效内核")
		return
	}
	v, err := d.cores.Check(r.Context(), kind)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, api.ManagedCoreRelease{Kind: v.Kind, Version: v.Version, AssetName: v.AssetName, ReleaseURL: v.ReleaseURL})
}
func (d *Daemon) handleManagedInstall(w http.ResponseWriter, r *http.Request) {
	req, ok := managedReq(w, r)
	if !ok {
		return
	}
	if req.Version == "" {
		writeError(w, 400, "请先检查更新并选定具体版本")
		return
	}
	if req.Config != "" {
		writeError(w, 400, "安装内核不接受配置")
		return
	}
	v, err := d.cores.Install(r.Context(), req.Kind, req.Version)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	d.appendLog("info", "core", "已校验并安装 "+v.Kind+" "+v.Version+"（未自动激活）")
	writeJSON(w, 200, versionInfo(v))
}
func (d *Daemon) nativeConfigPath(kind string) (string, error) {
	if !managedKind(kind) {
		return "", errors.New("无效内核")
	}
	dir := filepath.Join(d.opts.Endpoint.DataDir, "native-configs")
	if err := api.PreparePrivateDir(dir); err != nil {
		return "", err
	}
	return filepath.Join(dir, kind+".conf"), nil
}
func (d *Daemon) readNativeConfig(kind string) (string, error) {
	p, err := d.nativeConfigPath(kind)
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 || st.Size() > 1<<20 {
		return "", errors.New("原生配置文件无效")
	}
	if err = api.SecurePrivateFile(p); err != nil {
		return "", err
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return "", errors.New("读取原生配置失败")
	}
	return string(data), nil
}
func (d *Daemon) writeNativeConfig(kind, raw string) error {
	p, err := d.nativeConfigPath(kind)
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return errors.New("配置超过 1 MiB")
	}
	if err = api.SecurePrivateFile(p); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".native-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = api.SecurePrivateFile(tmp); err == nil {
		_, err = f.WriteString(raw)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
func (d *Daemon) handleManagedConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		kind := r.URL.Query().Get("kind")
		raw, err := d.readNativeConfig(kind)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, api.ManagedCoreConfig{Kind: kind, Config: raw, Revision: configRevision([]byte(raw))})
		return
	}
	req, ok := managedReq(w, r)
	if !ok {
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if err := d.ensureBackupRecovered(r.Context()); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	saved, err := d.readNativeConfig(req.Kind)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if req.ExpectedRevision == "" || req.ExpectedRevision != configRevision([]byte(saved)) {
		writeError(w, 409, "原生配置已变化，请重新读取再编辑")
		return
	}
	v, err := d.cores.Resolve(req.Kind, req.Version)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	settings, err := d.repo.LoadSettings(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if err = d.external.Check(r.Context(), v, []byte(req.Config), settings.MixedPort); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if err = d.writeNativeConfig(req.Kind, req.Config); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (d *Daemon) handleManagedStart(w http.ResponseWriter, r *http.Request) {
	req, ok := managedReq(w, r)
	if !ok {
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	ctx := r.Context()
	if err := d.ensureBackupRecovered(ctx); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	if d.engine.Running() || d.tunSession != nil {
		writeError(w, 409, "请先断开内嵌 sing-box 并核实 TUN 路由恢复，再启动独立内核")
		return
	}
	v, err := d.cores.Resolve(req.Kind, req.Version)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	raw, err := d.readNativeConfig(req.Kind)
	if err != nil || strings.TrimSpace(raw) == "" {
		writeError(w, 400, "请先编辑、校验并保存此内核的原生配置")
		return
	}
	if req.ExpectedRevision != "" && req.ExpectedRevision != configRevision([]byte(raw)) {
		writeError(w, 409, "已保存的原生配置已变化，请重新读取后再启动")
		return
	}
	if req.Config != "" {
		writeError(w, 400, "请通过原生配置保存接口校验配置后再启动")
		return
	}
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if settings.AllowLAN || settings.AdBlockEnabled {
		writeError(w, 409, "独立内核不使用 Velora 内嵌的局域网及广告域名设置；请在连接设置关闭后启动，并在原生配置中定义相应功能")
		return
	}
	// Do not strand OS traffic during replacement; no auto system proxy is
	// enabled by selecting or installing a core. Explicit toggle after readiness.
	if err = d.sysproxy.Restore(); err != nil {
		writeError(w, 409, "恢复系统代理失败，未切换核心")
		return
	}
	if err = d.external.Start(ctx, v, []byte(raw), settings.MixedPort); err != nil {
		d.emitStatus(ctx)
		writeError(w, 500, err.Error())
		return
	}
	d.mu.Lock()
	d.activeProfile = nil
	d.activeRouting = nil
	d.lastUpBytes = 0
	d.lastDownBytes = 0
	d.upRateBps = 0
	d.downRateBps = 0
	d.mu.Unlock()
	d.appendLog("info", "core", fmt.Sprintf("独立核心 %s %s 已确认启动", v.Kind, v.Version))
	d.emitStatus(ctx)
	writeJSON(w, 200, d.currentStatus(ctx))
}
func (d *Daemon) handleManagedMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if dec.Decode(&req) != nil || (req.Mode != "rule" && req.Mode != "global" && req.Mode != "direct") {
		writeError(w, 400, "无效模式")
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if !d.external.State().Running {
		writeError(w, 409, "独立内核未运行")
		return
	}
	if err := d.external.Mode(r.Context(), req.Mode); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	d.emitStatus(r.Context())
	writeJSON(w, 200, d.currentStatus(r.Context()))
}
func (d *Daemon) externalExited() {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	st := d.external.State()
	if st.Kind == "" || st.Running {
		return
	}
	if err := d.sysproxy.Restore(); err != nil {
		d.appendLog("error", "core", "独立核心意外退出，且系统代理恢复失败，请立即检查系统代理")
	} else {
		d.appendLog("error", "core", "独立核心意外退出；已尝试恢复系统代理")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d.emitStatus(ctx)
}
