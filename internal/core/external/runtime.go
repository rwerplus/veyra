// Package external supervises official, separately installed network cores.
package external

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"veyra/internal/api"
	"veyra/internal/core/drivers/mihomo"
	"veyra/internal/core/drivers/xray"
	"veyra/internal/core/manager"
	"veyra/internal/core/singbox"
)

type State struct {
	Kind, Version, Mode                     string
	Port                                    int
	Running, StatsAvailable, ModesAvailable bool
	StartedAt                               time.Time
}
type controlled interface {
	Ready(context.Context) error
	Stats(context.Context) (int64, int64, int64, error)
	Connections(context.Context) ([]singbox.ActiveConnection, error)
	CloseConnection(context.Context, string) error
	Mode(context.Context, string) error
	CurrentMode(context.Context) (string, error)
}
type session struct {
	info       manager.Installed
	state      State
	raw        []byte
	dir        string
	cmd        *exec.Cmd
	done       chan struct{}
	exitErr    error // published by closing done
	control    controlled
	diagnostic *limitedDiagnostic
	secret     string
}
type Supervisor struct {
	mu               sync.Mutex
	root             string
	profileInterface string
	active           *session
	onExit           func()
	diagnostic       io.Writer
}

func New(root string, onExit func()) *Supervisor { return &Supervisor{root: root, onExit: onExit} }

// NewProfile owns a single managed Xray relay. Generic native cores have no NIC override.
func NewProfile(root string, onExit func(), iface string) *Supervisor {
	return &Supervisor{root: root, onExit: onExit, profileInterface: iface}
}

// ProfileInterface describes the immutable supervisor configuration, not a settings draft.
func (s *Supervisor) ProfileInterface() string {
	return s.profileInterface
}

func (s *Supervisor) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		return State{}
	}
	st := s.active.state
	select {
	case <-s.active.done:
		st.Running = false
	default:
	}
	return st
}
func validKind(kind string) bool { return kind == "sing-box" || kind == "mihomo" || kind == "xray" }
func commandArgs(kind, path, dir string, check bool) []string {
	switch kind {
	case "mihomo":
		if check {
			return mihomo.CheckArgs(path, dir)
		}
		return mihomo.RunArgs(path, dir)
	case "xray":
		if check {
			return xray.CheckArgs(path, dir)
		}
		return xray.RunArgs(path, dir)
	default:
		if check {
			return []string{"check", "-c", path}
		}
		return []string{"run", "-c", path}
	}
}
func prepare(kind string, raw []byte, port, controller int, secret string) ([]byte, error) {
	if len(raw) == 0 || len(raw) > 1<<20 {
		return nil, errors.New("原生配置为空或超过 1 MiB")
	}
	switch kind {
	case "mihomo":
		return mihomo.Prepare(raw, port, controller, secret)
	case "xray":
		return xray.Prepare(raw, port, controller, secret)
	case "sing-box":
		return prepareSing(raw, port, controller, secret)
	default:
		return nil, errors.New("不支持的内核")
	}
}

