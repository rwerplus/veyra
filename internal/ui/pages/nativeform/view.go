package nativeform

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/core/drivers/mihomo"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

const visibleRows = 6

type crumb struct {
	label string
	node  *Node
}
type State struct {
	Open               bool
	SourceKind, Source string
	Model              *Model
	Error              string
	Search             string
	Page               int
	trail              []crumb
	baseline           []byte
	action             string // add or edit
	selected           uint64
	keyDraft           string
	newKind            Kind
	confirmKind        Kind
	confirmDelete      bool
}

// Begin snapshots the caller's draft. Mihomo is converted through its strict
// native JSON bridge; comments/layout cannot be represented in JSON, which is
// disclosed before applying the form. A failed parse never changes the draft.
func (s *State) Begin(kind, raw string) error {
	*s = State{Open: true, SourceKind: kind, Source: raw, newKind: Text}
	source := []byte(raw)
	if strings.TrimSpace(raw) == "" {
		source = []byte("{}")
	}
	var err error
	if kind == "mihomo" {
		source, err = mihomo.OverlayJSON(source)
	}
	if err != nil {
		s.Error = err.Error()
		return err
	}
	model, err := ParseJSON(source)
	if err != nil {
		s.Error = err.Error()
		return err
	}
	baseline, err := model.Encode()
	if err != nil {
		s.Error = err.Error()
		return err
	}
	s.Model = model
	s.baseline = baseline
	s.trail = []crumb{{"参数", model.Root}}
	return nil
}
func (s *State) current() *Node {
	if len(s.trail) == 0 {
		return nil
	}
	return s.trail[len(s.trail)-1].node
}
func (s *State) viewNode(label string, n *Node) {
	s.trail = append(s.trail, crumb{label, n})
	s.resetPage()
}
func (s *State) back() {
	if len(s.trail) > 1 {
		s.trail = s.trail[:len(s.trail)-1]
		s.resetPage()
	}
}
func (s *State) resetPage() { s.Search = ""; s.Page = 0; s.action = ""; s.selected = 0; s.Error = "" }
func (s *State) root() {
	if len(s.trail) > 0 {
		s.trail = s.trail[:1]
		s.resetPage()
	}
}
func (s *State) path() string {
	labels := make([]string, 0, len(s.trail))
	for _, v := range s.trail {
		labels = append(labels, v.label)
	}
	return strings.Join(labels, " / ")
}
func (s *State) commit(kind string, draft *string) error {
	if s.Model == nil {
		return fmt.Errorf("没有有效的配置草稿")
	}
	if draft == nil || kind != s.SourceKind || *draft != s.Source {
		return fmt.Errorf("原生配置草稿已变化，请关闭后重新打开")
	}
	raw, err := s.Model.Encode()
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, s.baseline) {
		*draft = string(raw)
	}
	return nil
}

