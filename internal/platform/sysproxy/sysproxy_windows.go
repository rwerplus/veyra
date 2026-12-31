//go:build windows

package sysproxy

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	internetSettingsKey          = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	internetOptionSettingsChange = 39
	internetOptionRefresh        = 37
)

var (
	wininetDLL        = windows.NewLazySystemDLL("wininet.dll")
	internetSetOption = wininetDLL.NewProc("InternetSetOptionW")
)

// The interface deliberately exposes only the values this manager owns.
// Tests inject a fake key and never touch the user's registry.
type wininetKey interface {
	GetIntegerValue(string) (uint64, uint32, error)
	GetStringValue(string) (string, uint32, error)
	SetDWordValue(string, uint32) error
	SetStringValue(string, string) error
	SetExpandStringValue(string, string) error
	DeleteValue(string) error
	Close() error
}

type windowsValue struct {
	Present bool
	Kind    uint32
	Number  uint32
	Text    string
}

type windowsSnapshot struct {
	Enable   windowsValue
	Server   windowsValue
	Override windowsValue
}

// Before and After differ by at most one registry write. A completed
// transaction stores the same snapshot in both fields.
type recoveryRecord struct {
	Original, Before, After windowsSnapshot
}

func (r recoveryRecord) valid() bool {
	for _, s := range []windowsSnapshot{r.Original, r.Before, r.After} {
		if s.Enable.Present && s.Enable.Kind != registry.DWORD {
			return false
		}
		for _, v := range []windowsValue{s.Server, s.Override} {
			if v.Present && (v.Kind != registry.SZ && v.Kind != registry.EXPAND_SZ || strings.ContainsRune(v.Text, 0)) {
				return false
			}
		}
	}
	return true
}

type windowsManager struct {
	mu      sync.Mutex
	journal journal
	cur     Config           // Last successful, verified Velora configuration.
	orig    *windowsSnapshot // The original registry values for this ownership session.
	last    windowsSnapshot  // The expected state after our most recent transaction.
	openKey func() (wininetKey, error)
	notify  func() error
}

// NewSystemManager creates the Windows WinINET system proxy manager.
func NewSystemManager() Manager {
	return &windowsManager{
		openKey: func() (wininetKey, error) {
			return registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
		},
		notify: notifyWinINET,
	}
}

func (m *windowsManager) Recover(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.journal = newJournal(dir)
	return m.restoreLocked()
}

func (m *windowsManager) Apply(cfg Config) error {
	return m.apply(cfg, false)
}

// ApplyIfDisabled is used only when leaving TUN. Another application may have
// taken ownership while Velora was using the virtual adapter alone.
func (m *windowsManager) ApplyIfDisabled(cfg Config) error {
	return m.apply(cfg, true)
}

func (m *windowsManager) apply(cfg Config, onlyIfDisabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Disabling Veyra means releasing the settings it owns. It must neither
	// disable an unrelated active proxy nor capture its state when inactive.
	if !cfg.Enabled {
		return m.restoreLocked()
	}
	if m.journal.pending {
		if err := m.restoreLocked(); err != nil {
			return err
		}
	}
	endpoint, err := netip.ParseAddrPort(cfg.Endpoint())
	if err != nil || !endpoint.Addr().IsLoopback() || endpoint.Addr().Zone() != "" || endpoint.Port() == 0 {
		return fmt.Errorf("invalid local system proxy endpoint")
	}

	k, err := m.openKey()
	if err != nil {
		return fmt.Errorf("open WinINET registry: %w", err)
	}
	defer k.Close()
	before, err := readWindowsSnapshot(k)
	if err != nil {
		return err
	}
	if m.orig != nil && before != m.last {
		return m.externalChange(before)
	}
	if onlyIfDisabled && m.orig == nil && before.Enable.Number != 0 {
		return errors.New("Windows 已启用其他系统代理，已保留原设置")
	}
	if m.orig == nil {
		original := before
		m.orig = &original
		m.last = before
	}

	desired := windowsSnapshot{
		Enable:   windowsValue{Present: true, Kind: registry.DWORD, Number: 1},
		Server:   windowsValue{Present: true, Kind: registry.SZ, Text: cfg.Endpoint()},
		Override: windowsValue{Present: true, Kind: registry.SZ, Text: FormatWindowsBypass(cfg.Bypass)},
	}
	actual, verified, err := m.transition(k, before, desired)
	m.last = actual
	if err != nil {
		// Keep the original snapshot for a later recovery when a partial
		// rollback could not be completed; never claim that the apply succeeded.
		if verified && actual == *m.orig {
			return errors.Join(err, m.releaseOwnership())
		} else if !verified || actual != before {
			m.cur = Config{}
		}
		return err
	}
	cfg.Bypass = append([]string(nil), cfg.Bypass...)
	m.cur = cfg
	return nil
}

