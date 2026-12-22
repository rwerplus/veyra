package manager

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"veyra/internal/api"
)

func testAsset(repo, tag, name, payload string) githubAsset {
	sum := sha256.Sum256([]byte(payload))
	return githubAsset{
		Name: name, URL: githubAssetURL(repo, tag, name),
		Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: int64(len(payload)), State: "uploaded",
	}
}

func TestOfficialAssetNaming(t *testing.T) {
	table := []struct{ kind, version, os, arch, want string }{
		{Mihomo, "v1.19.35", "windows", "amd64", "mihomo-windows-amd64-v1-v1.19.35.zip"},
		{Mihomo, "v1.19.35", "linux", "arm64", "mihomo-linux-arm64-v1.19.35.gz"},
		{Mihomo, "v1.19.35", "darwin", "amd64", "mihomo-darwin-amd64-v1-v1.19.35.gz"},
		{SingBox, "v1.14.10", "windows", "arm64", "sing-box-1.14.10-windows-arm64.zip"},
		{SingBox, "v1.14.10", "linux", "amd64", "sing-box-1.14.10-linux-amd64.tar.gz"},
		{SingBox, "v1.14.10", "darwin", "arm64", "sing-box-1.14.10-darwin-arm64.tar.gz"},
		{Xray, "v26.11.9", "windows", "amd64", "Xray-windows-64.zip"},
		{Xray, "v26.11.9", "darwin", "arm64", "Xray-macos-arm64-v8a.zip"},
		{Xray, "v26.11.9", "linux", "arm64", "Xray-linux-arm64-v8a.zip"},
	}
	for _, row := range table {
		got, err := assetCandidates(row.kind, row.version, row.os, row.arch)
		if err != nil || len(got) == 0 || got[0] != row.want {
			t.Errorf("%+v: got %v, %v", row, got, err)
		}
	}
	if _, err := assetCandidates(Xray, "v1.2.3", "linux", "386"); err == nil {
		t.Fatal("unsupported architecture accepted")
	}
}

func TestRejectUntrustedReleaseMetadata(t *testing.T) {
	repo, tag := "MetaCubeX/mihomo", "v1.19.35"
	good := testAsset(repo, tag, "mihomo-windows-amd64-v1-v1.19.35.zip", "payload")
	for _, tc := range []struct {
		name   string
		change func(*githubRelease)
	}{
		{"missing digest", func(r *githubRelease) { r.Assets[0].Digest = "" }},
		{"nonofficial URL", func(r *githubRelease) { r.Assets[0].URL = "https://evil.example/core.zip" }},
		{"unuploaded", func(r *githubRelease) { r.Assets[0].State = "new" }},
		{"prerelease", func(r *githubRelease) { r.Prerelease = true }},
		{"draft", func(r *githubRelease) { r.Draft = true }},
		{"wrong version", func(r *githubRelease) { r.Tag = "v1.19.34" }},
		{"duplicate asset", func(r *githubRelease) { r.Assets = append(r.Assets, r.Assets[0]) }},
		{"oversized", func(r *githubRelease) { r.Assets[0].Size = maxAssetSize + 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := githubRelease{Tag: tag, Assets: []githubAsset{good}}
			tc.change(&raw)
			if _, err := selectRelease(Mihomo, repo, tag, "windows", "amd64", raw); err == nil {
				t.Fatal("invalid release accepted")
			}
		})
	}
	for _, v := range []string{"../../temp", "v1.2.3-rc.1", "v1.02.3", "https://x", "latest"} {
		if _, err := normalizeVersion(v); err == nil {
			t.Fatalf("accepted invalid version %q", v)
		}
	}
}

func TestRedirectAllowlist(t *testing.T) {
	original, _ := http.NewRequest("GET", "https://github.com/MetaCubeX/mihomo/releases/download/v1.2.3/core.zip", nil)
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://release-assets.githubusercontent.com/a?signature=x", true},
		{"https://objects.githubusercontent.com/a?signature=x", true},
		{"http://release-assets.githubusercontent.com/a", false},
		{"https://release-assets.githubusercontent.com.evil.io/a", false},
		{"https://release-assets.githubusercontent.com:444/a", false},
		{"https://user@release-assets.githubusercontent.com/a", false},
		{"https://localhost/a", false},
		{"https://api.github.com/repos/someone/else", false},
	} {
		redirect, _ := http.NewRequest("GET", tc.url, nil)
		if got := checkRedirect(redirect, []*http.Request{original}) == nil; got != tc.allowed {
			t.Errorf("%s allowed=%v, want %v", tc.url, got, tc.allowed)
		}
	}
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(r *http.Request, data []byte) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Request: r}
}

