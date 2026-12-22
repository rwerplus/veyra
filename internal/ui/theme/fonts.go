package theme

import "strings"

// RecommendedInterfaceFont prefers platform-appropriate CJK sans-serif
// families (not a Latin-only face forcing Chinese glyph fallback). Select only
// a family that the actual native text engine reports installed.
func RecommendedInterfaceFont(goos string, available []string) string {
	preferences := map[string][]string{
		"windows": {"Microsoft YaHei UI", "Microsoft YaHei", "微软雅黑", "Segoe UI"},
		"darwin":  {"PingFang SC", "Heiti SC"},
		"linux":   {"Noto Sans CJK SC", "Source Han Sans SC", "Noto Sans SC", "WenQuanYi Micro Hei"},
	}
	for _, preferred := range preferences[goos] {
		for _, installed := range available {
			if strings.EqualFold(preferred, installed) {
				return installed
			}
		}
	}
	return ""
}
