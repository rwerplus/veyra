package mihomo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

var exactDomainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var windowsDrivePath = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// Native core's automatic GLOBAL selector has the user-selected global exit.
// DIRECT, REJECT and REJECT-DROP are built-ins. No made-up "proxy" alias.
var nativeRuleBuiltins = []string{"DIRECT", "REJECT", "REJECT-DROP", "GLOBAL"}

// ruleDocument retains the source AST, including non-rule entries and comments.
// Prepare independently validates the same safety boundary as actual execution;
// the temporary runtime settings generated there are deliberately discarded.
func ruleDocument(raw []byte) (*yaml.Node, *yaml.Node, error) {
	if _, err := Prepare(raw, 18080, 19090, "native-rule-validation-not-a-runtime-key"); err != nil {
		return nil, nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, errors.New("Mihomo 配置解析失败")
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, nil, errors.New("Mihomo 仅允许一个配置文档")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, errors.New("Mihomo 配置必须是对象")
	}
	return &doc, doc.Content[0], nil
}

// RuleTargets returns only documented built-ins and named local proxies/groups
// representable as a single token in native Mihomo rules. A name with a comma
// may be displayable elsewhere, but cannot safely be inserted as a CSV target.
func RuleTargets(raw []byte) ([]string, error) {
	_, root, err := ruleDocument(raw)
	if err != nil {
		return nil, err
	}
	return ruleTargets(root)
}

// RuleGroupNames returns only groups that can be safe, single-token native targets.
func RuleGroupNames(raw []byte) ([]string, error) {
	_, root, err := ruleDocument(raw)
	if err != nil {
		return nil, err
	}
	var groups []string
	if seq := field(root, "proxy-groups"); seq != nil {
		for _, entry := range seq.Content {
			if name := field(entry, "name"); name != nil && name.Value != "GLOBAL" && safeRuleToken(name.Value, 512) {
				groups = append(groups, name.Value)
			}
		}
	}
	return groups, nil
}

func ruleTargets(root *yaml.Node) ([]string, error) {
	targets := append([]string{}, nativeRuleBuiltins...)
	builtins := map[string]bool{}
	for _, n := range nativeRuleBuiltins {
		builtins[n] = true
	}
	// These native built-ins are reserved but intentionally not exposed as
	// assignment choices: PASS/PASS-RULE continue matching and COMPATIBLE is
	// a fallback transport, not an explicit user-directed exit.
	for _, n := range []string{"PASS", "PASS-RULE", "COMPATIBLE"} {
		builtins[n] = true
	}
	seen := map[string]bool{}
	for _, section := range []string{"proxy-groups", "proxies"} {
		if seq := field(root, section); seq != nil {
			if seq.Kind != yaml.SequenceNode {
				return nil, fmt.Errorf("Mihomo %s 必须是数组", section)
			}
			for _, entry := range seq.Content {
				if entry.Kind != yaml.MappingNode {
					return nil, fmt.Errorf("Mihomo %s 元素无效", section)
				}
				name := field(entry, "name")
				if name == nil || name.Tag != "!!str" || name.Value == "" {
					return nil, fmt.Errorf("Mihomo %s 存在空名称", section)
				}
				if seen[name.Value] {
					return nil, errors.New("Mihomo 节点/策略组存在重复名称")
				}
				seen[name.Value] = true
				if builtins[name.Value] {
					if name.Value == "GLOBAL" && section == "proxy-groups" {
						continue
					}
					return nil, errors.New("Mihomo 节点/策略组与内置出口名称冲突")
				}
				if safeRuleToken(name.Value, 512) {
					targets = append(targets, name.Value)
				}
			}
		}
	}
	return targets, nil
}

