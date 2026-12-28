//go:build linux

package sysproxy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGSettingsTimeout(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gsettings"), []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	start := time.Now()
	_, err := runGSettingsWithTimeout(100*time.Millisecond, "get", linuxKeys[0].schema, "mode")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Fatalf("stalled gsettings was not cancelled promptly: %v", err)
	}
}

func TestGNOMERecoverAcrossInterruptedWrites(t *testing.T) {
	for _, crashAt := range []int{1, 4, 8, 9, 12, 16} {
		t.Run(fmt.Sprint(crashAt), func(t *testing.T) {
			dir := recoveryDir(t)
			initial := linuxSnapshot{}
			for _, k := range linuxKeys {
				initial[k] = "'original'"
				if k.name == "port" {
					initial[k] = "8080"
				}
			}
			initial[linuxKeys[0]], initial[linuxKeys[7]] = "'auto'", "@as []"
			actual := copyLinux(initial)
			writes := 0
			run := func(args ...string) (string, error) {
				k := settingKey{args[1], args[2]}
				if args[0] == "get" {
					return actual[k], nil
				}
				actual[k] = args[3]
				writes++
				if writes == crashAt {
					panic("simulated crash")
				}
				return "", nil
			}
			m := &linuxManager{run: run}
			if err := m.Recover(dir); err != nil {
				t.Fatal(err)
			}
			interruptProxyWrite(t, func() error {
				if err := m.Apply(Config{Enabled: true, Port: 2080, Bypass: []string{"localhost"}}); err != nil {
					return err
				}
				return m.Restore()
			})
			restart := &linuxManager{run: func(...string) (string, error) {
				return "", context.DeadlineExceeded
			}}
			if err := restart.Recover(dir); !errors.Is(err, context.DeadlineExceeded) || !restart.recoverBy.IsZero() {
				t.Fatalf("recovery timeout was not confined to startup: %v", err)
			}
			restart.run = run
			if err := restart.Restore(); err != nil || !maps.Equal(actual, initial) {
				t.Fatalf("did not restore GNOME baseline: %v %v", actual, err)
			}
			assertRecovered(t, dir)
		})
	}
}

func TestGNOMEProxyTransactionsPreserveOriginalAndExternalSettings(t *testing.T) {
	initial := linuxSnapshot{}
	for _, k := range linuxKeys {
		initial[k] = "'existing'"
		if k.name == "port" {
			initial[k] = "8080"
		}
	}
	initial[linuxKeys[0]] = "'auto'"
	initial[linuxKeys[7]] = "['existing.example']"
	actual := copyLinux(initial)
	writes := 0
	fail := false
	timeoutAfterWrite := false
	m := &linuxManager{run: func(args ...string) (string, error) {
		k := settingKey{args[1], args[2]}
		if args[0] == "get" {
			return actual[k], nil
		}
		writes++
		if fail && k == linuxKeys[4] {
			fail = false
			return "", errors.New("injected write failure")
		}
		actual[k] = args[3]
		if timeoutAfterWrite && k == linuxKeys[0] {
			timeoutAfterWrite = false
			return "", context.DeadlineExceeded
		}
		return "", nil
	}}
	c := Config{Enabled: true, Host: "127.0.0.1", Port: 2080, Bypass: []string{"localhost"}}
	dir := recoveryDir(t)
	if err := m.Recover(dir); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(Config{}); err != nil || writes != 0 {
		t.Fatalf("inactive disable changed external settings")
	}
	fail = true
	if err := m.Apply(c); err == nil || !maps.Equal(actual, initial) || m.Current().Enabled {
		t.Fatalf("partial apply not rolled back: %+v", actual)
	}
	timeoutAfterWrite = true
	if err := m.Apply(c); !errors.Is(err, context.DeadlineExceeded) || !maps.Equal(actual, initial) || m.Current().Enabled {
		t.Fatalf("timed-out setter took effect without rollback: %+v", actual)
	}
	assertRecovered(t, dir)
	if err := m.Apply(c); err != nil {
		t.Fatal(err)
	}
	if actual[linuxKeys[0]] != "'manual'" || actual[linuxKeys[1]] != "'127.0.0.1'" || !m.Current().Enabled {
		t.Fatalf("apply not verified")
	}
	if err := m.Restore(); err != nil || !maps.Equal(actual, initial) || m.Current().Enabled {
		t.Fatalf("restore not exact: %+v %v", actual, err)
	}
	actual[linuxKeys[2]] = "9090"
	newBaseline := copyLinux(actual)
	if err := m.Apply(c); err != nil {
		t.Fatal(err)
	}
	if err := m.Restore(); err != nil || !maps.Equal(actual, newBaseline) {
		t.Fatalf("fresh session restore failed: %+v %v", actual, err)
	}
	if err := m.Apply(c); err != nil {
		t.Fatal(err)
	}
	actual[linuxKeys[1]] = "'externally.changed'"
	external := copyLinux(actual)
	restart := &linuxManager{run: m.run}
	if err := restart.Recover(dir); err == nil || !maps.Equal(actual, external) {
		t.Fatal("external configuration was overwritten or falsely reported restored")
	}
	actual[linuxKeys[1]] = "'127.0.0.1'"
	if err := restart.Restore(); err != nil || !maps.Equal(actual, newBaseline) {
		t.Fatalf("failed to recover after conflict was resolved: %v", err)
	}
	assertRecovered(t, dir)
}
