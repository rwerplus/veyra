package daemon

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/core/rulesets"
)

const ruleStorageError = "无法加载内置规则，请检查应用目录和用户数据目录的写入权限及可用空间"

type listCache struct {
	active    atomic.Pointer[rulesets.Collection]
	updating  atomic.Bool
	failure   atomic.Pointer[string]
	refresh   chan struct{}
	connected chan struct{}
}

// Open the complete rule library before serving the first connection. The
// executable may live in a read-only directory (e.g. Program Files).
func (d *Daemon) openRuleSets(ctx context.Context) (string, *rulesets.Collection, error) {
	dir := d.opts.RuleDirectory
	cached, err := rulesets.Bootstrap(ctx, dir)
	if err != nil && ctx.Err() == nil && d.opts.Endpoint.DataDir != "" {
		dir = filepath.Join(d.opts.Endpoint.DataDir, "rulesets", "loyalsoldier")
		cached, err = rulesets.Bootstrap(ctx, dir)
		if err == nil {
			d.appendLog("warn", "routing", "应用目录中的规则库不可用，已改用用户数据目录")
		}
	}
	return dir, cached, err
}

func (d *Daemon) ruleUpdateProxy(ctx context.Context) netip.AddrPort {
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	if !d.engine.Running() {
		return netip.AddrPort{}
	}
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		return netip.AddrPort{}
	}
	ip, err := netip.ParseAddr(s.MixedListenAddr)
	if err != nil || !ip.IsLoopback() || s.MixedPort < 1 || s.MixedPort > 65535 {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(ip, uint16(s.MixedPort))
}

func (d *Daemon) retryRulesOnConnect() {
	select {
	case d.lists.connected <- struct{}{}:
	default:
	}
}

func (d *Daemon) startRuleSets(ctx context.Context) {
	d.runRuleSets(ctx, rulesets.UpdateVia)
}

func (d *Daemon) runRuleSets(ctx context.Context, update func(context.Context, string, netip.AddrPort) (*rulesets.Collection, error)) {
	if d.opts.RuleDirectory == "" {
		return
	}
	d.lists.refresh = make(chan struct{}, 1)
	d.lists.connected = make(chan struct{}, 1)
	dir, cached, err := d.openRuleSets(ctx)
	if err == nil {
		d.lists.active.Store(cached)
		rulesets.CleanOld(dir, cached)
		source := "本地缓存"
		if cached.Bundled {
			source = "内置离线版"
		}
		d.appendLog("info", "routing", fmt.Sprintf("已从%s加载 %d 个规则集", source, len(rulesets.Providers())))
	} else {
		d.appendLog("error", "routing", ruleStorageError)
	}
	d.wg.Go(func() {
		delay := time.Duration(0)
		if cached != nil && !cached.Bundled {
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
			case <-d.lists.connected:
				// An offline attempt may still be running when the user connects.
				// Consume the buffered signal only after that attempt completes.
				if d.lists.failure.Load() == nil || !d.lists.updating.CompareAndSwap(false, true) {
					continue
				}
			case <-d.lists.refresh:
				manual = true
			}
			d.lists.failure.Store(nil)
			previous := d.lists.active.Load()
			proxy := d.ruleUpdateProxy(ctx)
			if proxy.IsValid() {
				d.appendLog("info", "routing", "正在通过当前节点更新本地规则集")
			}
			latest, err := update(ctx, dir, proxy)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				msg := "更新本地规则集失败，请检查网络和目录写入权限"
				if previous != nil && previous.Bundled {
					msg = "暂时无法更新规则，继续使用内置离线版"
				} else if previous != nil {
					msg = "暂时无法更新规则，继续使用上次完整版本"
				}
				d.lists.failure.Store(&msg)
				d.appendLog("warn", "routing", msg+"。"+err.Error())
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
	paths := d.engine.RuleSetPaths()
	if len(paths) != len(rulesets.Providers()) {
		return false
	}
	for tag, path := range paths {
		if !rulesets.Known(tag) || filepath.Join(c.Directory, tag+".srs") != path {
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
		s.Bundled = c.Bundled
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
