package reactshell

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"veyra/internal/core/drivers/mihomo"
)

// MihomoGroup preserves unknown fields as JSON text, not JavaScript numbers.
// A 64-bit integer must never round while crossing the WebView bridge.
type MihomoGroup struct {
	Name         string            `json:"name"`
	OriginalName string            `json:"original_name,omitempty"`
	Fields       map[string]string `json:"fields"`
	FieldOrder   []string          `json:"field_order"`
}

func toGroups(groups []mihomo.Group) ([]MihomoGroup, error) {
	out := make([]MihomoGroup, 0, len(groups))
	for _, g := range groups {
		dto := MihomoGroup{Name: g.Name, OriginalName: g.Name, Fields: map[string]string{}, FieldOrder: append([]string{}, g.FieldOrder...)}
		for k, v := range g.Fields {
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, errors.New("代理组字段无法无损编码")
			}
			dto.Fields[k] = string(raw)
		}
		out = append(out, dto)
	}
	return out, nil
}

func fromGroups(dtos []MihomoGroup, prior []mihomo.Group) ([]mihomo.Group, error) {
	if len(dtos) > 2000 {
		return nil, errors.New("代理组数量过多")
	}
	originals := map[string]mihomo.Group{}
	for _, g := range prior {
		originals[g.Name] = g
	}
	used := map[string]bool{}
	out := make([]mihomo.Group, 0, len(dtos))
	total := 0
	for _, dto := range dtos {
		name, err := json.Marshal(dto.Name)
		if err != nil {
			return nil, err
		}
		rawFields := map[string]json.RawMessage{"name": name}
		for k, v := range dto.Fields {
			total += len(k) + len(v)
			if total > 2<<20 || strings.EqualFold(k, "name") || !json.Valid([]byte(v)) {
				return nil, errors.New("代理组字段无效或超过 2 MiB")
			}
			rawFields[k] = json.RawMessage(v)
		}
		// Marshal RawMessage directly, then use the native strict importer:
		// no map[string]any float64 conversion, duplicate nested keys rejected.
		data, err := json.Marshal([]map[string]json.RawMessage{rawFields})
		if err != nil {
			return nil, errors.New("代理组字段编码失败")
		}
		parsed, err := mihomo.ImportGroupsJSON(data)
		if err != nil {
			return nil, err
		}
		if len(parsed) != 1 {
			return nil, errors.New("代理组导入结果无效")
		}
		g := parsed[0]
		if original, ok := originals[dto.OriginalName]; ok {
			if used[dto.OriginalName] {
				return nil, errors.New("原有代理组被重复引用")
			}
			used[dto.OriginalName] = true
			// Preserve the native group's internal identity on rename, so
			// ReplaceGroups can preserve comments and other unchanged values.
			original.Name = g.Name
			original.Fields = g.Fields
			g = original
		}
		g.FieldOrder = append([]string{}, dto.FieldOrder...)
		out = append(out, g)
	}
	return out, nil
}
func (b *Bridge) ParseMihomoGroups(raw string) ([]MihomoGroup, error) {
	groups, err := mihomo.ParseGroups([]byte(raw))
	if err != nil {
		return nil, err
	}
	return toGroups(groups)
}
func (b *Bridge) ImportMihomoGroupsJSON(raw string) ([]MihomoGroup, error) {
	groups, err := mihomo.ImportGroupsJSON([]byte(raw))
	if err != nil {
		return nil, err
	}
	return toGroups(groups)
}
func (b *Bridge) ReplaceMihomoGroups(raw string, dto []MihomoGroup) (string, error) {
	prior, err := mihomo.ParseGroups([]byte(raw))
	if err != nil {
		return "", err
	}
	groups, err := fromGroups(dto, prior)
	if err != nil {
		return "", err
	}
	out, err := mihomo.ReplaceGroups([]byte(raw), groups)
	return string(out), err
}
func (b *Bridge) ExportMihomoGroupsJSON(dto []MihomoGroup) (string, error) {
	groups, err := fromGroups(dto, nil)
	if err != nil {
		return "", err
	}
	out, err := mihomo.ExportGroupsJSON(groups)
	return string(out), err
}
func (b *Bridge) ClipboardText() (string, error) {
	b.hostMu.RLock()
	f := b.clipboard
	b.hostMu.RUnlock()
	if f == nil {
		return "", errors.New("本机剪贴板尚未就绪")
	}
	text, err := f()
	if err != nil {
		return "", err
	}
	if len(text) > 2<<20 || !utf8.ValidString(text) {
		return "", errors.New("剪贴板内容无效或超过 2 MiB")
	}
	return text, nil
}
func (b *Bridge) CopyText(text string) error {
	if len(text) > 2<<20 || !utf8.ValidString(text) {
		return errors.New("剪贴板内容无效或超过 2 MiB")
	}
	b.hostMu.RLock()
	f := b.copyText
	b.hostMu.RUnlock()
	if f == nil {
		return errors.New("本机剪贴板尚未就绪")
	}
	return f(text)
}
func (b *Bridge) OpenJSONFile() (string, error) {
	b.hostMu.RLock()
	f := b.openJSON
	b.hostMu.RUnlock()
	if f == nil {
		return "", errors.New("本机文件选择尚未就绪")
	}
	return f()
}
func (b *Bridge) SaveJSONFile(kind, text string) (string, error) {
	if len(text) > 2<<20 || !utf8.ValidString(text) {
		return "", errors.New("导出文本无效或超过 2 MiB")
	}
	// The frontend cannot choose a path or a name. Only the user via the
	// native save dialog chooses the destination.
	name := ""
	switch kind {
	case "policy":
		name = "velora-policy.json"
	case "groups":
		name = "velora-groups.json"
	case "native":
		name = "velora-native.yaml"
	default:
		return "", errors.New("未知的导出类型")
	}
	b.hostMu.RLock()
	f := b.saveJSON
	b.hostMu.RUnlock()
	if f == nil {
		return "", errors.New("本机文件保存尚未就绪")
	}
	return f(name, text)
}