func (m *windowsManager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.restoreLocked()
}

func (m *windowsManager) restoreLocked() error {
	rec, err := m.journal.load()
	if err != nil {
		return err
	}
	if rec == nil && m.orig == nil {
		return nil
	}
	k, err := m.openKey()
	if err != nil {
		return fmt.Errorf("open WinINET registry for restore: %w", err)
	}
	defer k.Close()
	before, err := readWindowsSnapshot(k)
	if err != nil {
		return err
	}
	if rec != nil {
		m.orig = &rec.Original
		m.last = rec.After
		if before == rec.Before || before == rec.Original {
			m.last = before
		}
		m.journal.pending = false
	}
	if before != m.last {
		return m.externalChange(before)
	}
	actual, verified, err := m.transition(k, before, *m.orig)
	m.last = actual
	if err != nil {
		if !verified || actual != before {
			m.cur = Config{}
		}
		return err
	}
	// Reset ownership after successful restoration. A future enable captures
	// a fresh baseline, including configuration changes made between sessions.
	return m.releaseOwnership()
}

func (m *windowsManager) externalChange(observed windowsSnapshot) error {
	// Another program/user changed at least one setting. Do not silently
	// overwrite that configuration, even when the original session was ours.
	// If Windows still points at our endpoint, retain the recovery baseline
	// and refuse future restoration attempts until the conflict is resolved;
	// the daemon must not stop a proxy that Windows still uses.
	if observed.Enable.Present && observed.Enable.Number != 0 &&
		m.last.Server.Present && observed.Server.Present &&
		observed.Server.Text == m.last.Server.Text {
		return errors.New("Windows system proxy was changed outside Velora and still points to its endpoint; external settings were left unchanged; resolve the conflict before stopping Velora")
	}
	return errors.Join(errors.New("Windows system proxy was changed outside Velora; external configuration was left unchanged"), m.releaseOwnership())
}

func (m *windowsManager) releaseOwnership() error {
	m.orig = nil
	m.last = windowsSnapshot{}
	m.cur = Config{}
	return m.journal.clear()
}

func (m *windowsManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cur
	if cfg.Enabled && m.orig != nil {
		k, err := m.openKey()
		if err != nil {
			return Config{}
		}
		defer k.Close()
		observed, err := readWindowsSnapshot(k)
		if err != nil || observed != m.last {
			// Never report cached ownership as confirmed OS state. Preserve
			// the original snapshot so Restore can still resolve/retry.
			return Config{}
		}
	}
	cfg.Bypass = append([]string(nil), cfg.Bypass...)
	return cfg
}

func readWindowsSnapshot(k wininetKey) (windowsSnapshot, error) {
	var s windowsSnapshot
	v, kind, err := k.GetIntegerValue("ProxyEnable")
	if err == nil {
		if kind != registry.DWORD {
			return s, fmt.Errorf("unsupported ProxyEnable registry value type: %d", kind)
		}
		s.Enable = windowsValue{Present: true, Kind: kind, Number: uint32(v)}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return s, fmt.Errorf("read ProxyEnable: %w", err)
	}
	readString := func(name string) (windowsValue, error) {
		v, kind, err := k.GetStringValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return windowsValue{}, nil
		}
		if err != nil {
			return windowsValue{}, fmt.Errorf("read %s: %w", name, err)
		}
		if kind != registry.SZ && kind != registry.EXPAND_SZ {
			return windowsValue{}, fmt.Errorf("unsupported %s registry value type: %d", name, kind)
		}
		return windowsValue{Present: true, Kind: kind, Text: v}, nil
	}
	if s.Server, err = readString("ProxyServer"); err != nil {
		return s, err
	}
	if s.Override, err = readString("ProxyOverride"); err != nil {
		return s, err
	}
	return s, nil
}

