package storage

import (
	"errors"
	"net/netip"
	"regexp"
)

var (
	lanUser = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
	// Restrict to alphanumeric credentials for interoperability with RFC 1929
	// SOCKS5 and HTTP Basic; the application provides cryptographic generation.
	lanPassword = regexp.MustCompile(`^[A-Za-z0-9]{20,64}$`)
)

func ValidateLAN(s GlobalSettings) error {
	if !s.AllowLAN {
		return nil
	}
	ip, err := netip.ParseAddr(s.LANListenAddr)
	if err != nil || !ip.Is4() || !ip.IsPrivate() || ip.IsLoopback() || ip.Zone() != "" {
		return errors.New("局域网代理必须绑定本机明确的 IPv4 私网地址（不能是 0.0.0.0）")
	}
	if s.LANPort < 1024 || s.LANPort > 65535 || s.LANPort == s.MixedPort {
		return errors.New("局域网代理端口必须为 1024–65535 且不同于本地混合端口")
	}
	if !lanUser.MatchString(s.LANUsername) || !lanPassword.MatchString(s.LANPassword) {
		return errors.New("局域网代理必须设置有效账号与 20–64 位字母数字密码")
	}
	return nil
}

// Invalid legacy records cannot accidentally enable an unauthenticated
// listener after migration. The explicit new credential fields are required.
func NormalizeLAN(s *GlobalSettings) {
	if ValidateLAN(*s) != nil {
		s.AllowLAN = false
	}
	if s.LANPort < 1024 || s.LANPort > 65535 {
		s.LANPort = 2081
	}
}
