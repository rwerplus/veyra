package storage

import (
	"strconv"
	"strings"
)

// EffectiveOutbounds supports the old numeric members format without losing
// the order of the newer heterogeneous outbound list.
func (g PolicyGroup) EffectiveOutbounds() []string {
	if g.Outbounds != nil {
		return append([]string{}, g.Outbounds...)
	}
	out := make([]string, 0, len(g.Members))
	for _, id := range g.Members {
		out = append(out, "profile:"+strconv.FormatInt(id, 10))
	}
	return out
}

func (g PolicyGroup) EffectiveDefault() string {
	if g.DefaultOutbound != "" {
		return g.DefaultOutbound
	}
	// Explicit new documents can use an empty default (= first member).
	if g.Outbounds == nil && g.Selected > 0 {
		return "profile:" + strconv.FormatInt(g.Selected, 10)
	}
	return ""
}

func ProfileTargetID(target string) (int64, bool) {
	if !strings.HasPrefix(target, "profile:") {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(target, "profile:"), 10, 64)
	return id, err == nil && id > 0 && target == "profile:"+strconv.FormatInt(id, 10)
}

// referenced nodes include individual rule targets as well as policy members.
func (p PolicyDocument) ReferencedProfileIDs() map[int64]bool {
	ids := map[int64]bool{}
	for _, g := range p.Groups {
		for _, target := range g.EffectiveOutbounds() {
			if id, ok := ProfileTargetID(target); ok {
				ids[id] = true
			}
		}
	}
	for _, r := range p.Rules {
		if id, ok := ProfileTargetID(r.Target); ok {
			ids[id] = true
		}
	}
	if id, ok := ProfileTargetID(p.DefaultTarget); ok {
		ids[id] = true
	}
	return ids
}

// RuntimeTag is the actual emitted sing-box outbound tag.
func (g PolicyGroup) RuntimeTag() string {
	if g.Tag != "" {
		return g.Tag
	}
	return "policy-" + g.ID
}