func TestCheckAndInstallRejectTamperedDownloadWithoutPublishing(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "cores"))
	kind, repo, tag := Xray, "XTLS/Xray-core", "v26.11.9"
	names, err := assetCandidates(kind, tag, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	a := testAsset(repo, tag, names[0], "original")
	metadata, _ := json.Marshal(githubRelease{Tag: tag, Assets: []githubAsset{a}})
	// Local deterministic HTTP transport fixture, no network connection.
	m.client.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://api.github.com/repos/" + repo + "/releases/latest",
			"https://api.github.com/repos/" + repo + "/releases/tags/" + tag:
			return response(r, metadata), nil
		case a.URL:
			return response(r, []byte("tampered")), nil
		default:
			t.Errorf("unexpected HTTP request: %s", r.URL.Host)
			return nil, errors.New("unexpected request")
		}
	})
	got, err := m.Check(context.Background(), kind)
	if err != nil || got.Version != tag || got.AssetName != a.Name {
		t.Fatalf("Check: %+v, %v", got, err)
	}
	if _, err := m.Install(context.Background(), kind, tag); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("tampered archive accepted: %v", err)
	}
	items, err := m.List(kind)
	if err != nil || len(items) != 0 {
		t.Fatalf("failed install published a version: %v %v", items, err)
	}
	entries, err := os.ReadDir(filepath.Join(m.root, kind))
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed install left temporary state: %v %v", entries, err)
	}
}

func makeZip(t *testing.T, path string, names []string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, n := range names {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "fixture"); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveTraversalAndDuplicateAreRejected(t *testing.T) {
	rel := Release{Kind: Xray, AssetName: "xray.zip"}
	for _, names := range [][]string{
		{executableName(Xray), "../escape"},
		{executableName(Xray), "C:/escape"},
		{executableName(Xray), "nested/" + executableName(Xray)},
	} {
		stage := filepath.Join(t.TempDir(), "private")
		if err := api.PreparePrivateDir(stage); err != nil {
			t.Fatal(err)
		}
		archive := filepath.Join(stage, "archive")
		makeZip(t, archive, append(names, "geoip.dat", "geosite.dat"))
		if _, err := extract(context.Background(), rel, archive, stage); err == nil {
			t.Fatal("unsafe archive accepted")
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(stage), "escape")); !os.IsNotExist(err) {
			t.Fatal("archive escaped staging")
		}
	}
}

func TestArchiveExtractsOnlyFixedCoreFiles(t *testing.T) {
	stage := filepath.Join(t.TempDir(), "private")
	if err := api.PreparePrivateDir(stage); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(stage, "archive")
	makeZip(t, archive, []string{"nested/" + executableName(Xray), "geoip.dat", "geosite.dat", "example-config.json"})
	digests, err := extract(context.Background(), Release{Kind: Xray, AssetName: "xray.zip"}, archive, stage)
	if err != nil || len(digests) != 3 {
		t.Fatalf("extract: %v %v", digests, err)
	}
	if _, err := os.Stat(filepath.Join(stage, "example-config.json")); !os.IsNotExist(err) {
		t.Fatal("upstream user config extracted")
	}
	if err := verifyIdentity(filepath.Join(stage, executableName(Xray)), Xray, runtime.GOOS, runtime.GOARCH); err == nil {
		t.Fatal("fixture bytes accepted as an executable")
	}
}

// This is an explicit remote CI integration check. The ordinary unit tests
// do not contact external sites; enable this only on a network-enabled,
// authorized GitHub Actions run, not during local development.
func TestOfficialDownloadIntegration(t *testing.T) {
	if os.Getenv("VEYRA_TEST_OFFICIAL_DOWNLOAD") != "1" {
		t.Skip("explicit official-download integration run not requested")
	}
	m := New(filepath.Join(t.TempDir(), "cores"))
	ctx := context.Background()
	for _, kind := range []string{Mihomo, Xray, SingBox} {
		t.Run(kind, func(t *testing.T) {
			release, err := m.Check(ctx, kind)
			if err != nil {
				t.Fatal(err)
			}
			installed, err := m.Install(ctx, kind, release.Version)
			if err != nil {
				t.Fatal(err)
			}
			verified, err := m.Resolve(kind, installed.Version)
			if err != nil || verified.SHA256 != installed.SHA256 || verified.Path != installed.Path {
				t.Fatalf("retained version verification failed: %v", err)
			}
			items, err := m.List(kind)
			if err != nil || len(items) != 1 || items[0].Version != installed.Version {
				t.Fatalf("retained versions not listed: %v", err)
			}
			// No downloaded executable is ever started by the manager or test.
		})
	}
}
