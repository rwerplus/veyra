//go:build darwin

package sysproxy

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type macRun func(...string) (string, error)
type macProxy struct {
	Enabled bool
	Host    string
	Port    int
}
type macChange struct {
	Service, Kind                 string
	Previous, Applied             macProxy
	PreviousBypass, AppliedBypass []string
	Restoring                     bool
}

type recoveryRecord struct {
	Changes []macChange
}

func (r recoveryRecord) valid() bool {
	for _, c := range r.Changes {
		if c.Service == "" || strings.ContainsAny(c.Service, "\x00\r\n") {
			return false
		}
		switch c.Kind {
		case "bypass":
			if len(c.AppliedBypass) == 0 {
				return false
			}
		case "webproxy", "securewebproxy", "socksfirewallproxy":
			for _, p := range []macProxy{c.Previous, c.Applied} {
				if p.Host == "" || strings.ContainsAny(p.Host, "\x00\r\n") || p.Port < 1 || p.Port > 65535 {
					return false
				}
			}
		default:
			return false
		}
	}
	return len(r.Changes) > 0
}

type darwinManager struct {
	mu        sync.Mutex
	journal   journal
	recoverBy time.Time
	cur       Config
	owned     []macChange
	run       macRun
}

func NewSystemManager() Manager {
	m := &darwinManager{}
	m.run = func(args ...string) (string, error) {
		return runNetworksetup(proxyCommandTimeout(m.recoverBy), args...)
	}
	return m
}

func (m *darwinManager) Recover(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.journal = newJournal(dir)
	m.recoverBy = time.Now().Add(startupRecoveryBudget)
	defer func() { m.recoverBy = time.Time{} }()
	return m.restoreLocked()
}

func runNetworksetup(timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		return "", context.DeadlineExceeded
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, "/usr/sbin/networksetup", args...)
	c.WaitDelay = time.Second
	c.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := c.CombinedOutput()
	if err != nil || ctx.Err() != nil {
		return "", fmt.Errorf("networksetup %s failed: %w", args[0], errors.Join(err, ctx.Err()))
	}
	result := strings.TrimSpace(string(out))
	// networksetup can report failures through stdout despite zero exit status.
	if strings.Contains(result, "** Error") || strings.Contains(result, "Error:") {
		return "", fmt.Errorf("networksetup %s reported an error", args[0])
	}
	if strings.HasPrefix(args[0], "-set") && result != "" {
		return "", fmt.Errorf("networksetup %s returned unexpected output", args[0])
	}
	return result, nil
}
func (m *darwinManager) services() ([]string, error) {
	out, err := m.run("-listallnetworkservices")
	if err != nil {
		return nil, err
	}
	var services []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "An asterisk") || strings.HasPrefix(line, "*") {
			continue
		}
		services = append(services, line)
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("no enabled macOS network services")
	}
	return services, nil
}
func macFields(out string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok {
			fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return fields
}
func (m *darwinManager) readProxy(svc, kind string) (macProxy, error) {
	out, err := m.run("-get"+kind, svc)
	if err != nil {
		return macProxy{}, err
	}
	f := macFields(out)
	p, err := strconv.Atoi(f["Port"])
	en, has := f["Enabled"]
	host, hasHost := f["Server"]
	auth, hasAuth := f["Authenticated Proxy Enabled"]
	if err != nil || !has || !hasHost || !hasAuth || (en != "Yes" && en != "No") || auth != "0" {
		return macProxy{}, fmt.Errorf("service %q has an authenticated or unrecognized %s configuration", svc, kind)
	}
	return macProxy{en == "Yes", host, p}, nil
}
func (m *darwinManager) checkAutomatic(svc string) error {
	out, err := m.run("-getautoproxyurl", svc)
	if err != nil {
		return err
	}
	if macFields(out)["Enabled"] != "No" {
		return fmt.Errorf("service %q uses PAC or its state is unknown", svc)
	}
	out, err = m.run("-getproxyautodiscovery", svc)
	if err != nil {
		return err
	}
	if macFields(out)["Auto Proxy Discovery"] != "Off" {
		return fmt.Errorf("service %q uses WPAD or its state is unknown", svc)
	}
	return nil
}
func (m *darwinManager) readBypass(svc string) ([]string, error) {
	out, err := m.run("-getproxybypassdomains", svc)
	if err != nil {
		return nil, err
	}
	if out == "There aren't any bypass domains set on "+svc+"." || out == "There aren't any bypass domains set on "+svc || out == "" {
		return nil, nil
	}
	var domains []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.ContainsAny(line, " \t\r") || strings.EqualFold(line, "empty") {
			return nil, fmt.Errorf("service %q has unknown bypass configuration", svc)
		}
		domains = append(domains, line)
	}
	return domains, nil
}
func (m *darwinManager) setProxy(svc, kind string, p macProxy) error {
	if _, err := m.run("-set"+kind, svc, p.Host, strconv.Itoa(p.Port), "off"); err != nil {
		return err
	}
	state := "off"
	if p.Enabled {
		state = "on"
	}
	_, err := m.run("-set"+kind+"state", svc, state)
	return err
}
func (m *darwinManager) setBypass(svc string, domains []string) error {
	args := []string{"-setproxybypassdomains", svc}
	if len(domains) == 0 {
		args = append(args, "Empty")
	} else {
		args = append(args, domains...)
	}
	_, err := m.run(args...)
	return err
}
func (m *darwinManager) plan(cfg Config) ([]macChange, error) {
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" || cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("system proxy requires a valid loopback address and port")
	}
	for _, d := range cfg.Bypass {
		if d == "" || strings.ContainsAny(d, " \t\r\n") || strings.EqualFold(d, "empty") {
			return nil, fmt.Errorf("invalid proxy bypass entry")
		}
	}
	services, err := m.services()
	if err != nil {
		return nil, err
	}
	var changes []macChange
	for _, svc := range services {
		if err := m.checkAutomatic(svc); err != nil {
			return nil, err
		}
		for _, kind := range []string{"webproxy", "securewebproxy", "socksfirewallproxy"} {
			old, err := m.readProxy(svc, kind)
			if err != nil {
				return nil, err
			}
			// networksetup documents setting a domain and port, but does not document
			// a reliable exact reset of an unset endpoint. Never overwrite such state.
			if old.Host == "" || old.Port <= 0 || old.Port > 65535 {
				return nil, fmt.Errorf("service %q has an unset %s endpoint; this beta cannot restore it exactly; use the app's local proxy manually", svc, kind)
			}
			wanted := macProxy{true, host, cfg.Port}
			if old != wanted {
				changes = append(changes, macChange{Service: svc, Kind: kind, Previous: old, Applied: wanted})
			}
		}
		if len(cfg.Bypass) > 0 {
			old, err := m.readBypass(svc)
			if err != nil {
				return nil, err
			}
			if !slices.Equal(old, cfg.Bypass) {
				changes = append(changes, macChange{Service: svc, Kind: "bypass", PreviousBypass: old, AppliedBypass: slices.Clone(cfg.Bypass)})
			}
		}
	}
	return changes, nil
}

