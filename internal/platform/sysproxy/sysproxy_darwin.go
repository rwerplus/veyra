//go:build darwin

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

type darwinManager struct {
	mu       sync.Mutex
	cur      Config
	services []string
}

func NewSystemManager() Manager {
	return &darwinManager{}
}

func (m *darwinManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	services, err := listMacServices()
	if err != nil {
		return err
	}
	m.services = services

	host := cfg.Host
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	portStr := strconv.Itoa(cfg.Port)

	for _, svc := range services {
		if !cfg.Enabled {
			_ = exec.Command("networksetup", "-setwebproxystate", svc, "off").Run()
			_ = exec.Command("networksetup", "-setsecurewebproxystate", svc, "off").Run()
			_ = exec.Command("networksetup", "-setsocksfirewallproxystate", svc, "off").Run()
			continue
		}
		_ = exec.Command("networksetup", "-setwebproxy", svc, host, portStr).Run()
		_ = exec.Command("networksetup", "-setsecurewebproxy", svc, host, portStr).Run()
		_ = exec.Command("networksetup", "-setsocksfirewallproxy", svc, host, portStr).Run()
		_ = exec.Command("networksetup", "-setwebproxystate", svc, "on").Run()
		_ = exec.Command("networksetup", "-setsecurewebproxystate", svc, "on").Run()
		_ = exec.Command("networksetup", "-setsocksfirewallproxystate", svc, "on").Run()
		if len(cfg.Bypass) > 0 {
			args := append([]string{"-setproxybypassdomains", svc}, cfg.Bypass...)
			_ = exec.Command("networksetup", args...).Run()
		}
	}
	m.cur = cfg
	return nil
}

func (m *darwinManager) Restore() error {
	m.mu.Lock()
	cur := m.cur
	m.mu.Unlock()
	if !cur.Enabled {
		return nil
	}
	cur.Enabled = false
	return m.Apply(cur)
}

func (m *darwinManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur
}

func listMacServices() ([]string, error) {
	out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil, fmt.Errorf("list macOS network services: %w", err)
	}
	var res []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "An asterisk") || strings.HasPrefix(line, "*") {
			continue
		}
		res = append(res, line)
	}
	return res, nil
}
