package appupdate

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
	"runtime"
	"strings"
	"time"

	"veyra/internal/api"
)

const (
	ChannelStable = "stable"
	ChannelTest   = "test"
	officialRepo  = "rwerplus/veyra"
	releaseAPI    = "https://api.github.com/repos/" + officialRepo + "/releases"
	maxMetadata   = 16 << 20
	maxPackage    = 256 << 20
	maxChecksum   = 64 << 10
	maxManifest   = 128 << 10
	maxPages      = 10
)

type Release struct {
	// Version matches veyra --version, without the tag's leading v.
	Version     string    `json:"version"`
	Tag         string    `json:"tag"`
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	SHA256      string    `json:"sha256"`
	Size        int64     `json:"size"`
	Prerelease  bool      `json:"prerelease"`
	PackageType string    `json:"package_type"`
	PublishedAt time.Time `json:"published_at"`
	ReleaseURL  string    `json:"release_url"`
}
type Status struct {
	CurrentVersion  string   `json:"current_version"`
	Channel         string   `json:"channel"`
	Comparable      bool     `json:"comparable"`
	Latest          *Release `json:"latest,omitempty"`
	UpdateAvailable bool     `json:"update_available"`
	Reason          string   `json:"reason,omitempty"`
}
type Progress struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
}
type Downloaded struct {
	Release              Release   `json:"release"`
	Path                 string    `json:"path"`
	DownloadedAt         time.Time `json:"downloaded_at"`
	InstallInstructions  string    `json:"install_instructions"`
	SignatureVerified    bool      `json:"signature_verified"`
	AutoInstallSupported bool      `json:"auto_install_supported"`
}

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
}
type githubRelease struct {
	Tag         string    `json:"tag_name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []asset   `json:"assets"`
}
type record struct {
	Release      Release   `json:"release"`
	OS           string    `json:"os"`
	Arch         string    `json:"arch"`
	Checksum     asset     `json:"checksum"`
	DownloadedAt time.Time `json:"downloaded_at"`
}
type Manager struct {
	root, current, goos, arch, packageType string
	client                                 *http.Client
}

func New(root, currentVersion string) *Manager {
	m, _ := NewForPackage(root, currentVersion, "")
	if m == nil {
		// Unsupported platforms return an explicit error from Check/Download.
		return &Manager{root: root, current: currentVersion, goos: runtime.GOOS, arch: runtime.GOARCH}
	}
	return m
}

// NewForPackage accepts the default platform archive, or an explicit Linux
// deb selection. It never infers a package format from a user-controlled path.
func NewForPackage(root, currentVersion, packageType string) (*Manager, error) {
	defaultType := map[string]string{"windows": "zip", "darwin": "dmg", "linux": "tar.gz"}[runtime.GOOS]
	if packageType == "" {
		packageType = defaultType
	}
	if defaultType == "" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") ||
		(packageType != defaultType && !(runtime.GOOS == "linux" && packageType == "deb")) {
		return nil, errors.New("unsupported Velora package format or platform")
	}
	tr := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		DisableCompression:    true,
	}
	return &Manager{
		root: root, current: currentVersion, goos: runtime.GOOS, arch: runtime.GOARCH, packageType: packageType,
		client: &http.Client{Transport: tr, Timeout: 4 * time.Minute, CheckRedirect: checkRedirect},
	}, nil
}

func channelValid(channel string) bool { return channel == ChannelStable || channel == ChannelTest }
func (m *Manager) platformOK() bool {
	return m.client != nil && (m.arch == "amd64" || m.arch == "arm64") &&
		((m.goos == "windows" && m.packageType == "zip") ||
			(m.goos == "darwin" && m.packageType == "dmg") ||
			(m.goos == "linux" && (m.packageType == "tar.gz" || m.packageType == "deb")))
}
func (m *Manager) packageName(tag string) string {
	osname := m.goos
	if osname == "darwin" {
		osname = "macos"
	}
	return "Velora-" + strings.TrimPrefix(tag, "v") + "-" + osname + "-" + m.arch + "." + m.packageType
}
// Releases published before the rename still use their exact original filenames.
func (m *Manager) legacyPackageName(tag string) string {
	return "Veyra-" + strings.TrimPrefix(m.packageName(tag), "Velora-")
}

func assetURL(tag, name string) string {
	return "https://github.com/" + officialRepo + "/releases/download/" + tag + "/" + name
}
func releaseURL(tag string) string {
	return "https://github.com/" + officialRepo + "/releases/tag/" + tag
}
func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func verifiedAsset(a asset, tag, name string, limit int64) bool {
	return a.Name == name && a.URL == assetURL(tag, name) && a.State == "uploaded" &&
		a.Size > 0 && a.Size <= limit && strings.HasPrefix(a.Digest, "sha256:") &&
		validDigest(strings.TrimPrefix(a.Digest, "sha256:"))
}
func candidate(raw githubRelease, channel string) (semanticVersion, bool) {
	tag, v, ok := canonicalTag(raw.Tag)
	if !ok || tag != raw.Tag || raw.Draft || raw.Prerelease != (len(v.pre) > 0) {
		return semanticVersion{}, false
	}
	if channel == ChannelStable && raw.Prerelease {
		return semanticVersion{}, false
	}
	return v, true
}
func (m *Manager) assets(raw githubRelease) (Release, asset, error) {
	name, legacy := m.packageName(raw.Tag), m.legacyPackageName(raw.Tag)
	var pkg, sums *asset
	for i := range raw.Assets {
		a := &raw.Assets[i]
		switch a.Name {
		case name, legacy:
			if pkg != nil {
				return Release{}, asset{}, errors.New("duplicate Velora package asset")
			}
			pkg = a
		case "SHA256SUMS":
			if sums != nil {
				return Release{}, asset{}, errors.New("duplicate Velora checksum asset")
			}
			sums = a
		}
	}
	if pkg == nil || !verifiedAsset(*pkg, raw.Tag, pkg.Name, maxPackage) {
		return Release{}, asset{}, errors.New("official release is missing a matching verified platform package")
	}
	if sums == nil || !verifiedAsset(*sums, raw.Tag, "SHA256SUMS", maxChecksum) {
		return Release{}, asset{}, errors.New("official release is missing a verified SHA256SUMS asset")
	}
	return Release{Version: strings.TrimPrefix(raw.Tag, "v"), Tag: raw.Tag, Name: pkg.Name, URL: pkg.URL,
		SHA256: strings.ToLower(strings.TrimPrefix(pkg.Digest, "sha256:")), Size: pkg.Size,
		Prerelease: raw.Prerelease, PackageType: m.packageType, PublishedAt: raw.PublishedAt,
		ReleaseURL: releaseURL(raw.Tag)}, *sums, nil
}
func strictHTTPS(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Port() == "" &&
		u.Host == u.Hostname() && u.Fragment == "" && u.Opaque == ""
}
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) >= 5 || !strictHTTPS(req.URL) {
		return errors.New("untrusted Velora update redirect")
	}
	origin := via[0].URL
	if origin.Host == "api.github.com" && req.URL.Host == origin.Host &&
		req.URL.EscapedPath() == origin.EscapedPath() && req.URL.RawQuery == origin.RawQuery {
		return nil
	}
	if origin.Host == "github.com" {
		switch req.URL.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
			return nil
		}
	}
	return errors.New("untrusted Velora update redirect")
}
func (m *Manager) get(ctx context.Context, address string, metadata bool) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || !strictHTTPS(req.URL) ||
		(metadata && req.URL.Host != "api.github.com") ||
		(!metadata && (req.URL.Host != "github.com" || req.URL.RawQuery != "")) {
		return nil, errors.New("invalid official Velora update URL")
	}
	req.Header.Set("User-Agent", "Velora-App-Updater")
	if metadata {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Signed GitHub asset redirect query strings must not leak into logs.
		return nil, errors.New("official Velora update request failed")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("official Velora update returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func decodeResponse(resp *http.Response, out any, max int64) error {
	defer resp.Body.Close()
	bytes, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || int64(len(bytes)) > max {
		return errors.New("oversized or incomplete Velora release response")
	}
	if err := json.Unmarshal(bytes, out); err != nil {
		return errors.New("invalid Velora release metadata")
	}
	return nil
}

// Check compares actual semantic versions, not GitHub release order or text
// comparison. Stable users never receive test releases. Empty stable release
// history is normal, not a fabricated available update.
func (m *Manager) Check(ctx context.Context, channel string) (Status, error) {
	current, comparable := parseVersion(m.current)
	status := Status{CurrentVersion: m.current, Channel: channel, Comparable: comparable}
	if !m.platformOK() || !channelValid(channel) {
		return status, errors.New("invalid Velora update platform/channel")
	}
	var highest *githubRelease
	var version semanticVersion
	for page := 1; page <= maxPages; page++ {
		address := fmt.Sprintf("%s?per_page=100&page=%d", releaseAPI, page)
		resp, err := m.get(ctx, address, true)
		if err != nil {
			return status, err
		}
		var releases []githubRelease
		if err := decodeResponse(resp, &releases, maxMetadata); err != nil {
			return status, err
		}
		for _, raw := range releases {
			v, ok := candidate(raw, channel)
			if !ok {
				continue
			}
			if highest == nil || v.compare(version) > 0 {
				copy := raw
				highest = &copy
				version = v
			} else if v.compare(version) == 0 && raw.Tag == highest.Tag {
				return status, errors.New("duplicate release tag in official release listing")
			}
		}
		if len(releases) < 100 {
			break
		}
		if page == maxPages {
			return status, errors.New("official release listing exceeds safe pagination limit")
		}
	}
	if highest == nil {
		status.Reason = "该更新通道暂无公开版本"
		return status, nil
	}
	release, _, err := m.assets(*highest)
	if err != nil {
		return status, err
	}
	status.Latest = &release
	if !comparable {
		status.Reason = "当前开发构建无法进行版本比较；可手工下载指定公开发行包"
		return status, nil
	}
	status.UpdateAvailable = version.compare(current) > 0
	if !status.UpdateAvailable {
		status.Reason = "当前版本不低于该通道的最新公开版本"
	}
	return status, nil
}

func (m *Manager) exact(ctx context.Context, channel, requested string) (Release, asset, error) {
	if !m.platformOK() || !channelValid(channel) {
		return Release{}, asset{}, errors.New("invalid Velora update platform/channel")
	}
	tag, version, ok := canonicalTag(requested)
	if !ok {
		return Release{}, asset{}, errors.New("invalid exact Velora release version")
	}
	if current, known := parseVersion(m.current); known && version.compare(current) <= 0 {
		return Release{}, asset{}, errors.New("selected release is not newer than the current Velora version")
	}
	resp, err := m.get(ctx, releaseAPI+"/tags/"+tag, true)
	if err != nil {
		return Release{}, asset{}, err
	}
	var raw githubRelease
	if err := decodeResponse(resp, &raw, maxMetadata); err != nil {
		return Release{}, asset{}, err
	}
	if _, ok := candidate(raw, channel); !ok || raw.Tag != tag {
		return Release{}, asset{}, errors.New("requested version is not a published release in this channel")
	}
	return m.assets(raw)
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}
func (m *Manager) checksum(ctx context.Context, a asset, pkg Release) ([]byte, error) {
	resp, err := m.get(ctx, a.URL, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(ctxReader{ctx, resp.Body}, a.Size+1))
	if err != nil || int64(len(b)) != a.Size {
		return nil, errors.New("SHA256SUMS size mismatch")
	}
	got := sha256.Sum256(b)
	if hex.EncodeToString(got[:]) != strings.ToLower(strings.TrimPrefix(a.Digest, "sha256:")) {
		return nil, errors.New("SHA256SUMS official asset digest mismatch")
	}
	if err := checkSums(string(b), pkg.Name, pkg.SHA256); err != nil {
		return nil, err
	}
	return b, nil
}
func checkSums(text, name, digest string) error {
	matched := false
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		if len(line) < 67 || !validDigest(line[:64]) || line[64] != ' ' || (line[65] != ' ' && line[65] != '*') {
			return errors.New("invalid official SHA256SUMS format")
		}
		file := line[66:]
		if strings.ContainsAny(file, ":/\\\x00\r\n") || strings.TrimSpace(file) != file || file == "" || seen[file] {
			return errors.New("unsafe or duplicate SHA256SUMS filename")
		}
		seen[file] = true
		if file == name {
			if !strings.EqualFold(line[:64], digest) {
				return errors.New("official package and SHA256SUMS disagree")
			}
			matched = true
		}
	}
	if !matched {
		return errors.New("official SHA256SUMS missing selected package")
	}
	return nil
}

func (m *Manager) privateRoot(create bool) (string, error) {
	if strings.TrimSpace(m.root) == "" {
		return "", errors.New("missing private Velora update directory")
	}
	root, err := filepath.Abs(m.root)
	if err != nil {
		return "", err
	}
	if !create {
		if _, err := os.Lstat(root); err != nil {
			return "", err
		}
	}
	if err := api.PreparePrivateDir(root); err != nil {
		return "", errors.New("invalid private Velora update directory")
	}
	return root, nil
}
func (m *Manager) versionDir(root, tag string) string {
	return filepath.Join(root, tag+"-"+m.goos+"-"+m.arch+"-"+m.packageType)
}
func emit(cb func(Progress), phase string, n, total int64) {
	if cb == nil {
		return
	}
	p := 0
	if total > 0 {
		p = int(n * 100 / total)
		if p > 100 {
			p = 100
		}
	}
	cb(Progress{Phase: phase, Downloaded: n, Total: total, Percent: p})
}

type progressSink struct {
	n, total int64
	last     time.Time
	cb       func(Progress)
}

func (w *progressSink) Write(buf []byte) (int, error) {
	w.n += int64(len(buf))
	if time.Since(w.last) >= 100*time.Millisecond || w.n >= w.total {
		emit(w.cb, "download", w.n, w.total)
		w.last = time.Now()
	}
	return len(buf), nil
}

func writePrivate(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := api.SecurePrivateFile(path); err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}

// Download stages a complete publisher-hash-verified package and checksum file
// in a private version directory. No executable is unpacked or launched.
// Release/install instructions explicitly require a user-driven installation.
func (m *Manager) Download(ctx context.Context, channel, version string, onProgress func(Progress)) (Downloaded, error) {
	emit(onProgress, "metadata", 0, 0)
	pkg, sums, err := m.exact(ctx, channel, version)
	if err != nil {
		return Downloaded{}, err
	}
	root, err := m.privateRoot(true)
	if err != nil {
		return Downloaded{}, err
	}
	target := m.versionDir(root, pkg.Tag)
	if _, err := os.Lstat(target); err == nil {
		d, err := m.resolve(pkg.Tag, &pkg, &sums)
		if err == nil {
			emit(onProgress, "ready", pkg.Size, pkg.Size)
		}
		return d, err
	} else if !os.IsNotExist(err) {
		return Downloaded{}, err
	}
	stage, err := os.MkdirTemp(root, ".stage-")
	if err != nil {
		return Downloaded{}, err
	}
	defer os.RemoveAll(stage)
	if err := api.PreparePrivateDir(stage); err != nil {
		return Downloaded{}, err
	}
	emit(onProgress, "checksum", 0, pkg.Size)
	checksum, err := m.checksum(ctx, sums, pkg)
	if err != nil {
		return Downloaded{}, err
	}
	if err := writePrivate(filepath.Join(stage, "SHA256SUMS"), checksum); err != nil {
		return Downloaded{}, err
	}
	emit(onProgress, "download", 0, pkg.Size)
	if err := m.downloadPackage(ctx, pkg, filepath.Join(stage, pkg.Name), onProgress); err != nil {
		return Downloaded{}, err
	}
	emit(onProgress, "verify", pkg.Size, pkg.Size)
	if err := verifyPackageFormat(filepath.Join(stage, pkg.Name), pkg.PackageType, pkg.Size); err != nil {
		return Downloaded{}, err
	}
	r := record{Release: pkg, OS: m.goos, Arch: m.arch, Checksum: sums, DownloadedAt: time.Now().UTC()}
	data, err := json.Marshal(r)
	if err != nil {
		return Downloaded{}, err
	}
	if err := writePrivate(filepath.Join(stage, "manifest.json"), data); err != nil {
		return Downloaded{}, err
	}
	if err := ctx.Err(); err != nil {
		return Downloaded{}, err
	}
	if err := os.Rename(stage, target); err != nil {
		if _, statErr := os.Lstat(target); statErr != nil {
			return Downloaded{}, err
		}
	}
	d, err := m.resolve(pkg.Tag, &pkg, &sums)
	if err == nil {
		emit(onProgress, "ready", pkg.Size, pkg.Size)
	}
	return d, err
}

func (m *Manager) downloadPackage(ctx context.Context, pkg Release, path string, cb func(Progress)) error {
	resp, err := m.get(ctx, pkg.URL, false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength >= 0 && resp.ContentLength != pkg.Size {
		return errors.New("Velora package size mismatch")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := api.SecurePrivateFile(path); err != nil {
		return err
	}
	hash := sha256.New()
	sink := &progressSink{total: pkg.Size, cb: cb}
	n, err := io.Copy(io.MultiWriter(f, hash, sink), io.LimitReader(ctxReader{ctx, resp.Body}, pkg.Size+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("failed to download Velora package")
	}
	if n != pkg.Size || hex.EncodeToString(hash.Sum(nil)) != pkg.SHA256 {
		return errors.New("Velora package SHA-256 or size verification failed")
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}