// External sing-box accepts a native config (official CLI performs its full
// version-specific validation). The supervisor owns all ingress and control.
func prepareSing(raw []byte, port, controller int, secret string) ([]byte, error) {
	if err := strictJSONObject(raw); err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, errors.New("sing-box 需要 JSON 对象")
	}
	for _, k := range []string{"services", "endpoints", "network_namespaces", "certificate_providers"} {
		if v, ok := obj[k]; ok && string(v) != "null" && string(v) != "[]" && string(v) != "{}" {
			return nil, fmt.Errorf("暂不允许外置 sing-box 的 %s", k)
		}
	}
	tag := "mixed-in"
	if v, ok := obj["inbounds"]; ok {
		var ins []map[string]json.RawMessage
		if json.Unmarshal(v, &ins) != nil {
			return nil, errors.New("inbounds 必须为数组")
		}
		for _, i := range ins {
			var typ string
			_ = json.Unmarshal(i["type"], &typ)
			if typ != "mixed" {
				return nil, errors.New("外置 sing-box 只接管 mixed 入站；TUN 或其他监听未接入")
			}
			for field := range i {
				if field != "type" && field != "tag" && field != "listen" && field != "listen_port" {
					return nil, fmt.Errorf("暂不支持原 mixed 入站字段 %s；请先调整配置", field)
				}
			}
			if b, ok := i["tag"]; ok {
				if json.Unmarshal(b, &tag) != nil || tag == "" {
					return nil, errors.New("无效的 mixed tag")
				}
			}
		}
		if len(ins) > 1 {
			return nil, errors.New("只支持一个由 Velora 管理的 mixed 入站")
		}
	}
	if v, ok := obj["experimental"]; ok && string(v) != "{}" && string(v) != "null" {
		return nil, errors.New("experimental 由内核管理器接管，请删除原有实验 API/缓存配置")
	}
	set := func(k string, v any) { obj[k], _ = json.Marshal(v) }
	set("inbounds", []any{map[string]any{"type": "mixed", "tag": tag, "listen": "127.0.0.1", "listen_port": port}})
	set("experimental", map[string]any{"clash_api": map[string]any{"external_controller": net.JoinHostPort("127.0.0.1", strconv.Itoa(controller)), "secret": secret, "default_mode": "rule"}})
	// Reject external local file paths rather than let an imported document read
	// or overwrite arbitrary user data. Inline/HTTPS sources are handled natively.
	var walk func(any) error
	walk = func(v any) error {
		switch a := v.(type) {
		case map[string]any:
			for k, x := range a {
				switch k {
				case "path", "certificate_path", "key_path", "private_key_path", "private_key_file", "log_file", "output", "external_ui":
					if str, ok := x.(string); x != nil && (!ok || str != "") {
						return fmt.Errorf("不支持原生配置中的本地路径字段 %s", k)
					}
				}
				if err := walk(x); err != nil {
					return err
				}
			}
		case []any:
			for _, x := range a {
				if err := walk(x); err != nil {
					return err
				}
			}
		}
		return nil
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("无效 JSON")
	}
	if err := walk(parsed); err != nil {
		return nil, err
	}
	return json.MarshalIndent(obj, "", "  ")
}

// Never let inherited CLASH_/XRAY_ overrides, proxy variables or a user
// home directory supersede the validated private configuration.
func childEnv(dir string, info manager.Installed) []string {
	env := []string{"HOME=" + dir, "USERPROFILE=" + dir, "APPDATA=" + dir, "LOCALAPPDATA=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_DATA_HOME=" + dir, "XDG_CACHE_HOME=" + dir, "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir}
	for _, e := range os.Environ() {
		key, _, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(key) {
		case "SYSTEMROOT", "WINDIR", "LANG", "LC_ALL", "LC_CTYPE":
			env = append(env, e)
		}
	}
	if info.Kind == "xray" {
		env = append(env, "XRAY_LOCATION_ASSET="+filepath.Dir(info.Path), "XRAY_JSON_STRICT=true")
	}
	return env
}
func versionMatches(out, version string) bool {
	want := strings.TrimPrefix(version, "v")
	for _, part := range strings.FieldsFunc(out, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("()[],:", r) }) {
		if strings.TrimPrefix(part, "v") == want {
			return true
		}
	}
	return false
}