// Render is called from the parent native configuration page. It writes only
// the draft, after an explicit button press and revision/source comparison; the
// parent owns actual core validation, persistence, and runtime activation.
func (s *State) Render(kind string, draft *string, t theme.Tokens) {
	if !s.Open {
		return
	}
	open := s.Open
	ui.Modal(&open, "原生参数表单", ui.ModalSpec{Width: 700}, func() {
		if s.Model == nil {
			ui.Wrap("无法无损转换此配置，请在原始编辑器修正后重试。原始草稿未修改。").FillWidth().Color(t.Danger)
		} else if s.action == "add" {
			s.addPanel(t)
		} else if s.action == "edit" {
			s.editPanel(t)
		} else {
			s.listPanel(t)
		}
		if s.Error != "" {
			ui.Wrap(s.Error).FillWidth().Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() {
			open = false
		}
		if vcomp.Button("写回配置草稿").Disabled(s.Model == nil || s.action != "").Clicked() {
			if err := s.commit(kind, draft); err != nil {
				s.Error = err.Error()
			} else {
				open = false
			}
		}
	})
	s.Open = open
}
func (s *State) beginAdd() {
	s.action = "add"
	s.keyDraft = ""
	s.newKind = Text
	s.Error = ""
	s.confirmKind = ""
	s.confirmDelete = false
}
func (s *State) beginEdit(key string, n *Node) {
	s.action = "edit"
	s.selected = n.ID
	s.keyDraft = key
	s.newKind = n.Kind
	s.Error = ""
	s.confirmKind = ""
	s.confirmDelete = false
}
func (s *State) endAction() {
	s.action = ""
	s.selected = 0
	s.confirmKind = ""
	s.confirmDelete = false
	s.Error = ""
}
func kindLabel(k Kind) string {
	switch k {
	case Text:
		return "文本"
	case Number:
		return "数字"
	case Boolean:
		return "开关"
	case Object:
		return "对象"
	case Array:
		return "数组"
	default:
		return "空值"
	}
}
func short(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
func nodeDescription(n *Node) string {
	if n == nil {
		return ""
	}
	if n.Kind == Object {
		for _, key := range []string{"name", "tag", "type", "protocol"} {
			v := n.Child(key)
			if v != nil && v.Kind == Text && v.Text != "" {
				return short(v.Text, 50)
			}
		}
		return fmt.Sprintf("%d 个字段", n.Count())
	}
	if n.Kind == Array {
		return fmt.Sprintf("%d 个元素", n.Count())
	}
	return ""
}
func nodeSearch(key string, n *Node, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(key), query) || strings.Contains(strings.ToLower(nodeDescription(n)), query) {
		return true
	}
	if n.Kind == Text {
		return strings.Contains(strings.ToLower(n.Text), query)
	}
	return false
}
func (s *State) listPanel(t theme.Tokens) {
	parent := s.current()
	if parent == nil {
		return
	}
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if vcomp.Button("根目录").Small().Ghost().Disabled(len(s.trail) == 1).Clicked() {
			s.root()
		}
		if vcomp.Button("返回").Small().Secondary().Disabled(len(s.trail) == 1).Clicked() {
			s.back()
		}
		ui.Wrap(short(s.path(), 65)).Grow(1).Color(t.TextPrimary).Weight(gfx.WeightSemibold)
		ui.Text(fmt.Sprintf("%d 项", parent.Count())).Color(t.TextMuted)
	})
	// Do not make the entire document one unbounded recursive scroll view.
	if len(s.trail) == 1 {
		s.commonSections(parent, t)
	}
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.TextField(&s.Search, "筛选", "字段名 / 元素名").Grow(1)
		label := "新增字段"
		if parent.Kind == Array {
			label = "添加元素"
		}
		if vcomp.Button(label).Small().Clicked() {
			s.beginAdd()
		}
	})
	query := strings.ToLower(strings.TrimSpace(s.Search))
	indexes := make([]int, 0, min(parent.Count(), visibleRows))
	pages := 0
	matches := 0
	// Only store the current page. Count matches first so a shortened filter
	// cannot leave a blank page outside the available result set.
	for i := 0; i < parent.Count(); i++ {
		key, n := parent.At(i)
		if nodeSearch(key, n, query) {
			matches++
		}
	}
	pages = (matches + visibleRows - 1) / visibleRows
	if pages == 0 {
		pages = 1
	}
	if s.Page >= pages {
		s.Page = pages - 1
	}
	if s.Page < 0 {
		s.Page = 0
	}
	seen := 0
	start := s.Page * visibleRows
	for i := 0; i < parent.Count(); i++ {
		key, n := parent.At(i)
		if !nodeSearch(key, n, query) {
			continue
		}
		if seen >= start && seen < start+visibleRows {
			indexes = append(indexes, i)
		}
		seen++
		if len(indexes) == visibleRows {
			break
		}
	}
	ui.Scroll().FillWidth().Height(230).Children(func() {
		if len(indexes) == 0 {
			ui.Text("暂无匹配参数").Color(t.TextMuted)
		}
		for _, i := range indexes {
			key, n := parent.At(i)
			if n == nil {
				continue
			}
			ui.Key(fmt.Sprintf("nativeform-row-%d", n.ID))
			ui.Row().FillWidth().Gap(7).Items(ui.Center).PadY(4).Children(func() {
				ui.Column().Width(145).Gap(2).Children(func() {
					label := key
					if label == "" {
						label = "（空字段名）"
					}
					ui.Wrap(short(label, 35)).FillWidth().Weight(gfx.WeightMedium).Color(t.TextPrimary)
					ui.Text(kindLabel(n.Kind)).Color(t.TextMuted).FontSize(ui.PageTheme().Metrics.ScaledText(11))
				})
				ui.Column().Grow(1).Children(func() {
					switch n.Kind {
					case Text:
						if strings.ContainsAny(n.Text, "\r\n") {
							ui.Wrap(short(n.Text, 50)).FillWidth().Color(t.TextSecondary)
						} else {
							ui.TextField(&n.Text, "文本", "").FillWidth()
						}
					case Number:
						ui.TextField(&n.Text, "数字", "0").FillWidth()
						if !validNumber(n.Text) {
							ui.Text("无效数字").Color(t.Danger)
						}
					case Boolean:
						vcomp.Switch(&n.Bool, "启用", t)
					case Null:
						ui.Text("null").Color(t.TextSecondary)
					case Object, Array:
						ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
							ui.Wrap(nodeDescription(n)).Grow(1).Color(t.TextSecondary)
							if vcomp.Button("打开").Small().Secondary().Clicked() {
								s.viewNode(key, n)
							}
						})
					}
				})
				ui.Key(fmt.Sprintf("nativeform-edit-%d", n.ID))
				label := "操作"
				if n.Kind == Text && len(s.enumOptions(key)) > 0 {
					label = "选项"
				}
				if vcomp.Button(label).Small().Ghost().Clicked() {
					s.beginEdit(key, n)
				}
			})
			vcomp.HairlineH(t)
		}
	})
	ui.Row().FillWidth().Justify(ui.Between).Items(ui.Center).Children(func() {
		if vcomp.Button("上一页").Small().Secondary().Disabled(s.Page == 0).Clicked() {
			s.Page--
		}
		ui.Text(fmt.Sprintf("%d / %d 页 · %d 项", s.Page+1, pages, matches)).Color(t.TextMuted)
		if vcomp.Button("下一页").Small().Secondary().Disabled(s.Page+1 >= pages).Clicked() {
			s.Page++
		}
	})
	if s.SourceKind == "mihomo" && len(s.trail) == 1 {
		ui.Wrap("修改后写回 JSON，保留所有参数值；YAML 注释与排版不保留。").FillWidth().Color(t.TextMuted).FontSize(ui.PageTheme().Metrics.ScaledText(11))
	}
}

