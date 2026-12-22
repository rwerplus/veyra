//go:build linux

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

type linuxManager struct {
	mu  sync.Mutex
	cur Config
}

func NewSystemManager() Manager {
	return &linuxManager{}
}

func (m *linuxManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := exec.LookPath("gsettings"); err == nil {
		if !cfg.Enabled {
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy", "mode", "none").Run()
		} else {
			host := cfg.Host
			if host == "" || host == "0.0.0.0" {
				host = "127.0.0.1"
			}
			portStr := strconv.Itoa(cfg.Port)
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy", "mode", "manual").Run()
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy.http", "host", host).Run()
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy.http", "port", portStr).Run()
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy.https", "host", host).Run()
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy.https", "port", portStr).Run()
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy.socks", "host", host).Run()
			_ = exec.Command("gsettings", "set", "org.gnome.system.proxy.socks", "port", portStr).Run()
			if len(cfg.Bypass) > 0 {
				quoted := make([]string, 0, len(cfg.Bypass))
				for _, b := range cfg.Bypass {
					quoted = append(quoted, fmt.Sprintf("'%s'", strings.TrimSpace(b)))
				}
				_ = exec.Command("gsettings", "set", "org.gnome.system.proxy", "ignore-hosts", "["+strings.Join(quoted, ", ")+"]").Run()
			}
		}
	}
	m.cur = cfg
	return nil
}

func (m *linuxManager) Restore() error {
	m.mu.Lock()
	cur := m.cur
	m.mu.Unlock()
	if !cur.Enabled {
		return nil
	}
	cur.Enabled = false
	return m.Apply(cur)
}

func (m *linuxManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur
}