// Linux sends Pdeathsig on exit of the creating thread. Keep that thread
// alive until Wait finishes, including for version and validation commands.
func runCoreCommand(cmd *exec.Cmd, started chan<- error) error {
	if runtime.GOOS == "linux" {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	err := configureCommand(cmd)
	if err == nil {
		cmd.WaitDelay = time.Second
		err = cmd.Start()
	}
	if started != nil {
		started <- err
	}
	if err != nil {
		return err
	}
	return cmd.Wait()
}

func strictJSONObject(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 64 {
			return errors.New("配置嵌套过深")
		}
		t, e := dec.Token()
		if e != nil {
			return e
		}
		d, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		switch d {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				k, e := dec.Token()
				if e != nil {
					return e
				}
				key, ok := k.(string)
				if !ok {
					return errors.New("无效 JSON 键")
				}
				lower := strings.ToLower(key)
				if seen[lower] || lower != key {
					return fmt.Errorf("重复或非标准 JSON 键 %s", key)
				}
				seen[lower] = true
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		case '[':
			for dec.More() {
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		default:
			return errors.New("无效 JSON")
		}
		_, e = dec.Token()
		return e
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("只允许一个 JSON 文档")
	}
	return nil
}
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
func portAvailable(port int) error {
	l, e := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if e != nil {
		return startFailure("本地代理端口已被占用", e)
	}
	return l.Close()
}

// Check uses the real installed executable's native config validation command.
func (s *Supervisor) Check(ctx context.Context, info manager.Installed, raw []byte, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tmp, err := s.stage(ctx, info, raw, port)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp.dir)
	return nil
}
func (s *Supervisor) stage(ctx context.Context, info manager.Installed, raw []byte, port int) (*session, error) {
	if !validKind(info.Kind) || !filepath.IsAbs(info.Path) || port < 1024 || port > 65535 {
		return nil, errors.New("无效的已安装内核或本地端口")
	}
	file, err := os.Open(info.Path)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, err = io.Copy(h, io.LimitReader(file, 512<<20))
	closeErr := file.Close()
	if err != nil || closeErr != nil || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), info.SHA256) {
		return nil, startFailure("内核文件完整性校验失败", nil)
	}
	ctrl, err := freePort()
	if err != nil {
		return nil, err
	}
	if ctrl == port {
		ctrl, err = freePort()
		if err != nil || ctrl == port {
			return nil, errors.New("无法分配管理端口")
		}
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, err
	}
	secret := hex.EncodeToString(key[:])
	var data []byte
	if s.profileInterface != "" {
		if info.Kind != "xray" {
			return nil, errors.New("仅支持给 Xray 节点指定出口网卡")
		}
		data, err = xray.PrepareBoundProfile(raw, port, ctrl, s.profileInterface)
	} else {
		data, err = prepare(info.Kind, raw, port, ctrl, secret)
	}
	if err != nil {
		return nil, err
	}
	if err = api.PreparePrivateDir(s.root); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(s.root, "session-")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	if err = api.PreparePrivateDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "config.json")
	if info.Kind == "mihomo" {
		path = filepath.Join(dir, "config.yaml")
		seedMihomoData(s.active, info, raw, dir)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		return nil, err
	}
	if err = api.SecurePrivateFile(path); err != nil {
		return nil, err
	}
	versionCtx, cancelVersion := context.WithTimeout(ctx, 5*time.Second)
	args := []string{"version"}
	if info.Kind == "mihomo" {
		args = mihomo.VersionArgs()
	} else if info.Kind == "xray" {
		args = xray.VersionArgs()
	}
	versionCmd := exec.CommandContext(versionCtx, info.Path, args...)
	versionCmd.Dir = dir
	versionCmd.Env = childEnv(dir, info)
	var out limitedDiagnostic
	versionCmd.Stdout, versionCmd.Stderr = &out, &out
	versionErr := runCoreCommand(versionCmd, nil)
	versionContextErr := versionCtx.Err()
	cancelVersion()
	if versionErr != nil {
		return nil, startFailure("无法运行内核版本检查", errors.Join(versionContextErr, versionErr))
	}
	if out.truncated || !versionMatches(out.String(), info.Version) {
		return nil, startFailure("真实内核版本未匹配已校验的安装版本", nil)
	}
	checkCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	check := exec.CommandContext(checkCtx, info.Path, commandArgs(info.Kind, path, dir, true)...)
	check.Dir = dir
	check.Env = childEnv(dir, info)
	check.Stdout, check.Stderr = io.Discard, io.Discard
	var diagnostic limitedDiagnostic
	if s.diagnostic != nil {
		check.Stdout, check.Stderr = &diagnostic, &diagnostic
	}
	if err = runCoreCommand(check, nil); err != nil {
		if s.diagnostic != nil {
			fmt.Fprintf(s.diagnostic, "native %s configuration diagnostic (synthetic CI only): %s\n", info.Kind, strings.ReplaceAll(diagnostic.String(), secret, "[redacted]"))
		}
		return nil, startFailure("原生配置校验未通过，请检查节点参数和内核版本", errors.Join(checkCtx.Err(), err))
	}
	x := &session{info: info, state: State{Kind: info.Kind, Version: info.Version, Port: port}, raw: append([]byte(nil), raw...), dir: dir, done: make(chan struct{})}
	if info.Kind != "xray" {
		x.control = mihomo.NewClient(ctrl, secret)
		x.state.StatsAvailable = true
		x.state.ModesAvailable = true
	}
	x.cmd = exec.Command(info.Path, commandArgs(info.Kind, path, dir, false)...)
	x.cmd.Dir = dir
	x.cmd.Env = childEnv(dir, info)
	x.cmd.Stdout, x.cmd.Stderr = io.Discard, io.Discard
	if s.diagnostic != nil {
		x.diagnostic = &limitedDiagnostic{}
		x.secret = secret
		x.cmd.Stdout, x.cmd.Stderr = x.diagnostic, x.diagnostic
	}
	ok = true
	return x, nil
}
func waitSOCKS(ctx context.Context, port int) error {
	c, err := (&net.Dialer{Timeout: 50 * time.Millisecond}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		return err
	}
	var reply [2]byte
	if _, err = io.ReadFull(c, reply[:]); err != nil {
		return err
	}
	if reply != [2]byte{5, 0} {
		return errors.New("本机 SOCKS5 握手失败")
	}
	return nil
}
func (s *Supervisor) launch(ctx context.Context, x *session) error {
	if err := portAvailable(x.state.Port); err != nil {
		return err
	}
	started := make(chan error)
	go func() {
		x.exitErr = runCoreCommand(x.cmd, started)
		close(x.done)
		s.exited(x)
	}()
	if err := <-started; err != nil {
		return startFailure("无法启动内核进程", err)
	}
	startup := 12 * time.Second
	if x.info.Kind == "mihomo" && bytes.Contains(x.raw, []byte("rule-providers")) {
		startup = 50 * time.Second
	}
	retry := 12 * time.Millisecond
	deadline, cancel := context.WithTimeout(ctx, startup)
	defer cancel()
	for {
		select {
		case <-x.done:
			return startFailure("内核进程在启动过程中退出", x.exitErr)
		case <-deadline.Done():
			_ = s.kill(x)
			return startFailure("内核本地监听或管理接口未就绪", deadline.Err())
		default:
		}
		if err := waitSOCKS(deadline, x.state.Port); err == nil {
			if x.control == nil || x.control.Ready(deadline) == nil {
				if x.info.Kind == "mihomo" {
					mc, ok := x.control.(*mihomo.Client)
					if !ok {
						return errors.New("Mihomo 控制接口不可用")
					}
					if err := mc.CheckMihomoReadback(deadline, x.raw, x.state.Port); err != nil {
						select {
						case <-deadline.Done():
						case <-time.After(150 * time.Millisecond):
						}
						continue
					}
					if err := mc.WaitBuiltinProviders(deadline, x.raw); err != nil {
						return err
					}
					if err := mc.MihomoStartupBarrier(deadline); err != nil {
						return fmt.Errorf("Mihomo 启动同步失败: %w", err)
					}
					if err := mc.CheckMihomoReadback(deadline, x.raw, x.state.Port); err != nil {
						return fmt.Errorf("Mihomo 配置回读失败: %w", err)
					}
					if err := mc.WaitBuiltinProviders(deadline, x.raw); err != nil {
						return err
					}
				}
				select {
				case <-x.done:
					return startFailure("核心未持续运行", x.exitErr)
				default:
				}
				x.state.Running = true
				x.state.StartedAt = time.Now()
				if x.control != nil {
					mode, err := x.control.CurrentMode(deadline)
					if err != nil {
						x.state.ModesAvailable = false
					} else {
						x.state.Mode = mode
					}
				}
				return nil
			}
		}
		select {
		case <-deadline.Done():
		case <-time.After(retry):
			retry = min(150*time.Millisecond, retry*2)
		}
	}
}
func (s *Supervisor) kill(x *session) error {
	if x == nil {
		return nil
	}
	select {
	case <-x.done:
		_ = os.RemoveAll(x.dir)
		return nil
	default:
	}
	if x.cmd.Process == nil {
		_ = os.RemoveAll(x.dir)
		return nil
	}
	err := x.cmd.Process.Kill()
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	select {
	case <-x.done:
		_ = os.RemoveAll(x.dir)
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("未能确认内核进程已终止")
	}
}
func (s *Supervisor) exited(x *session) {
	s.mu.Lock()
	unexpected := s.active == x
	s.mu.Unlock()
	if unexpected && s.onExit != nil {
		s.onExit()
	}
}