// A readback is required after each write, even on failure. Track ownership
// only of observed changes compatible with the attempted operation.
func (m *darwinManager) applyChange(c macChange) (*macChange, error) {
	if c.Kind == "bypass" {
		before, err := m.readBypass(c.Service)
		if err != nil {
			return nil, err
		}
		if !slices.Equal(before, c.PreviousBypass) {
			return nil, fmt.Errorf("proxy bypass changed externally on %q", c.Service)
		}
		if err := m.journal.save(recoveryRecord{append(m.owned, c)}); err != nil {
			return nil, err
		}
		e := m.setBypass(c.Service, c.AppliedBypass)
		observed, err := m.readBypass(c.Service)
		if err != nil {
			return &c, errors.Join(e, err)
		}
		if slices.Equal(observed, c.AppliedBypass) {
			return &c, e
		}
		if slices.Equal(observed, c.PreviousBypass) {
			return nil, errors.Join(e, fmt.Errorf("proxy bypass did not change on %q", c.Service))
		}
		return nil, errors.Join(e, fmt.Errorf("proxy bypass changed unexpectedly on %q; external state preserved", c.Service))
	}
	before, err := m.readProxy(c.Service, c.Kind)
	if err != nil {
		return nil, err
	}
	if before != c.Previous {
		return nil, fmt.Errorf("%s changed externally on %q", c.Kind, c.Service)
	}
	if err := m.journal.save(recoveryRecord{append(m.owned, c)}); err != nil {
		return nil, err
	}
	e := m.setProxy(c.Service, c.Kind, c.Applied)
	observed, err := m.readProxy(c.Service, c.Kind)
	if err != nil {
		return &c, errors.Join(e, err)
	}
	if observed == c.Applied {
		return &c, e
	}
	if observed == c.Previous {
		return nil, errors.Join(e, fmt.Errorf("%s did not change on %q", c.Kind, c.Service))
	}
	if (observed.Host == c.Applied.Host && observed.Port == c.Applied.Port) || (observed.Host == c.Previous.Host && observed.Port == c.Previous.Port) {
		c.Applied = observed
		return &c, errors.Join(e, fmt.Errorf("%s only partly changed on %q", c.Kind, c.Service))
	}
	return nil, errors.Join(e, fmt.Errorf("%s changed unexpectedly on %q; external state preserved", c.Kind, c.Service))
}

