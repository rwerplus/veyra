// Package manager installs isolated, versioned official external proxy cores.
// It performs no execution, configuration import, or privileged system changes.
package manager

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"veyra/internal/api"
)

const (
	SingBox = "sing-box"
	Mihomo  = "mihomo"
	Xray    = "xray"

	maxAssetSize = 256 << 20
	maxManifest  = 128 << 10
	maxMetadata  = 16 << 20
)

var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var ErrNotInstalled = errors.New("core version not installed")

type Release struct {
	Kind        string    `json:"kind"`
	Version     string    `json:"version"`
	AssetName   string    `json:"asset_name"`
	AssetURL    string    `json:"asset_url"`
	AssetSHA256 string    `json:"asset_sha256"`
	Size        int64     `json:"size"`
	ReleaseURL  string    `json:"release_url"`
	PublishedAt time.Time `json:"published_at"`
}

type Installed struct {
	Kind        string    `json:"kind"`
	Version     string    `json:"version"`
	Path        string    `json:"path"`
	SHA256      string    `json:"sha256"`
	InstalledAt time.Time `json:"installed_at"`
}

type manifest struct {
	Release     Release           `json:"release"`
	OS          string            `json:"os"`
	Arch        string            `json:"arch"`
	Files       map[string]string `json:"files"`
	InstalledAt time.Time         `json:"installed_at"`
}

type Manager struct {
	root   string
	client *http.Client
}

func New(root string) *Manager {
	// Dedicated transport: do not inherit a mutable global transport or an
	// untrusted environment-configured proxy. TLS verification is mandatory.
	tr := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		DisableCompression:    true,
	}
	return &Manager{
		root: root,
		client: &http.Client{
			Transport:     tr,
			Timeout:       4 * time.Minute,
			CheckRedirect: checkRedirect,
		},
	}
}

func normalizeKind(kind string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case SingBox, "singbox":
		return SingBox, "SagerNet/sing-box", nil
	case Mihomo:
		return Mihomo, "MetaCubeX/mihomo", nil
	case Xray:
		return Xray, "XTLS/Xray-core", nil
	default:
		return "", "", errors.New("unsupported core kind")
	}
}

func normalizeVersion(version string) (string, error) {
	version = strings.TrimSpace(version)
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	if !tagPattern.MatchString(version) {
		return "", errors.New("expected an exact stable core version, e.g. v1.2.3")
	}
	return version, nil
}

func assetCandidates(kind, version, goos, arch string) ([]string, error) {
	if !tagPattern.MatchString(version) {
		return nil, errors.New("invalid stable core version")
	}
	if (goos != "windows" && goos != "linux" && goos != "darwin") ||
		(arch != "amd64" && arch != "arm64") {
		return nil, errors.New("unsupported external core platform")
	}
	switch kind {
	case SingBox:
		ext := ".tar.gz"
		if goos == "windows" {
			ext = ".zip"
		}
		return []string{fmt.Sprintf("sing-box-%s-%s-%s%s", version[1:], goos, arch, ext)}, nil
	case Mihomo:
		ext := ".gz"
		if goos == "windows" {
			ext = ".zip"
		}
		base := "mihomo-" + goos + "-" + arch
		// Prefer the baseline instruction set (not v2/v3-only builds).
		if arch == "amd64" {
			return []string{base + "-v1-" + version + ext, base + "-compatible-" + version + ext, base + "-" + version + ext}, nil
		}
		return []string{base + "-" + version + ext}, nil
	case Xray:
		osname := goos
		if goos == "darwin" {
			osname = "macos"
		}
		cpu := "64"
		if arch == "arm64" {
			cpu = "arm64-v8a"
		}
		return []string{"Xray-" + osname + "-" + cpu + ".zip"}, nil
	}
	return nil, errors.New("unsupported core")
}

type githubAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
}
type githubRelease struct {
	Tag         string        `json:"tag_name"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt time.Time     `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

func validDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size
}
func githubAssetURL(repo, tag, asset string) string {
	return "https://github.com/" + repo + "/releases/download/" + tag + "/" + asset
}

