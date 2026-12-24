package mihomo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Only the bundled rule collections are supported. No custom hosts, local
// files, request headers, update commands or provider proxy settings.
func builtinProviders(n *yaml.Node) (map[string]bool, error) {
	names := map[string]bool{}
	if n == nil {
		return names, nil
	}
	invalid := errors.New("仅支持内置 Loyalsoldier 规则集的地址、类型和缓存路径")
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 {
		return nil, invalid
	}
	for i := 0; i < len(n.Content); i += 2 {
		name, v := n.Content[i].Value, n.Content[i+1]
		var behavior string
		switch name {
		case "reject", "icloud", "apple", "google", "proxy", "direct", "private", "gfw", "tld-not-cn":
			behavior = "domain"
		case "telegramcidr", "cncidr", "lancidr":
			behavior = "ipcidr"
		case "applications":
			behavior = "classical"
		default:
			return nil, invalid
		}
		expected := map[string]string{
			"type": "http", "format": "yaml", "behavior": behavior, "interval": "86400", "proxy": "DIRECT",
			"url":  "https://fastly.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/" + name + ".txt",
			"path": "./rulesets/loyalsoldier/" + name + ".yaml",
		}
		if v.Kind != yaml.MappingNode || len(v.Content) != len(expected)*2 {
			return nil, invalid
		}
		for key, want := range expected {
			f := field(v, key)
			tag := "!!str"
			if key == "interval" {
				tag = "!!int"
			}
			if f == nil || f.Kind != yaml.ScalarNode || f.Tag != tag || f.Value != want {
				return nil, invalid
			}
		}
		names[name] = true
	}
	return names, nil
}

func validateProviderRule(rule string, providers map[string]bool) error {
	if !strings.Contains(strings.ToUpper(rule), "RULE-SET,") {
		return nil
	}
	fields := strings.Split(rule, ",")
	if (len(fields) != 3 && len(fields) != 4) || fields[0] != "RULE-SET" || !providers[fields[1]] || !safeRuleToken(fields[2], 512) || (len(fields) == 4 && fields[3] != "no-resolve") {
		return errors.New("规则集引用无效，请使用内置规则集和明确的目标代理组")
	}
	return nil
}

// BuiltinProviderNames returns only names with the pinned source, path and format.
func BuiltinProviderNames(raw []byte) (map[string]bool, error) {
	_, root, err := ruleDocument(raw)
	if err != nil {
		return nil, err
	}
	return builtinProviders(field(root, "rule-providers"))
}

// The core can report the expected number of rules even when every referenced
// collection is empty. Wait for actual provider contents before accepting it.
func (c *Client) WaitBuiltinProviders(ctx context.Context, raw []byte) error {
	names, err := BuiltinProviderNames(raw)
	if err != nil || len(names) == 0 {
		return err
	}
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		var result struct {
			Providers map[string]struct {
				RuleCount int `json:"ruleCount"`
			} `json:"providers"`
		}
		if c.request(ctx, http.MethodGet, "/providers/rules", nil, &result) == nil {
			ready := true
			for name := range names {
				if result.Providers[name].RuleCount <= 0 {
					ready = false
					break
				}
			}
			if ready {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("Mihomo 内置规则集未全部加载，请检查 jsDelivr 的连通性后重试")
		case <-ticker.C:
		}
	}
}
