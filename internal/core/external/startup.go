package external

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// Diagnostics for a relay cross IPC and may be displayed in logs. Only use
// fixed stage names and numeric status codes, never paths, stderr or JSON.
type startupError struct {
	reason string
	cause  error
}

func (e *startupError) Unwrap() error { return e.cause }
func (e *startupError) Error() string {
	var exit *exec.ExitError
	var code syscall.Errno
	switch {
	case errors.Is(e.cause, context.DeadlineExceeded):
		return e.reason + "（超时）"
	case errors.Is(e.cause, context.Canceled):
		return e.reason + "（请求已取消）"
	case errors.As(e.cause, &exit) && exit.ProcessState != nil:
		if runtime.GOOS == "windows" && uint32(exit.ExitCode()) > 0xffff {
			return fmt.Sprintf("%s（退出码 0x%08X）", e.reason, uint32(exit.ExitCode()))
		}
		return fmt.Sprintf("%s（退出码 %d）", e.reason, exit.ExitCode())
	case errors.As(e.cause, &code):
		return fmt.Sprintf("%s（系统错误 %d）", e.reason, code)
	case errors.Is(e.cause, os.ErrPermission):
		return e.reason + "（权限不足）"
	}
	return e.reason
}

func startFailure(reason string, cause error) error {
	var existing *startupError
	if errors.As(cause, &existing) {
		return existing
	}
	return &startupError{reason, cause}
}

// RelayStartReason deliberately ignores arbitrary messages from parsers.
func RelayStartReason(err error) string {
	var failure *startupError
	if errors.As(err, &failure) {
		return failure.Error()
	}
	var file *os.PathError
	if errors.As(err, &file) {
		return startFailure("读取内核或写入临时配置失败", err).Error()
	}
	return startFailure("本地配置准备失败，请检查节点参数和目录权限", err).Error()
}
