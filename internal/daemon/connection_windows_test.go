//go:build windows

package daemon

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"veyra/internal/platform/sysproxy"
)

// Only run this with explicit opt-in on the ephemeral GitHub-hosted CI machine.
// Never mutate a developer's actual Windows proxy during go test.
func TestConnectionManagerWindowsSystemProxy(t *testing.T) {
	if os.Getenv("VEYRA_TEST_WINDOWS_SYSTEM_PROXY") != "1" {
		t.Skip("requires explicit CI opt-in")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("refusing actual system proxy test outside disposable GitHub hosted runner")
	}
	read := func() map[string]any {
		t.Helper()
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
		if err != nil { t.Fatal(err) }
		defer k.Close()
		fields := map[string]any{}
		for _, name := range []string{"ProxyEnable","ProxyServer","ProxyOverride"} {
			if name == "ProxyEnable" {
				v, kind, err := k.GetIntegerValue(name)
				if err == nil { fields[name] = []any{v,kind} } else if !errors.Is(err,registry.ErrNotExist) { t.Fatal(err) }
			} else {
				v, kind, err := k.GetStringValue(name)
				if err == nil { fields[name] = []any{v,kind} } else if !errors.Is(err,registry.ErrNotExist) { t.Fatal(err) }
			}
		}
		return fields
	}
	baseline := read()
	proxy := sysproxy.NewSystemManager()
	defer func() {
		if err := proxy.Restore(); err != nil { t.Errorf("final recovery: %v", err) }
		if !reflect.DeepEqual(read(), baseline) { t.Error("actual WinINET proxy values were not restored") }
	}()
	connectionRuntimeFixture(t, proxy, func(port int, markerURL string) {
		got := read()
		if !reflect.DeepEqual(got["ProxyEnable"], []any{uint64(1),uint32(registry.DWORD)}) ||
			!reflect.DeepEqual(got["ProxyServer"], []any{fmt.Sprintf("127.0.0.1:%d", port),uint32(registry.SZ)}) {
			t.Fatal("actual WinINET registry did not reference the working proxy")
		}
		wininetMarker(t, markerURL)
	}, func() {
		if !reflect.DeepEqual(read(), baseline) { t.Fatal("WinINET settings changed after a failed start or stop") }
	})
}

// InternetOpen PRECONFIG uses the Windows registry, not an explicit proxy URL
// or Go's environment-based transport. The .invalid marker resolves only via
// the synthetic upstream, and the expected body proves actual application I/O.
func wininetMarker(t *testing.T, address string) {
	t.Helper()
	dll := windows.NewLazySystemDLL("wininet.dll")
	open := dll.NewProc("InternetOpenW")
	openURL := dll.NewProc("InternetOpenUrlW")
	read := dll.NewProc("InternetReadFile")
	closeHandle := dll.NewProc("InternetCloseHandle")
	setOption := dll.NewProc("InternetSetOptionW")
	agent, _ := windows.UTF16PtrFromString("Veyra-CI")
	session, _, err := open.Call(uintptr(unsafe.Pointer(agent)), 0, 0, 0, 0)
	if session == 0 { t.Fatalf("InternetOpen PRECONFIG: %v", err) }
	defer closeHandle.Call(session)
	timeout := uint32(5000)
	for _, option := range []uintptr{2,5,6} {
		ok, _, err := setOption.Call(session, option, uintptr(unsafe.Pointer(&timeout)), 4)
		if ok == 0 { t.Fatalf("WinINET timeout option: %v", err) }
	}
	target, _ := windows.UTF16PtrFromString(address)
	// RELOAD | NO_CACHE_WRITE | NO_UI.
	handle, _, err := openURL.Call(session, uintptr(unsafe.Pointer(target)), 0, 0, 0x80000000|0x04000000|0x00000200, 0)
	if handle == 0 { t.Fatalf("WinINET request did not traverse the system proxy: %v", err) }
	defer closeHandle.Call(handle)
	body := []byte{}
	buf := make([]byte, 128)
	for len(body) < 1024 {
		var n uint32
		ok, _, err := read.Call(handle, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
		if ok == 0 { t.Fatalf("WinINET read: %v", err) }
		if n == 0 { break }
		body = append(body, buf[:n]...)
	}
	if string(body) != "VEYRA_NATIVE_SYSTEM_PROXY_OK" { t.Fatal("native application did not receive fixture marker") }
}