// Start prevalidates candidate before replacing current external core and
// restores the previous version/config if the new process fails readiness.
func (s *Supervisor) Start(ctx context.Context, info manager.Installed, raw []byte, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.stage(ctx, info, raw, port)
	if err != nil {
		return err
	}
	old := s.active
	if old != nil {
		if err = s.kill(old); err != nil {
			_ = os.RemoveAll(next.dir)
			return err
		}
		s.active = nil
	}
	if err = s.launch(ctx, next); err != nil {
		if stopErr := s.kill(next); stopErr != nil {
			s.active = next
			return fmt.Errorf("新内核启动失败且无法确认已停止：%v / %v", err, stopErr)
		}
		_ = os.RemoveAll(next.dir)
		if old != nil {
			restoreCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			restored, re := s.stage(restoreCtx, old.info, old.raw, old.state.Port)
			if re == nil {
				re = s.launch(restoreCtx, restored)
			}
			if re == nil {
				s.active = restored
				return fmt.Errorf("新内核启动失败，已恢复原版本：%w", err)
			}
			if restored != nil {
				_ = s.kill(restored)
				_ = os.RemoveAll(restored.dir)
			}
			return fmt.Errorf("新内核启动及回滚失败：%v / %v", err, re)
		}
		return err
	}
	s.active = next
	return nil
}
func (s *Supervisor) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.active
	if err := s.kill(x); err != nil {
		return err
	}
	s.active = nil
	return nil
}
func (s *Supervisor) Stats(ctx context.Context) (singbox.TrafficStats, error) {
	s.mu.Lock()
	x := s.active
	s.mu.Unlock()
	if x == nil || x.control == nil {
		return singbox.TrafficStats{}, errors.New("此内核不提供连接统计")
	}
	up, down, active, err := x.control.Stats(ctx)
	return singbox.TrafficStats{UploadBytes: up, DownloadBytes: down, ActiveConns: active}, err
}
func (s *Supervisor) Connections(ctx context.Context) ([]singbox.ActiveConnection, error) {
	s.mu.Lock()
	x := s.active
	s.mu.Unlock()
	if x == nil || x.control == nil {
		return nil, errors.New("此内核不提供连接列表")
	}
	return x.control.Connections(ctx)
}
func (s *Supervisor) CloseConnection(ctx context.Context, id string) error {
	s.mu.Lock()
	x := s.active
	s.mu.Unlock()
	if x == nil || x.control == nil {
		return errors.New("此内核不支持断开单条连接")
	}
	return x.control.CloseConnection(ctx, id)
}
func (s *Supervisor) Mode(ctx context.Context, mode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.active
	if x == nil || !x.state.ModesAvailable {
		return errors.New("当前内核不支持规则/全局/直连切换")
	}
	if err := x.control.Mode(ctx, mode); err != nil {
		return err
	}
	actual, err := x.control.CurrentMode(ctx)
	if err != nil {
		return err
	}
	x.state.Mode = actual
	if actual != mode {
		return errors.New("内核未确认所选模式")
	}
	return nil
}

