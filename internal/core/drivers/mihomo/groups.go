package mihomo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Group is an editable native Mihomo policy group. Name is authoritative;
// Fields excludes "name" and retains every other native field, including
// unknown extension keys. Values are nil, string, bool, json.Number, []any,
// or map[string]any. Use json.Number (not float64) for numeric edits.
type Group struct {
	Name         string
	Fields       map[string]any
	FieldOrder   []string // original order for visual presentation; optional on new groups
	originalName string
}

func groupDocument(raw []byte) (*yaml.Node, *yaml.Node, error) {
	if len(raw) == 0 || len(raw) > maxConfigBytes || !utf8.Valid(raw) {
		return nil, nil, errors.New("Mihomo 配置为空、过大或不是 UTF-8")
	}
	var doc yaml.Node
	if json.Valid(raw) {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		count := 0
		parsed, err := parseJSONNode(d, 0, &count)
		if err != nil {
			return nil, nil, err
		}
		if parsed.Kind != yaml.MappingNode {
			return nil, nil, errors.New("Mihomo 配置必须是对象")
		}
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{parsed}
		return &doc, parsed, nil
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&doc); err != nil {
		return nil, nil, errors.New("Mihomo 配置 YAML/JSON 无效")
	}
	var extra yaml.Node
	if err := d.Decode(&extra); err != io.EOF {
		return nil, nil, errors.New("只支持一个 Mihomo 配置文档")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, errors.New("Mihomo 配置必须是对象")
	}
	root := doc.Content[0]
	count := 0
	if err := checkTree(root, 0, &count); err != nil {
		return nil, nil, err
	}
	if err := checkFoldedKeys(root); err != nil {
		return nil, nil, err
	}
	return &doc, root, nil
}
func checkFoldedKeys(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := strings.ToLower(n.Content[i].Value)
			if seen[k] {
				return errors.New("Mihomo 配置包含大小写歧义的重复键")
			}
			seen[k] = true
		}
	}
	for _, c := range n.Content {
		if err := checkFoldedKeys(c); err != nil {
			return err
		}
	}
	return nil
}

// ParseGroups reads groups without applying runtime safety restrictions: users
// can inspect legitimate yet unsupported native fields. ReplaceGroups and the
// actual driver's Prepare/native executable validation enforce application.
func ParseGroups(raw []byte) ([]Group, error) {
	_, root, err := groupDocument(raw)
	if err != nil {
		return nil, err
	}
	seq := field(root, "proxy-groups")
	if seq == nil {
		return []Group{}, nil
	}
	return groupsFromNode(seq)
}
func groupsFromNode(seq *yaml.Node) ([]Group, error) {
	if seq.Kind != yaml.SequenceNode {
		return nil, errors.New("Mihomo proxy-groups 必须是数组")
	}
	groups := make([]Group, 0, len(seq.Content))
	for _, n := range seq.Content {
		if n.Kind != yaml.MappingNode {
			return nil, errors.New("Mihomo 代理组必须为对象")
		}
		g := Group{Fields: map[string]any{}, FieldOrder: []string{}}
		name := field(n, "name")
		if name == nil || name.Tag != "!!str" {
			return nil, errors.New("Mihomo 代理组名称必须为字符串")
		}
		g.Name = name.Value
		g.originalName = g.Name
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i].Value
			if key == "name" {
				continue
			}
			v, err := yamlValue(n.Content[i+1])
			if err != nil {
				return nil, fmt.Errorf("Mihomo 代理组字段不可无损转换: %w", err)
			}
			g.Fields[key] = v
			g.FieldOrder = append(g.FieldOrder, key)
		}
		groups = append(groups, g)
	}
	if err := validateGroups(groups); err != nil {
		return nil, err
	}
	return groups, nil
}
func validateGroups(groups []Group) error {
	names := map[string]bool{}
	for _, g := range groups {
		if strings.TrimSpace(g.Name) == "" || strings.TrimSpace(g.Name) != g.Name || strings.ContainsAny(g.Name, "\r\n\x00") {
			return errors.New("Mihomo 代理组名称为空或含无效字符")
		}
		if names[g.Name] {
			return errors.New("Mihomo 代理组名称重复")
		}
		names[g.Name] = true
		kind, ok := g.Fields["type"].(string)
		if !ok || strings.TrimSpace(kind) == "" || strings.TrimSpace(kind) != kind {
			return errors.New("Mihomo 代理组 type 必须是非空字符串")
		}
		keys := map[string]bool{"name": true}
		for key := range g.Fields {
			k := strings.ToLower(key)
			if key == "" || keys[k] || key == "<<" {
				return errors.New("Mihomo 代理组字段重复或无效")
			}
			keys[k] = true
		}
	}
	return nil
}

var yamlDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func yamlNumber(n *yaml.Node) (json.Number, error) {
	raw := strings.ReplaceAll(n.Value, "_", "")
	if n.Tag == "!!int" {
		var value big.Int
		if _, ok := value.SetString(raw, 0); !ok {
			if _, ok = value.SetString(raw, 10); !ok {
				return "", errors.New("不能无损表示 YAML 整数")
			}
		}
		return json.Number(value.String()), nil
	}
	if !yamlDecimal.MatchString(raw) {
		return "", errors.New("JSON 无法表示非有限或非十进制 YAML 数值")
	}
	// Normalize YAML spellings without ever converting through binary float64.
	negative := strings.HasPrefix(raw, "-")
	raw = strings.TrimPrefix(strings.TrimPrefix(raw, "+"), "-")
	mantissa, exponent := raw, ""
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		mantissa, exponent = raw[:i], raw[i:]
	}
	integer, fraction, point := strings.Cut(mantissa, ".")
	integer = strings.TrimLeft(integer, "0")
	if integer == "" {
		integer = "0"
	}
	if point {
		if fraction == "" {
			fraction = "0"
		}
		integer += "." + fraction
	}
	if negative {
		integer = "-" + integer
	}
	return json.Number(integer + exponent), nil
}
func yamlValue(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.MappingNode:
		m := map[string]any{}
		for i := 0; i < len(n.Content); i += 2 {
			v, err := yamlValue(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			m[n.Content[i].Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		list := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := yamlValue(c)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		return list, nil
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return n.Value, nil
		case "!!bool":
			return strings.EqualFold(n.Value, "true"), nil
		case "!!null":
			return nil, nil
		case "!!int", "!!float":
			return yamlNumber(n)
		}
	}
	return nil, errors.New("不支持此 YAML 字段类型")
}
func valueNode(v any, depth int, count *int) (*yaml.Node, error) {
	*count++
	if depth > 64 || *count > 100000 {
		return nil, errors.New("Mihomo 字段嵌套或元素数量过多")
	}
	switch v := v.(type) {
	case nil:
		return scalar("!!null", "null"), nil
	case string:
		if !utf8.ValidString(v) {
			return nil, errors.New("Mihomo 字符串不是有效 UTF-8")
		}
		return scalar("!!str", v), nil
	case bool:
		if v {
			return scalar("!!bool", "true"), nil
		}
		return scalar("!!bool", "false"), nil
	case json.Number:
		b, err := json.Marshal(v)
		if err != nil || !json.Valid(b) || string(b) != v.String() {
			return nil, errors.New("无效 JSON 数值")
		}
		tag := "!!int"
		if strings.ContainsAny(v.String(), ".eE") {
			tag = "!!float"
		}
		return scalar(tag, v.String()), nil
	case []any:
		out := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range v {
			n, err := valueNode(item, depth+1, count)
			if err != nil {
				return nil, err
			}
			out.Content = append(out.Content, n)
		}
		return out, nil
	case map[string]any:
		out := mapping()
		keys := make([]string, 0, len(v))
		seen := map[string]bool{}
		for k := range v {
			fold := strings.ToLower(k)
			if k == "" || k == "<<" || seen[fold] || !utf8.ValidString(k) {
				return nil, errors.New("Mihomo 嵌套键重复或无效")
			}
			seen[fold] = true
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			n, err := valueNode(v[k], depth+1, count)
			if err != nil {
				return nil, err
			}
			out.Content = append(out.Content, scalar("!!str", k), n)
		}
		return out, nil
	default:
		return nil, errors.New("Mihomo 数值须使用 json.Number；未知 Go 类型不能无损转换")
	}
}
func orderedFields(g Group) []string {
	var order []string
	seen := map[string]bool{}
	for _, k := range g.FieldOrder {
		if _, exists := g.Fields[k]; exists && !seen[k] {
			seen[k] = true
			order = append(order, k)
		}
	}
	var missing []string
	for k := range g.Fields {
		if !seen[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	return append(order, missing...)
}
func equalValues(a, b any) bool {
	// Comparison via JSON avoids map order and never rounds json.Number.
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}
func oldPair(n *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if n == nil {
		return nil, nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}
func appendGroupField(out, old *yaml.Node, key string, v any, count *int) error {
	value, err := valueNode(v, 0, count)
	if err != nil {
		return err
	}
	oldKey, oldValue := oldPair(old, key)
	if oldValue != nil {
		before, err := yamlValue(oldValue)
		if err == nil && equalValues(before, v) {
			out.Content = append(out.Content, oldKey, oldValue)
			return nil
		}
		value.HeadComment = oldValue.HeadComment
		value.LineComment = oldValue.LineComment
		value.FootComment = oldValue.FootComment
	} else {
		oldKey = scalar("!!str", key)
	}
	out.Content = append(out.Content, oldKey, value)
	return nil
}
func groupSequence(groups []Group, oldSeq *yaml.Node) (*yaml.Node, error) {
	if err := validateGroups(groups); err != nil {
		return nil, err
	}
	previous := map[string]*yaml.Node{}
	if oldSeq != nil {
		if oldSeq.Kind != yaml.SequenceNode {
			return nil, errors.New("Mihomo proxy-groups 必须是数组")
		}
		if _, err := groupsFromNode(oldSeq); err != nil {
			return nil, err
		}
		for _, n := range oldSeq.Content {
			previous[field(n, "name").Value] = n
		}
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if oldSeq != nil {
		*seq = *oldSeq
		seq.Content = nil
	}
	used := map[*yaml.Node]bool{}
	count := 0
	for _, g := range groups {
		old := previous[g.originalName]
		if old == nil {
			old = previous[g.Name]
		}
		if used[old] {
			old = nil
		}
		if old != nil {
			used[old] = true
		}
		obj := mapping()
		if old != nil {
			*obj = *old
			obj.Content = nil
		}
		// Name first for new groups; when present, retain its original key position.
		fields := orderedFields(g)
		if old != nil {
			namePos := 0
			for i := 0; i < len(old.Content); i += 2 {
				if old.Content[i].Value == "name" {
					break
				}
				if _, ok := g.Fields[old.Content[i].Value]; ok {
					namePos++
				}
			}
			if namePos > len(fields) {
				namePos = len(fields)
			}
			fields = append(fields, "")
			copy(fields[namePos+1:], fields[namePos:])
			fields[namePos] = "name"
		} else {
			fields = append([]string{"name"}, fields...)
		}
		for _, k := range fields {
			var v any = g.Name
			if k != "name" {
				v = g.Fields[k]
			}
			if err := appendGroupField(obj, old, k, v, &count); err != nil {
				return nil, err
			}
		}
		seq.Content = append(seq.Content, obj)
	}
	return seq, nil
}

// ReplaceGroups only replaces the proxy-groups field of the parsed AST.
// Unchanged fields keep their YAML nodes and comments when possible. Other
// top-level sections are not reconstructed and are never discarded.
func ReplaceGroups(raw []byte, groups []Group) ([]byte, error) {
	doc, root, err := groupDocument(raw)
	if err != nil {
		return nil, err
	}
	seq, err := groupSequence(groups, field(root, "proxy-groups"))
	if err != nil {
		return nil, err
	}
	if err := checkGroups(seq); err != nil {
		return nil, err
	}
	found := false
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "proxy-groups" {
			root.Content[i+1] = seq
			found = true
			break
		}
	}
	if !found {
		root.Content = append(root.Content, scalar("!!str", "proxy-groups"), seq)
	}
	count := 0
	if err := checkTree(root, 0, &count); err != nil {
		return nil, err
	}
	if err := checkFoldedKeys(root); err != nil {
		return nil, err
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, errors.New("Mihomo 代理组 YAML 编码失败")
	}
	if len(out) > maxConfigBytes {
		return nil, errors.New("Mihomo 编辑后配置超过 2 MiB")
	}
	return out, nil
}

// parseJSONNode retains the exact JSON number token and object field order,
// unlike a YAML resolver or json.Unmarshal into float64.
func parseJSONNode(d *json.Decoder, depth int, count *int) (*yaml.Node, error) {
	*count++
	if depth > 64 || *count > 100000 {
		return nil, errors.New("Mihomo JSON 嵌套或元素数量过多")
	}
	t, e := d.Token()
	if e != nil {
		return nil, errors.New("Mihomo JSON 无效")
	}
	delim, container := t.(json.Delim)
	if !container {
		return valueNode(t, depth, count)
	}
	if delim == '{' {
		m := mapping()
		seen := map[string]bool{}
		for d.More() {
			token, e := d.Token()
			key, ok := token.(string)
			fold := strings.ToLower(key)
			if e != nil || !ok || key == "" || seen[fold] || key == "<<" {
				return nil, errors.New("Mihomo JSON 字段重复或无效")
			}
			seen[fold] = true
			v, e := parseJSONNode(d, depth+1, count)
			if e != nil {
				return nil, e
			}
			m.Content = append(m.Content, scalar("!!str", key), v)
		}
		if _, e := d.Token(); e != nil {
			return nil, errors.New("Mihomo JSON 对象无效")
		}
		return m, nil
	}
	if delim == '[' {
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for d.More() {
			v, e := parseJSONNode(d, depth+1, count)
			if e != nil {
				return nil, e
			}
			n.Content = append(n.Content, v)
		}
		if _, e := d.Token(); e != nil {
			return nil, errors.New("Mihomo JSON 数组无效")
		}
		return n, nil
	}
	return nil, errors.New("Mihomo JSON 无效")
}

// ImportGroupsJSON accepts a native array or a sole proxy-groups envelope
// (not an arbitrary full document: importing that as groups would discard data).
func ImportGroupsJSON(raw []byte) ([]Group, error) {
	if len(raw) == 0 || len(raw) > maxConfigBytes || !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, errors.New("Mihomo 代理组必须是合法且不超过 2 MiB 的 JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	count := 0
	n, err := parseJSONNode(d, 0, &count)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("仅支持一个 Mihomo JSON 文档")
	}
	if n.Kind == yaml.MappingNode {
		if len(n.Content) != 2 || n.Content[0].Value != "proxy-groups" {
			return nil, errors.New("只支持原生代理组数组或仅包含 proxy-groups 的对象")
		}
		n = n.Content[1]
	}
	return groupsFromNode(n)
}

// ExportGroupsJSON emits a native array with all keys, including extensions.
func ExportGroupsJSON(groups []Group) ([]byte, error) {
	if err := validateGroups(groups); err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(groups))
	count := 0
	for _, g := range groups {
		obj := map[string]any{"name": g.Name}
		for k, v := range g.Fields {
			if _, err := valueNode(v, 0, &count); err != nil {
				return nil, err
			}
			obj[k] = v
		}
		out = append(out, obj)
	}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, errors.New("Mihomo 代理组 JSON 编码失败")
	}
	if len(raw) > maxConfigBytes {
		return nil, errors.New("Mihomo 导出代理组超过 2 MiB")
	}
	return raw, nil
}