func selectRelease(kind, repo, wanted, goos, arch string, raw githubRelease) (Release, error) {
	tag, err := normalizeVersion(raw.Tag)
	if err != nil || tag != raw.Tag || raw.Draft || raw.Prerelease || (wanted != "" && wanted != tag) {
		return Release{}, errors.New("official release is not the requested stable version")
	}
	candidates, err := assetCandidates(kind, tag, goos, arch)
	if err != nil {
		return Release{}, err
	}
	for _, target := range candidates {
		var found *githubAsset
		for i := range raw.Assets {
			if raw.Assets[i].Name == target {
				if found != nil {
					return Release{}, errors.New("duplicate official release asset")
				}
				found = &raw.Assets[i]
			}
		}
		if found == nil {
			continue
		}
		expected := githubAssetURL(repo, tag, target)
		digest := strings.TrimPrefix(found.Digest, "sha256:")
		if found.URL != expected || found.State != "uploaded" ||
			found.Size <= 0 || found.Size > maxAssetSize ||
			!strings.HasPrefix(found.Digest, "sha256:") || !validDigest(digest) {
			return Release{}, errors.New("official asset has no usable publisher SHA-256 or invalid release metadata")
		}
		return Release{
			Kind: kind, Version: tag, AssetName: target, AssetURL: expected,
			AssetSHA256: strings.ToLower(digest), Size: found.Size,
			ReleaseURL:  "https://github.com/" + repo + "/releases/tag/" + tag,
			PublishedAt: raw.PublishedAt,
		}, nil
	}
	return Release{}, errors.New("official release does not include a matching CPU/OS asset")
}

func strictHTTPS(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Port() == "" &&
		u.Fragment == "" && u.Opaque == "" && u.Host == u.Hostname()
}
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) >= 5 || !strictHTTPS(req.URL) {
		return errors.New("untrusted core download redirect")
	}
	origin := via[0].URL
	switch origin.Host {
	case "api.github.com":
		if req.URL.Host == origin.Host && req.URL.EscapedPath() == origin.EscapedPath() && req.URL.RawQuery == origin.RawQuery {
			return nil
		}
	case "github.com":
		switch req.URL.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
			return nil
		}
	}
	return errors.New("untrusted core download redirect")
}

func (m *Manager) get(ctx context.Context, location string, metadata bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil || !strictHTTPS(req.URL) || req.URL.RawQuery != "" ||
		(metadata && req.URL.Host != "api.github.com") || (!metadata && req.URL.Host != "github.com") {
		return nil, errors.New("invalid official core URL")
	}
	req.Header.Set("User-Agent", "Velora-Core-Manager")
	if metadata {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		// Do not echo transient signed redirect query strings.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("official core request failed")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("official core request returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (m *Manager) release(ctx context.Context, kind, version string) (Release, error) {
	kind, repo, err := normalizeKind(kind)
	if err != nil {
		return Release{}, err
	}
	endpoint := "https://api.github.com/repos/" + repo + "/releases/latest"
	if version != "" {
		version, err = normalizeVersion(version)
		if err != nil {
			return Release{}, err
		}
		endpoint = "https://api.github.com/repos/" + repo + "/releases/tags/" + version
	}
	resp, err := m.get(ctx, endpoint, true)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
	if err != nil || len(data) > maxMetadata {
		return Release{}, errors.New("invalid or oversized official release response")
	}
	var raw githubRelease
	if err := json.Unmarshal(data, &raw); err != nil {
		return Release{}, errors.New("invalid official release metadata")
	}
	return selectRelease(kind, repo, version, runtime.GOOS, runtime.GOARCH, raw)
}

// Check returns the official repository's latest non-prerelease.
func (m *Manager) Check(ctx context.Context, kind string) (Release, error) {
	return m.release(ctx, kind, "")
}

func (m *Manager) kindDir(kind string, create bool) (string, error) {
	if strings.TrimSpace(m.root) == "" {
		return "", errors.New("missing private core storage")
	}
	root, err := filepath.Abs(m.root)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, kind)
	for _, p := range []string{root, dir} {
		if !create {
			if _, err := os.Lstat(p); err != nil {
				return "", err
			}
		}
		if err := api.PreparePrivateDir(p); err != nil {
			return "", fmt.Errorf("invalid private core storage: %w", err)
		}
	}
	return dir, nil
}

