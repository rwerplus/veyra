// Package nativeform implements a lossless typed JSON configuration editor.
// It intentionally does not decide what a specific network core supports;
// only that core's existing native validation may authorize saving a draft.
package nativeform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

const MaxDocumentBytes = 2 << 20
const maxNodes = 100000
const maxDepth = 64

type Kind string

const (
	Object  Kind = "object"
	Array   Kind = "array"
	Text    Kind = "string"
	Number  Kind = "number"
	Boolean Kind = "boolean"
	Null    Kind = "null"
)

var kinds = []Kind{Text, Number, Boolean, Object, Array, Null}

type Field struct {
	Key   string
	Value *Node
}
type Node struct {
	ID     uint64
	Kind   Kind
	Text   string // string value or exact number lexeme; invalid numeric draft stays editable
	Bool   bool
	Fields []Field
	Items  []*Node
}
type Model struct {
	Root *Node
	next uint64
	size int
}

func validKind(k Kind) bool {
	switch k {
	case Object, Array, Text, Number, Boolean, Null:
		return true
	}
	return false
}
func (m *Model) node(k Kind) *Node {
	m.next++
	m.size++
	n := &Node{ID: m.next, Kind: k}
	if k == Number {
		n.Text = "0"
	}
	return n
}
func ParseJSON(raw []byte) (*Model, error) {
	if len(raw) == 0 || len(raw) > MaxDocumentBytes || !utf8.Valid(raw) || !json.Valid(raw) || !validSurrogates(raw) {
		return nil, errors.New("配置不是有效 UTF-8 JSON，或超过 2 MiB／含无法无损表示的字符")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	m := &Model{}
	root, err := m.read(d, 0)
	if err != nil {
		return nil, err
	}
	if root.Kind != Object {
		return nil, errors.New("原生配置必须是 JSON 对象")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("只允许一个 JSON 文档")
	}
	m.Root = root
	return m, nil
}
func (m *Model) read(d *json.Decoder, depth int) (*Node, error) {
	if depth > maxDepth || m.size >= maxNodes {
		return nil, errors.New("配置层级或字段数量过多")
	}
	t, err := d.Token()
	if err != nil {
		return nil, errors.New("JSON 解析失败")
	}
	switch v := t.(type) {
	case string:
		n := m.node(Text)
		n.Text = v
		return n, nil
	case json.Number:
		n := m.node(Number)
		n.Text = v.String()
		return n, nil
	case bool:
		n := m.node(Boolean)
		n.Bool = v
		return n, nil
	case nil:
		return m.node(Null), nil
	case json.Delim:
		switch v {
		case '{':
			n := m.node(Object)
			seen := map[string]bool{}
			for d.More() {
				q, e := d.Token()
				key, ok := q.(string)
				if e != nil || !ok {
					return nil, errors.New("对象字段无效")
				}
				fold := strings.ToLower(key)
				if seen[fold] {
					return nil, errors.New("对象包含重复或大小写歧义字段")
				}
				seen[fold] = true
				child, e := m.read(d, depth+1)
				if e != nil {
					return nil, e
				}
				n.Fields = append(n.Fields, Field{key, child})
			}
			_, e := d.Token()
			return n, e
		case '[':
			n := m.node(Array)
			for d.More() {
				child, e := m.read(d, depth+1)
				if e != nil {
					return nil, e
				}
				n.Items = append(n.Items, child)
			}
			_, e := d.Token()
			return n, e
		}
	}
	return nil, errors.New("不支持的 JSON 数据")
}
func (n *Node) Count() int {
	if n == nil {
		return 0
	}
	if n.Kind == Object {
		return len(n.Fields)
	}
	if n.Kind == Array {
		return len(n.Items)
	}
	return 0
}
func (n *Node) Child(key string) *Node {
	if n == nil || n.Kind != Object {
		return nil
	}
	for _, f := range n.Fields {
		if f.Key == key {
			return f.Value
		}
	}
	return nil
}
func (n *Node) Index(id uint64) int {
	if n != nil {
		if n.Kind == Object {
			for i, f := range n.Fields {
				if f.Value.ID == id {
					return i
				}
			}
		}
		if n.Kind == Array {
			for i, c := range n.Items {
				if c.ID == id {
					return i
				}
			}
		}
	}
	return -1
}
func (n *Node) At(i int) (string, *Node) {
	if n == nil || i < 0 || i >= n.Count() {
		return "", nil
	}
	if n.Kind == Object {
		return n.Fields[i].Key, n.Fields[i].Value
	}
	return fmt.Sprintf("[%d]", i), n.Items[i]
}
func sameKey(a, b string) bool { return strings.EqualFold(a, b) }
func validKey(s string) bool   { return utf8.ValidString(s) && len(s) <= MaxDocumentBytes }
func (n *Node) checkKey(key string, ignoreID uint64) error {
	if n == nil || n.Kind != Object {
		return errors.New("当前不是对象")
	}
	if !validKey(key) {
		return errors.New("字段名无效")
	}
	for _, f := range n.Fields {
		if f.Value.ID != ignoreID && sameKey(f.Key, key) {
			return errors.New("字段名已存在")
		}
	}
	return nil
}
func (m *Model) Add(parent *Node, key string, kind Kind) (*Node, error) {
	if parent == nil || (parent.Kind != Object && parent.Kind != Array) || !validKind(kind) {
		return nil, errors.New("不能在此位置添加字段")
	}
	if m.size >= maxNodes {
		return nil, errors.New("字段数量已达上限")
	}
	if parent.Kind == Object {
		if err := parent.checkKey(key, 0); err != nil {
			return nil, err
		}
	}
	n := m.node(kind)
	if parent.Kind == Object {
		parent.Fields = append(parent.Fields, Field{key, n})
	} else {
		parent.Items = append(parent.Items, n)
	}
	return n, nil
}
func (m *Model) Rename(parent *Node, id uint64, key string) error {
	if parent == nil || parent.Kind != Object {
		return errors.New("数组元素不需要重命名")
	}
	i := parent.Index(id)
	if i < 0 {
		return errors.New("字段不存在")
	}
	if err := parent.checkKey(key, id); err != nil {
		return err
	}
	parent.Fields[i].Key = key
	return nil
}
func total(n *Node) int {
	if n == nil {
		return 0
	}
	count := 1
	for _, f := range n.Fields {
		count += total(f.Value)
	}
	for _, v := range n.Items {
		count += total(v)
	}
	return count
}
func (m *Model) Remove(parent *Node, id uint64) error {
	if parent == nil {
		return errors.New("对象不存在")
	}
	i := parent.Index(id)
	if i < 0 {
		return errors.New("字段不存在")
	}
	_, child := parent.At(i)
	m.size -= total(child)
	if parent.Kind == Object {
		copy(parent.Fields[i:], parent.Fields[i+1:])
		parent.Fields[len(parent.Fields)-1] = Field{}
		parent.Fields = parent.Fields[:len(parent.Fields)-1]
	} else {
		copy(parent.Items[i:], parent.Items[i+1:])
		parent.Items[len(parent.Items)-1] = nil
		parent.Items = parent.Items[:len(parent.Items)-1]
	}
	return nil
}
func (m *Model) Move(parent *Node, id uint64, delta int) error {
	if parent == nil || (delta != -1 && delta != 1) {
		return errors.New("无效移动")
	}
	i := parent.Index(id)
	j := i + delta
	if i < 0 || j < 0 || j >= parent.Count() {
		return errors.New("已到边界")
	}
	if parent.Kind == Object {
		parent.Fields[i], parent.Fields[j] = parent.Fields[j], parent.Fields[i]
	} else {
		parent.Items[i], parent.Items[j] = parent.Items[j], parent.Items[i]
	}
	return nil
}

// ChangeKind deliberately replaces the previous value. The UI requires an
// explicit confirmation for this potentially lossy operation; no automatic
// conversions between string, number, boolean and containers are performed.
func (m *Model) ChangeKind(n *Node, kind Kind) error {
	if n == nil || n == m.Root || !validKind(kind) {
		return errors.New("不可修改此处的数据类型")
	}
	if n.Kind == kind {
		return nil
	}
	m.size -= total(n) - 1
	id := n.ID
	*n = Node{ID: id, Kind: kind}
	if kind == Number {
		n.Text = "0"
	}
	return nil
}
func validNumber(s string) bool {
	if s == "" || strings.TrimSpace(s) != s || !utf8.ValidString(s) {
		return false
	}
	// JSON number grammar without float64 conversion; exact lexeme retained.
	if !json.Valid([]byte(s)) {
		return false
	}
	return s[0] == '-' || (s[0] >= '0' && s[0] <= '9')
}
func (m *Model) Encode() ([]byte, error) {
	if m == nil || m.Root == nil || m.Root.Kind != Object {
		return nil, errors.New("没有可用配置")
	}
	var b bytes.Buffer
	count := 0
	if err := writeNode(&b, m.Root, 0, &count); err != nil {
		return nil, err
	}
	if b.Len() > MaxDocumentBytes {
		return nil, errors.New("修改后配置超过 2 MiB")
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, b.Bytes(), "", "  "); err != nil {
		return nil, errors.New("配置 JSON 编码失败")
	}
	if formatted.Len() > MaxDocumentBytes {
		return nil, errors.New("修改后配置超过 2 MiB")
	}
	return formatted.Bytes(), nil
}
func writeNode(b *bytes.Buffer, n *Node, depth int, count *int) error {
	*count++
	if n == nil || depth > maxDepth || *count > maxNodes {
		return errors.New("配置层级或字段数量过多")
	}
	if b.Len() > MaxDocumentBytes {
		return errors.New("配置超过 2 MiB")
	}
	switch n.Kind {
	case Text:
		if !utf8.ValidString(n.Text) {
			return errors.New("字符串含无效字符")
		}
		v, _ := json.Marshal(n.Text)
		b.Write(v)
	case Number:
		if !validNumber(n.Text) {
			return errors.New("存在无效数字，请修正表单中的数字字段")
		}
		b.WriteString(n.Text)
	case Boolean:
		if n.Bool {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case Null:
		b.WriteString("null")
	case Object:
		b.WriteByte('{')
		seen := map[string]bool{}
		for i, f := range n.Fields {
			fold := strings.ToLower(f.Key)
			if seen[fold] || !validKey(f.Key) {
				return errors.New("存在重复或无效字段名")
			}
			seen[fold] = true
			if i > 0 {
				b.WriteByte(',')
			}
			k, _ := json.Marshal(f.Key)
			b.Write(k)
			b.WriteByte(':')
			if err := writeNode(b, f.Value, depth+1, count); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case Array:
		b.WriteByte('[')
		for i, v := range n.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeNode(b, v, depth+1, count); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	default:
		return errors.New("不支持的数据类型")
	}
	return nil
}

// Reject unmatched UTF-16 surrogate escapes rather than let encoding/json
// replace them silently. Literal U+FFFD or valid pairs remain allowed.
func validSurrogates(raw []byte) bool {
	inside := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inside = !inside
			continue
		}
		if !inside || raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw) {
			return false
		}
		if raw[i] != 'u' {
			continue
		}
		if i+4 >= len(raw) {
			return false
		}
		a, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if a >= 0xd800 && a <= 0xdbff {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			z, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if err != nil || z < 0xdc00 || z > 0xdfff {
				return false
			}
			i += 6
		} else if a >= 0xdc00 && a <= 0xdfff {
			return false
		}
	}
	return true
}
