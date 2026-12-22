// Package overlayjs runs explicitly trusted JavaScript config transforms in a
// disposable local worker. It is not a sandbox for untrusted downloaded code.
// Preview is a pure configuration transform; it never persists or applies it.
package overlayjs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

const (
	WorkerArg        = "__overlay-js-worker"
	MaxScriptBytes   = 64 << 10
	MaxConfigBytes   = 1 << 20
	maxWireBytes     = 8 << 20
	WorkerTimeout    = 5 * time.Second
	engineTimeout    = 2 * time.Second
	softWorkerMemory = 96 << 20
)

var (
	ErrTrustRequired = errors.New("仅允许明确受信任、用户主动运行的本地 JavaScript 覆写脚本")
	ErrInput         = errors.New("JavaScript 覆写输入无效、过大或含无法无损表示的 JSON 数值")
	ErrTimeout       = errors.New("JavaScript 覆写超时或已取消")
	ErrScript        = errors.New("JavaScript 覆写执行失败（语法、运行时或递归错误）")
	ErrOutput        = errors.New("JavaScript main 必须返回不含非 JSON 值的配置对象")
	ErrWorker        = errors.New("JavaScript 覆写工作进程异常退出")
)

// Request contains native configuration JSON. Trusted must be explicitly
// selected by the user for this manual preview; never infer trust from source.
type Request struct {
	Config      json.RawMessage `json:"config"`
	Script      string          `json:"script"`
	ProfileName string          `json:"profile_name"`
	Trusted     bool            `json:"trusted"`
}
type workerReply struct {
	Config json.RawMessage `json:"config,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func validateRequest(req Request) error {
	if !req.Trusted {
		return ErrTrustRequired
	}
	if len(req.Script) == 0 || len(req.Script) > MaxScriptBytes || strings.TrimSpace(req.Script) == "" || len(req.ProfileName) > 1024 || !validJSONStringText(req.Script) || !validJSONStringText(req.ProfileName) {
		return ErrInput
	}
	if err := validateConfig(req.Config); err != nil {
		return ErrInput
	}
	return nil
}

// Preview launches the current executable in WorkerArg mode. main must dispatch
// WorkerArg to ServeWorker before loading GUI/daemon/database or user settings.
// The executable is never taken from the script or configuration.
func Preview(ctx context.Context, req Request) ([]byte, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	binary, err := os.Executable()
	if err != nil || !filepath.IsAbs(binary) {
		return nil, ErrWorker
	}
	return previewCommand(ctx, req, binary, []string{WorkerArg}, workerEnv())
}
func workerEnv() []string {
	env := []string{"GOMEMLIMIT=96MiB", "GOGC=50"}
	// Windows child process may require its own system root for normal startup.
	// No proxy settings, credentials, arbitrary XRAY/Node environment or PATH.
	if runtime.GOOS == "windows" {
		for _, k := range []string{"SystemRoot", "WINDIR"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
	}
	return env
}
func previewCommand(ctx context.Context, req Request, binary string, args, env []string) ([]byte, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	wire, err := json.Marshal(req)
	if err != nil || len(wire) > maxWireBytes {
		return nil, ErrInput
	}
	deadline, cancel := context.WithTimeout(ctx, WorkerTimeout)
	defer cancel()
	cmd := exec.CommandContext(deadline, binary, args...)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(wire)
	cmd.Stderr = io.Discard // script contents and config secrets are never logged
	out := &limitedOutput{limit: maxWireBytes}
	cmd.Stdout = out
	// The default CommandContext cancellation kills the worker process.
	if err := cmd.Run(); err != nil {
		if deadline.Err() != nil {
			return nil, ErrTimeout
		}
		return nil, ErrWorker
	}
	if deadline.Err() != nil {
		return nil, ErrTimeout
	}
	var rep workerReply
	dec := json.NewDecoder(bytes.NewReader(out.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rep); err != nil {
		return nil, ErrWorker
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, ErrWorker
	}
	if rep.Error != "" {
		switch rep.Error {
		case "trust":
			return nil, ErrTrustRequired
		case "input":
			return nil, ErrInput
		case "timeout":
			return nil, ErrTimeout
		case "script":
			return nil, ErrScript
		case "output":
			return nil, ErrOutput
		default:
			return nil, ErrWorker
		}
	}
	if err := validateConfig(rep.Config); err != nil {
		return nil, ErrOutput
	}
	return append([]byte(nil), rep.Config...), nil
}

type limitedOutput struct {
	buf   bytes.Buffer
	limit int
}

func (o *limitedOutput) Write(b []byte) (int, error) {
	if len(b) > o.limit-o.buf.Len() {
		return 0, errors.New("worker response too large")
	}
	return o.buf.Write(b)
}
func (o *limitedOutput) Bytes() []byte { return o.buf.Bytes() }

// ServeWorker is exclusively for the standalone executable command. It reads
// one bounded message and replies with one JSON message. Exit after the call;
// the memory limit is a Go GC target, not a hard operating-system memory cap.
func ServeWorker(in io.Reader, out io.Writer) int {
	debug.SetMemoryLimit(softWorkerMemory)
	debug.SetGCPercent(50)
	raw, err := io.ReadAll(io.LimitReader(in, maxWireBytes+1))
	if err != nil || len(raw) > maxWireBytes {
		return writeWorkerReply(out, workerReply{Error: "input"})
	}
	// Strict wire JSON also rejects duplicate keys, including spoofed trust fields.
	if err := validateJSON(raw, maxWireBytes, false); err != nil {
		return writeWorkerReply(out, workerReply{Error: "input"})
	}
	var req Request
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return writeWorkerReply(out, workerReply{Error: "input"})
	}
	if err := validateRequest(req); err != nil {
		return writeWorkerReply(out, workerReply{Error: codeFor(err)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), engineTimeout)
	defer cancel()
	cfg, err := runEngine(ctx, req)
	if err != nil {
		return writeWorkerReply(out, workerReply{Error: codeFor(err)})
	}
	return writeWorkerReply(out, workerReply{Config: cfg})
}
func writeWorkerReply(out io.Writer, rep workerReply) int {
	if err := json.NewEncoder(out).Encode(rep); err != nil {
		return 2
	}
	return 0
}
func codeFor(err error) string {
	switch {
	case errors.Is(err, ErrTrustRequired):
		return "trust"
	case errors.Is(err, ErrInput):
		return "input"
	case errors.Is(err, ErrTimeout):
		return "timeout"
	case errors.Is(err, ErrScript):
		return "script"
	case errors.Is(err, ErrOutput):
		return "output"
	default:
		return "worker"
	}
}

// ErrorDescription is useful for UI without ever attaching raw script content.
func ErrorDescription(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprint(err)
}
