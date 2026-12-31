package reactshell

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"veyra/internal/api"
)

// Exercise the real local events, process handle and exit-code check with two
// ordinary test processes. Never request UAC or change any network settings.
func TestWindowsTUNRestartHandoff(t *testing.T) {
	if os.Getenv("VEYRA_TEST_TUN_PARENT") == "1" {
		err := launchTUNRestart(42, func(params string) error {
			_, err := fmt.Println(params)
			return err
		}, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsTUNRestartHandoff$")
	cmd.Env = append(os.Environ(), "VEYRA_TEST_TUN_PARENT=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(out)
	line, err := reader.ReadString('\n')
	if err != nil {
		cancel()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	args := strings.Fields(line)
	if !windows.GetCurrentProcessToken().IsElevated() {
		if _, err := AwaitTUNRestart(args); err == nil {
			t.Error("normal process accepted an elevated handoff")
		}
	}
	id, err := waitForTUNParent(args)
	if err != nil {
		cancel()
	}
	if childErr := cmd.Wait(); childErr != nil || err != nil || id == nil || *id != 42 {
		t.Fatalf("handoff: id=%v, err=%v, parent=%v", id, err, childErr)
	}
}

func TestWindowsTUNRestartCancel(t *testing.T) {
	prepared := false
	err := launchTUNRestart(5, func(string) error {
		return windows.ERROR_CANCELLED
	}, func() error {
		prepared = true
		return nil
	})
	if prepared || err == nil || !strings.Contains(err.Error(), "取消管理员授权") {
		t.Fatalf("cancelled restart disturbed the session: %v", err)
	}
	if id, err := AwaitTUNRestart(nil); err != nil || id != nil {
		t.Fatal("ordinary app start must not reconnect")
	}
	for _, args := range [][]string{{tunRestartArg}, {tunRestartArg, "1", "x", "-1"}, {tunRestartArg, "-1", "x", "1"}} {
		if _, err := waitForTUNParent(args); err == nil {
			t.Fatal("accepted malformed request")
		}
	}
}

func TestWindowsTUNRestartChoice(t *testing.T) {
	s := api.RuntimeStatus{WindowsTUNAccess: "standard", TUNState: "off"}
	if checkTUNRestart(&s, "preselect", 0) != nil || checkTUNRestart(&s, "enable", 1) == nil ||
		checkTUNRestart(&s, "connect", 1) == nil || checkTUNRestart(&s, "unknown", 0) == nil {
		t.Fatal("unexpected preselection request")
	}
	s.TUNOnConnect = true
	if checkTUNRestart(&s, "connect", 2) != nil || checkTUNRestart(&s, "preselect", 0) == nil {
		t.Fatal("unexpected saved preference request")
	}
	s.Running, s.ActiveProfileID = true, 3
	if checkTUNRestart(&s, "enable", 3) != nil || checkTUNRestart(&s, "enable", 2) == nil ||
		checkTUNRestart(&s, "connect", 3) == nil {
		t.Fatal("stale node must not be restarted")
	}
	for _, change := range []func(*api.RuntimeStatus){
		func(s *api.RuntimeStatus) { s.CoreExternal = true },
		func(s *api.RuntimeStatus) { s.TUNState = "restore_failed" },
		func(s *api.RuntimeStatus) { s.AllowLAN = true },
		func(s *api.RuntimeStatus) { s.WindowsTUNAccess = "admin" },
		func(s *api.RuntimeStatus) { s.XrayTUNBlock = "blocked" },
	} {
		blocked := s
		change(&blocked)
		if checkTUNRestart(&blocked, "enable", 3) == nil {
			t.Fatal("restart accepted an incompatible connection")
		}
	}
}

func restartTestBridge(t *testing.T, handler http.HandlerFunc) *Bridge {
	t.Helper()
	dir := t.TempDir()
	endpoint := api.DefaultEndpoint(dir)
	ln, err := api.Listen(endpoint.Address)
	if err != nil {
		t.Fatal(err)
	}
	server := http.Server{Handler: handler}
	go server.Serve(ln)
	client := api.NewClient(endpoint.Address, "test-only")
	b := newBridge(t.Context(), client, "test", dir)
	t.Cleanup(func() { b.close(); client.Close(); server.Close() })
	return b
}

func TestWindowsTUNRestartRechecksBeforeStopping(t *testing.T) {
	var id atomic.Int64
	id.Store(10)
	b := restartTestBridge(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/status" {
			t.Errorf("unexpected mutation %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(api.RuntimeStatus{Running: true, ActiveProfileID: id.Load(), WindowsTUNAccess: "standard"})
	})
	b.quit = func() { t.Error("quit without a successful handoff") }
	if b.RestartForTUN("enable", 10) == nil {
		t.Fatal("allowed an unowned daemon")
	}
	b.restartTUN = func(_ int64, prepare func() error) error {
		id.Store(11)
		return prepare()
	}
	if b.RestartForTUN("enable", 10) == nil || id.Load() != 11 {
		t.Fatal("stale restart did not recheck the node after UAC")
	}
}

func TestWindowsTUNRestartResume(t *testing.T) {
	for _, tc := range []struct {
		name, access string
		id           int64
		wantStart    bool
		wantError    bool
	}{
		{"preselect only", "admin", 0, false, false},
		{"connect selected", "admin", 12, true, false},
		{"wrong daemon", "standard", 12, false, true},
		{"unverified TUN", "admin", 13, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var saved, started atomic.Bool
			b := restartTestBridge(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/status":
				case "/v1/proxy/mode":
					var req api.ProxyModeReq
					if json.NewDecoder(r.Body).Decode(&req) != nil || req.TUNOnConnect == nil || !*req.TUNOnConnect || req.SystemProxy != nil {
						t.Error("expected only a TUN preselection")
					}
					saved.Store(true)
				case "/v1/core/start":
					var req api.StartProfileReq
					if json.NewDecoder(r.Body).Decode(&req) != nil || !req.UseTUNPreference || req.ProfileID != tc.id || !saved.Load() {
						t.Error("wrong node or TUN preference")
					}
					started.Store(true)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				s := api.RuntimeStatus{TUNState: "off", TUNOnConnect: saved.Load(), WindowsTUNAccess: tc.access}
				if started.Load() {
					s.Running, s.ActiveProfileID = true, tc.id
					if !tc.wantError {
						s.TUNEnabled, s.TUNState = true, "active"
					}
				}
				json.NewEncoder(w).Encode(s)
			})
			err := b.resumeTUN(tc.id)
			if (err != nil) != tc.wantError || errors.Is(err, context.DeadlineExceeded) ||
				started.Load() != tc.wantStart || saved.Load() != (tc.access == "admin") {
				t.Fatalf("saved=%v started=%v err=%v", saved.Load(), started.Load(), err)
			}
		})
	}
}
