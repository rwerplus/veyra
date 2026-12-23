package appupdate

import (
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
	"strings"
	"testing"
)

func TestSemanticVersionOrdering(t *testing.T) {
	for _, row := range [][2]string{
		{"0.1.0-beta.1", "0.1.0-beta.2"},
		{"0.1.0-beta.9", "0.1.0-beta.10"},
		{"0.1.0-beta.10", "0.1.0"},
		{"1.2.9", "1.2.10"},
		{"1.2.99", "1.3.0"},
		{"1.0.0-alpha", "1.0.0-alpha.1"},
		{"1.0.0-1", "1.0.0-alpha"},
	} {
		a, okA := parseVersion(row[0])
		b, okB := parseVersion(row[1])
		if !okA || !okB || a.compare(b) >= 0 || b.compare(a) <= 0 {
			t.Fatalf("incorrect version ordering: %v", row)
		}
	}
	for _, s := range []string{"dev-aabbcc", "v01.0.0", "1.0.0-beta.01", "v1.2", "../../x", "https://x"} {
		if _, ok := parseVersion(s); ok {
			t.Fatalf("accepted invalid version %s", s)
		}
	}
	a, _ := parseVersion("v1.0.0+build.1")
	b, _ := parseVersion("1.0.0+build.2")
	if a.compare(b) != 0 {
		t.Fatal("build metadata must not affect precedence")
	}
	if SuggestedChannel("0.1.0-beta.1") != ChannelTest || SuggestedChannel("0.1.0") != ChannelStable {
		t.Fatal("wrong suggested channel")
	}
}

