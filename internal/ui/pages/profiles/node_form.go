package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
	"veyra/internal/parser"
	vcomp "veyra/internal/ui/components"
	"veyra/internal/ui/theme"
)

type nodeForm struct {
	Config                       parser.NodeConfig
	Original                     string
	ALPN, Ports, Up, Down, Alter string
	Error                        string
}

func (f *nodeForm) load(raw string) error {
	cfg, e := parser.DecodeNodeConfig(raw)
	if e != nil {
		return errors.New("节点参数 JSON 无效，请在高级参数中修复")
	}
	*f = nodeForm{Config: cfg, Original: raw, ALPN: strings.Join(cfg.ALPN, ","), Ports: strings.Join(cfg.ServerPorts, ","), Up: strconv.Itoa(cfg.UpMbps), Down: strconv.Itoa(cfg.DownMbps), Alter: strconv.Itoa(cfg.AlterID)}
	return nil
}
func parseNumber(raw string, max int) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	n, e := strconv.Atoi(strings.TrimSpace(raw))
	if e != nil || n < 0 || n > max {
		return 0, errors.New("数字参数超出允许范围")
	}
	return n, nil
}
func splitNonEmpty(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
func (f *nodeForm) encode() (string, error) {
	c := f.Config
	var e error
	c.UpMbps, e = parseNumber(f.Up, 1000000)
	if e != nil {
		return "", e
	}
	c.DownMbps, e = parseNumber(f.Down, 1000000)
	if e != nil {
		return "", e
	}
	c.AlterID, e = parseNumber(f.Alter, 65535)
	if e != nil {
		return "", e
	}
	c.ALPN = splitNonEmpty(f.ALPN)
	c.ServerPorts = nil
	for _, p := range splitNonEmpty(f.Ports) {
		p = strings.ReplaceAll(p, "-", ":")
		v := strings.Split(p, ":")
		if len(v) == 1 {
			v = append(v, v[0])
		}
		if len(v) != 2 {
			return "", errors.New("端口范围格式应为 443,5000-6000")
		}
		lo, e := strconv.Atoi(v[0])
		hi, e2 := strconv.Atoi(v[1])
		if e != nil || e2 != nil || lo < 1 || hi < lo || hi > 65535 {
			return "", errors.New("端口范围无效")
		}
		c.ServerPorts = append(c.ServerPorts, fmt.Sprintf("%d:%d", lo, hi))
	}
	if c.HopInterval != "" {
		d, e := time.ParseDuration(c.HopInterval)
		if e != nil || d <= 0 || len(c.ServerPorts) == 0 {
			return "", errors.New("跳跃间隔须为正时长（如 30s）且设置端口范围")
		}
	}
	if c.Insecure {
		return "", errors.New("安全模式不允许跳过 TLS 证书验证")
	}
	// Keep unknown stored fields exactly as opaque JSON rather than losing them
	// through typed decoding. Known fields are replaced even when cleared.
	original := map[string]json.RawMessage{}
	if strings.TrimSpace(f.Original) != "" {
		if e = json.Unmarshal([]byte(f.Original), &original); e != nil || original == nil {
			return "", errors.New("高级参数必须为 JSON 对象")
		}
	}
	old, e := parser.DecodeNodeConfig(f.Original)
	if e != nil {
		return "", e
	}
	if reflect.DeepEqual(c, old) {
		return f.Original, nil
	}
	// A share URI copied from old credentials must not masquerade as current.
	c.RawURI = ""
	encoded, e := json.Marshal(c)
	if e != nil {
		return "", e
	}
	fields := map[string]json.RawMessage{}
	if e = json.Unmarshal(encoded, &fields); e != nil {
		return "", e
	}
	typ := reflect.TypeOf(c)
	for i := 0; i < typ.NumField(); i++ {
		name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if name != "" {
			delete(original, name)
		}
	}
	for k, v := range fields {
		original[k] = v
	}
	out, e := json.Marshal(original)
	return string(out), e
}

func renderNodeForm(f *nodeForm, protocol string, t theme.Tokens) {
	c := &f.Config
	text := func(label string, ptr *string, placeholder string) {
		ui.Text(label).Color(t.TextSecondary)
		ui.TextField(ptr, label, placeholder).FillWidth()
	}
	secret := func(label string, ptr *string) {
		ui.Text(label).Color(t.TextSecondary)
		ui.TextField(ptr, label, "").Secure().FillWidth()
	}
	choice := func(label string, ptr *string, vals []string) {
		ui.Text(label).Color(t.TextSecondary)
		ui.TextField(ptr, label, choosePlaceholder(vals)).FillWidth()
		ui.Row().Gap(5).Children(func() {
			for _, v := range vals {
				value := v
				label := value
				if label == "" {
					label = "无"
				}
				vcomp.ModeChoice(label, *ptr == value, false, t, func() { *ptr = value })
			}
		})
	}
	title := func(s string) { vcomp.HairlineH(t); ui.Text(s).Color(t.TextPrimary) }
	protocol = strings.ToLower(protocol)
	title("认证")
	switch protocol {
	case "vless", "vmess":
		secret("UUID", &c.UUID)
	case "tuic":
		secret("UUID", &c.UUID)
		secret("密码", &c.Password)
	case "ss", "shadowsocks":
		text("加密方法", &c.Method, "aes-256-gcm")
		secret("密码", &c.Password)
	case "socks", "socks5", "http", "https":
		text("用户名", &c.Username, "")
		secret("密码", &c.Password)
	default:
		secret("认证密码", &c.Password)
	}
	switch protocol {
	case "vless":
		choice("Flow", &c.Flow, []string{"", "xtls-rprx-vision"})
	case "vmess":
		choice("Security", &c.Security, []string{"auto", "aes-128-gcm", "chacha20-poly1305"})
		text("Alter ID", &f.Alter, "0")
	case "hy2", "hysteria2":
		title("QUIC 与混淆")
		text("端口跳跃（逗号 / 范围）", &f.Ports, "443,5000-6000")
		text("跳跃间隔", &c.HopInterval, "30s")
		choice("混淆方式", &c.Obfs, []string{"", "salamander"})
		if c.Obfs != "" {
			secret("混淆密码", &c.ObfsPassword)
		}
		text("上行 Mbps（0 自动）", &f.Up, "0")
		text("下行 Mbps（0 自动）", &f.Down, "0")
	case "tuic":
		title("QUIC 参数")
		choice("拥塞控制", &c.CongestionControl, []string{"bbr", "cubic", "new_reno"})
		choice("UDP 转发", &c.UDPRelayMode, []string{"native", "quic"})
		vcomp.Switch(&c.ZeroRTT, "0-RTT 握手", t)
	}
	if protocol == "vless" || protocol == "vmess" || protocol == "trojan" {
		title("传输")
		text("传输类型", &c.Network, "tcp / ws / grpc / http / httpupgrade")
		ui.Row().Gap(5).Children(func() {
			for _, network := range []string{"tcp", "ws", "grpc", "http"} {
				n := network
				vcomp.ModeChoice(n, c.Network == n || n == "tcp" && c.Network == "", false, t, func() { c.Network = n })
			}
		})
		switch c.Network {
		case "grpc":
			text("ServiceName", &c.ServiceName, "")
		case "ws", "http", "h2", "httpupgrade":
			text("Path", &c.Path, "/")
			text("Host", &c.Host, "")
		}
	}
	if protocol != "ss" && protocol != "shadowsocks" && protocol != "socks" && protocol != "socks5" {
		title("TLS 与证书")
		forced := protocol == "hy2" || protocol == "hysteria2" || protocol == "tuic" || protocol == "trojan"
		if forced {
			vcomp.TogglePill("TLS（协议需要）", true, false, false, t, func() {})
		} else {
			vcomp.Switch(&c.TLS, "TLS", t)
		}
		if protocol == "vless" {
			vcomp.Switch(&c.Reality, "Reality", t)
		}
		if c.TLS || forced || c.Reality {
			text("SNI / 服务器名称", &c.SNI, "example.com")
			text("ALPN（逗号分隔）", &f.ALPN, "h2,http/1.1")
			if protocol != "hy2" && protocol != "hysteria2" && protocol != "tuic" {
				text("uTLS 指纹", &c.Fingerprint, "chrome")
			}
			if protocol == "vless" || protocol == "vmess" || protocol == "trojan" || protocol == "http" || protocol == "https" {
				if !c.Reality || c.TLSRecordFragment {
					vcomp.Switch(&c.TLSRecordFragment, "TLS 记录分片", t)
					if c.TLSRecordFragment {
						ui.Wrap("仅适用含域名 SNI 的 TCP TLS；不会关闭证书校验。").Color(t.TextMuted).FillWidth()
					}
				}
			}
			if c.Reality {
				text("公钥", &c.RealityPubKey, "")
				text("Short ID", &c.RealityShortID, "")
			}
		}
		if c.TLSRecordFragment && (protocol == "hy2" || protocol == "hysteria2" || protocol == "tuic" || !(c.TLS || forced) || c.Reality) {
			ui.Wrap("当前协议或 TLS 模式不支持已配置的 TLS 记录分片。").FillWidth().Color(t.Warning)
			if vcomp.Button("关闭分片").Small().Clicked() {
				c.TLSRecordFragment = false
			}
		}
		if c.Insecure {
			ui.Wrap("旧配置要求跳过证书验证，无法安全启动。").FillWidth().Color(t.Danger)
			if vcomp.Button("恢复证书验证").Small().Clicked() {
				c.Insecure = false
			}
		} else {
			vcomp.TogglePill("证书验证", true, false, false, t, func() {})
		}
	}
	if c.TLSRecordFragment && (protocol == "ss" || protocol == "shadowsocks" || protocol == "socks" || protocol == "socks5") {
		ui.Wrap("当前协议不支持 TLS 记录分片。").FillWidth().Color(t.Warning)
		if vcomp.Button("关闭分片").Small().Clicked() {
			c.TLSRecordFragment = false
		}
	}
	if f.Error != "" {
		ui.Wrap(f.Error).FillWidth().Color(t.Danger)
	}
}
func choosePlaceholder(vals []string) string { return strings.Join(vals, " / ") }
