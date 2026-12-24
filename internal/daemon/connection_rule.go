package daemon

import (
	"errors"
	"strconv"
	"strings"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/storage"
)

// Called under policyMu. The GUI can choose the dimension and target, never the
// match text. Keep the existing policy transaction, checks and rollback path.
func (d *Daemon) connectionPolicy(old storage.PolicyDocument, req api.NativeRuleRequest) (storage.PolicyDocument, error) {
	if d.external.State().Kind != "" || !d.engine.Running() || d.activeProfile == nil || !builder.IsRuleMode(d.activeRouting) {
		return old, errors.New("请切换到规则模式，再为活跃连接分流")
	}
	if req.Revision != strconv.FormatInt(old.Revision, 10) {
		return old, errors.New("代理组或规则已更新，请重新选择连接")
	}
	for _, row := range d.engine.Connections() {
		if req.ConnectionID == "" || row.ID != req.ConnectionID {
			continue
		}
		value, err := nativeRuleMatch(row, req.Kind)
		if err != nil {
			return old, err
		}
		if req.Kind == "domain" {
			value = strings.ToLower(strings.TrimSuffix(value, "."))
		}
		next := old.Clone()
		next.Rules = []storage.PolicyRule{{Kind: req.Kind, Value: value, Target: req.Target}}
		for _, r := range old.Rules {
			if r.Kind != req.Kind || r.Value != value {
				next.Rules = append(next.Rules, r)
			}
		}
		return next, nil
	}
	return old, errors.New("连接已结束，请重新选择活跃连接")
}