func TestOfficialPlatformNames(t *testing.T) {
	for _, row := range []struct{ os, arch, format, want string }{
		{"windows", "amd64", "zip", "Velora-0.1.0-beta.1-windows-amd64.zip"},
		{"windows", "arm64", "zip", "Velora-0.1.0-beta.1-windows-arm64.zip"},
		{"darwin", "amd64", "dmg", "Velora-0.1.0-beta.1-macos-amd64.dmg"},
		{"darwin", "arm64", "dmg", "Velora-0.1.0-beta.1-macos-arm64.dmg"},
		{"linux", "amd64", "tar.gz", "Velora-0.1.0-beta.1-linux-amd64.tar.gz"},
		{"linux", "arm64", "deb", "Velora-0.1.0-beta.1-linux-arm64.deb"},
	} {
		m := Manager{goos: row.os, arch: row.arch, packageType: row.format}
		if got := m.packageName("v0.1.0-beta.1"); got != row.want {
			t.Errorf("got %q, want %q", got, row.want)
		}
	}
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(r *http.Request, b []byte) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header),
		ContentLength: int64(len(b)), Body: io.NopCloser(bytes.NewReader(b)), Request: r}
}
func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func fixturePackage(format string) []byte {
	switch format {
	case "zip":
		return []byte{'P', 'K', 3, 4, 't', 'e', 's', 't'}
	case "tar.gz":
		return []byte{0x1f, 0x8b, 8, 0, 't', 'e', 's', 't'}
	case "deb":
		return []byte("!<arch>\nfixture")
	default:
		b := make([]byte, 1024)
		copy(b[512:], "koly")
		return b
	}
}
func fixtureRelease(m *Manager, tag string, pre bool, payload []byte) (githubRelease, []byte) {
	name := m.packageName(tag)
	checksum := []byte(digest(payload) + "  " + name + "\n")
	raw := githubRelease{Tag: tag, Prerelease: pre, Assets: []asset{
		{Name: name, URL: assetURL(tag, name), Digest: "sha256:" + digest(payload), Size: int64(len(payload)), State: "uploaded"},
		{Name: "SHA256SUMS", URL: assetURL(tag, "SHA256SUMS"), Digest: "sha256:" + digest(checksum), Size: int64(len(checksum)), State: "uploaded"},
	}}
	return raw, checksum
}
func encode(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPreRenamePackageAndAmbiguousRelease(t *testing.T) {
	m := New(t.TempDir(), "0.0.0")
	m.goos, m.arch, m.packageType = "windows", "amd64", "zip"
	raw, _ := fixtureRelease(m, "v1.0.0", false, fixturePackage("zip"))
	current := raw.Assets[0]
	legacy := "Veyra-1.0.0-windows-amd64.zip"
	raw.Assets[0].Name = legacy
	raw.Assets[0].URL = assetURL(raw.Tag, legacy)
	pkg, _, err := m.assets(raw)
	if err != nil || pkg.Name != legacy || !strings.Contains(m.installInstructions(pkg.Name), "veyra.exe") {
		t.Fatalf("legacy package: %v %v", pkg, err)
	}
	raw.Assets = append(raw.Assets, current)
	if _, _, err := m.assets(raw); err == nil {
		t.Fatal("ambiguous release accepted")
	}
	if !strings.Contains(m.installInstructions(current.Name), "velora.exe") {
		t.Fatal("new binary missing from instructions")
	}
}

func TestChannelAndLatestSelection(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "updates"), "0.1.0-beta.1")
	p := fixturePackage(m.packageType)
	beta2, _ := fixtureRelease(m, "v0.1.0-beta.2", true, p)
	beta10, _ := fixtureRelease(m, "v0.1.0-beta.10", true, p)
	old, _ := fixtureRelease(m, "v0.0.9", false, p)
	draft, _ := fixtureRelease(m, "v9.0.0", false, p)
	draft.Draft = true
	m.client.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != releaseAPI+"?per_page=100&page=1" {
			t.Fatalf("unexpected URL %s", r.URL.Host)
		}
		return response(r, encode(t, []githubRelease{beta2, old, draft, beta10})), nil
	})
	test, err := m.Check(context.Background(), ChannelTest)
	if err != nil || test.Latest == nil || test.Latest.Tag != "v0.1.0-beta.10" || !test.UpdateAvailable {
		t.Fatalf("test channel selection: %+v %v", test, err)
	}
	stable, err := m.Check(context.Background(), ChannelStable)
	if err != nil || stable.Latest == nil || stable.Latest.Tag != "v0.0.9" || stable.UpdateAvailable {
		t.Fatalf("stable channel incorrectly chose a test release: %+v %v", stable, err)
	}
	m.current = "dev-123456"
	dev, err := m.Check(context.Background(), ChannelTest)
	if err != nil || dev.Latest == nil || dev.Comparable || dev.UpdateAvailable {
		t.Fatalf("development build incorrectly compared: %+v %v", dev, err)
	}
	m.client.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		return response(r, encode(t, []githubRelease{beta2})), nil
	})
	empty, err := m.Check(context.Background(), ChannelStable)
	if err != nil || empty.Latest != nil || empty.UpdateAvailable {
		t.Fatalf("no stable release must be an honest empty result: %+v %v", empty, err)
	}
}

func TestDownloadDoubleVerificationAndProgress(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "updates"), "0.1.0-beta.1")
	payload := fixturePackage(m.packageType)
	raw, sums := fixtureRelease(m, "v0.1.0-beta.2", true, payload)
	m.client.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case releaseAPI + "/tags/" + raw.Tag:
			return response(r, encode(t, raw)), nil
		case raw.Assets[0].URL:
			return response(r, payload), nil
		case raw.Assets[1].URL:
			return response(r, sums), nil
		default:
			return nil, errors.New("unexpected request")
		}
	})
	var phases []string
	got, err := m.Download(context.Background(), ChannelTest, "0.1.0-beta.2", func(p Progress) {
		phases = append(phases, p.Phase)
		if p.Percent < 0 || p.Percent > 100 {
			t.Fatalf("invalid progress: %+v", p)
		}
	})
	if err != nil || got.Release.Tag != raw.Tag || got.Release.SHA256 != digest(payload) || got.Path == "" ||
		got.SignatureVerified || got.AutoInstallSupported || got.InstallInstructions == "" {
		t.Fatalf("stage failed or misstated signature/install: %+v %v", got, err)
	}
	if len(phases) < 4 || phases[0] != "metadata" || phases[len(phases)-1] != "ready" {
		t.Fatalf("incomplete progress phases: %v", phases)
	}
	if r, err := m.Resolve(raw.Tag); err != nil || r.Path != got.Path {
		t.Fatalf("resolve: %+v %v", r, err)
	}
	if err := os.WriteFile(got.Path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resolve(raw.Tag); err == nil {
		t.Fatal("tampered staged update accepted")
	}
}

