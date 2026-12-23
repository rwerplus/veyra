//go:build linux

package sysproxy

import (
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

type settingKey struct{ schema, name string }

var linuxKeys = []settingKey{
	{"org.gnome.system.proxy", "mode"},
	{"org.gnome.system.proxy.http", "host"},
	{"org.gnome.system.proxy.http", "port"},
	{"org.gnome.system.proxy.https", "host"},
	{"org.gnome.system.proxy.https", "port"},
	{"org.gnome.system.proxy.socks", "host"},
	{"org.gnome.system.proxy.socks", "port"},
	{"org.gnome.system.proxy", "ignore-hosts"},
}

type linuxSnapshot map[settingKey]string

type linuxManager struct {
	mu             sync.Mutex
	cur            Config
	original, last linuxSnapshot
	run            func(args ...string) (string, error)
}

func NewSystemManager() Manager {
	return &linuxManager{run: func(args ...string) (string, error) {
		out, err := exec.Command("gsettings", args...).Output()
		return strings.TrimSpace(string(out)), err
	}}
}

func (m *linuxManager) read() (linuxSnapshot, error) {
	s := make(linuxSnapshot, len(linuxKeys))
	for _, k := range linuxKeys {
		v, err := m.run("get", k.schema, k.name)
		if err != nil {
			return nil, fmt.Errorf("read GNOME system proxy %s/%s: %w", k.schema, k.name, err)
		}
		if v == "" {
			return nil, fmt.Errorf("empty system proxy setting %s/%s", k.schema, k.name)
		}
		s[k] = v
	}
	return s, nil
}
func copyLinux(s linuxSnapshot) linuxSnapshot {
	out := make(linuxSnapshot, len(s))
	for k, v := range s {
		out[k] = v
	}
	return out
}

// GVariant strings are quoted, never interpreted by a shell.
func gvariantString(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "'", "\\'")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	return "'" + s + "'"
}

func (m *linuxManager) write(before, target linuxSnapshot, bestEffort bool) error {
	order := append([]settingKey(nil), linuxKeys[1:]...)
	mode := linuxKeys[0]
	if target[mode] == "'manual'" {
		order = append(order, mode)
	} else {
		order = append([]settingKey{mode}, order...)
	}
	var result error
	for _, k := range order {
		if before[k] == target[k] {
			continue
		}
		_, err := m.run("set", k.schema, k.name, target[k])
		if err != nil {
			result = errors.Join(result, fmt.Errorf("write GNOME system proxy %s/%s: %w", k.schema, k.name, err))
			if !bestEffort {
				return result
			}
		}
	}
	return result
}

func (m *linuxManager) transition(before, target linuxSnapshot) (linuxSnapshot, error) {
	err := m.write(before, target, false)
	if err == nil {
		actual, e := m.read()
		if e == nil && reflect.DeepEqual(actual, target) {
			return actual, nil
		}
		err = errors.Join(e, errors.New("GNOME proxy readback did not match requested values"))
	}
	actual, readErr := m.read()
	if readErr != nil {
		// We can no longer determine which writes took effect; attempt all
		// fields from the known prior snapshot, then read back the result.
		actual = make(linuxSnapshot)
	}
	rollbackErr := m.write(actual, before, true)
	after, verifyErr := m.read()
	if verifyErr != nil || !reflect.DeepEqual(after, before) {
		return after, errors.Join(err, readErr, rollbackErr, verifyErr, errors.New("GNOME proxy rollback not confirmed"))
	}
	return after, errors.Join(err, rollbackErr)
}

func (m *linuxManager) release() { m.original = nil; m.last = nil; m.cur = Config{} }
func (m *linuxManager) externalChange(actual linuxSnapshot) error {
	// If external settings still route traffic to our endpoint, don't
	// relinquish ownership and then let the caller stop the core. Keep it
	// available until a user reconciles the mixed external configuration.
	if actual[linuxKeys[0]] == "'manual'" && m.last != nil {
		for _, i := range []int{1, 3, 5} {
			if actual[linuxKeys[i]] == m.last[linuxKeys[i]] && actual[linuxKeys[i+1]] == m.last[linuxKeys[i+1]] {
				return errors.New("GNOME proxy changed externally and still points to Velora; reconcile settings before stopping core")
			}
		}
	}
	m.release()
	return errors.New("GNOME system proxy changed externally; external configuration left unchanged")
}

func (m *linuxManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !cfg.Enabled {
		return m.restoreLocked()
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.IsLoopback() || addr.Zone() != "" || cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("invalid local system proxy endpoint")
	}
	before, err := m.read()
	if err != nil {
		return err
	}
	if m.original != nil && !reflect.DeepEqual(before, m.last) {
		return m.externalChange(before)
	}
	if m.original == nil {
		m.original = copyLinux(before)
	}
	target := copyLinux(before)
	target[linuxKeys[0]] = "'manual'"
	for _, k := range linuxKeys[1:7] {
		if k.name == "host" {
			target[k] = gvariantString(addr.String())
		} else {
			target[k] = strconv.Itoa(cfg.Port)
		}
	}
	if len(cfg.Bypass) > 0 {
		items := make([]string, 0, len(cfg.Bypass))
		for _, b := range cfg.Bypass {
			if b = strings.TrimSpace(b); b != "" {
				items = append(items, gvariantString(b))
			}
		}
		if len(items) == 0 {
			target[linuxKeys[7]] = "@as []"
		} else {
			target[linuxKeys[7]] = "[" + strings.Join(items, ", ") + "]"
		}
	}
	after, err := m.transition(before, target)
	m.last = after
	if err != nil {
		if reflect.DeepEqual(after, m.original) {
			m.release()
		} else if !reflect.DeepEqual(after, before) {
			m.cur = Config{}
		}
		return err
	}
	cfg.Host = addr.String()
	cfg.Bypass = append([]string(nil), cfg.Bypass...)
	m.cur = cfg
	return nil
}

func (m *linuxManager) restoreLocked() error {
	if m.original == nil {
		return nil
	}
	before, err := m.read()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, m.last) {
		return m.externalChange(before)
	}
	after, err := m.transition(before, m.original)
	m.last = after
	if err != nil {
		if !reflect.DeepEqual(after, before) {
			m.cur = Config{}
		}
		return err
	}
	m.release()
	return nil
}
func (m *linuxManager) Restore() error { m.mu.Lock(); defer m.mu.Unlock(); return m.restoreLocked() }
func (m *linuxManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cur
	c.Bypass = append([]string(nil), c.Bypass...)
	return c
}
