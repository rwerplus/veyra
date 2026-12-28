//go:build darwin

package sysproxy

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type fakeMac struct {
	proxies     map[string]macProxy
	bypass      []string
	pac, auth   bool
	failCommand string
	writes      int
}

func TestMacRecoverAfterInterruptedNetworksetup(t *testing.T) {
	// Three endpoints take two commands each, followed by the bypass list.
	// Restore runs in reverse and can stop between setting and disabling.
	for crashAt := 1; crashAt <= 14; crashAt++ {
		t.Run(strconv.Itoa(crashAt), func(t *testing.T) {
			dir := recoveryDir(t)
			f := fixtureMac()
			m := &darwinManager{run: func(args ...string) (string, error) {
				out, err := f.run(args...)
				if f.writes == crashAt {
					panic("simulated crash")
				}
				return out, err
			}}
			if err := m.Recover(dir); err != nil {
				t.Fatal(err)
			}
			interruptProxyWrite(t, func() error {
				if err := m.Apply(Config{Enabled: true, Port: 2080, Bypass: []string{"localhost"}}); err != nil {
					return err
				}
				return m.Restore()
			})
			restart := &darwinManager{run: f.run}
			if err := restart.Recover(dir); err != nil {
				t.Fatal(err)
			}
			original := fixtureMac()
			if !maps.Equal(f.proxies, original.proxies) || !slices.Equal(f.bypass, original.bypass) {
				t.Fatalf("did not restore original service: %+v", f)
			}
			assertRecovered(t, dir)
		})
	}
}

func TestMacRecoveryPreservesSubsequentChange(t *testing.T) {
	dir := recoveryDir(t)
	f := fixtureMac()
	m := &darwinManager{run: f.run}
	if err := m.Recover(dir); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(Config{Enabled: true, Port: 2080}); err != nil {
		t.Fatal(err)
	}
	external := fixtureMac().proxies["securewebproxy"]
	external.Enabled = true
	f.proxies["securewebproxy"] = external
	restart := &darwinManager{run: f.run}
	if err := restart.Recover(dir); err == nil || f.proxies["securewebproxy"] != external {
		t.Fatal("external change must be reported and preserved")
	}
	if f.proxies["webproxy"] != fixtureMac().proxies["webproxy"] {
		t.Fatal("unrelated proxy was not restored")
	}
	assertRecovered(t, dir)
}

func fixtureMac() *fakeMac {
	return &fakeMac{proxies: map[string]macProxy{"webproxy": {true, "original.example", 8080}, "securewebproxy": {false, "https.example", 8443}, "socksfirewallproxy": {false, "socks.example", 1080}}, bypass: []string{"*.local"}}
}
func (f *fakeMac) run(args ...string) (string, error) {
	cmd := args[0]
	switch cmd {
	case "-listallnetworkservices":
		return "An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Other", nil
	case "-getautoproxyurl":
		if f.pac {
			return "URL: https://pac.example\nEnabled: Yes", nil
		}
		return "URL: (null)\nEnabled: No", nil
	case "-getproxyautodiscovery":
		return "Auto Proxy Discovery: Off", nil
	case "-getproxybypassdomains":
		return strings.Join(f.bypass, "\n"), nil
	case "-setproxybypassdomains":
		f.writes++
		f.bypass = slices.Clone(args[2:])
		if len(f.bypass) == 1 && f.bypass[0] == "Empty" {
			f.bypass = nil
		}
		return "", nil
	}
	if strings.HasPrefix(cmd, "-get") {
		kind := strings.TrimPrefix(cmd, "-get")
		p, ok := f.proxies[kind]
		if !ok {
			return "", fmt.Errorf("unexpected read")
		}
		enabled := "No"
		if p.Enabled {
			enabled = "Yes"
		}
		auth := 0
		if f.auth {
			auth = 1
		}
		return fmt.Sprintf("Enabled: %s\nServer: %s\nPort: %d\nAuthenticated Proxy Enabled: %d", enabled, p.Host, p.Port, auth), nil
	}
	if strings.HasPrefix(cmd, "-set") {
		f.writes++
		if f.failCommand == cmd {
			f.failCommand = ""
			return "", fmt.Errorf("simulated setter failure")
		}
		kind := strings.TrimPrefix(cmd, "-set")
		if strings.HasSuffix(kind, "state") {
			kind = strings.TrimSuffix(kind, "state")
			p := f.proxies[kind]
			p.Enabled = args[2] == "on"
			f.proxies[kind] = p
			return "", nil
		}
		p, err := strconv.Atoi(args[3])
		if err != nil {
			return "", err
		}
		f.proxies[kind] = macProxy{true, args[2], p}
		return "", nil
	}
	return "", fmt.Errorf("unexpected command %s", cmd)
}
func TestMacRestoresOwnedSnapshots(t *testing.T) {
	f := fixtureMac()
	m := &darwinManager{run: f.run}
	original := fixtureMac()
	cfg := Config{Enabled: true, Host: "127.0.0.1", Port: 2080, Bypass: []string{"localhost"}}
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if !m.Current().Enabled || f.proxies["webproxy"] != (macProxy{true, "127.0.0.1", 2080}) {
		t.Fatal("application not reflected")
	}
	// A subsequent external change to HTTPS must not be overwritten.
	external := macProxy{true, "different.example", 9999}
	f.proxies["securewebproxy"] = external
	if err := m.Restore(); err == nil {
		t.Fatal("external change must be reported")
	}
	if f.proxies["webproxy"] != original.proxies["webproxy"] || f.proxies["socksfirewallproxy"] != original.proxies["socksfirewallproxy"] || f.proxies["securewebproxy"] != external || !slices.Equal(f.bypass, original.bypass) {
		t.Fatal("restoration did not preserve original/external states")
	}
}
func TestMacRollsBackPartialFailure(t *testing.T) {
	f := fixtureMac()
	m := &darwinManager{run: f.run}
	original := fixtureMac()
	f.failCommand = "-setsecurewebproxystate"
	if err := m.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 2080}); err == nil {
		t.Fatal("setter failure ignored")
	}
	for kind, old := range original.proxies {
		if f.proxies[kind] != old {
			t.Fatalf("%s was not restored", kind)
		}
	}
	if m.Current().Enabled {
		t.Fatal("reported success despite rollback")
	}
}
func TestMacRejectsUnrestorableBeforeWrites(t *testing.T) {
	for _, configure := range []func(*fakeMac){func(f *fakeMac) { f.pac = true }, func(f *fakeMac) { f.auth = true }, func(f *fakeMac) { f.proxies["socksfirewallproxy"] = macProxy{false, "", 0} }} {
		f := fixtureMac()
		configure(f)
		m := &darwinManager{run: f.run}
		if err := m.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 2080}); err == nil || f.writes != 0 {
			t.Fatal("unrestorable settings were changed")
		}
	}
}
func TestMacDisableWithoutOwnershipDoesNothing(t *testing.T) {
	f := fixtureMac()
	m := &darwinManager{run: f.run}
	if err := m.Apply(Config{}); err != nil || f.writes != 0 {
		t.Fatal("disabled externally owned proxy")
	}
}
