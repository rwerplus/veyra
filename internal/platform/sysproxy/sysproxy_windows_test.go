//go:build windows

package sysproxy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"golang.org/x/sys/windows/registry"
	"veyra/internal/api"
)

var errFakeRegistry = errors.New("injected registry failure")

// No operating-system registry or WinINET access is used by these tests.
type fakeWininetKey struct {
	values    map[string]windowsValue
	reads     map[string]error
	failWrite map[string]map[int]bool
	attempts  map[string]int
	writes    []string
	crashAt   int
}

func fakeDWord(v uint32) windowsValue {
	return windowsValue{Present: true, Kind: registry.DWORD, Number: v}
}
func fakeStr(v string) windowsValue { return windowsValue{Present: true, Kind: registry.SZ, Text: v} }
func fakeExpand(v string) windowsValue {
	return windowsValue{Present: true, Kind: registry.EXPAND_SZ, Text: v}
}

func newFakeWininet(orig windowsSnapshot) *fakeWininetKey {
	f := &fakeWininetKey{
		values:    make(map[string]windowsValue),
		reads:     make(map[string]error),
		failWrite: make(map[string]map[int]bool),
		attempts:  make(map[string]int),
	}
	for name, value := range map[string]windowsValue{
		"ProxyEnable": orig.Enable, "ProxyServer": orig.Server, "ProxyOverride": orig.Override,
	} {
		if value.Present {
			f.values[name] = value
		}
	}
	return f
}

func (f *fakeWininetKey) GetIntegerValue(name string) (uint64, uint32, error) {
	if err := f.reads[name]; err != nil {
		return 0, 0, err
	}
	v, ok := f.values[name]
	if !ok {
		return 0, 0, registry.ErrNotExist
	}
	return uint64(v.Number), v.Kind, nil
}
func (f *fakeWininetKey) GetStringValue(name string) (string, uint32, error) {
	if err := f.reads[name]; err != nil {
		return "", 0, err
	}
	v, ok := f.values[name]
	if !ok {
		return "", 0, registry.ErrNotExist
	}
	return v.Text, v.Kind, nil
}
func (f *fakeWininetKey) set(name string, v windowsValue) error {
	f.writes = append(f.writes, name)
	f.attempts[name]++
	if f.failWrite[name][f.attempts[name]] {
		return errFakeRegistry
	}
	if v.Present {
		f.values[name] = v
	} else {
		delete(f.values, name)
	}
	if len(f.writes) == f.crashAt {
		panic("simulated crash")
	}
	return nil
}
func (f *fakeWininetKey) SetDWordValue(name string, v uint32) error {
	return f.set(name, fakeDWord(v))
}
func (f *fakeWininetKey) SetStringValue(name, v string) error {
	return f.set(name, fakeStr(v))
}
func (f *fakeWininetKey) SetExpandStringValue(name, v string) error {
	return f.set(name, fakeExpand(v))
}
func (f *fakeWininetKey) DeleteValue(name string) error {
	return f.set(name, windowsValue{})
}
func (*fakeWininetKey) Close() error { return nil }

func fakeWindowsManager(f *fakeWininetKey) *windowsManager {
	return &windowsManager{
		openKey: func() (wininetKey, error) { return f, nil },
		notify:  func() error { return nil },
	}
}

func assertWininetSnapshot(t *testing.T, f *fakeWininetKey, want windowsSnapshot) {
	t.Helper()
	got, err := readWindowsSnapshot(f)
	if err != nil {
		t.Fatalf("read fake snapshot: %v", err)
	}
	if got != want {
		t.Fatalf("snapshot mismatch: got %+v, want %+v", got, want)
	}
}

var testWindowsConfig = Config{Enabled: true, Host: "127.0.0.1", Port: 2080, Bypass: []string{"localhost"}}

func TestWindowsProxyResumePreservesExternalOwner(t *testing.T) {
	original := windowsSnapshot{Enable: fakeDWord(1), Server: fakeStr("192.0.2.1:3128")}
	f := newFakeWininet(original)
	m := fakeWindowsManager(f)
	if err := m.ApplyIfDisabled(testWindowsConfig); err == nil || len(f.writes) != 0 || m.Current().Enabled {
		t.Fatal("another program's proxy must not be replaced after TUN")
	}
	assertWininetSnapshot(t, f, original)
}

func TestWindowsRecoverAtEveryRegistryWrite(t *testing.T) {
	for i := 1; i <= 6; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			dir := recoveryDir(t)
			orig := windowsSnapshot{Server: fakeExpand("%ORIGINAL%")}
			f := newFakeWininet(orig)
			m := fakeWindowsManager(f)
			if err := m.Recover(dir); err != nil {
				t.Fatal(err)
			}
			f.crashAt = i
			interruptProxyWrite(t, func() error {
				if err := m.Apply(testWindowsConfig); err != nil {
					return err
				}
				return m.Restore()
			})
			if err := api.CheckPrivateFile(newJournal(dir).path); err != nil {
				t.Fatal(err)
			}
			if err := fakeWindowsManager(f).Recover(dir); err != nil {
				t.Fatal(err)
			}
			assertWininetSnapshot(t, f, orig)
			assertRecovered(t, dir)
		})
	}
}