type section struct {
	key, label string
	kind       Kind
}

func (s *State) sections() []section {
	if s.SourceKind == "mihomo" {
		return []section{{"proxies", "节点", Array}, {"proxy-groups", "代理组", Array}, {"rules", "规则", Array}, {"dns", "DNS", Object}, {"sniffer", "嗅探", Object}, {"profile", "缓存", Object}}
	}
	if s.SourceKind == "xray" {
		return []section{{"outbounds", "出站", Array}, {"inbounds", "入站", Array}, {"routing", "路由", Object}, {"dns", "DNS", Object}, {"log", "日志", Object}, {"policy", "策略", Object}}
	}
	return []section{{"outbounds", "出站", Array}, {"inbounds", "入站", Array}, {"route", "路由", Object}, {"dns", "DNS", Object}, {"log", "日志", Object}}
}
func (s *State) commonSections(parent *Node, t theme.Tokens) {
	ui.Row().FillWidth().Gap(5).Items(ui.Center).Children(func() {
		for _, sec := range s.sections() {
			n := parent.Child(sec.key)
			label := sec.label
			if n == nil {
				label = "+" + label
			}
			ui.Key("nativeform-section-" + sec.key)
			if vcomp.Button(label).Small().Secondary().Clicked() {
				if n == nil {
					s.beginAdd()
					s.keyDraft = sec.key
					s.newKind = sec.kind
				} else if n.Kind == Object || n.Kind == Array {
					s.viewNode(sec.key, n)
				} else {
					s.beginEdit(sec.key, n)
				}
			}
		}
	})
}
func (s *State) kindChoices(chosen Kind, onSelect func(Kind)) {
	ui.Row().Gap(5).Items(ui.Center).Children(func() {
		for _, kind := range kinds {
			ui.Key("nativeform-kind-" + string(kind))
			b := vcomp.Button(kindLabel(kind)).Small()
			if chosen != kind {
				b = b.Secondary()
			}
			if b.Clicked() {
				onSelect(kind)
			}
		}
	})
}
func (s *State) addPanel(t theme.Tokens) {
	parent := s.current()
	if parent == nil {
		return
	}
	ui.Wrap("新增 · " + short(s.path(), 60)).FillWidth().Weight(gfx.WeightSemibold).Color(t.TextPrimary)
	if parent.Kind == Object {
		ui.TextField(&s.keyDraft, "原生字段名", "例如 interval").FillWidth()
	} else {
		ui.Text("添加到数组末尾，可稍后调整顺序").Color(t.TextSecondary)
	}
	ui.Text("值类型").Color(t.TextSecondary)
	s.kindChoices(s.newKind, func(k Kind) { s.newKind = k })
	ui.Row().Gap(7).Children(func() {
		if vcomp.Button("返回").Secondary().Clicked() {
			s.endAction()
		}
		if vcomp.Button("添加").Clicked() {
			if parent.Kind == Object && strings.TrimSpace(s.keyDraft) == "" {
				s.Error = "请填写原生字段名"
				return
			}
			n, err := s.Model.Add(parent, s.keyDraft, s.newKind)
			if err != nil {
				s.Error = err.Error()
				return
			}
			key := s.keyDraft
			if parent.Kind == Array {
				key = fmt.Sprintf("[%d]", parent.Count()-1)
			}
			s.Search = ""
			s.Page = (parent.Count() - 1) / visibleRows
			s.beginEdit(key, n)
		}
	})
}
func (s *State) editPanel(t theme.Tokens) {
	parent := s.current()
	i := parent.Index(s.selected)
	key, n := parent.At(i)
	if n == nil {
		s.endAction()
		return
	}
	ui.Wrap("参数 · " + short(key, 65)).FillWidth().Weight(gfx.WeightSemibold).Color(t.TextPrimary)
	ui.Scroll().FillWidth().Height(275).Children(func() {
		if parent.Kind == Object {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.TextField(&s.keyDraft, "字段名", "").Grow(1)
				if vcomp.Button("重命名").Small().Secondary().Disabled(s.keyDraft == key).Clicked() {
					if err := s.Model.Rename(parent, n.ID, s.keyDraft); err != nil {
						s.Error = err.Error()
					} else {
						s.Error = ""
					}
				}
			})
		}
		switch n.Kind {
		case Text:
			ui.TextArea(&n.Text, "文本值", "").FillWidth().Height(70)
			opts := s.enumOptions(key)
			for start := 0; start < len(opts); start += 5 {
				end := min(start+5, len(opts))
				ui.Row().Gap(5).Children(func() {
					for _, value := range opts[start:end] {
						ui.Key("nativeform-enum-" + value)
						b := vcomp.Button(value).Small()
						if n.Text != value {
							b = b.Secondary()
						}
						if b.Clicked() {
							n.Text = value
							s.Error = ""
						}
					}
				})
			}
		case Number:
			ui.TextField(&n.Text, "数字（保留原始精度）", "0").FillWidth()
			if !validNumber(n.Text) {
				ui.Text("请填写有效 JSON 数字，例如 12、0.25 或 1e3").Color(t.Danger)
			}
		case Boolean:
			vcomp.Switch(&n.Bool, "启用", t)
		case Null:
			ui.Text("当前值为 null").Color(t.TextSecondary)
		case Object, Array:
			if vcomp.Button(fmt.Sprintf("打开%s（%d 项）", kindLabel(n.Kind), n.Count())).Secondary().Clicked() {
				s.viewNode(key, n)
			}
		}
		ui.Text("更改类型").Color(t.TextSecondary)
		s.kindChoices(n.Kind, func(k Kind) {
			if k != n.Kind {
				s.confirmKind = k
				s.confirmDelete = false
			} else {
				s.confirmKind = ""
			}
		})
		if s.confirmKind != "" {
			ui.Wrap("改类型将清空此字段原有值。").FillWidth().Color(t.Warning)
			ui.Row().Gap(6).Children(func() {
				if vcomp.Button("保留原值").Small().Ghost().Clicked() {
					s.confirmKind = ""
				}
				if vcomp.Button("确认清空并改为" + kindLabel(s.confirmKind)).Small().Danger().Clicked() {
					if err := s.Model.ChangeKind(n, s.confirmKind); err != nil {
						s.Error = err.Error()
					} else {
						s.Error = ""
					}
					s.confirmKind = ""
				}
			})
		}
	})
	ui.Row().Gap(6).Items(ui.Center).Children(func() {
		if vcomp.Button("上移").Small().Secondary().Disabled(i <= 0).Clicked() {
			_ = s.Model.Move(parent, n.ID, -1)
		}
		if vcomp.Button("下移").Small().Secondary().Disabled(i+1 >= parent.Count()).Clicked() {
			_ = s.Model.Move(parent, n.ID, 1)
		}
		if !s.confirmDelete {
			if vcomp.Button("删除").Small().Danger().Clicked() {
				s.confirmDelete = true
				s.confirmKind = ""
			}
		} else {
			if vcomp.Button("确认删除").Small().Danger().Clicked() {
				if err := s.Model.Remove(parent, n.ID); err != nil {
					s.Error = err.Error()
				} else {
					s.endAction()
				}
			}
			if vcomp.Button("不删除").Small().Ghost().Clicked() {
				s.confirmDelete = false
			}
		}
		if vcomp.Button("完成字段编辑").Small().Clicked() {
			if parent.Kind == Object && s.keyDraft != key {
				if err := s.Model.Rename(parent, n.ID, s.keyDraft); err != nil {
					s.Error = err.Error()
					return
				}
			}
			if n.Kind == Number && !validNumber(n.Text) {
				s.Error = "数字无效，请修正后完成"
			} else {
				s.endAction()
			}
		}
	})
}
func (s *State) enumOptions(key string) []string {
	// Suggestions are contextual, not a schema allowlist: arbitrary existing or
	// newer native values remain editable as strings and actual core validates.
	sectionKey := ""
	if len(s.trail) > 1 {
		sectionKey = s.trail[1].label
	}
	switch s.SourceKind {
	case "mihomo":
		switch key {
		case "mode":
			return []string{"rule", "global", "direct"}
		case "log-level":
			return []string{"error", "warning", "info", "debug", "silent"}
		case "enhanced-mode":
			return []string{"normal", "fake-ip", "redir-host"}
		case "find-process-mode":
			return []string{"always", "strict", "off"}
		case "strategy":
			return []string{"consistent-hashing", "round-robin", "sticky-sessions"}
		case "type":
			if sectionKey == "proxy-groups" {
				return []string{"select", "url-test", "fallback", "load-balance"}
			}
			if sectionKey == "proxies" {
				return []string{"ss", "vmess", "vless", "trojan", "socks5", "http", "hysteria2", "tuic", "wireguard"}
			}
		}
	case "xray":
		switch key {
		case "loglevel":
			return []string{"none", "error", "warning"}
		case "domainStrategy":
			return []string{"AsIs", "IPIfNonMatch", "IPOnDemand"}
		case "security":
			return []string{"none", "tls", "reality"}
		case "network":
			return []string{"tcp", "raw", "ws", "grpc", "httpupgrade"}
		case "protocol":
			if sectionKey == "inbounds" {
				return []string{"socks", "mixed"}
			}
			if sectionKey == "outbounds" {
				return []string{"freedom", "blackhole", "socks", "http", "vless", "vmess", "trojan", "shadowsocks", "dns"}
			}
		}
	default:
		switch key {
		case "level":
			if sectionKey == "log" {
				return []string{"trace", "debug", "info", "warn", "error", "fatal", "panic"}
			}
		case "default_mode":
			return []string{"rule", "global", "direct"}
		case "type":
			if sectionKey == "inbounds" {
				return []string{"mixed"}
			}
			if sectionKey == "outbounds" {
				return []string{"direct", "selector", "urltest", "socks", "http", "shadowsocks", "vmess", "vless", "trojan", "hysteria2", "tuic"}
			}
		}
	}
	return nil
}
