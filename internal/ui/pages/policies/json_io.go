package policies

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"veyra/internal/core/builder"
	"veyra/internal/storage"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

const maxImportSize = 1 << 20

var jsonFilters = []vivaapp.FileFilter{{Name: "JSON", Pattern: "*.json"}}

func (s *State) openImport(p storage.PolicyDocument) {
	s.ImportOpen = true
	s.ImportRevision = p.Revision
	s.ImportJSON = ""
	s.ImportCandidate = nil
	s.clearPreview()
	s.ImportError = ""
}
func (s *State) readImportFile() {
	paths, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{Title: "导入代理组 JSON", Filters: jsonFilters})
	if err != nil {
		s.ImportError = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	f, err := os.Open(paths[0])
	if err != nil {
		s.ImportError = err.Error()
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxImportSize+1))
	if err != nil {
		s.ImportError = err.Error()
		return
	}
	if len(raw) > maxImportSize {
		s.ImportError = "JSON 超过 1 MiB"
		return
	}
	s.ImportJSON = string(raw)
	s.ImportCandidate = nil
	s.clearPreview()
	s.ImportError = ""
}
func (s *State) exportGroups(p storage.PolicyDocument, nodes []storage.Profile) {
	raw, err := builder.ExportGroupJSON(p, nodes)
	if err != nil {
		s.FileStatus = err.Error()
		return
	}
	s.writeJSON(raw, "velora-groups.json")
}
func (s *State) exportPolicy(p storage.PolicyDocument) {
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		s.FileStatus = err.Error()
		return
	}
	s.writeJSON(raw, "velora-policy.json")
}
func (s *State) writeJSON(raw []byte, name string) {
	path, err := vivaapp.SaveFile(vivaapp.SaveFileOptions{Title: "导出 JSON", SuggestedName: name, DefaultExtension: "json", Filters: jsonFilters})
	if err != nil {
		s.FileStatus = err.Error()
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		s.FileStatus = err.Error()
		return
	}
	s.FileStatus = "已导出：" + path
}
func (s *State) importModal(p storage.PolicyDocument, nodes []storage.Profile, t theme.Tokens, act Actions) {
	open := s.ImportOpen
	ui.Modal(&open, "导入 JSON", ui.ModalSpec{Width: 760}, func() {
		if len(s.ImportRows) > 0 {
			s.readOnlyPreview(t)
		} else if s.ImportCandidate == nil {
			if vcomp.Button("选择 JSON 文件").Small().Secondary().Clicked() && !act.Pending {
				s.readImportFile()
			}
			ui.TextArea(&s.ImportJSON, "或粘贴 JSON", "{}").FillWidth().Height(270)
			ui.Text("Velora 完整覆写替换；sing-box 组按 tag 合并；其他合法 JSON 可只读查看。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.TextSecondary)
		} else {
			candidate := *s.ImportCandidate
			ui.Text(fmt.Sprintf("应用后：%d 个代理组 · %d 条规则", len(candidate.Groups), len(candidate.Rules))).FontSize(ui.PageTheme().Metrics.ScaledText(13)).Color(t.TextPrimary)
			field("默认出口", targetName(candidate, nodes, candidate.DefaultTarget), t)
			ui.Scroll().FillWidth().Height(390).Children(func() {
				for _, g := range candidate.Groups {
					ui.Column().FillWidth().Gap(6).Pad(9).Border(1, t.Border).Children(func() {
						ui.Text(g.Name).FontSize(ui.PageTheme().Metrics.ScaledText(14)).Color(t.TextPrimary)
						groupDetails(g, candidate, nodes, t)
						for i, ref := range g.EffectiveOutbounds() {
							field(fmt.Sprintf("出站 %d", i+1), targetName(candidate, nodes, ref)+" · "+ref, t)
						}
					})
				}
				for _, r := range candidate.Rules {
					field(r.Kind+" · "+r.Value, targetName(candidate, nodes, r.Target), t)
				}
			})
		}
		if p.Revision != s.ImportRevision {
			ui.Text("配置版本已变化，请重新打开；不会覆盖新配置。").FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
		if s.ImportError != "" {
			ui.Text(s.ImportError).FontSize(ui.PageTheme().Metrics.ScaledText(12)).Color(t.Danger)
		}
	}, func() {
		if vcomp.Button("取消").Ghost().Clicked() && !s.ImportSaving {
			open = false
		}
		if len(s.ImportRows) > 0 {
			if vcomp.Button("返回 JSON").Secondary().Clicked() {
				s.clearPreview()
				s.ImportError = ""
			}
		} else if s.ImportCandidate == nil {
			if vcomp.Button("校验并预览").Clicked() && !act.Pending {
				if p.Revision != s.ImportRevision {
					s.ImportError = "配置已变化，请重新打开"
					return
				}
				next, err := builder.ImportPolicyJSON([]byte(s.ImportJSON), p, nodes)
				if err != nil {
					s.ImportError = err.Error()
					if rows, parseErr := jsonPreview([]byte(s.ImportJSON)); parseErr == nil {
						s.ImportRows = rows
						s.ImportPage = 0
						s.ImportDetail = -1
						s.ImportDetailPage = 0
					}
					return
				}
				s.ImportCandidate = &next
				s.ImportError = ""
			}
		} else {
			if vcomp.Button("返回 JSON").Secondary().Clicked() && !act.Pending {
				s.ImportCandidate = nil
				s.ImportError = ""
			}
			if vcomp.Button("保存并应用").Clicked() && !act.Pending && act.OnSave != nil {
				if p.Revision != s.ImportRevision {
					s.ImportError = "配置已变化，请重新打开"
					return
				}
				if act.OnSave(s.ImportCandidate.Clone()) {
					s.ImportSaving = true
				}
			}
		}
	})
	s.ImportOpen = open || s.ImportSaving
}
