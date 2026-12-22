package cores

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"veyra/internal/core/drivers/mihomo"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type nativeField struct{ Key, Value string }
type nativeGroupEditor struct {
	Open          bool
	Source        string
	Groups        []mihomo.Group
	Editing       int // -1 new, -2 closed
	Name          string
	Fields        []nativeField
	Import        bool
	ImportText    string
	ImportPreview []mihomo.Group
	ImportReady   bool
	Error         string
}

func (g *nativeGroupEditor) begin(raw string) {
	*g = nativeGroupEditor{Open: true, Source: raw, Editing: -2}
	base := raw
	if strings.TrimSpace(base) == "" {
		base = "proxy-groups: []\n"
	}
	groups, err := mihomo.ParseGroups([]byte(base))
	if err != nil {
		g.Error = err.Error()
		g.Editing = -3
		return
	}
	g.Groups = groups
}
func (g *nativeGroupEditor) edit(i int) {
	g.Editing = i
	g.Error = ""
	g.Name = ""
	g.Fields = nil
	item := mihomo.Group{Name: "", Fields: map[string]any{"type": "select", "proxies": []any{"DIRECT"}}, FieldOrder: []string{"type", "proxies"}}
	if i >= 0 {
		item = g.Groups[i]
	}
	g.Name = item.Name
	keys := append([]string(nil), item.FieldOrder...)
	seen := map[string]bool{}
	for _, k := range keys {
		seen[k] = true
	}
	var extra []string
	for k := range item.Fields {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	keys = append(keys, extra...)
	for _, k := range keys {
		if v, ok := item.Fields[k]; ok {
			raw, err := json.Marshal(v)
			if err != nil {
				g.Error = err.Error()
				return
			}
			g.Fields = append(g.Fields, nativeField{Key: k, Value: string(raw)})
		}
	}
}
func (g *nativeGroupEditor) finishEdit() {
	if strings.TrimSpace(g.Name) == "" {
		g.Error = "代理组名称不能为空"
		return
	}
	f := map[string]json.RawMessage{"name": json.RawMessage(mustString(g.Name))}
	for _, row := range g.Fields {
		key := strings.TrimSpace(row.Key)
		if key == "" || key == "name" || f[key] != nil {
			g.Error = "参数名为空或重复：" + key
			return
		}
		if !json.Valid([]byte(row.Value)) {
			g.Error = "参数值需要合法 JSON：" + key
			return
		}
		f[key] = json.RawMessage(row.Value)
	}
	raw, e := json.Marshal([]map[string]json.RawMessage{f})
	if e != nil {
		g.Error = e.Error()
		return
	}
	items, e := mihomo.ImportGroupsJSON(raw)
	if e != nil || len(items) != 1 {
		if e != nil {
			g.Error = e.Error()
		} else {
			g.Error = "代理组格式无效"
		}
		return
	}
	item := items[0]
	item.FieldOrder = nil
	for _, row := range g.Fields {
		item.FieldOrder = append(item.FieldOrder, strings.TrimSpace(row.Key))
	}
	for i, other := range g.Groups {
		if i != g.Editing && other.Name == item.Name {
			g.Error = "代理组名称重复：" + item.Name
			return
		}
	}
	if g.Editing < 0 {
		g.Groups = append(g.Groups, item)
	} else {
		g.Groups[g.Editing] = item
	}
	g.Editing = -2
	g.Error = ""
}
func mustString(s string) []byte { b, _ := json.Marshal(s); return b }
func (g *nativeGroupEditor) readJSON() {
	paths, e := vivaapp.OpenFiles(vivaapp.OpenFileOptions{Title: "导入 Mihomo 代理组", Filters: []vivaapp.FileFilter{{Name: "JSON", Pattern: "*.json"}}})
	if e != nil {
		g.Error = e.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	f, e := os.Open(paths[0])
	if e != nil {
		g.Error = e.Error()
		return
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		g.Error = "文件无法读取或超过 1 MiB"
		return
	}
	g.ImportText = string(b)
	g.ImportReady = false
	g.ImportPreview = nil
}
func (g *nativeGroupEditor) exportJSON() {
	b, e := mihomo.ExportGroupsJSON(g.Groups)
	if e != nil {
		g.Error = e.Error()
		return
	}
	path, e := vivaapp.SaveFile(vivaapp.SaveFileOptions{Title: "导出 Mihomo 代理组", SuggestedName: "mihomo-proxy-groups.json", DefaultExtension: "json", Filters: []vivaapp.FileFilter{{Name: "JSON", Pattern: "*.json"}}})
	if e != nil {
		g.Error = e.Error()
		return
	}
	if path == "" {
		return
	}
	if e = os.WriteFile(path, b, 0600); e != nil {
		g.Error = e.Error()
		return
	}
	g.Error = ""
}
func (g *nativeGroupEditor) render(s *State, t theme.Tokens) {
	if !g.Open {
		return
	}
	open := g.Open
	ui.Modal(&open, "Mihomo 原生代理组", ui.ModalSpec{Width: 740}, func() {
		if g.Editing == -3 {
			ui.Wrap("原生配置解析失败；请先修复配置后再打开组编辑器。").FillWidth().Color(t.Danger)
		} else if g.Import {
			ui.Text("仅替换代理组草稿，其余原生配置保留。").Color(t.TextSecondary)
			if vcomp.Button("选择 JSON 文件").Small().Secondary().Clicked() {
				g.readJSON()
			}
			ui.TextArea(&g.ImportText, "原生代理组 JSON", "[...]").FillWidth().Height(220)
			if vcomp.Button("校验并预览").Secondary().Small().Clicked() {
				items, e := mihomo.ImportGroupsJSON([]byte(g.ImportText))
				if e != nil {
					g.Error = e.Error()
					g.ImportReady = false
					g.ImportPreview = nil
				} else {
					g.ImportPreview = items
					g.ImportReady = true
					g.Error = ""
				}
			}
			if g.ImportReady {
				ui.Text(fmt.Sprintf("将替换为 %d 个代理组：", len(g.ImportPreview))).Weight(gfx.WeightSemibold)
				ui.Scroll().FillWidth().Height(100).Children(func() {
					for _, v := range g.ImportPreview {
						ui.Wrap(v.Name).FillWidth().Color(t.TextPrimary)
					}
				})
				if vcomp.Button("确认替换代理组草稿").Clicked() {
					items, e := mihomo.ImportGroupsJSON([]byte(g.ImportText))
					if e != nil {
						g.Error = e.Error()
						return
					}
					g.Groups = items
					g.Import = false
					g.ImportReady = false
					g.Error = ""
				}
			}
			if vcomp.Button("返回代理组").Ghost().Clicked() {
				g.Import = false
				g.Error = ""
			}
		} else if g.Editing != -2 {
			ui.TextField(&g.Name, "name（代理组名称）", "").FillWidth()
			ui.Wrap("每个原生字段都独立编辑；值为 JSON（字符串加双引号，数字、布尔、列表和对象保留类型）。").FillWidth().Color(t.TextSecondary)
			// Fast choices for common Mihomo groups; other native group types
			// and every present field remain editable without lossy conversion.
			ui.Row().Gap(6).Children(func() {
				for _, kind := range []string{"select", "url-test", "fallback", "load-balance"} {
					if vcomp.Button(kind).Small().Secondary().Clicked() {
						found := false
						for i := range g.Fields {
							if g.Fields[i].Key == "type" {
								g.Fields[i].Value = string(mustString(kind))
								found = true
							}
						}
						if !found {
							g.Fields = append(g.Fields, nativeField{Key: "type", Value: string(mustString(kind))})
						}
					}
				}
			})
			ui.Scroll().FillWidth().Height(320).Children(func() {
				for i := 0; i < len(g.Fields); i++ {
					idx := i
					ui.Key(fmt.Sprintf("native-group-field-%d", idx))
					ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
						ui.TextField(&g.Fields[idx].Key, "参数", "").Width(145)
						ui.TextField(&g.Fields[idx].Value, "JSON 值", "null").Grow(1)
						if vcomp.Button("删除参数").Small().Ghost().Clicked() {
							g.Fields = append(g.Fields[:idx], g.Fields[idx+1:]...)
						}
					})
				}
			})
			ui.Row().Gap(5).Items(ui.Center).Children(func() {
				for _, f := range []nativeField{{"proxies", "[]"}, {"interval", "300"}, {"timeout", "5000"}, {"tolerance", "50"}, {"lazy", "true"}} {
					exists := false
					for _, v := range g.Fields {
						if v.Key == f.Key {
							exists = true
							break
						}
					}
					ui.Key("quick-field-" + f.Key)
					if vcomp.Button("+" + f.Key).Small().Ghost().Disabled(exists).Clicked() {
						g.Fields = append(g.Fields, f)
					}
				}
			})
			if vcomp.Button("新增参数").Small().Secondary().Clicked() {
				g.Fields = append(g.Fields, nativeField{Value: "null"})
			}
			ui.Row().Gap(8).Children(func() {
				if vcomp.Button("取消编辑").Ghost().Clicked() {
					g.Editing = -2
					g.Error = ""
				}
				if vcomp.Button("确认代理组").Clicked() {
					g.finishEdit()
				}
			})
		} else {
			ui.Row().Gap(8).Children(func() {
				if vcomp.Button("新建代理组").Clicked() {
					g.edit(-1)
				}
				if vcomp.Button("导入 JSON").Small().Secondary().Clicked() {
					g.Import = true
					g.ImportText = ""
					g.ImportPreview = nil
					g.ImportReady = false
					g.Error = ""
				}
				if vcomp.Button("导出 JSON").Small().Secondary().Clicked() {
					g.exportJSON()
				}
			})
			ui.Scroll().FillWidth().Height(330).Children(func() {
				if len(g.Groups) == 0 {
					ui.Text("暂无代理组").Color(t.TextMuted)
				}
				for i := 0; i < len(g.Groups); i++ {
					idx := i
					v := g.Groups[idx]
					ui.Key("native-group-" + v.Name)
					ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
						ui.Column().Grow(1).Children(func() {
							ui.Wrap(v.Name).FillWidth().Weight(gfx.WeightMedium).Color(t.TextPrimary)
							ui.Wrap(fmt.Sprintf("%v · %d 个原生参数", v.Fields["type"], len(v.Fields))).FillWidth().Color(t.TextSecondary)
						})
						if vcomp.Button("编辑组").Small().Secondary().Clicked() {
							g.edit(idx)
						}
						if vcomp.Button("删除组").Small().Danger().Clicked() {
							g.Groups = append(g.Groups[:idx], g.Groups[idx+1:]...)
						}
					})
				}
			})
		}
		if g.Error != "" {
			ui.Wrap(g.Error).FillWidth().Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() {
			open = false
		}
		if vcomp.Button("写回原生配置草稿").Disabled(g.Editing != -2 || g.Import).Clicked() {
			if s.Kind != "mihomo" || s.Draft != g.Source {
				g.Error = "原生配置已变化，请重新打开"
				return
			}
			base := g.Source
			if strings.TrimSpace(base) == "" {
				base = "proxy-groups: []\n"
			}
			raw, e := mihomo.ReplaceGroups([]byte(base), g.Groups)
			if e != nil {
				g.Error = e.Error()
				return
			}
			s.Draft = string(raw)
			s.Message = "已写回原生草稿，请校验并保存后启动或切换版本"
			s.MessageError = false
			open = false
		}
	})
	g.Open = open
}
