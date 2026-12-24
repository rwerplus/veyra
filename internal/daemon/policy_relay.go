package daemon

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"veyra/internal/core/drivers/xray"
	"veyra/internal/core/external"
	"veyra/internal/storage"
)

// Group members use separate, supervised loopback relays. References across
// multiple groups share one relay per profile. policyMu owns all transitions.
type policyRelay struct {
	profile    storage.Profile
	supervisor *external.Supervisor
}
type policyRelays map[int64]policyRelay

// The active profile and a group may reference the same session. Keep the
// original owner alive until the new profile and policy pass verification.
func (r policyRelay) reusable(n storage.Profile, iface string) *external.Supervisor {
	old := r.profile
	if r.supervisor == nil || old.ID != n.ID || old.ConfigJSON != n.ConfigJSON || old.Address != n.Address ||
		old.Port != n.Port || old.Protocol != n.Protocol || r.supervisor.ProfileInterface() != iface || !r.supervisor.State().Running {
		return nil
	}
	return r.supervisor
}

func (d *Daemon) primaryRelay() policyRelay {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.activeProfile == nil {
		return policyRelay{}
	}
	return policyRelay{*d.activeProfile, d.profileXray}
}

func (rs policyRelays) owns(s *external.Supervisor) bool {
	for _, r := range rs {
		if r.supervisor == s {
			return true
		}
	}
	return false
}

func (rs policyRelays) stopExcept(keep policyRelays, primary *external.Supervisor) error {
	var err error
	for id, r := range rs {
		if keep[id].supervisor != r.supervisor && r.supervisor != primary {
			err = errors.Join(err, r.supervisor.Stop())
		}
	}
	return err
}
func (rs policyRelays) running() bool {
	for _, r := range rs {
		if !r.supervisor.State().Running {
			return false
		}
	}
	return true
}
func (rs policyRelays) tunBlock() string {
	for _, r := range rs {
		if reason := xrayTUNBlock(&r.profile, r.supervisor.ProfileInterface()); reason != "" {
			return "代理组成员需要单独检查。" + reason
		}
	}
	return ""
}

// Transient profiles never enter SQLite, export or a policy document. Keep
// previous relays through verification and through policy persistence rollback.
func (d *Daemon) stageMembers(ctx context.Context, s storage.GlobalSettings, p storage.PolicyDocument, profiles []storage.Profile, live bool) ([]storage.Profile, func(bool), error) {
	return d.stageWithPrimary(ctx, s, p, profiles, live, d.primaryRelay())
}

func (d *Daemon) stageWithPrimary(ctx context.Context, s storage.GlobalSettings, p storage.PolicyDocument, profiles []storage.Profile, live bool, primary policyRelay) ([]storage.Profile, func(bool), error) {
	oldPrimary := d.primaryRelay()
	refs := p.ReferencedProfileIDs()
	effective := append([]storage.Profile(nil), profiles...)
	next := policyRelays{}
	previous := d.policyXrays
	finished := false
	finish := func(commit bool) {
		if finished {
			return
		}
		finished = true
		var err error
		if commit {
			d.mu.Lock()
			d.policyXrays = next
			d.mu.Unlock()
			err = previous.stopExcept(next, primary.supervisor)
		} else {
			err = next.stopExcept(previous, oldPrimary.supervisor)
		}
		if err != nil {
			d.appendLog("error", "core", "代理组旧传输进程未确认停止")
		}
	}
	fail := func(e error) ([]storage.Profile, func(bool), error) { finish(false); return nil, nil, e }
	count := 0
	for _, n := range profiles {
		if refs[n.ID] && xray.UsesRelay(n, s.XrayInterface) {
			count++
		}
	}
	// Each native core owns a process. Reject oversized drafts before launching any.
	if count > 8 {
		return fail(errors.New("代理组和分流规则最多同时引用 8 个独立 Xray 节点，请精简成员"))
	}
	// Validate all members before starting new processes. Stage independent
	// listeners in a bounded pool; only this goroutine commits or retires them.
	type job struct {
		index int
		relay *external.Supervisor
		err   error
	}
	jobs := make([]job, 0, count)
	for i, n := range profiles {
		if !refs[n.ID] || !xray.UsesRelay(n, s.XrayInterface) {
			continue
		}
		if !live {
			if _, err := xray.BuildProfile(n); err != nil {
				return fail(err)
			}
		} else if d.tunSession != nil {
			if reason := xrayTUNBlock(&n, s.XrayInterface); reason != "" {
				return fail(errors.New(reason))
			}
		}
		jobs = append(jobs, job{index: i})
	}
	if live {
		var wg sync.WaitGroup
		slots := make(chan struct{}, 3)
		for i := range jobs {
			j := &jobs[i]
			n := profiles[j.index]
			for _, candidate := range []policyRelay{primary, previous[n.ID], oldPrimary} {
				if j.relay = candidate.reusable(n, s.XrayInterface); j.relay != nil {
					break
				}
			}
			if j.relay != nil {
				continue
			}
			wg.Go(func() {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-ctx.Done():
					j.err = ctx.Err()
					return
				}
				j.relay, j.err = d.startXrayRelay(ctx, n, s, d.profileXrayExited)
			})
		}
		wg.Wait()
	}
	var failure error
	for _, j := range jobs {
		n := profiles[j.index]
		port := 1
		if live {
			if j.err != nil {
				if failure == nil {
					failure = fmt.Errorf("代理组节点 #%d 启动失败，%w", n.ID, j.err)
				}
				continue
			}
			// The current primary owns its own stop/rollback. Other members are
			// group-owned, including a previous primary moving back into a group.
			if j.relay != primary.supervisor {
				next[n.ID] = policyRelay{n, j.relay}
			}
			port = j.relay.State().Port
		}
		effective[j.index] = storage.Profile{ID: n.ID, Name: n.Name, Protocol: "socks", Address: "127.0.0.1", Port: port, ConfigJSON: "{}"}
	}
	if failure != nil {
		return fail(failure)
	}
	if !next.running() {
		return fail(errors.New("代理组传输已停止"))
	}
	return effective, finish, nil
}