func TestWindowsRecoverReapplyAndRetry(t *testing.T) {
	dir := recoveryDir(t)
	orig := windowsSnapshot{Enable: fakeDWord(1), Server: fakeStr("original:3128"), Override: fakeExpand("%LOCAL%")}
	f := newFakeWininet(orig)
	m := fakeWindowsManager(f)
	if err := m.Recover(dir); err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{2080, 2081} {
		cfg := testWindowsConfig
		cfg.Port = port
		if err := m.Apply(cfg); err != nil {
			t.Fatal(err)
		}
	}
	f.reads["ProxyServer"] = errFakeRegistry
	restart := fakeWindowsManager(f)
	if err := restart.Recover(dir); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("failed snapshot read: %v", err)
	}
	delete(f.reads, "ProxyServer")
	f.failWrite["ProxyServer"] = map[int]bool{3: true}
	if err := restart.Restore(); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("failed recovery: %v", err)
	}
	if err := fakeWindowsManager(f).Recover(dir); err != nil {
		t.Fatal(err)
	}
	assertWininetSnapshot(t, f, orig)
	assertRecovered(t, dir)
}

func TestWindowsRecoveryPreservesExternalChange(t *testing.T) {
	dir := recoveryDir(t)
	f := newFakeWininet(windowsSnapshot{Enable: fakeDWord(0)})
	m := fakeWindowsManager(f)
	if err := m.Recover(dir); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	// This was a legitimate intermediate state *before* committing Apply.
	f.values["ProxyEnable"] = fakeDWord(0)
	writes := len(f.writes)
	if err := fakeWindowsManager(f).Recover(dir); err == nil || len(f.writes) != writes {
		t.Fatal("recovery overwrote a later user change or hid the conflict")
	}
	assertRecovered(t, dir)
}

