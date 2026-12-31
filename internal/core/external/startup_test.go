package external

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestRelayStartupDiagnostics(t *testing.T) {
	const private = "private-node-credential"
	for _, tc := range []struct {
		err  error
		want string
	}{
		{startFailure("无法运行内核版本检查", &os.PathError{Op: "open", Path: private, Err: syscall.Errno(1346)}), "无法运行内核版本检查（系统错误 1346）"},
		{startFailure("无法启动内核进程", startFailure("无法创建外部内核进程组", errors.New(private))), "无法创建外部内核进程组"},
		{startFailure("原生配置校验未通过", fmt.Errorf("%s %w", private, context.DeadlineExceeded)), "原生配置校验未通过（超时）"},
		{fmt.Errorf("failed %s", private), "本地配置准备失败"},
		{&os.PathError{Op: "write", Path: private, Err: os.ErrPermission}, "权限不足"},
	} {
		s := RelayStartReason(tc.err)
		if !strings.Contains(s, tc.want) || strings.Contains(s, private) {
			t.Fatalf("unexpected diagnostic: %s", s)
		}
	}
}
