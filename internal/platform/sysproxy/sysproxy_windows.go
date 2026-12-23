//go:build windows

package sysproxy

import (
	"errors"
	"fmt"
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
	present bool
	kind    uint32
	number  uint32
	text    string
}

type windowsSnapshot struct {
	enable   windowsValue
	server   windowsValue
	override windowsValue
}

type windowsManager struct {
	mu      sync.Mutex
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

func (m *windowsManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Disabling Veyra means releasing the settings it owns. It must neither
	// disable an unrelated active proxy nor capture its state when inactive.
	if !cfg.Enabled {
		return m.restoreLocked()
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("invalid system proxy port: %d", cfg.Port)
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
	if m.orig == nil {
		original := before
		m.orig = &original
		m.last = before
	}

	desired := windowsSnapshot{
		enable:   windowsValue{present: true, kind: registry.DWORD, number: 1},
		server:   windowsValue{present: true, kind: registry.SZ, text: cfg.Endpoint()},
		override: windowsValue{present: true, kind: registry.SZ, text: FormatWindowsBypass(cfg.Bypass)},
	}
	actual, verified, err := m.transition(k, before, desired)
	m.last = actual
	if err != nil {
		// Keep the original snapshot for a later recovery when a partial
		// rollback could not be completed; never claim that the apply succeeded.
		if verified && actual == *m.orig {
			m.releaseOwnership()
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
	if m.orig == nil {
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
	m.releaseOwnership()
	return nil
}

func (m *windowsManager) externalChange(observed windowsSnapshot) error {
	// Another program/user changed at least one setting. Do not silently
	// overwrite that configuration, even when the original session was ours.
	// If Windows still points at our endpoint, retain the recovery baseline
	// and refuse future restoration attempts until the conflict is resolved;
	// the daemon must not stop a proxy that Windows still uses.
	if observed.enable.present && observed.enable.number != 0 &&
		m.last.server.present && observed.server.present &&
		observed.server.text == m.last.server.text {
		return errors.New("Windows system proxy was changed outside Velora and still points to its endpoint; external settings were left unchanged; resolve the conflict before stopping Velora")
	}
	m.releaseOwnership()
	return errors.New("Windows system proxy was changed outside Velora; external configuration was left unchanged")
}

func (m *windowsManager) releaseOwnership() {
	m.orig = nil
	m.last = windowsSnapshot{}
	m.cur = Config{}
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
		s.enable = windowsValue{present: true, kind: kind, number: uint32(v)}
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
		return windowsValue{present: true, kind: kind, text: v}, nil
	}
	if s.server, err = readString("ProxyServer"); err != nil {
		return s, err
	}
	if s.override, err = readString("ProxyOverride"); err != nil {
		return s, err
	}
	return s, nil
}

func setWindowsValue(k wininetKey, name string, v windowsValue) error {
	if !v.present {
		err := k.DeleteValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	switch v.kind {
	case registry.DWORD:
		return k.SetDWordValue(name, v.number)
	case registry.SZ:
		return k.SetStringValue(name, v.text)
	case registry.EXPAND_SZ:
		return k.SetExpandStringValue(name, v.text)
	default:
		return fmt.Errorf("unsupported registry value type: %d", v.kind)
	}
}

// writeWindowsSnapshot writes the endpoint/bypass before enabling, and disables
// before removing/changing an endpoint. On rollback, try each field and report
// all errors so one failed write cannot silently skip the remaining restoration.
func writeWindowsSnapshot(k wininetKey, state, target windowsSnapshot, bestEffort bool) (windowsSnapshot, error) {
	names := []string{"ProxyServer", "ProxyOverride", "ProxyEnable"}
	if !target.enable.present || target.enable.number == 0 {
		names = []string{"ProxyEnable", "ProxyServer", "ProxyOverride"}
	}
	var errs error
	for _, name := range names {
		var field *windowsValue
		var value windowsValue
		switch name {
		case "ProxyEnable":
			field, value = &state.enable, target.enable
		case "ProxyServer":
			field, value = &state.server, target.server
		case "ProxyOverride":
			field, value = &state.override, target.override
		}
		if *field == value {
			continue
		}
		if err := setWindowsValue(k, name, value); err != nil {
			errs = errors.Join(errs, fmt.Errorf("write %s: %w", name, err))
			if !bestEffort {
				break
			}
		} else {
			*field = value
		}
	}
	return state, errs
}

// transition is a compensating transaction over the three WinINET values.
// The system registry does not expose an atomic multi-value update through this
// adapter. Read back each completed write set; refuse to roll back if the
// observed values differ from ours, to avoid overwriting third-party changes.
func (m *windowsManager) transition(k wininetKey, before, target windowsSnapshot) (windowsSnapshot, bool, error) {
	expected, applyErr := writeWindowsSnapshot(k, before, target, false)
	if applyErr == nil {
		applyErr = m.notify()
	}
	observed, readErr := readWindowsSnapshot(k)
	if readErr != nil {
		return expected, false, errors.Join(applyErr, fmt.Errorf("verify WinINET update: %w", readErr))
	}
	if observed != expected {
		return expected, false, errors.Join(applyErr, errors.New("WinINET values changed during update; refusing to overwrite unexpected values"))
	}
	if applyErr == nil {
		return expected, true, nil
	}

	expected, rollbackErr := writeWindowsSnapshot(k, expected, before, true)
	refreshErr := m.notify()
	observed, readErr = readWindowsSnapshot(k)
	recoveryErr := errors.Join(rollbackErr, refreshErr, readErr)
	if readErr == nil && observed != expected {
		recoveryErr = errors.Join(recoveryErr, errors.New("WinINET values changed during rollback"))
	}
	if recoveryErr != nil {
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
