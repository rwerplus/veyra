package sysproxy

import (
	"net"
	"strconv"
	"strings"
	"sync"
)

// Config describes the desired OS system proxy configuration.
type Config struct {
	Enabled bool     `json:"enabled"`
	Host    string   `json:"host"`
	Port    int      `json:"port"`
	Bypass  []string `json:"bypass"`
}

// Manager abstracts OS-level system proxy settings across Windows, macOS, and Linux.
type Manager interface {
	Apply(cfg Config) error
	Restore() error
	Current() Config
}

// FormatWindowsBypass formats bypass entries for Windows WinINET ProxyOverride.
func FormatWindowsBypass(bypass []string) string {
	clean := make([]string, 0, len(bypass))
	for _, b := range bypass {
		b = strings.TrimSpace(b)
		if b != "" {
			clean = append(clean, b)
		}
	}
	if len(clean) == 0 {
		return "localhost;127.*;10.*;172.16.*;192.168.*;<local>"
	}
	return strings.Join(clean, ";")
}

// Endpoint returns host:port formatted for proxy configuration.
func (c Config) Endpoint() string {
	host := strings.TrimSpace(c.Host)
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(c.Port))
}

// MemoryManager is an in-memory sysproxy Manager for tests and headless environments.
type MemoryManager struct {
	mu  sync.RWMutex
	cfg Config
}

func NewMemoryManager() *MemoryManager {
	return &MemoryManager{}
}

func (m *MemoryManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	return nil
}

func (m *MemoryManager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg.Enabled = false
	return nil
}

func (m *MemoryManager) Current() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}
