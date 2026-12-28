//go:build linux

package sysproxy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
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

func (k settingKey) MarshalText() ([]byte, error) {
	return []byte(k.schema + "/" + k.name), nil
}

func (k *settingKey) UnmarshalText(raw []byte) error {
	for _, known := range linuxKeys {
		if string(raw) == known.schema+"/"+known.name {
			*k = known
			return nil
		}
	}
	return errInvalidJournal
}

type recoveryRecord struct {
	Original, Before, After linuxSnapshot
}

func (r recoveryRecord) valid() bool {
	for _, s := range []linuxSnapshot{r.Original, r.Before, r.After} {
		for _, k := range linuxKeys {
			if s[k] == "" || strings.ContainsRune(s[k], 0) {
				return false
			}
		}
	}
	return true
}

type linuxManager struct {
	mu             sync.Mutex
	journal        journal
	recoverBy      time.Time
	cur            Config
	original, last linuxSnapshot
	run            func(args ...string) (string, error)
}

func NewSystemManager() Manager {
	m := &linuxManager{}
	m.run = func(args ...string) (string, error) {
		return runGSettingsWithTimeout(proxyCommandTimeout(m.recoverBy), args...)
	}
	return m
}

func runGSettingsWithTimeout(timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		return "", context.DeadlineExceeded
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gsettings", args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return strings.TrimSpace(string(out)), err
}

func (m *linuxManager) Recover(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.journal = newJournal(dir)
	m.recoverBy = time.Now().Add(startupRecoveryBudget)
	defer func() { m.recoverBy = time.Time{} }()
	return m.restoreLocked()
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
	return maps.Clone(s)
}

// GVariant strings are quoted, never interpreted by a shell.
func gvariantString(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "'", "\\'")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	return "'" + s + "'"
}

func (m *linuxManager) write(before, target linuxSnapshot) (recoveryRecord, error) {
	state := copyLinux(before)
	order := append([]settingKey(nil), linuxKeys[1:]...)
	mode := linuxKeys[0]
	if target[mode] == "'manual'" {
		order = append(order, mode)
	} else {
		order = append([]settingKey{mode}, order...)
	}
	for _, k := range order {
		if state[k] == target[k] {
			continue
		}
		next := copyLinux(state)
		next[k] = target[k]
		change := recoveryRecord{m.original, state, next}
		if err := m.journal.save(change); err != nil {
			return recoveryRecord{m.original, state, state}, err
		}
		_, err := m.run("set", k.schema, k.name, target[k])
		if err != nil {
			// Don't replace the journal until we know if this write landed.
			return change, fmt.Errorf("write GNOME system proxy %s/%s: %w", k.schema, k.name, err)
		}
		state = next
	}
	return recoveryRecord{m.original, state, state}, nil
}

func (m *linuxManager) transition(before, target linuxSnapshot) (linuxSnapshot, error) {
	expected, err := m.write(before, target)
	actual, readErr := m.read()
	// A failed or timed-out setter may have taken effect. Only undo a
	// state we could have produced, never roll back unknown values.
	if readErr != nil || (!maps.Equal(actual, expected.Before) && !maps.Equal(actual, expected.After)) {
		m.journal.pending = m.journal.path != ""
		return expected.After, errors.Join(err, readErr, errors.New("GNOME proxy update not confirmed"))
	}
	if err == nil && !maps.Equal(actual, m.original) {
		err = m.journal.save(recoveryRecord{m.original, actual, actual})
	}
	if err == nil {
		return actual, nil
	}
	expected, rollbackErr := m.write(actual, before)
	after, verifyErr := m.read()
	if verifyErr != nil || !maps.Equal(after, expected.After) || !maps.Equal(after, before) {
		m.journal.pending = m.journal.path != ""
		return expected.After, errors.Join(err, rollbackErr, verifyErr, errors.New("GNOME proxy rollback not confirmed"))
	}
	if !maps.Equal(after, m.original) {
		rollbackErr = errors.Join(rollbackErr, m.journal.save(recoveryRecord{m.original, after, after}))
	}
	return after, errors.Join(err, rollbackErr)
}

func (m *linuxManager) release() error {
	m.original = nil
	m.last = nil
	m.cur = Config{}
	return m.journal.clear()
}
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
	return errors.Join(errors.New("GNOME system proxy changed externally; external configuration left unchanged"), m.release())
}

func (m *linuxManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !cfg.Enabled {
		return m.restoreLocked()
	}
	if m.journal.pending {
		if err := m.restoreLocked(); err != nil {
			return err
		}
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
	if m.original != nil && !maps.Equal(before, m.last) {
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
		if !m.journal.pending && maps.Equal(after, m.original) {
			return errors.Join(err, m.release())
		} else if m.journal.pending || !maps.Equal(after, before) {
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
	rec, err := m.journal.load()
	if err != nil {
		return err
	}
	if rec == nil && m.original == nil {
		return nil
	}
	before, err := m.read()
	if err != nil {
		return err
	}
	if rec != nil {
		m.original, m.last = rec.Original, rec.After
		if maps.Equal(before, rec.Before) || maps.Equal(before, rec.Original) {
			m.last = before
		}
		m.journal.pending = false
	}
	if !maps.Equal(before, m.last) {
		return m.externalChange(before)
	}
	after, err := m.transition(before, m.original)
	m.last = after
	if err != nil {
		if m.journal.pending || !maps.Equal(after, before) {
			m.cur = Config{}
		}
		return err
	}
	return m.release()
}
func (m *linuxManager) Restore() error { m.mu.Lock(); defer m.mu.Unlock(); return m.restoreLocked() }
func (m *linuxManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cur
	c.Bypass = append([]string(nil), c.Bypass...)
	return c
}
