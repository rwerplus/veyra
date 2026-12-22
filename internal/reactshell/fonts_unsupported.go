//go:build (!linux && !windows && !darwin) || (darwin && !cgo)

package reactshell

import "errors"

func platformFontFamilies() ([]string, error) {
	return nil, errors.New("当前桌面构建未启用系统字体枚举")
}