// CurrentConfig returns a private copy of the running native document; callers
// must not expose credentials in logs or use a stale saved file to edit routing.
func (s *Supervisor) CurrentConfig() (State, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.active
	if x == nil {
		return State{}, nil
	}
	st := x.state
	select {
	case <-x.done:
		st.Running = false
		return st, nil
	default:
	}
	if !st.Running {
		return st, nil
	}
	return st, append([]byte(nil), x.raw...)
}

// Only the synthetic CI fixture sets Supervisor.diagnostic. Production never
// captures a native configuration error that might quote private node data.
type limitedDiagnostic struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
}

func (l *limitedDiagnostic) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.String() }
func (s *Supervisor) dumpSyntheticDiagnostic() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.diagnostic != nil && s.active != nil && s.active.diagnostic != nil {
		x := s.active
		payload := x.diagnostic.String()
		if x.secret != "" {
			payload = strings.ReplaceAll(payload, x.secret, "[redacted]")
		}
		fmt.Fprintf(s.diagnostic, "native %s runtime diagnostic (synthetic CI only): %s\n", x.info.Kind, payload)
	}
}

func (l *limitedDiagnostic) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(p)
	left := 16384 - l.buf.Len()
	if n > left {
		l.truncated = true
		p = p[:left]
	}
	if left > 0 {
		_, _ = l.buf.Write(p)
	}
	return n, nil
}