func safeRuleToken(v string, maxBytes int) bool {
	if v == "" || len(v) > maxBytes || !utf8.ValidString(v) || strings.TrimSpace(v) != v || strings.Contains(v, ",") {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return true
}

type assignmentCondition struct {
	kind, match string
	noResolve   bool
}

func conditionFromSelection(kind, match string) (assignmentCondition, error) {
	var c assignmentCondition
	if !safeRuleToken(match, 4096) {
		return c, errors.New("Mihomo 分流条件含非法字符或长度无效")
	}
	switch strings.ToLower(kind) {
	case "domain":
		d := strings.ToLower(strings.TrimSuffix(match, "."))
		if d == "" || len(d) > 253 {
			return c, errors.New("Mihomo 域名无效")
		}
		if _, err := netip.ParseAddr(d); err == nil {
			return c, errors.New("Mihomo IP 地址必须使用 IP 条件")
		}
		for _, label := range strings.Split(d, ".") {
			if !exactDomainLabel.MatchString(label) {
				return c, errors.New("Mihomo 域名必须为精确域名，不能包含通配符或端口")
			}
		}
		return assignmentCondition{kind: "DOMAIN", match: d}, nil
	case "ip_cidr", "ip_cidr6", "ip":
		var ip netip.Addr
		if strings.Contains(match, "/") {
			prefix, err := netip.ParsePrefix(match)
			if err != nil || prefix.Bits() != prefix.Addr().BitLen() {
				return c, errors.New("Mihomo 连接分流只接受单一 IP 地址，不会扩大网段")
			}
			ip = prefix.Addr()
		} else {
			addr, err := netip.ParseAddr(match)
			if err != nil {
				return c, errors.New("Mihomo 目标 IP 无效")
			}
			ip = addr
		}
		if ip.Zone() != "" {
			return c, errors.New("Mihomo 不支持带 zone 的连接 IP")
		}
		ip = ip.Unmap()
		typ := "IP-CIDR"
		if ip.Is6() {
			typ = "IP-CIDR6"
		}
		return assignmentCondition{kind: typ, match: netip.PrefixFrom(ip, ip.BitLen()).String(), noResolve: true}, nil
	case "process_name":
		if len(match) > 255 || strings.ContainsAny(match, "/\\") || match == "." || match == ".." {
			return c, errors.New("Mihomo 进程名称无效，请使用精确文件名")
		}
		return assignmentCondition{kind: "PROCESS-NAME", match: match}, nil
	case "process_path":
		if !absoluteProcessPath(match) {
			return c, errors.New("Mihomo 进程路径必须是精确的绝对路径")
		}
		return assignmentCondition{kind: "PROCESS-PATH", match: match}, nil
	default:
		return c, errors.New("Mihomo 不支持该连接分流条件")
	}
}
func absoluteProcessPath(p string) bool {
	normalized := strings.ReplaceAll(p, "\\", "/")
	switch {
	case windowsDrivePath.MatchString(p):
		normalized = normalized[3:]
	case strings.HasPrefix(p, `\\`):
		trimmed := strings.TrimPrefix(normalized, "//")
		parts := strings.Split(trimmed, "/")
		if len(parts) < 3 || parts[0] == "" || parts[1] == "" {
			return false
		}
		normalized = trimmed
	case strings.HasPrefix(p, "/"):
		normalized = strings.TrimPrefix(p, "/")
	default:
		return false
	}
	if normalized == "" {
		return false
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func sameRuleCondition(value string, c assignmentCondition) bool {
	tokens := strings.Split(value, ",")
	if len(tokens) < 3 {
		return false
	}
	for i := range tokens {
		tokens[i] = strings.TrimSpace(tokens[i])
	}
	typ := strings.ToUpper(tokens[0])
	kind := strings.ToLower(strings.ReplaceAll(typ, "-", "_"))
	// no-resolve is essential: a preexisting resolving rule may also match
	// domains and must remain untouched. Likewise never replace a src rule.
	if c.noResolve {
		if (typ != "IP-CIDR" && typ != "IP-CIDR6") || len(tokens) != 4 || !strings.EqualFold(tokens[3], "no-resolve") {
			return false
		}
	} else if len(tokens) != 3 || typ != c.kind {
		return false
	}
	other, err := conditionFromSelection(kind, tokens[1])
	if err != nil || other.kind != c.kind || other.noResolve != c.noResolve {
		return false
	}
	if c.kind == "PROCESS-NAME" || c.kind == "PROCESS-PATH" {
		// Mihomo native process matcher uses EqualFold for exact path/name.
		return strings.EqualFold(other.match, c.match)
	}
	return other.match == c.match
}

// AssignRule inserts an exact, high-priority connection rule. Only previous
// rules with the same semantics are replaced. It never modifies other native
// rules, groups, credentials or fallback order. Runtime application and native
// core -t validation are the supervisor's separate responsibility.
func AssignRule(raw []byte, ruleKind, match, target string) ([]byte, error) {
	c, err := conditionFromSelection(ruleKind, match)
	if err != nil {
		return nil, err
	}
	if !safeRuleToken(target, 512) {
		return nil, errors.New("Mihomo 分流出口含非法字符或长度无效")
	}
	doc, root, err := ruleDocument(raw)
	if err != nil {
		return nil, err
	}
	targets, err := ruleTargets(root)
	if err != nil {
		return nil, err
	}
	found := false
	for _, n := range targets {
		if n == target {
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("Mihomo 分流出口不存在")
	}
	if c.kind == "PROCESS-PATH" || c.kind == "PROCESS-NAME" {
		if p := field(root, "find-process-mode"); p != nil && strings.EqualFold(p.Value, "off") {
			return nil, errors.New("Mihomo 当前已关闭进程识别，请先启用再设置应用分流")
		}
	}
	rules := field(root, "rules")
	if rules == nil {
		rules = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		put(root, "rules", rules)
	}
	if rules.Kind != yaml.SequenceNode {
		return nil, errors.New("Mihomo rules 必须是数组")
	}
	value := c.kind + "," + c.match + "," + target
	if c.noResolve {
		value += ",no-resolve"
	}
	added := scalar("!!str", value)
	next := []*yaml.Node{added}
	for _, r := range rules.Content {
		if r.Kind != yaml.ScalarNode || r.Tag != "!!str" {
			return nil, errors.New("Mihomo 规则必须为字符串")
		}
		if sameRuleCondition(r.Value, c) {
			if added.HeadComment == "" {
				added.HeadComment = r.HeadComment
			}
			if added.LineComment == "" {
				added.LineComment = r.LineComment
			}
			if added.FootComment == "" {
				added.FootComment = r.FootComment
			}
			continue
		}
		next = append(next, r)
	}
	rules.Content = next
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, errors.New("Mihomo 配置编码失败")
	}
	if _, err = Prepare(out, 18080, 19090, "native-rule-validation-not-a-runtime-key"); err != nil {
		return nil, err
	}
	return out, nil
}
