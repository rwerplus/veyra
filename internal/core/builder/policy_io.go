package builder

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"veyra/internal/storage"
)

// Strict decoding is intentional: importing a format with fields this core
// cannot honor must fail rather than quietly remove the user's configuration.
func decodeStrict(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("仅支持单个 JSON 值")
	}
	return nil
}

type singGroupJSON struct {
	Type        string   `json:"type"`
	Tag         string   `json:"tag"`
	Outbounds   []string `json:"outbounds"`
	Default     string   `json:"default,omitempty"`
	Interrupt   bool     `json:"interrupt_exist_connections,omitempty"`
	URL         string   `json:"url,omitempty"`
	Interval    string   `json:"interval,omitempty"`
	Tolerance   *uint16  `json:"tolerance,omitempty"`
	IdleTimeout string   `json:"idle_timeout,omitempty"`
}

// ImportPolicyJSON returns a detached, validated draft. Veyra documents replace
// the policy after confirmation; native sing-box group JSON merges by tag.
// It cannot import arbitrary non-group outbound configurations as groups.
func ImportPolicyJSON(raw []byte, current storage.PolicyDocument, nodes []storage.Profile) (storage.PolicyDocument, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 1<<20 {
		return current, fmt.Errorf("JSON 为空或超过 1 MiB")
	}
	var shape any
	if err := json.Unmarshal(raw, &shape); err != nil {
		return current, err
	}
	var groups []singGroupJSON
	if obj, ok := shape.(map[string]any); ok {
		if _, ok := obj["groups"]; ok {
			var next storage.PolicyDocument
			if err := decodeStrict(raw, &next); err != nil {
				return current, err
			}
			next.Revision = current.Revision
			return ValidatePolicy(next, nodes)
		}
		if _, hasType := obj["type"]; hasType {
			var g singGroupJSON
			if err := decodeStrict(raw, &g); err != nil {
				return current, err
			}
			groups = []singGroupJSON{g}
		} else {
			var envelope struct {
				Outbounds []singGroupJSON `json:"outbounds"`
			}
			if err := decodeStrict(raw, &envelope); err != nil {
				return current, err
			}
			groups = envelope.Outbounds
		}
	} else if _, ok := shape.([]any); ok {
		if err := decodeStrict(raw, &groups); err != nil {
			return current, err
		}
	} else {
		return current, fmt.Errorf("需要 Velora 配置对象、sing-box 代理组对象或代理组数组")
	}
	if len(groups) == 0 {
		return current, fmt.Errorf("未找到可导入的代理组")
	}
	next := current.Clone()
	tagToID := map[string]string{}
	for _, g := range current.Groups {
		tagToID[g.RuntimeTag()] = g.ID
	}
	seen := map[string]bool{}
	for _, g := range groups {
		if g.Type != "selector" && g.Type != "urltest" {
			return current, fmt.Errorf("不支持的代理组类型 %q：仅 selector/urltest", g.Type)
		}
		if strings.TrimSpace(g.Tag) == "" || seen[g.Tag] {
			return current, fmt.Errorf("代理组 tag 为空或重复")
		}
		seen[g.Tag] = true
		if _, ok := tagToID[g.Tag]; !ok {
			hash := sha256.Sum256([]byte(g.Tag))
			tagToID[g.Tag] = fmt.Sprintf("g-%x", hash[:12])
		}
	}
	ref := func(tag string) (string, error) {
		if tag == "proxy" || tag == "direct" {
			return tag, nil
		}
		if id, ok := tagToID[tag]; ok {
			return "group:" + id, nil
		}
		var matched []int64
		for _, n := range nodes {
			if nodeTag(n.ID) == tag || n.Name == tag {
				matched = append(matched, n.ID)
			}
		}
		if len(matched) != 1 {
			return "", fmt.Errorf("出站 %q 未找到唯一的本地节点/代理组；请先导入对应节点", tag)
		}
		return fmt.Sprintf("profile:%d", matched[0]), nil
	}
	for _, g := range groups {
		out := []string{}
		for _, tag := range g.Outbounds {
			target, err := ref(tag)
			if err != nil {
				return current, err
			}
			out = append(out, target)
		}
		def := ""
		if g.Default != "" {
			var err error
			def, err = ref(g.Default)
			if err != nil {
				return current, err
			}
		}
		id := tagToID[g.Tag]
		name := g.Tag
		for _, existing := range next.Groups {
			if existing.ID == id {
				name = existing.Name
				break
			}
		}
		item := storage.PolicyGroup{ID: id, Name: name, Tag: g.Tag, Type: g.Type, Outbounds: out, DefaultOutbound: def, InterruptExistingConnections: g.Interrupt, URL: g.URL, Interval: g.Interval, Tolerance: g.Tolerance, IdleTimeout: g.IdleTimeout}
		replaced := false
		for i := range next.Groups {
			if next.Groups[i].ID == id {
				next.Groups[i] = item
				replaced = true
				break
			}
		}
		if !replaced {
			next.Groups = append(next.Groups, item)
		}
	}
	next.Revision = current.Revision
	return ValidatePolicy(next, nodes)
}

// ExportGroupJSON contains only native group definitions, not node credentials.
// Export a full Veyra policy document separately for rules and display names.
func ExportGroupJSON(p storage.PolicyDocument, nodes []storage.Profile) ([]byte, error) {
	p, err := ValidatePolicy(p, nodes)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, g := range p.Groups {
		items = append(items, compileGroupOutbound(p, g))
	}
	return json.MarshalIndent(items, "", "  ")
}
