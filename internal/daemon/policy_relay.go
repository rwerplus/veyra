package daemon

import (
	"context"
	"errors"
	"fmt"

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

func (rs policyRelays) stopExcept(keep policyRelays) error {
	var err error
	for id, r := range rs {
		if keep[id].supervisor != r.supervisor {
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
			err = previous.stopExcept(next)
		} else {
			err = next.stopExcept(previous)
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
	for i, n := range profiles {
		if !refs[n.ID] || !xray.UsesRelay(n, s.XrayInterface) {
			continue
		}
		port := 1 // validation-only value while the engine is stopped
		if live {
			if d.tunSession != nil {
				if reason := xrayTUNBlock(&n, s.XrayInterface); reason != "" {
					return fail(errors.New(reason))
				}
			}
			old := previous[n.ID]
			relay := old.supervisor
			if relay == nil || !relay.State().Running || old.profile.ConfigJSON != n.ConfigJSON || old.profile.Address != n.Address || old.profile.Port != n.Port || old.profile.Protocol != n.Protocol || relay.ProfileInterface() != s.XrayInterface {
				var err error
				relay, err = d.startXrayRelay(ctx, n, s, d.profileXrayExited)
				if err != nil {
					return fail(fmt.Errorf("代理组节点 #%d 启动失败，%w", n.ID, err))
				}
			}
			next[n.ID] = policyRelay{n, relay}
			port = relay.State().Port
		} else if _, err := xray.BuildProfile(n); err != nil {
			return fail(err)
		}
		effective[i] = storage.Profile{ID: n.ID, Name: n.Name, Protocol: "socks", Address: "127.0.0.1", Port: port, ConfigJSON: "{}"}
	}
	if !next.running() {
		return fail(errors.New("代理组传输已停止"))
	}
	return effective, finish, nil
}
