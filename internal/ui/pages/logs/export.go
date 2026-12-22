package logs

import (
	"context"
	"fmt"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"veyra/internal/diagnostics"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type exportState struct {
	backend *diagnostics.Exporter
	redraw  func()
	pending bool
	path    string
	message string
	failed  bool
	results chan exportResult
}

type exportResult struct {
	result diagnostics.ExportResult
	err    error
}

func (s *State) Init(backend *diagnostics.Exporter, redraw func()) {
	s.export.backend = backend
	s.export.redraw = redraw
}

func (s *exportState) poll() {
	select {
	case r := <-s.results:
		s.pending = false
		s.failed = r.err != nil
		if r.err != nil {
			s.message = r.err.Error()
		} else {
			s.path = r.result.Path
			s.message = fmt.Sprintf("已保存脱敏诊断 · %d 条事件", r.result.Events)
			if r.result.IPC != "ready" || r.result.LogRead != "ready" {
				s.message = "已保存部分诊断；守护进程状态或日志读取未完成"
			}
		}
	default:
	}
}

func (s *exportState) view(t theme.Tokens) {
	s.poll()
	ui.Row().Gap(8).Items(ui.Center).Children(func() {
		if vcomp.Button("导出脱敏诊断").Small().Disabled(s.backend == nil || s.pending).Clicked() {
			s.pending = true
			s.failed = false
			s.message = "正在读取守护进程并生成报告"
			s.results = make(chan exportResult, 1)
			backend, redraw, results := s.backend, s.redraw, s.results
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				result, err := backend.ExportWithSummary(ctx)
				results <- exportResult{result: result, err: err}
				if redraw != nil {
					redraw()
				}
			}()
		}
		if s.path != "" && vcomp.Button("定位报告").Secondary().Small().Disabled(s.pending).Clicked() {
			if err := vivaapp.RevealPath(s.path); err != nil {
				s.failed = true
				s.message = "无法打开文件位置，报告仍保存在本地"
			}
		}
		ui.Text("导出全部守护进程日志（脱敏），仅保存本地").Color(t.TextMuted).FontSize(ui.PageTheme().Metrics.ScaledText(11))
	})
	if s.message != "" {
		fg := t.TextSecondary
		if s.failed {
			fg = t.Danger
		}
		ui.Wrap(s.message).Color(fg).FillWidth()
	}
	if s.path != "" {
		ui.Wrap(s.path).Color(t.TextMuted).FillWidth().FontSize(ui.PageTheme().Metrics.ScaledText(11))
	}
}