func executableName(kind string) string {
	if runtime.GOOS == "windows" {
		return kind + ".exe"
	}
	return kind
}

// Install resolves exact official metadata, verifies the archive before
// processing it, then publishes a complete private version directory atomically.
// It never replaces an existing user-selected version.
func (m *Manager) Install(ctx context.Context, kind, version string) (Installed, error) {
	if strings.TrimSpace(version) == "" {
		return Installed{}, errors.New("select an exact official version to install")
	}
	release, err := m.release(ctx, kind, version)
	if err != nil {
		return Installed{}, err
	}
	dir, err := m.kindDir(release.Kind, true)
	if err != nil {
		return Installed{}, err
	}
	target := filepath.Join(dir, release.Version)
	if _, err := os.Lstat(target); err == nil {
		return m.resolve(release.Kind, release.Version, &release)
	} else if !os.IsNotExist(err) {
		return Installed{}, err
	}
	stage, err := os.MkdirTemp(dir, ".stage-")
	if err != nil {
		return Installed{}, err
	}
	defer os.RemoveAll(stage)
	if err := api.PreparePrivateDir(stage); err != nil {
		return Installed{}, err
	}
	archive := filepath.Join(stage, "download")
	if err := m.download(ctx, release, archive); err != nil {
		return Installed{}, err
	}
	files, err := extract(ctx, release, archive, stage)
	if err != nil {
		return Installed{}, err
	}
	binary := filepath.Join(stage, executableName(release.Kind))
	if err := verifyIdentity(binary, release.Kind, runtime.GOOS, runtime.GOARCH); err != nil {
		return Installed{}, err
	}
	if err := os.Remove(archive); err != nil {
		return Installed{}, err
	}
	record := manifest{Release: release, OS: runtime.GOOS, Arch: runtime.GOARCH, Files: files, InstalledAt: time.Now().UTC()}
	data, err := json.Marshal(record)
	if err != nil {
		return Installed{}, err
	}
	if _, err := writeFile(ctx, filepath.Join(stage, "manifest.json"), strings.NewReader(string(data)), maxManifest, false); err != nil {
		return Installed{}, err
	}
	if err := ctx.Err(); err != nil {
		return Installed{}, err
	}
	if err := os.Rename(stage, target); err != nil {
		// A concurrent installation can succeed only if its version is valid.
		if _, statErr := os.Lstat(target); statErr == nil {
			return m.resolve(release.Kind, release.Version, &release)
		}
		return Installed{}, err
	}
	return m.resolve(release.Kind, release.Version, &release)
}

