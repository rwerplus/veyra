package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"veyra/internal/api"
	"veyra/internal/core/singbox"
	"veyra/internal/platform/sysproxy"
)

func TestNativeRuleMatchUsesOnlyActualMetadata(t *testing.T) {
	c := singbox.ActiveConnection{ID: "fixture", Domain: "known.example", ProcessName: "client.exe", ProcessPath: "C:/Apps/client.exe", DestinationIP: "2001:db8::1"}
	for k, want := range map[string]string{"domain": "known.example", "process_name": "client.exe", "process_path": "C:/Apps/client.exe", "ip_cidr": "2001:db8::1/128"} {
		got, e := nativeRuleMatch(c, k)
		if e != nil || got != want {
			t.Fatalf("%s => %q %v", k, got, e)
		}
	}
	if _, e := nativeRuleMatch(singbox.ActiveConnection{Host: "fake.example"}, "domain"); e == nil {
		t.Fatal("host fallback fabricated domain")
	}
	if _, e := nativeRuleMatch(c, "global"); e == nil {
		t.Fatal("made up rule kind")
	}
}
func TestNativeConfigRevisionConflictAndIdleRuleEndpoint(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	d, e := New(context.Background(), Options{Endpoint: api.DefaultEndpoint(dir), DBPath: filepath.Join(dir, "veyra.db"), SysProxy: sysproxy.NewMemoryManager()})
	if e != nil {
		t.Fatal(e)
	}
	defer d.repo.Close()
	const raw = "mode: rule\nrules: [\"MATCH,DIRECT\"]\n"
	if e = d.writeNativeConfig("mihomo", raw); e != nil {
		t.Fatal(e)
	}
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/cores/config", strings.NewReader(`{"kind":"mihomo","version":"v1.19.35","config":"unverified","expected_revision":"stale"}`))
	d.handleManagedConfig(res, req)
	if res.Code != http.StatusConflict {
		t.Fatalf("stale save code=%d", res.Code)
	}
	if current, e := d.readNativeConfig("mihomo"); e != nil || current != raw {
		t.Fatal("stale edit changed configuration")
	}
	res = httptest.NewRecorder()
	d.handleManagedRules(res, httptest.NewRequest(http.MethodGet, "/v1/cores/rules", nil))
	if res.Code != http.StatusConflict {
		t.Fatal("idle core fabricated targets")
	}
}
