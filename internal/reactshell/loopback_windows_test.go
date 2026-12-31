package reactshell

import (
	"errors"
	"strings"
	"testing"
)

func TestLoopbackAppScope(t *testing.T) {
	const storeSID = "S-1-15-2-111-222-333-444-555-666-777"
	apps := loopbackApps(map[string]string{
		"microsoft.windowsstore_8wekyb3d8bbwe": storeSID,
		"microsoft.todos_8wekyb3d8bbwe":        storeSID + "1",
		"unrelated_8wekyb3d8bbwe":              storeSID + "2",
	}, []byte("SID: "+storeSID+"1\r\nSID: "+storeSID+"2\r\n"))
	if len(apps) != 2 || apps[0].Allowed || !apps[1].Allowed || apps[0].Family != "Microsoft.WindowsStore_8wekyb3d8bbwe" {
		t.Fatalf("unexpected matched apps: %+v", apps)
	}
}

func TestChangeLoopbackUsesOneRegisteredFamilyAndConfirms(t *testing.T) {
	const name = "Microsoft.WindowsStore_8wekyb3d8bbwe"
	status := LoopbackStatus{Apps: []LoopbackApp{{Family: name}}}
	read := func() (LoopbackStatus, error) { return status, nil }
	var calls []string
	change := func(op, family string) error {
		if family != name {
			t.Fatal("unexpected command target")
		}
		calls = append(calls, op)
		status.Apps[0].Allowed = op == "-a"
		return nil
	}
	if _, err := changeLoopback(name, true, read, change); err == nil {
		t.Fatal("non-admin mutation")
	}
	status.Admin = true
	for _, bad := range []string{"", "-c", name + " -c", "other"} {
		if _, err := changeLoopback(bad, true, read, change); err == nil {
			t.Fatal("accepted unknown name")
		}
	}
	for _, allow := range []bool{true, true, false, false} {
		got, err := changeLoopback(name, allow, read, change)
		if err != nil || got.Apps[0].Allowed != allow {
			t.Fatal(err)
		}
	}
	if strings.Join(calls, ",") != "-a,-d" {
		t.Fatal(calls)
	}
	for _, result := range []error{nil, errors.New("operation failed")} {
		if _, err := changeLoopback(name, true, read, func(string, string) error { return result }); err == nil {
			t.Fatal("unverified write succeeded")
		}
	}
}
