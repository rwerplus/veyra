package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/drivers/mihomo"
	"veyra/internal/core/singbox"
)

// Only an actual active Mihomo connection can seed a native rule. The server
// derives match values from the core's live metadata; an arbitrary UI string
// can neither manufacture a rule nor widen an address match.
func nativeRuleMatch(c singbox.ActiveConnection, kind string) (string, error) {
	switch kind {
	case "process_path":
		if c.ProcessPath != "" {
			return c.ProcessPath, nil
		}
	case "process_name":
		if c.ProcessName != "" {
			return c.ProcessName, nil
		}
	case "domain":
		if c.Domain != "" {
			return c.Domain, nil
		}
	case "ip_cidr":
		ip, e := netip.ParseAddr(c.DestinationIP)
		if e == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			return netip.PrefixFrom(ip, ip.BitLen()).String(), nil
		}
	}
	return "", errors.New("当前连接没有对应的真实匹配信息")
}

func (d *Daemon) handleManagedRules(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	ctx := r.Context()
	st, raw := d.external.CurrentConfig()
	if !st.Running || st.Kind != "mihomo" || st.Mode != "rule" {
		writeError(w, 409, "请在 Mihomo 规则模式下操作原生分流")
		return
	}
	saved, e := d.readNativeConfig("mihomo")
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	if !bytes.Equal([]byte(saved), raw) {
		writeError(w, 409, "原生配置存在尚未应用的修改，请先校验并启动该配置")
		return
	}
	revision := configRevision(raw)
	if r.Method == http.MethodGet {
		targets, e := mihomo.RuleTargets(raw)
		if e != nil {
			writeError(w, 400, e.Error())
			return
		}
		groups, e := mihomo.RuleGroupNames(raw)
		if e != nil {
			writeError(w, 400, e.Error())
			return
		}
		writeJSON(w, 200, api.NativeRuleTargets{Revision: revision, Targets: targets, Groups: groups})
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	var req api.NativeRuleRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || req.Revision != revision || req.ConnectionID == "" || dec.Decode(new(any)) != io.EOF {
		writeError(w, 409, "分流请求无效或配置已变化，请重新选择连接")
		return
	}
	rows, e := d.external.Connections(ctx)
	if e != nil {
		writeError(w, 502, e.Error())
		return
	}
	var selected *singbox.ActiveConnection
	for _, c := range rows {
		if c.ID == req.ConnectionID {
			v := c
			selected = &v
			break
		}
	}
	if selected == nil {
		writeError(w, 409, "连接已结束，请重新选择活跃连接")
		return
	}
	match, e := nativeRuleMatch(*selected, req.Kind)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	next, e := mihomo.AssignRule(raw, req.Kind, match, req.Target)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	info, e := d.cores.Resolve(st.Kind, st.Version)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	// Preflight before touching the OS proxy or active process. The supervisor
	// checks again on Start, and has its own startup rollback.
	if e = d.external.Check(ctx, info, next, st.Port); e != nil {
		writeError(w, 400, e.Error())
		return
	}
	owned := d.sysproxy.Current()
	if e = d.sysproxy.Restore(); e != nil {
		writeError(w, 409, "恢复系统代理失败，原生分流未应用")
		return
	}
	// Preserve the prior owned system proxy only after the chosen/restored
	// process and its mode are confirmed; never point OS traffic at a failed core.
	restoreProxy := func() error {
		now := d.external.State()
		if owned.Enabled && now.Running && now.Kind == st.Kind && now.Port == st.Port {
			settings, err := d.repo.LoadSettings(context.Background())
			if err != nil {
				return errors.New("无法读取验证配置")
			}
			verify, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			return d.applyVerifiedSystemProxy(verify, settings, owned)
		}
		return nil
	}
	ensureRule := func(c context.Context) error {
		n := d.external.State()
		if !n.Running || n.Kind != "mihomo" {
			return errors.New("无法确认 Mihomo 仍运行")
		}
		if n.Mode == "rule" {
			return nil
		}
		return d.external.Mode(c, "rule")
	}
	resetRates := func() {
		d.mu.Lock()
		d.lastUpBytes = 0
		d.lastDownBytes = 0
		d.upRateBps = 0
		d.downRateBps = 0
		d.mu.Unlock()
	}
	rollback := func() error {
		c, cancel := context.WithTimeout(context.Background(), 70*time.Second)
		defer cancel()
		now, actual := d.external.CurrentConfig()
		if !now.Running || !bytes.Equal(actual, raw) {
			if e := d.external.Start(c, info, raw, st.Port); e != nil {
				return e
			}
		}
		return ensureRule(c)
	}
	if e = d.external.Start(ctx, info, next, st.Port); e == nil {
		e = ensureRule(ctx)
	}
	if e != nil {
		re := rollback()
		if re == nil {
			re = restoreProxy()
		}
		resetRates()
		d.emitStatus(ctx)
		if re != nil {
			writeError(w, 500, fmt.Sprintf("新规则应用失败，恢复未确认：%v / %v", e, re))
			return
		}
		writeError(w, 500, "新规则应用失败，已恢复原运行配置")
		return
	}
	if e = d.writeNativeConfig(st.Kind, string(next)); e != nil {
		re := rollback()
		if re == nil {
			re = restoreProxy()
		}
		resetRates()
		d.emitStatus(ctx)
		if re != nil {
			writeError(w, 500, fmt.Sprintf("保存失败且恢复未确认：%v / %v", e, re))
			return
		}
		writeError(w, 500, "无法保存原生分流，已恢复原运行配置")
		return
	}
	resetRates()
	if e = restoreProxy(); e != nil {
		d.emitStatus(ctx)
		writeError(w, 500, "原生规则已生效，但系统代理恢复失败，请检查系统代理")
		return
	}
	d.appendLog("info", "core", "Mihomo 原生分流规则已校验、重启应用并保存")
	d.emitStatus(ctx)
	writeJSON(w, 200, d.currentStatus(ctx))
}