// Restore only settings whose values still match the state this manager wrote.
func (m *darwinManager) restoreLocked() error {
	rec, err := m.journal.load()
	if err != nil {
		return err
	}
	if rec != nil {
		m.owned = rec.Changes
		m.journal.pending = false
	}
	if len(m.owned) == 0 && !m.cur.Enabled {
		return nil
	}
	var failures []error
	var remaining []macChange
	for i := len(m.owned) - 1; i >= 0; i-- {
		c := m.owned[i]
		if c.Kind == "bypass" {
			now, err := m.readBypass(c.Service)
			if err != nil {
				failures = append(failures, err)
				remaining = append(remaining, c)
				continue
			}
			if slices.Equal(now, c.PreviousBypass) {
				continue
			}
			if !slices.Equal(now, c.AppliedBypass) {
				failures = append(failures, fmt.Errorf("proxy bypass changed externally on %q; not overwritten", c.Service))
				continue
			}
			err = m.setBypass(c.Service, c.PreviousBypass)
			observed, checkErr := m.readBypass(c.Service)
			if err != nil || checkErr != nil || !slices.Equal(observed, c.PreviousBypass) {
				failures = append(failures, errors.Join(err, checkErr, fmt.Errorf("proxy bypass restore unverified on %q", c.Service)))
				remaining = append(remaining, c)
			}
			continue
		}
		now, err := m.readProxy(c.Service, c.Kind)
		if err != nil {
			failures = append(failures, err)
			remaining = append(remaining, c)
			continue
		}
		if now == c.Previous {
			continue
		}
		// networksetup sets the endpoint (and enables it) before the
		// separate state command can disable a previously inactive proxy.
		intermediate := c.Previous
		intermediate.Enabled = true
		if now != c.Applied && !(c.Restoring && now == intermediate) {
			failures = append(failures, fmt.Errorf("%s changed externally on %q; not overwritten", c.Kind, c.Service))
			continue
		}
		if !c.Previous.Enabled && !c.Restoring {
			c.Restoring = true
			m.owned[i] = c
			if err := m.journal.save(recoveryRecord{m.owned}); err != nil {
				c.Restoring = false
				m.owned[i] = c
				failures = append(failures, err)
				remaining = append(remaining, c)
				continue
			}
		}
		err = m.setProxy(c.Service, c.Kind, c.Previous)
		observed, checkErr := m.readProxy(c.Service, c.Kind)
		if err != nil || checkErr != nil || observed != c.Previous {
			failures = append(failures, errors.Join(err, checkErr, fmt.Errorf("%s restore unverified on %q", c.Kind, c.Service)))
			// A partly restored endpoint is still ours if it equals one of the
			// endpoints we just touched, permitting a subsequent safe retry.
			if checkErr == nil && ((observed.Host == c.Previous.Host && observed.Port == c.Previous.Port) || (observed.Host == c.Applied.Host && observed.Port == c.Applied.Port)) {
				c.Applied = observed
			}
			remaining = append(remaining, c)
		}
	}
	slices.Reverse(remaining)
	m.owned = remaining
	if len(remaining) == 0 {
		m.cur = Config{}
		failures = append(failures, m.journal.clear())
	} else {
		failures = append(failures, m.journal.save(recoveryRecord{remaining}))
	}
	return errors.Join(failures...)
}
func (m *darwinManager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !cfg.Enabled {
		return m.restoreLocked()
	}
	if m.journal.pending || len(m.owned) > 0 {
		if err := m.restoreLocked(); err != nil {
			return err
		}
	}
	changes, err := m.plan(cfg)
	if err != nil {
		return err
	}
	m.cur = cfg
	m.cur.Bypass = slices.Clone(cfg.Bypass)
	for _, c := range changes {
		owned, err := m.applyChange(c)
		if owned != nil {
			m.owned = append(m.owned, *owned)
		}
		if err != nil {
			return errors.Join(err, m.restoreLocked())
		}
	}
	return nil
}
func (m *darwinManager) Restore() error { m.mu.Lock(); defer m.mu.Unlock(); return m.restoreLocked() }
func (m *darwinManager) Current() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cur
	c.Bypass = slices.Clone(c.Bypass)
	return c
}