func (m *Manager) download(ctx context.Context, release Release, path string) error {
	resp, err := m.get(ctx, release.AssetURL, false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength >= 0 && resp.ContentLength != release.Size {
		return errors.New("official archive size mismatch")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := api.SecurePrivateFile(path); err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(contextReader{ctx, resp.Body}, release.Size+1))
	if err != nil {
		return errors.New("failed to read official archive")
	}
	if n != release.Size || hex.EncodeToString(hash.Sum(nil)) != release.AssetSHA256 {
		return errors.New("official archive size or SHA-256 verification failed")
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}

// Resolve verifies a retained local version; choosing an older retained version
// is the rollback operation. No external program is launched by this package.
func (m *Manager) Resolve(kind, version string) (Installed, error) {
	return m.resolve(kind, version, nil)
}

func (m *Manager) resolve(kind, version string, expected *Release) (Installed, error) {
	kind, repo, err := normalizeKind(kind)
	if err != nil {
		return Installed{}, err
	}
	version, err = normalizeVersion(version)
	if err != nil {
		return Installed{}, err
	}
	base, err := m.kindDir(kind, false)
	if os.IsNotExist(err) {
		return Installed{}, ErrNotInstalled
	}
	if err != nil {
		return Installed{}, err
	}
	dir := filepath.Join(base, version)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return Installed{}, ErrNotInstalled
	} else if err != nil {
		return Installed{}, err
	}
	if err := api.PreparePrivateDir(dir); err != nil {
		return Installed{}, err
	}
	file := filepath.Join(dir, "manifest.json")
	if err := validatePrivateFile(file, false); err != nil {
		return Installed{}, err
	}
	f, err := os.Open(file)
	if err != nil {
		return Installed{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	f.Close()
	if err != nil || len(data) > maxManifest {
		return Installed{}, errors.New("invalid core manifest")
	}
	var record manifest
	if err := json.Unmarshal(data, &record); err != nil {
		return Installed{}, errors.New("invalid core manifest")
	}
	r := record.Release
	if r.Kind != kind || r.Version != version || record.OS != runtime.GOOS ||
		record.Arch != runtime.GOARCH || !validDigest(r.AssetSHA256) ||
		r.Size <= 0 || r.Size > maxAssetSize || r.AssetURL != githubAssetURL(repo, version, r.AssetName) {
		return Installed{}, errors.New("core manifest identity mismatch")
	}
	candidates, err := assetCandidates(kind, version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Installed{}, err
	}
	assetValid := false
	for _, candidate := range candidates {
		assetValid = assetValid || r.AssetName == candidate
	}
	if !assetValid {
		return Installed{}, errors.New("core manifest asset mismatch")
	}
	if expected != nil && (r.AssetName != expected.AssetName || r.AssetSHA256 != expected.AssetSHA256 || r.Size != expected.Size) {
		return Installed{}, errors.New("retained core conflicts with current official release asset; not overwriting installed version")
	}
	name := executableName(kind)
	if !validDigest(record.Files[name]) {
		return Installed{}, errors.New("missing executable digest")
	}
	if kind == Xray && (!validDigest(record.Files["geoip.dat"]) || !validDigest(record.Files["geosite.dat"])) {
		return Installed{}, errors.New("missing verified Xray geodata")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Installed{}, err
	}
	if len(entries) != len(record.Files)+1 {
		return Installed{}, errors.New("unexpected files in immutable core version directory")
	}
	for _, entry := range entries {
		if entry.Name() != "manifest.json" {
			if _, ok := record.Files[entry.Name()]; !ok {
				return Installed{}, errors.New("unverified file in core version directory")
			}
		}
	}
	for n, digest := range record.Files {
		if n != name && !(kind == Xray && (n == "geoip.dat" || n == "geosite.dat")) {
			return Installed{}, errors.New("unexpected core manifest file")
		}
		if !validDigest(digest) {
			return Installed{}, errors.New("invalid core manifest digest")
		}
		if err := validatePrivateFile(filepath.Join(dir, n), n == name); err != nil {
			return Installed{}, err
		}
		got, err := hashFile(filepath.Join(dir, n))
		if err != nil || got != digest {
			return Installed{}, errors.New("installed core file failed SHA-256 verification")
		}
	}
	binary := filepath.Join(dir, name)
	if err := verifyIdentity(binary, kind, runtime.GOOS, runtime.GOARCH); err != nil {
		return Installed{}, err
	}
	return Installed{Kind: kind, Version: version, Path: binary, SHA256: record.Files[name], InstalledAt: record.InstalledAt}, nil
}

// List reports verified retained versions, in newest-installed-first order.
// Corrupt version directories are not selectable and return an explicit error.
func (m *Manager) List(kind string) ([]Installed, error) {
	kind, _, err := normalizeKind(kind)
	if err != nil {
		return nil, err
	}
	base, err := m.kindDir(kind, false)
	if os.IsNotExist(err) {
		return []Installed{}, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	result := make([]Installed, 0)
	var problems error
	for _, entry := range entries {
		if !tagPattern.MatchString(entry.Name()) {
			continue
		}
		item, err := m.Resolve(kind, entry.Name())
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("verify %s: %w", entry.Name(), err))
			continue
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].InstalledAt.After(result[j].InstalledAt) })
	return result, problems
}
