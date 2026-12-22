//go:build windows

package sysproxy

import (
	"fmt"
	"sync"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	internetSettingsKey          = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	internetOptionSettingsChange = 39
	internetOptionRefresh        = 37
)

var (
	wininetDLL        = syscall.NewLazyDLL("wininet.dll")
	internetSetOption = wininetDLL.NewProc("InternetSetOptionW")
)

type windowsSnapshot struct {
	captured      bool
	proxyEnable   uint32
	proxyServer   string
	hasServer     bool
	proxyOverride string
	hasOverride   bool
}

type windowsManager struct {
	mu   sync.Mutex
	cur  Config
	orig windowsSnapshot
}

// NewSystemManager creates the Windows WinINET system proxy manager.
func NewSystemManager() Manager {
	return &windowsManager{}
}

func (m *windowsManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open wininet registry: %w", err)
	}
	defer k.Close()

	if !m.orig.captured {
		if v, _, err := k.GetIntegerValue("ProxyEnable"); err == nil {
			m.orig.proxyEnable = uint32(v)
		}
		if v, _, err := k.GetStringValue("ProxyServer"); err == nil {
			m.orig.proxyServer = v
			m.orig.hasServer = true
		}
		if v, _, err := k.GetStringValue("ProxyOverride"); err == nil {
			m.orig.proxyOverride = v
			m.orig.hasOverride = true
		}
		m.orig.captured = true
	}

	if !cfg.Enabled {
		if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
			return fmt.Errorf("disable ProxyEnable: %w", err)
		}
		m.cur = cfg
		notifyWinINET()
		return nil
	}

	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return fmt.Errorf("enable ProxyEnable: %w", err)
	}
	if err := k.SetStringValue("ProxyServer", cfg.Endpoint()); err != nil {
		return fmt.Errorf("set ProxyServer: %w", err)
	}
	if err := k.SetStringValue("ProxyOverride", FormatWindowsBypass(cfg.Bypass)); err != nil {
		return fmt.Errorf("set ProxyOverride: %w", err)
	}
	m.cur = cfg
	notifyWinINET()
	return nil
}

func (m *windowsManager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.orig.captured {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open wininet registry for restore: %w", err)
	}
	defer k.Close()

	_ = k.SetDWordValue("ProxyEnable", m.orig.proxyEnable)
	if m.orig.hasServer {
		_ = k.SetStringValue("ProxyServer", m.orig.proxyServer)
	} else {
		_ = k.DeleteValue("ProxyServer")
	}
	if m.orig.hasOverride {
		_ = k.SetStringValue("ProxyOverride", m.orig.proxyOverride)
	} else {
		_ = k.DeleteValue("ProxyOverride")
	}
	m.cur.Enabled = false
	notifyWinINET()
	return nil
}

func (m *windowsManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur
}

func notifyWinINET() {
	_, _, _ = internetSetOption.Call(0, internetOptionSettingsChange, 0, 0)
	_, _, _ = internetSetOption.Call(0, internetOptionRefresh, 0, 0)
}
