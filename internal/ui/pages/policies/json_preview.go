package policies

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

// Parent links avoid allocating a full JSON path for every row in deeply
// nested documents. Repeated object keys and number precision are retained.
type previewPath struct {
	parent  *previewPath
	segment string
}

func (p *previewPath) String() string {
	var parts []string
	for current := p; current != nil; current = current.parent {
		parts = append(parts, current.segment)
	}
	var b strings.Builder
	b.WriteByte('$')
	for i := len(parts) - 1; i >= 0; i-- {
		b.WriteString(parts[i])
	}
	return b.String()
}

type jsonPreviewRow struct {
	path  *previewPath
	value string
}

func jsonPreview(raw []byte) ([]jsonPreviewRow, error) {
	if len(raw) == 0 || len(raw) > maxImportSize || !json.Valid(raw) {
		return nil, fmt.Errorf("JSON 无效或超过 1 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var rows []jsonPreviewRow
	var visit func(*previewPath) error
	visit = func(path *previewPath) error {
		v, err := dec.Token()
		if err != nil {
			return err
		}
		d, container := v.(json.Delim)
		if !container {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			rows = append(rows, jsonPreviewRow{path, string(b)})
			return nil
		}
		rowIndex := len(rows)
		rows = append(rows, jsonPreviewRow{path, ""})
		n := 0
		for dec.More() {
			var segment string
			switch d {
			case '{':
				key, err := dec.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok {
					return fmt.Errorf("无效对象字段")
				}
				keyJSON, _ := json.Marshal(name)
				segment = "[" + string(keyJSON) + "]"
			case '[':
				segment = "[" + strconv.Itoa(n) + "]"
			default:
				return fmt.Errorf("无效 JSON 容器")
			}
			if err := visit(&previewPath{parent: path, segment: segment}); err != nil {
				return err
			}
			n++
		}
		if _, err := dec.Token(); err != nil {
			return err
		}
		if d == '{' {
			rows[rowIndex].value = fmt.Sprintf("对象 · %d 个字段", n)
		} else {
			rows[rowIndex].value = fmt.Sprintf("数组 · %d 个元素", n)
		}
		return nil
	}
	if err := visit(nil); err != nil {
		return nil, err
	}
	return rows, nil
}
func (s *State) clearPreview() {
	s.ImportRows = nil
	s.ImportPage = 0
	s.ImportDetail = -1
	s.ImportDetailPage = 0
}

const previewPageSize = 32

func abbreviated(str string) string {
	r := []rune(str)
	if len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return str
}
func (s *State) readOnlyPreview(t theme.Tokens) {
	ui.Text("只读预览 · 格式不兼容，转换后才可应用").FontSize(ui.PageTheme().Metrics.ScaledText(14)).Color(t.Danger)
	rows := s.ImportRows
	if s.ImportDetail >= 0 && s.ImportDetail < len(rows) {
		row := rows[s.ImportDetail]
		all := []rune(row.path.String() + "\n" + row.value)
		const chunk = 800
		pages := (len(all) + chunk - 1) / chunk
		if s.ImportDetailPage >= pages {
			s.ImportDetailPage = pages - 1
		}
		start := s.ImportDetailPage * chunk
		end := min(start+chunk, len(all))
		ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
			if vcomp.Button("返回字段列表").Small().Ghost().Clicked() {
				s.ImportDetail = -1
			}
			ui.Text(fmt.Sprintf("%d / %d", s.ImportDetailPage+1, pages)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
			if s.ImportDetailPage > 0 && vcomp.Button("上一段").Small().Secondary().Clicked() {
				s.ImportDetailPage--
			}
			if s.ImportDetailPage+1 < pages && vcomp.Button("下一段").Small().Secondary().Clicked() {
				s.ImportDetailPage++
			}
		})
		ui.Scroll().FillWidth().Height(300).Children(func() {
			ui.Wrap(string(all[start:end])).FillWidth().FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextPrimary)
		})
		return
	}
	pages := (len(rows) + previewPageSize - 1) / previewPageSize
	start := s.ImportPage * previewPageSize
	end := min(start+previewPageSize, len(rows))
	ui.Row().FillWidth().Items(ui.Center).Justify(ui.Between).Children(func() {
		ui.Text(fmt.Sprintf("%d 个字段与容器 · %d / %d 页", len(rows), s.ImportPage+1, pages)).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextMuted)
		if s.ImportPage > 0 && vcomp.Button("上一页").Small().Secondary().Clicked() {
			s.ImportPage--
		}
		if s.ImportPage+1 < pages && vcomp.Button("下一页").Small().Secondary().Clicked() {
			s.ImportPage++
		}
	})
	ui.Scroll().FillWidth().Height(350).Children(func() {
		for i := start; i < end; i++ {
			row := rows[i]
			path := row.path.String()
			ui.Column().FillWidth().Gap(4).Pad(6).Border(1, t.Border).Children(func() {
				ui.Wrap(abbreviated(path)).FillWidth().FontSize(ui.PageTheme().Metrics.ScaledText(11)).Color(t.TextMuted)
				ui.Wrap(abbreviated(row.value)).FillWidth().FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextPrimary)
				if len([]rune(path)) > 160 || len([]rune(row.value)) > 160 {
					ui.Key(fmt.Sprintf("json-preview-detail-%d", i))
					if vcomp.Button("查看完整").Small().Ghost().Clicked() {
						s.ImportDetail = i
						s.ImportDetailPage = 0
					}
				}
			})
		}
	})
}
