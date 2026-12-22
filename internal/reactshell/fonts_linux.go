//go:build linux

package reactshell

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

func platformFontFamilies() ([]string, error) {
	// Fontconfig's fc-list reads the actual user/system font database. A
	// fixed executable/argument, no shell or path from the renderer.
	const executable = "/usr/bin/fc-list"
	if s, err := os.Stat(executable); err != nil || !s.Mode().IsRegular() {
		return nil, errors.New("Linux 未安装 Fontconfig 字体枚举工具")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "-f", "%{family}\n")
	raw, err := cmd.Output()
	if err != nil || len(raw) > 2<<20 {
		return nil, errors.New("Linux 字体枚举失败")
	}
	var names []string
	for _, line := range strings.Split(string(raw), "\n") {
		names = append(names, strings.Split(line, ",")...)
	}
	return names, nil
}
