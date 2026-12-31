package storage

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
)

const policySettingsKey = "proxy_policy_v1"

// PolicyGroup is an outgoing policy, independent of a subscription's inventory
// group. Members reference stable profile IDs; a profile may belong to many
// policy groups.
type PolicyGroup struct {
	ID                           string   `json:"id"`
	Name                         string   `json:"name"`
	Tag                          string   `json:"tag,omitempty"`
	Type                         string   `json:"type"` // selector | urltest
	Members                      []int64  `json:"members"`
	Selected                     int64    `json:"selected,omitempty"`         // legacy selector default
	Outbounds                    []string `json:"outbounds,omitempty"`        // ordered stable outbound references
	DefaultOutbound              string   `json:"default_outbound,omitempty"` // selector, empty = first
	InterruptExistingConnections bool     `json:"interrupt_exist_connections"`
	URL                          string   `json:"url,omitempty"` // urltest
	Interval                     string   `json:"interval,omitempty"`
	Tolerance                    *uint16  `json:"tolerance,omitempty"`
	IdleTimeout                  string   `json:"idle_timeout,omitempty"`
}

type PolicyRule struct {
	Kind   string `json:"kind"` // domain | domain_suffix | ip_cidr | process_name
	Value  string `json:"value"`
	Target string `json:"target"` // proxy | direct | block | group:<id>
}

// PolicyDocument is a separately persisted, revisioned local overlay. Rules
// are prepended in explicit order, without rewriting subscription contents.
type PolicyDocument struct {
	Revision      int64             `json:"revision"`
	Groups        []PolicyGroup     `json:"groups"`
	Rules         []PolicyRule      `json:"rules"`
	Steam         map[string]string `json:"steam,omitempty"`
	DefaultTarget string            `json:"default_target,omitempty"`
}

func (p PolicyDocument) Clone() PolicyDocument {
	out := p
	out.Steam = maps.Clone(p.Steam)
	out.Groups = append([]PolicyGroup{}, p.Groups...)
	for i := range out.Groups {
		out.Groups[i].Members = append([]int64{}, p.Groups[i].Members...)
		if p.Groups[i].Outbounds != nil {
			out.Groups[i].Outbounds = append([]string{}, p.Groups[i].Outbounds...)
		}
		if p.Groups[i].Tolerance != nil {
			v := *p.Groups[i].Tolerance
			out.Groups[i].Tolerance = &v
		}
	}
	out.Rules = append([]PolicyRule{}, p.Rules...)
	return out
}

func (r *Repository) LoadPolicy(ctx context.Context) (PolicyDocument, error) {
	p := PolicyDocument{Groups: []PolicyGroup{}, Rules: []PolicyRule{}}
	raw, err := r.GetSettingRaw(ctx, policySettingsKey)
	if errors.Is(err, ErrNotFound) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(raw), &p)
	return p, err
}

func (r *Repository) SavePolicy(ctx context.Context, p PolicyDocument) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return r.SetSettingRaw(ctx, policySettingsKey, string(raw))
}
