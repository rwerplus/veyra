package cores

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/vivaui/viva/ui"
	"veyra/internal/core/drivers/mihomo"
	"veyra/internal/core/overlayjs"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type jsResult struct {
	output string
	err    error
}
type jsEditor struct {
	Open, Trusted, Pending              bool
	Source, Kind, Script, Output, Error string
	Result                              chan jsResult
}

func (j *jsEditor) begin(raw, kind string) {
	script := j.Script
	if script == "" {
		script = "function main(config, profileName) {\n  return config;\n}"
	}
	*j = jsEditor{Open: true, Source: raw, Kind: kind, Script: script}
}
func (j *jsEditor) render(s *State, t theme.Tokens, redraw func()) {
	if !j.Open {
		return
	}
	if j.Result != nil {
		select {
		case r := <-j.Result:
			j.Pending = false
			if r.err != nil {
				j.Error = r.err.Error()
				j.Output = ""
			} else {
				j.Error = ""
				j.Output = r.output
			}
		default:
		}
	}
	open := true
	ui.Modal(&open, "JavaScript 原生覆写", ui.ModalSpec{Width: 740}, func() {
		ui.Wrap("仅执行自己编写、明确受信任的脚本；不会执行订阅脚本。结果先预览，再由原生内核校验。").FillWidth().Color(t.TextSecondary)
		if j.Kind == "mihomo" {
			ui.Text("Mihomo 将 YAML 转为原生 JSON；应用后注释和排版不会保留。").Color(t.TextMuted)
		}
		if !j.Pending {
			ui.TextArea(&j.Script, "main(config, profileName)", "function main(config) { return config; }").FillWidth().Height(120)
			vcomp.Switch(&j.Trusted, "确认信任此脚本", t)
			if vcomp.Button("执行预览").Small().Disabled(!j.Trusted || strings.TrimSpace(j.Script) == "").Clicked() {
				j.Pending = true
				j.Output = ""
				j.Error = ""
				j.Result = make(chan jsResult, 1)
				source, kind, script, ch := j.Source, j.Kind, j.Script, j.Result
				go func() {
					raw := []byte(source)
					var e error
					if kind == "mihomo" {
						raw, e = mihomo.OverlayJSON(raw)
					}
					if e != nil {
						ch <- jsResult{err: e}
					} else {
						result, e := overlayjs.Preview(context.Background(), overlayjs.Request{Config: json.RawMessage(raw), Script: script, ProfileName: kind, Trusted: true})
						ch <- jsResult{output: string(result), err: e}
					}
					if redraw != nil {
						redraw()
					}
				}()
			}
		} else {
			ui.Text("正在执行受限预览…").Color(t.AccentStrong)
		}
		if j.Output != "" {
			ui.Text("预览结果（可能包含节点凭据）").Color(t.TextSecondary)
			ui.TextArea(&j.Output, "原生 JSON", "").FillWidth().Height(115)
		}
		if j.Error != "" {
			ui.Wrap(j.Error).FillWidth().Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Disabled(j.Pending).Clicked() {
			open = false
		}
		if vcomp.Button("写回待校验配置").Disabled(j.Pending || j.Output == "").Clicked() {
			if s.Draft != j.Source || s.Kind != j.Kind {
				j.Error = "原生草稿已变更，请重新打开覆写编辑器"
			} else {
				s.Draft = j.Output
				s.Message = "覆写结果已写回草稿，请校验并保存；运行中的配置未改变"
				s.MessageError = false
				open = false
			}
		}
	})
	if j.Pending {
		open = true
	}
	j.Open = open
}
