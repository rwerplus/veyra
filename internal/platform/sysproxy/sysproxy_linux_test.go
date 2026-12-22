//go:build linux

package sysproxy

import (
	"errors"
	"reflect"
	"testing"
)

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
		return "", nil
	}}
	c := Config{Enabled: true, Host: "127.0.0.1", Port: 2080, Bypass: []string{"localhost"}}
	if err := m.Apply(Config{}); err != nil || writes != 0 {
		t.Fatalf("inactive disable changed external settings")
	}
	fail = true
	if err := m.Apply(c); err == nil || !reflect.DeepEqual(actual, initial) || m.Current().Enabled {
		t.Fatalf("partial apply not rolled back: %+v", actual)
	}
	if err := m.Apply(c); err != nil {
		t.Fatal(err)
	}
	if actual[linuxKeys[0]] != "'manual'" || actual[linuxKeys[1]] != "'127.0.0.1'" || !m.Current().Enabled {
		t.Fatalf("apply not verified")
	}
	if err := m.Restore(); err != nil || !reflect.DeepEqual(actual, initial) || m.Current().Enabled {
		t.Fatalf("restore not exact: %+v %v", actual, err)
	}
	actual[linuxKeys[2]] = "9090"
	newBaseline := copyLinux(actual)
	if err := m.Apply(c); err != nil {
		t.Fatal(err)
	}
	if err := m.Restore(); err != nil || !reflect.DeepEqual(actual, newBaseline) {
		t.Fatalf("fresh session restore failed: %+v %v", actual, err)
	}
	if err := m.Apply(c); err != nil {
		t.Fatal(err)
	}
	actual[linuxKeys[1]] = "'externally.changed'"
	external := copyLinux(actual)
	if err := m.Restore(); err == nil || !reflect.DeepEqual(actual, external) {
		t.Fatal("external configuration was overwritten or falsely reported restored")
	}
}
