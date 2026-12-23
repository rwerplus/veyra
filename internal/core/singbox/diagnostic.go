package singbox

import (
	"strings"

	boxlog "github.com/sagernet/sing-box/log"
)

const RealityVerificationFailed = "REALITY 验证失败，请核对服务端公钥、短 ID 和 SNI"

// The core can include credentials, addresses, URLs and user-controlled node
// names in raw errors. Classify real diagnostics rather than forwarding raw
// output into the daemon ring or IPC. No silently ignored warnings/errors.
type platformDiagnostics struct{ sink LogSink }

func (p platformDiagnostics) DisableColors() bool { return true }
func (p platformDiagnostics) WriteMessage(level boxlog.Level, message string) {
	if p.sink == nil || level > boxlog.LevelWarn {
		return
	}
	severity := "warn"
	if level <= boxlog.LevelError {
		severity = "error"
	}
	p.sink(severity, DiagnosticReason(message))
}

// DiagnosticReason provides a specific, bounded category for errors received
// from real core callbacks (not an assertion of remote connection success).
func DiagnosticReason(raw string) string {
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "xhttp 传输要求"):
		return "XHTTP 传输要求 Xray 内核，内嵌 sing-box 不支持"
	case strings.Contains(s, "内嵌 sing-box 不支持此传输"):
		return "内嵌 sing-box 不支持此传输类型"
	case strings.Contains(s, "tls 记录分片"):
		return "此节点的协议、TLS 模式或域名 SNI 不支持 TLS 记录分片"
	case strings.Contains(s, "局域网认证监听回读失败"):
		return "局域网认证监听回读失败，请检查私网地址与端口"
	case strings.Contains(s, "跳过 tls") || strings.Contains(s, "跳过 tls 证书"):
		return "节点要求跳过 TLS 证书验证；当前安全模式不允许"
	case strings.Contains(s, "reality verification failed"):
		return RealityVerificationFailed
	case strings.Contains(s, "certificate") || strings.Contains(s, "x509") || strings.Contains(s, "tls handshake"):
		return "TLS 握手或证书校验失败，请核对服务器证书和 SNI"
	case strings.Contains(s, "authentication") || strings.Contains(s, "unauthorized") || strings.Contains(s, "auth failed") || strings.Contains(s, "status code: 401") || strings.Contains(s, "status code: 403"):
		return "远端认证失败，请核对协议和认证信息"
	case strings.Contains(s, "probe unexpected http status"):
		return "代理连通性检测未返回预期 HTTP 204；请检查节点和测试目标"
	case strings.Contains(s, "address already in use") || strings.Contains(s, "only one usage of each socket"):
		return "本地代理端口已被占用"
	case strings.Contains(s, "connection refused"):
		return "目标连接被拒绝"
	case strings.Contains(s, "deadline exceeded") || strings.Contains(s, "timeout") || strings.Contains(s, "no recent network activity") || strings.Contains(s, "timed out"):
		return "连接超时；HY2 等 QUIC 协议还需要 UDP 连通性"
	case strings.Contains(s, "no such host") || strings.Contains(s, "dns") || strings.Contains(s, "lookup"):
		return "DNS 解析或域名连接失败"
	case strings.Contains(s, "network is unreachable") || strings.Contains(s, "no route to host") || strings.Contains(s, "network unreachable"):
		return "目标网络不可达"
	case strings.Contains(s, "obfs"):
		return "混淆配置或握手错误，请核对混淆方式与密码"
	case strings.Contains(s, "unsupported") || strings.Contains(s, "unknown") || strings.Contains(s, "not supported"):
		return "内核不支持此协议或配置参数"
	case strings.Contains(s, "permission denied") || strings.Contains(s, "access is denied"):
		return "内核权限不足"
	case strings.Contains(s, "sing-box config") || strings.Contains(s, "sing-box create"):
		return "内核配置校验或初始化失败"
	default:
		return "核心报告运行错误（原始内容可能包含敏感配置，已隐藏）"
	}
}