func TestWindowsJournalFailureNeverTakesOver(t *testing.T) {
	dir := recoveryDir(t)
	f := newFakeWininet(windowsSnapshot{})
	m := fakeWindowsManager(f)
	if err := m.Recover(dir); err != nil {
		t.Fatal(err)
	}
	m.journal.path = filepath.Join(dir, "missing", "journal")
	if err := m.Apply(testWindowsConfig); err == nil || len(f.writes) != 0 {
		t.Fatal("failed journal write allowed registry changes")
	}
	path := newJournal(dir).path
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := api.SecurePrivateFile(path); err != nil {
		t.Fatal(err)
	}
	restart := fakeWindowsManager(f)
	if !errors.Is(restart.Recover(dir), errInvalidJournal) || !errors.Is(restart.Apply(testWindowsConfig), errInvalidJournal) {
		t.Fatal("corrupt journal must block takeover and stay available for recovery")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "broken" || len(f.writes) != 0 {
		t.Fatal("invalid journal or proxy was overwritten")
	}
}

func TestWindowsDisableUnownedProxyLeavesOriginalUntouched(t *testing.T) {
	orig := windowsSnapshot{Enable: fakeDWord(1), Server: fakeStr("external:8080"), Override: fakeStr("<local>")}
	f := newFakeWininet(orig)
	m := fakeWindowsManager(f)
	m.openKey = func() (wininetKey, error) {
		t.Fatal("unowned disable must not even open the Windows registry")
		return nil, nil
	}
	if err := m.Apply(Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	assertWininetSnapshot(t, f, orig)
}

func TestWindowsSnapshotRestoresAbsenceAndTypesAcrossSessions(t *testing.T) {
	orig := windowsSnapshot{Server: fakeExpand("%EXTERNAL_PROXY%")}
	f := newFakeWininet(orig)
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	if want := []string{"ProxyServer", "ProxyOverride", "ProxyEnable"}; !reflect.DeepEqual(f.writes, want) {
		t.Fatalf("proxy enabled before configuration was staged: %v", f.writes)
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	if m.orig != nil || m.Current().Enabled {
		t.Fatal("successful restore must release ownership")
	}
	assertWininetSnapshot(t, f, orig)

	// Simulate an external proxy configured between Veyra sessions.
	next := windowsSnapshot{Enable: fakeDWord(1), Server: fakeStr("other-proxy:8080"), Override: fakeExpand("%LOCAL%")}
	f.values = newFakeWininet(next).values
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	assertWininetSnapshot(t, f, next)
}

func TestWindowsFailedApplyRollsBackAndReturnsError(t *testing.T) {
	orig := windowsSnapshot{Enable: fakeDWord(0), Server: fakeStr("external:8080"), Override: fakeStr("external-bypass")}
	f := newFakeWininet(orig)
	f.failWrite["ProxyOverride"] = map[int]bool{1: true}
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("expected apply error, got %v", err)
	}
	assertWininetSnapshot(t, f, orig)
	if m.orig != nil || m.Current().Enabled {
		t.Fatal("failed apply reported ownership or enabled state after rollback")
	}
}

func TestWindowsFailedRestoreRetainsOriginalAndAllowsRetry(t *testing.T) {
	orig := windowsSnapshot{Enable: fakeDWord(0), Server: fakeStr("external:8080"), Override: fakeStr("external-bypass")}
	f := newFakeWininet(orig)
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	owned := m.last
	f.failWrite["ProxyServer"] = map[int]bool{2: true}
	if err := m.Restore(); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("expected restore error, got %v", err)
	}
	assertWininetSnapshot(t, f, owned)
	if m.orig == nil || !m.Current().Enabled {
		t.Fatal("failed restore released ownership or incorrectly reported success")
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	assertWininetSnapshot(t, f, orig)
}

func TestWindowsRollbackFailureRetainsBaselineForRecovery(t *testing.T) {
	orig := windowsSnapshot{Enable: fakeDWord(0), Server: fakeStr("external:8080")}
	f := newFakeWininet(orig)
	f.failWrite["ProxyOverride"] = map[int]bool{1: true}
	f.failWrite["ProxyServer"] = map[int]bool{2: true}
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("expected failed transaction, got %v", err)
	}
	if m.orig == nil {
		t.Fatal("partial rollback lost the recovery baseline")
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	assertWininetSnapshot(t, f, orig)
}

func TestWindowsExternalChangeIsNotClobbered(t *testing.T) {
	f := newFakeWininet(windowsSnapshot{Enable: fakeDWord(0), Server: fakeStr("original:8080")})
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	f.values["ProxyServer"] = fakeStr("external-takeover:9090")
	external, err := readWindowsSnapshot(f)
	if err != nil {
		t.Fatal(err)
	}
	n := len(f.writes)
	if err := m.Restore(); err == nil {
		t.Fatal("external proxy change must be reported to caller")
	}
	if len(f.writes) != n {
		t.Fatal("Veyra overwrote externally changed settings")
	}
	assertWininetSnapshot(t, f, external)
}

func TestWindowsReadFailurePreventsAnyWrite(t *testing.T) {
	f := newFakeWininet(windowsSnapshot{})
	f.reads["ProxyServer"] = errFakeRegistry
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("expected snapshot error, got %v", err)
	}
	if len(f.writes) > 0 || m.orig != nil {
		t.Fatal("invalid snapshot must not trigger registry writes")
	}
}

func TestWindowsNotificationFailureRollsBack(t *testing.T) {
	orig := windowsSnapshot{Enable: fakeDWord(0), Server: fakeStr("original:8080")}
	f := newFakeWininet(orig)
	m := fakeWindowsManager(f)
	calls := 0
	m.notify = func() error {
		calls++
		if calls == 1 {
			return errFakeRegistry
		}
		return nil
	}
	if err := m.Apply(testWindowsConfig); !errors.Is(err, errFakeRegistry) {
		t.Fatalf("expected notification error, got %v", err)
	}
	assertWininetSnapshot(t, f, orig)
	if calls != 2 || m.Current().Enabled {
		t.Fatal("notification failure not rolled back and refreshed")
	}
}

func TestWindowsExternalBypassChangeKeepsRecoveryBaseline(t *testing.T) {
	f := newFakeWininet(windowsSnapshot{Enable: fakeDWord(0)})
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	f.values["ProxyOverride"] = fakeStr("external")
	n := len(f.writes)
	for i := 0; i < 2; i++ {
		if err := m.Restore(); err == nil {
			t.Fatal("external bypass change must block stopping the owned endpoint")
		}
	}
	if m.orig == nil || len(f.writes) != n {
		t.Fatal("external change was overwritten or recovery ownership was lost")
	}
	// Simulate resolving the external conflict; restoring is now safe.
	f.values["ProxyOverride"] = m.last.Override
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	assertWininetSnapshot(t, f, windowsSnapshot{Enable: fakeDWord(0)})
}

func TestWindowsCurrentReadsBackActualRegistry(t *testing.T) {
	f := newFakeWininet(windowsSnapshot{Enable: fakeDWord(0)})
	m := fakeWindowsManager(f)
	if err := m.Apply(testWindowsConfig); err != nil {
		t.Fatal(err)
	}
	f.values["ProxyEnable"] = fakeDWord(0)
	if m.Current().Enabled || m.orig == nil {
		t.Fatal("cached state presented as actual settings or recovery baseline lost")
	}
}
