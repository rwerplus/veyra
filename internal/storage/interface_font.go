package storage

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Font family is an installed local font name, not CSS, a URL, or a path.
// Backend validates the shape; the native frontend checks actual membership.
func ValidateInterfaceFont(s GlobalSettings) error {
	if s.UIFontMode == "" || s.UIFontMode == "system" || s.UIFontMode == "cjk" {
		return nil
	}
	if s.UIFontMode != "custom" {
		return errors.New("无效字体模式")
	}
	family := strings.TrimSpace(s.UIFontFamily)
	if family == "" || len(family) > 256 || !utf8.ValidString(family) {
		return errors.New("请选择本机已安装字体")
	}
	for _, r := range family {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == ';' || r == '{' || r == '}' {
			return errors.New("无效字体名称")
		}
	}
	return nil
}

func NormalizeInterfaceFont(s *GlobalSettings) {
	s.UIFontFamily = strings.TrimSpace(s.UIFontFamily)
	// Legacy cjk was an implicit default, not explicit user-selected font.
	// New preferences default to the operating system's interface face.
	if s.UIFontMode != "custom" || ValidateInterfaceFont(*s) != nil {
		s.UIFontMode = "system"
		s.UIFontFamily = ""
	}
}