func setWindowsValue(k wininetKey, name string, v windowsValue) error {
	if !v.Present {
		err := k.DeleteValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	switch v.Kind {
	case registry.DWORD:
		return k.SetDWordValue(name, v.Number)
	case registry.SZ:
		return k.SetStringValue(name, v.Text)
	case registry.EXPAND_SZ:
		return k.SetExpandStringValue(name, v.Text)
	default:
		return fmt.Errorf("unsupported registry value type: %d", v.Kind)
	}
}

// writeWindowsSnapshot writes the endpoint/bypass before enabling, and disables
// before removing/changing an endpoint. On rollback, try each field and report
// all errors so one failed write cannot silently skip the remaining restoration.
func (m *windowsManager) writeWindowsSnapshot(k wininetKey, state, target windowsSnapshot, bestEffort bool) (windowsSnapshot, error) {
	names := []string{"ProxyServer", "ProxyOverride", "ProxyEnable"}
	if !target.Enable.Present || target.Enable.Number == 0 {
		names = []string{"ProxyEnable", "ProxyServer", "ProxyOverride"}
	}
	var errs error
	for _, name := range names {
		next := state
		var field *windowsValue
		var value windowsValue
		switch name {
		case "ProxyEnable":
			field, value = &next.Enable, target.Enable
		case "ProxyServer":
			field, value = &next.Server, target.Server
		case "ProxyOverride":
			field, value = &next.Override, target.Override
		}
		if *field == value {
			continue
		}
		*field = value
		if err := m.journal.save(recoveryRecord{*m.orig, state, next}); err != nil {
			return state, errors.Join(errs, err)
		}
		if err := setWindowsValue(k, name, value); err != nil {
			errs = errors.Join(errs, fmt.Errorf("write %s: %w", name, err))
			if !bestEffort {
				break
			}
		} else {
			state = next
		}
	}
	return state, errs
}

// transition is a compensating transaction over the three WinINET values.
// The system registry does not expose an atomic multi-value update through this
// adapter. Read back each completed write set; refuse to roll back if the
// observed values differ from ours, to avoid overwriting third-party changes.
func (m *windowsManager) transition(k wininetKey, before, target windowsSnapshot) (windowsSnapshot, bool, error) {
	expected, applyErr := m.writeWindowsSnapshot(k, before, target, false)
	if applyErr == nil {
		applyErr = m.notify()
	}
	observed, readErr := readWindowsSnapshot(k)
	if readErr != nil {
		m.journal.pending = m.journal.path != ""
		return expected, false, errors.Join(applyErr, fmt.Errorf("verify WinINET update: %w", readErr))
	}
	if observed != expected {
		m.journal.pending = m.journal.path != ""
		return expected, false, errors.Join(applyErr, errors.New("WinINET values changed during update; refusing to overwrite unexpected values"))
	}
	if applyErr == nil && target != *m.orig {
		applyErr = m.journal.save(recoveryRecord{*m.orig, expected, expected})
	}
	if applyErr == nil {
		return expected, true, nil
	}

	expected, rollbackErr := m.writeWindowsSnapshot(k, expected, before, true)
	refreshErr := m.notify()
	observed, readErr = readWindowsSnapshot(k)
	recoveryErr := errors.Join(rollbackErr, refreshErr, readErr)
	if readErr == nil && observed != expected {
		recoveryErr = errors.Join(recoveryErr, errors.New("WinINET values changed during rollback"))
	}
	if readErr == nil && observed == expected && expected != *m.orig {
		recoveryErr = errors.Join(recoveryErr, m.journal.save(recoveryRecord{*m.orig, expected, expected}))
	}
	if recoveryErr != nil {
		m.journal.pending = m.journal.path != ""
		return expected, false, errors.Join(applyErr, fmt.Errorf("WinINET rollback incomplete: %w", recoveryErr))
	}
	if expected != before {
		return expected, false, errors.Join(applyErr, errors.New("WinINET rollback did not restore the original values"))
	}
	return expected, true, applyErr
}

func notifyWinINET() error {
	var errs error
	for _, option := range []uintptr{internetOptionSettingsChange, internetOptionRefresh} {
		r, _, callErr := internetSetOption.Call(0, option, 0, 0)
		if r == 0 {
			errs = errors.Join(errs, fmt.Errorf("InternetSetOptionW(%d) failed: %v", option, callErr))
		}
	}
	return errs
}
