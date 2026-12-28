package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/core/rulesets"
)

type listCache struct {
	active   atomic.Pointer[rulesets.Collection]
	updating atomic.Bool
	failure  atomic.Pointer[string]
	refresh  chan struct{}
}

func (d *Daemon) startRuleSets(ctx context.Context) {
	dir := d.opts.RuleDirectory
	if dir == "" {
		return
	}
	d.lists.refresh = make(chan struct{}, 1)
	cached, err := rulesets.Load(dir)
	if err == nil {
		d.lists.active.Store(cached)
		rulesets.CleanOld(dir, cached)
		d.appendLog("info", "routing", fmt.Sprintf("已从应用目录读取 %d 个本地规则集", len(rulesets.Providers())))
	}
	d.wg.Go(func() {
		delay := time.Duration(0)
		if cached != nil {
			delay = time.Until(time.Unix(cached.Updated, 0).Add(rulesets.Lifetime))
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		for {
			manual := false
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				if !d.lists.updating.CompareAndSwap(false, true) {
					continue
				}
			case <-d.lists.refresh:
				manual = true
			}
			d.lists.failure.Store(nil)
			previous := d.lists.active.Load()
			latest, err := rulesets.Update(ctx, dir)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				msg := "更新本地规则集失败：" + err.Error()
				if previous != nil {
					msg += "。继续使用上次完整版本"
				}
				d.lists.failure.Store(&msg)
				d.appendLog("warn", "routing", msg)
				timer.Reset(30 * time.Minute)
			} else {
				d.lists.active.Store(latest)
				d.appendLog("info", "routing", fmt.Sprintf("已下载并校验 %d 个本地规则集", len(rulesets.Providers())))
				// Background updates never disconnect live traffic. Explicit updates use
				// the existing validated handoff with the old engine available to roll back.
				if manual {
					d.policyMu.Lock()
					if ctx.Err() == nil && d.engine.Running() && builder.PresetLists(d.activeRouting) && !d.appliedLists(latest) {
						d.reloadRunningRoutingRules(ctx, d.activeRouting.ID)
						if !d.appliedLists(latest) {
							msg := "本地规则已更新，内核重载未成功。请查看日志并重新连接。"
							d.lists.failure.Store(&msg)
						}
					}
					d.policyMu.Unlock()
				}
				timer.Reset(rulesets.Lifetime)
			}
			d.lists.updating.Store(false)
			d.emitStatus(ctx)
		}
	})
}

func (d *Daemon) appliedLists(c *rulesets.Collection) bool {
	if c == nil || !d.engine.Running() {
		return false
	}
	var config struct {
		Route struct {
			Sets []struct {
				Path string `json:"path"`
				Tag  string `json:"tag"`
			} `json:"rule_set"`
		} `json:"route"`
	}
	if json.Unmarshal(d.engine.CurrentConfig(), &config) != nil || len(config.Route.Sets) != len(rulesets.Providers()) {
		return false
	}
	for _, set := range config.Route.Sets {
		if !rulesets.Known(set.Tag) || filepath.Join(c.Directory, set.Tag+".srs") != set.Path {
			return false
		}
	}
	return true
}

func (d *Daemon) ruleSetStatus() *api.RuleSetStatus {
	if d.opts.RuleDirectory == "" {
		return nil
	}
	c := d.lists.active.Load()
	s := &api.RuleSetStatus{Directory: d.opts.RuleDirectory, Updating: d.lists.updating.Load()}
	if c != nil {
		s.Directory = c.Directory
		s.Updated = c.Updated
		s.Applied = d.appliedLists(c)
	}
	if err := d.lists.failure.Load(); err != nil {
		s.Error = *err
	}
	for _, p := range rulesets.Providers() {
		s.Lists = append(s.Lists, api.RuleSetInfo{Tag: p.Tag, Label: p.Label, Group: p.Group, Action: p.Action, Count: c.Count(p.Tag)})
	}
	return s
}

func (d *Daemon) handleRuleSets(w http.ResponseWriter, r *http.Request) {
	if d.lists.refresh == nil {
		writeError(w, 503, "当前后台未启用本地规则库")
		return
	}
	switch r.Method {
	case http.MethodPost:
		if !d.lists.updating.CompareAndSwap(false, true) {
			writeError(w, 409, "正在更新规则集")
			return
		}
		d.lists.refresh <- struct{}{}
		writeJSON(w, 202, map[string]bool{"updating": true})
	case http.MethodGet:
		q := r.URL.Query()
		offset, err := strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			writeError(w, 400, "无效的查询位置")
			return
		}
		page, err := d.lists.active.Load().Search(q.Get("tag"), q.Get("query"), offset)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, page)
	default:
		writeError(w, 405, "method not allowed")
	}
}
