package builder

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"veyra/internal/core/rulesets"
	"veyra/internal/storage"
)

// Generated lists follow the user's ordered overrides. They are not inserted
// into SQLite, so existing profiles and priorities survive rule updates.
func PresetLists(rp *storage.RoutingProfile) bool {
	return rp != nil && rp.IsPreset && rp.Name == "绕过中国大陆"
}

func ProviderTarget(p rulesets.Provider, policy storage.PolicyDocument) string {
	if p.Group != "" {
		for _, g := range policy.Groups {
			if g.ID == "velora-"+p.Group {
				return "group:" + g.ID
			}
		}
	}
	return p.Action
}

func RoutingLists(rp *storage.RoutingProfile, rules []storage.RoutingRule, policy storage.PolicyDocument, lists *rulesets.Collection) ([]storage.RoutingRule, error) {
	if !IsRuleMode(rp) {
		return nil, nil
	}
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		c, err := ValidatedConditions(r)
		if err != nil {
			return nil, fmt.Errorf("规则 %q：%w", r.Name, err)
		}
		for _, tag := range c.RuleSets {
			if !rulesets.Known(tag) || lists.Count(tag) == 0 {
				return nil, fmt.Errorf("规则集 %q 不存在或尚未下载", tag)
			}
		}
	}
	if !PresetLists(rp) {
		return rules, nil
	}
	if err := validateSteamChoices(policy.Steam); err != nil {
		return nil, err
	}
	result, legacy := storage.SplitRoutingRules(rules)
	for _, g := range SteamGroups() {
		cond, _ := json.Marshal(storage.RoutingConditions{Domains: g.Domains, DomainSuffixes: g.DomainSuffixes})
		action := nonEmpty(policy.Steam[g.ID], g.DefaultOutbound)
		result = append(result, storage.RoutingRule{Enabled: true, Name: g.Name, ConditionsJSON: string(cond), Action: action})
	}
	if lists == nil {
		return append(result, legacy...), nil
	}
	for _, p := range rulesets.Providers() {
		if p.Tag == "private" {
			local, _ := json.Marshal(storage.RoutingConditions{Domains: []string{"clash.razord.top", "yacd.haishan.me"}})
			result = append(result, storage.RoutingRule{Enabled: true, Name: "本地控制台", ConditionsJSON: string(local), Action: "direct"})
		}
		cond, _ := json.Marshal(storage.RoutingConditions{RuleSets: []string{p.Tag}})
		result = append(result, storage.RoutingRule{Enabled: true, Name: p.Label + " · " + p.Tag, ConditionsJSON: string(cond), Action: ProviderTarget(p, policy)})
	}
	return result, nil
}

func localLists(lists *rulesets.Collection, used map[string]bool) []any {
	var refs []any
	for _, p := range rulesets.Providers() {
		if used[p.Tag] {
			refs = append(refs, map[string]any{"type": "local", "format": "binary", "tag": p.Tag, "path": filepath.Join(lists.Directory, p.Tag+".srs")})
		}
	}
	return refs
}
