package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veyra/internal/api"
)

type fakeBackend struct {
	status                *api.RuntimeStatus
	statusErr, logsErr    error
	logs                  []api.LogEntry
	statusCalls, logCalls int
}

func (b *fakeBackend) GetStatus(context.Context) (*api.RuntimeStatus, error) {
	b.statusCalls++
	return b.status, b.statusErr
}
func (b *fakeBackend) GetRecentLogs(context.Context) ([]api.LogEntry, error) {
	b.logCalls++
	return b.logs, b.logsErr
}

func fixture() *fakeBackend {
	return &fakeBackend{
		status: &api.RuntimeStatus{Running: true, MixedPort: 2080, CoreType: "mihomo", CoreVersion: "v1.19.16", ActiveName: "PRIVATE-NAME", ActiveAddress: "example.private:443", RoutingName: "PRIVATE-ROUTE", TUNState: "restore_failed", SystemProxy: true},
		logs: []api.LogEntry{
			{Timestamp: 1, Level: "error", Source: "core", Message: "远端认证失败 https://example.private/sub?token=SECRET"},
			{Timestamp: 2, Level: "warn", Source: "sing-box", Message: "PRIVATE-USER:SECRET@123.45.67.89"},
			{Timestamp: 3, Level: "info", Source: "groups", Message: "PRIVATE-NAME"},
			{Timestamp: 4, Level: "info", Source: "conn", Message: "example.private"},
			{Timestamp: 5, Level: "SECRET", Source: "private-host", Message: "SECRET"},
			{Timestamp: 6, Level: "error", Source: "tun", Message: "TUN 路由读回失败 SECRET"},
		},
	}
}

func TestReportPrivacyAndReadback(t *testing.T) {
	b := fixture()
	r := New(b, "", "0.1.0-beta.1").Collect(context.Background())
	if b.statusCalls != 1 || b.logCalls != 1 || r.IPC != "ready" || r.LogRead != "ready" || r.Runtime == nil || !r.Runtime.Running || r.Runtime.MixedPort != 2080 || r.Runtime.TUNState != "restore_failed" || r.Runtime.TUNEnabled {
		t.Fatalf("incorrect fresh diagnostics: %+v", r)
	}
	if len(r.Logs) != 4 || r.Omitted != 2 || r.Logs[0].Code != "authentication_failed" || r.Logs[1].Code != "event_redacted" || r.Logs[3].Code != "tun_readback_failed" {
		t.Fatalf("incorrect safe classification: %+v", r.Logs)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"example.private", "PRIVATE", "SECRET", "123.45.67.89", "https://", "token="} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("leaked fixture field %q", secret)
		}
	}
}

func TestUnavailableAndUnknownNotFabricated(t *testing.T) {
	b := fixture()
	b.statusErr = errors.New("token SECRET")
	b.logsErr = errors.New("https://SECRET")
	r := New(b, "", "SECRET").Collect(context.Background())
	if r.IPC != "unavailable" || r.LogRead != "unavailable" || r.Runtime != nil || r.AppVersion != "unknown" || len(r.Logs) != 0 {
		t.Fatalf("incorrect failed reads: %+v", r)
	}
	b.statusErr = nil
	b.logsErr = nil
	b.status.CoreType = "SECRET"
	b.status.CoreVersion = "SECRET"
	b.status.TUNState = "SECRET"
	r = New(b, "", "dev").Collect(context.Background())
	if r.Runtime.CoreKind != "unknown" || r.Runtime.CoreVersion != "unknown" || r.Runtime.TUNState != "unknown" {
		t.Fatal("raw status string was accepted")
	}
}

func TestExportUniquePrivatePreservesPriorAndDeniesUnsafePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	e := New(fixture(), root, "0.1.0-beta.1")
	p1, err := e.Export(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw1, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := e.Export(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p1 == p2 {
		t.Fatal("report overwritten")
	}
	got, err := os.ReadFile(p1)
	if err != nil || string(got) != string(raw1) {
		t.Fatal("prior report changed")
	}
	var r Report
	if err = json.Unmarshal(raw1, &r); err != nil || r.Runtime == nil {
		t.Fatal("export invalid")
	}
	if strings.Contains(string(raw1), "SECRET") {
		t.Fatal("export leaked fixture")
	}
	hostile := filepath.Join(t.TempDir(), "file")
	if err = os.WriteFile(hostile, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := New(fixture(), hostile, "dev").Export(context.Background()); p != "" || err == nil {
		t.Fatal("accepted regular file as export root")
	}
	content, err := os.ReadFile(hostile)
	if err != nil || string(content) != "preserve" {
		t.Fatal("overwrote existing file")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p, err := e.Export(ctx); p != "" || err == nil {
		t.Fatal("exported after cancellation")
	}
}
