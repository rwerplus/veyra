package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"veyra/internal/core/builder"
	"veyra/internal/storage"
)

// policyMu serializes the candidate, the live handoff and the final DB write.
// A no-op or an inactive profile still needs to persist the requested change.
func (d *Daemon) applyRouting(ctx context.Context, rid int64, rules []storage.RoutingRule, save func() error) error {
	rp, err := d.repo.GetRoutingProfile(ctx, rid)
	if err != nil {
		return errors.New("路由方案不存在")
	}
	if !builder.IsRuleMode(rp) {
		return errors.New("请在白名单规则模式编辑分流")
	}
	policy, profiles, err := d.readPolicyInput(ctx)
	if err != nil {
		return err
	}
	lists := d.lists.active.Load()
	if d.opts.RuleDirectory != "" && builder.PresetLists(rp) && lists == nil {
		return errors.New(ruleStorageError)
	}
	if _, err = builder.RoutingLists(rp, rules, policy, lists); err != nil {
		return err
	}
	d.mu.RLock()
	active, route := d.activeProfile, d.activeRouting
	d.mu.RUnlock()
	if !d.engine.Running() || active == nil || route == nil || route.ID != rid || d.external.State().Kind != "" {
		return save()
	}
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		return err
	}
	profiles, finish, err := d.stageMembers(ctx, s, policy, profiles, true)
	if err != nil {
		return err
	}
	defer finish(false)
	raw, err := buildWithTransport(builder.BuildInput{Profile: active, RoutingProfile: rp, RoutingRules: rules, RuleSets: lists, Policy: policy, PolicyProfiles: profiles, Settings: s}, d.profileXray)
	if err != nil {
		return errors.New("无法生成候选配置，未保存")
	}
	committed := false
	persist := func() error {
		if committed {
			return nil
		}
		if err := save(); err != nil {
			return fmt.Errorf("路由写入失败：%w", err)
		}
		committed = true
		return nil
	}
	if _, err = d.activateEmbedded(ctx, active, rp, s, activationMode{preserveProxy: true, persistRules: persist}, raw, d.profileXray, finish); err != nil {
		return err
	}
	if err = persist(); err != nil {
		return err
	}
	d.emitStatus(ctx)
	return nil
}

func (d *Daemon) reloadRunningRoutingRules(ctx context.Context, rid int64) {
	if rid == 0 {
		d.mu.RLock()
		if d.activeRouting != nil {
			rid = d.activeRouting.ID
		}
		d.mu.RUnlock()
	}
	rules, err := d.repo.ListRoutingRules(ctx, rid)
	if err == nil {
		err = d.applyRouting(ctx, rid, rules, func() error { return nil })
	}
	if err != nil {
		d.appendLog("error", "routing", "运行中路由未能更新，请检查当前连接")
	}
}
func (d *Daemon) editableRules(ctx context.Context, rid int64) ([]storage.RoutingRule, error) {
	rules, err := d.repo.ListRoutingRules(ctx, rid)
	if err != nil {
		return nil, err
	}
	if d.opts.RuleDirectory != "" {
		rp, e := d.repo.GetRoutingProfile(ctx, rid)
		if e != nil {
			return nil, e
		}
		if builder.PresetLists(rp) {
			rules = storage.UserRoutingRules(rules)
		}
	}
	return rules, nil
}
func (d *Daemon) handleRoutingRules(w http.ResponseWriter, r *http.Request) {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	ctx := r.Context()
	rid, _ := strconv.ParseInt(r.URL.Query().Get("routing_profile_id"), 10, 64)
	var change storage.RoutingRule
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if json.NewDecoder(r.Body).Decode(&change) != nil {
			writeError(w, 400, "无效的规则")
			return
		}
		rid = change.RoutingProfileID
		change.Name = strings.TrimSpace(change.Name)
		if change.Action == "" {
			change.Action = "proxy"
		}
		if change.Name == "" || change.ID < 0 || (change.Action != "direct" && change.Action != "proxy" && change.Action != "block" && change.Action != "reject") {
			writeError(w, 400, "规则名称或出口无效")
			return
		}
		if change.Enabled || change.ID == 0 {
			if _, err := builder.ValidatedConditions(change); err != nil {
				writeError(w, 400, err.Error())
				return
			}
		}
	case http.MethodDelete:
		id, e := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if e != nil || id <= 0 {
			writeError(w, 400, "规则编号无效")
			return
		}
		change.ID = id
		rid, e = d.repo.RoutingRuleOwner(ctx, id)
		if e != nil {
			writeError(w, 404, "未找到规则")
			return
		}
	default:
		writeError(w, 405, "method not allowed")
		return
	}
	if rid <= 0 {
		s, err := d.repo.LoadSettings(ctx)
		if err != nil {
			writeError(w, 500, "读取路由失败")
			return
		}
		rid = s.ActiveRoutingID
	}
	rules, err := d.editableRules(ctx, rid)
	if err != nil {
		writeError(w, 400, "读取路由规则失败")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, rules)
		return
	}
	change.RoutingProfileID = rid
	var save func() error
	if change.ID == 0 {
		rules = append(rules, change)
		save = func() error { _, e := d.repo.CreateRoutingRule(ctx, &change); return e }
	} else {
		for i, v := range rules {
			if v.ID != change.ID {
				continue
			}
			if r.Method == http.MethodDelete {
				rules = append(rules[:i], rules[i+1:]...)
				save = func() error { return d.repo.DeleteRoutingRule(ctx, change.ID) }
			} else {
				rules[i] = change
				save = func() error { return d.repo.UpdateRoutingRule(ctx, &change) }
			}
			break
		}
	}
	if save == nil {
		writeError(w, 409, "规则已变化，请刷新")
		return
	}
	sort.SliceStable(rules, func(i, j int) bool {
		a, b := rules[i], rules[j]
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		return a.ID != 0 && (b.ID == 0 || a.ID < b.ID)
	})
	if err = d.applyRouting(ctx, rid, rules, save); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	if r.Method == http.MethodDelete {
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, 200, change)
}
func (d *Daemon) handleRoutingOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	var req struct {
		Profile int64
		IDs     []int64
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.IDs) == 0 {
		writeError(w, 400, "排序参数无效")
		return
	}
	ctx := r.Context()
	rules, err := d.editableRules(ctx, req.Profile)
	if err != nil || len(req.IDs) != len(rules) {
		writeError(w, 409, "规则数量已变化")
		return
	}
	byID := map[int64]storage.RoutingRule{}
	for _, rule := range rules {
		byID[rule.ID] = rule
	}
	for i, id := range req.IDs {
		rule, ok := byID[id]
		if !ok {
			writeError(w, 409, "规则已变化")
			return
		}
		delete(byID, id)
		rule.SortOrder = i
		rules[i] = rule
	}
	if err = d.applyRouting(ctx, req.Profile, rules, func() error { return d.repo.ReorderRoutingRules(ctx, req.Profile, req.IDs) }); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