func TestBadChecksumAndPackageNeverPublished(t *testing.T) {
	for _, mode := range []string{"wrong sums", "wrong payload", "missing digest", "wrong format"} {
		t.Run(mode, func(t *testing.T) {
			m := New(filepath.Join(t.TempDir(), "updates"), "0.0.0")
			payload := fixturePackage(m.packageType)
			if mode == "wrong format" {
				payload = []byte("fake package")
			}
			raw, sums := fixtureRelease(m, "v1.2.3", false, payload)
			switch mode {
			case "wrong sums":
				sums = []byte(strings.Repeat("0", 64) + "  " + raw.Assets[0].Name + "\n")
				raw.Assets[1].Digest = "sha256:" + digest(sums)
				raw.Assets[1].Size = int64(len(sums))
			case "wrong payload":
				payload = append([]byte(nil), payload...)
				payload[0] ^= 0xff
			case "missing digest":
				raw.Assets[0].Digest = ""
			}
			m.client.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case releaseAPI + "/tags/" + raw.Tag:
					return response(r, encode(t, raw)), nil
				case raw.Assets[0].URL:
					return response(r, payload), nil
				case raw.Assets[1].URL:
					return response(r, sums), nil
				default:
					return nil, errors.New("unexpected request")
				}
			})
			ready := false
			if _, err := m.Download(context.Background(), ChannelStable, "1.2.3", func(p Progress) { ready = ready || p.Phase == "ready" }); err == nil || ready {
				t.Fatal("invalid update was published")
			}
			if _, err := m.Resolve("1.2.3"); !errors.Is(err, ErrNotDownloaded) {
				t.Fatalf("failed stage left version: %v", err)
			}
		})
	}
}

func TestRedirectAndVersionRejection(t *testing.T) {
	from, _ := http.NewRequest("GET", assetURL("v1.2.3", "Velora-1.2.3-windows-amd64.zip"), nil)
	for _, row := range []struct {
		url   string
		allow bool
	}{
		{"https://release-assets.githubusercontent.com/signed?token=x", true},
		{"http://release-assets.githubusercontent.com/signed", false},
		{"https://release-assets.githubusercontent.com.evil.example/x", false},
		{"https://localhost/x", false},
		{"https://release-assets.githubusercontent.com:444/x", false},
		{"https://user@release-assets.githubusercontent.com/x", false},
	} {
		r, _ := http.NewRequest("GET", row.url, nil)
		if got := checkRedirect(r, []*http.Request{from}) == nil; got != row.allow {
			t.Errorf("redirect %s allowed=%v", row.url, got)
		}
	}
	m := New(filepath.Join(t.TempDir(), "updates"), "1.2.3")
	m.client.Transport = fixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("same/older version must not contact external URL")
		return nil, errors.New("unexpected HTTP")
	})
	for _, v := range []string{"1.2.3", "1.2.2", "../../tmp", "https://example.com"} {
		if _, err := m.Download(context.Background(), ChannelStable, v, nil); err == nil {
			t.Fatalf("invalid update version accepted: %s", v)
		}
	}
}

// Optional explicit remote CI integration; never invoked during local dev.
func TestOfficialReleaseDownloadIntegration(t *testing.T) {
	if os.Getenv("VEYRA_TEST_APP_UPDATE_DOWNLOAD") != "1" {
		t.Skip("official app update download integration not requested")
	}
	m := New(filepath.Join(t.TempDir(), "updates"), "0.0.0")
	ctx := context.Background()
	status, err := m.Check(ctx, ChannelTest)
	if err != nil || status.Latest == nil || !status.UpdateAvailable {
		t.Fatalf("official Velora release unavailable: %+v %v", status, err)
	}
	result, err := m.Download(ctx, ChannelTest, status.Latest.Tag, nil)
	if err != nil {
		t.Fatal(err)
	}
	if verified, err := m.Resolve(result.Release.Tag); err != nil || verified.Path != result.Path || verified.SignatureVerified || verified.AutoInstallSupported {
		t.Fatalf("official staged package not verified: %+v %v", verified, err)
	}
	// Deliberately no installation, daemon shutdown, execution, or elevation.
}
