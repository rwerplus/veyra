package appupdate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"veyra/internal/api"
)

var ErrNotDownloaded = errors.New("Velora release package not downloaded")

func readPrivate(file string, limit int64) ([]byte, error) {
	if err := validatePrivateFile(file); err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("invalid staged Velora update file")
	}
	return b, nil
}
func fileDigest(file string, size int64) (string, error) {
	if err := validatePrivateFile(file); err != nil {
		return "", err
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, size+1))
	if err != nil || n != size {
		return "", errors.New("staged Velora package size mismatch")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Basic format magic is checked without extracting attacker-controlled archives
// or executing a disk image. Architecture is tied to the exact official asset
// name and digest, not guessed from arbitrary filenames.
func verifyPackageFormat(file, kind string, size int64) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [8]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return errors.New("invalid Velora package format")
	}
	ok := false
	switch kind {
	case "zip":
		ok = bytes.Equal(header[:4], []byte{'P', 'K', 3, 4})
	case "tar.gz":
		ok = bytes.Equal(header[:3], []byte{0x1f, 0x8b, 8})
	case "deb":
		ok = string(header[:]) == "!<arch>\n"
	case "dmg":
		// Standard UDIF DMG has the koly trailer at end minus 512 bytes.
		var trailer [4]byte
		if size >= 512 {
			_, err := f.ReadAt(trailer[:], size-512)
			ok = err == nil && string(trailer[:]) == "koly"
		}
	}
	if !ok {
		return errors.New("verified Velora asset does not match its package format")
	}
	return nil
}

func (m *Manager) installInstructions(name string) string {
	exe, app := "velora.exe", "Velora.app"
	if strings.HasPrefix(name, "Veyra-") {
		exe, app = "veyra.exe", "Veyra.app"
	}
	prefix := "下载包已通过 GitHub 官方发行资产 SHA-256 和 SHA256SUMS 完整性校验，但未验证独立发布者数字签名。请先备份配置并从系统托盘完全退出 Velora，确认核心守护进程停止。"
	switch m.packageType {
	case "zip":
		return prefix + "将 ZIP 解压到新的目录，保留旧版本目录作为回退，再手动运行新版 " + exe + "。请勿覆盖正在运行的程序或关闭系统安全保护。"
	case "dmg":
		return prefix + "打开 DMG，按系统正常流程将 " + app + " 安装到 Applications。保留原版本备份；不要绕过 Gatekeeper 或安全提示。"
	case "deb":
		return prefix + "通过系统的软件包管理器安装已下载的 DEB（可能需要管理员授权），先保留旧安装包作为回退。"
	default:
		return prefix + "将 tar.gz 解压到独立的新目录并手动启动新版，保留旧目录作为回退。"
	}
}

// Resolve rechecks a staged package and its checksum manifest before returning
// the local path; selecting an older staged package is possible for manual
// recovery, but this method never initiates installation or rollback.
func (m *Manager) Resolve(version string) (Downloaded, error) {
	return m.resolve(version, nil, nil)
}
func (m *Manager) resolve(version string, expected *Release, expectedSums *asset) (Downloaded, error) {
	if !m.platformOK() {
		return Downloaded{}, errors.New("unsupported Velora update platform")
	}
	tag, semantic, ok := canonicalTag(version)
	if !ok {
		return Downloaded{}, errors.New("invalid staged Velora release version")
	}
	root, err := m.privateRoot(false)
	if os.IsNotExist(err) {
		return Downloaded{}, ErrNotDownloaded
	}
	if err != nil {
		return Downloaded{}, err
	}
	dir := m.versionDir(root, tag)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return Downloaded{}, ErrNotDownloaded
	} else if err != nil {
		return Downloaded{}, err
	}
	if err := api.PreparePrivateDir(dir); err != nil {
		return Downloaded{}, errors.New("invalid staged Velora version directory")
	}
	b, err := readPrivate(filepath.Join(dir, "manifest.json"), maxManifest)
	if err != nil {
		return Downloaded{}, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return Downloaded{}, errors.New("invalid staged Velora manifest")
	}
	pkg := r.Release
	if r.OS != m.goos || r.Arch != m.arch || pkg.Tag != tag || pkg.Version != strings.TrimPrefix(tag, "v") ||
		pkg.Prerelease != (len(semantic.pre) > 0) || pkg.PackageType != m.packageType ||
		(pkg.Name != m.packageName(tag) && pkg.Name != m.legacyPackageName(tag)) || pkg.URL != assetURL(tag, pkg.Name) || pkg.ReleaseURL != releaseURL(tag) ||
		pkg.Size <= 0 || pkg.Size > maxPackage || !validDigest(pkg.SHA256) ||
		!verifiedAsset(r.Checksum, tag, "SHA256SUMS", maxChecksum) {
		return Downloaded{}, errors.New("staged Velora manifest identity mismatch")
	}
	if expected != nil && (pkg.Name != expected.Name || pkg.Size != expected.Size || pkg.SHA256 != expected.SHA256) {
		return Downloaded{}, errors.New("staged Velora package differs from current official asset; retained copy was not overwritten")
	}
	if expectedSums != nil && r.Checksum != *expectedSums {
		return Downloaded{}, errors.New("staged Velora checksums differ from current official asset")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Downloaded{}, err
	}
	if len(entries) != 3 {
		return Downloaded{}, errors.New("unexpected files in staged Velora update directory")
	}
	for _, entry := range entries {
		if entry.Name() != pkg.Name && entry.Name() != "manifest.json" && entry.Name() != "SHA256SUMS" {
			return Downloaded{}, errors.New("unexpected file in staged Velora update directory")
		}
	}
	sums, err := readPrivate(filepath.Join(dir, "SHA256SUMS"), maxChecksum)
	if err != nil || int64(len(sums)) != r.Checksum.Size {
		return Downloaded{}, errors.New("staged SHA256SUMS size mismatch")
	}
	h := sha256.Sum256(sums)
	if hex.EncodeToString(h[:]) != strings.ToLower(strings.TrimPrefix(r.Checksum.Digest, "sha256:")) {
		return Downloaded{}, errors.New("staged SHA256SUMS digest mismatch")
	}
	if err := checkSums(string(sums), pkg.Name, pkg.SHA256); err != nil {
		return Downloaded{}, err
	}
	local := filepath.Join(dir, pkg.Name)
	digest, err := fileDigest(local, pkg.Size)
	if err != nil || digest != pkg.SHA256 {
		return Downloaded{}, errors.New("staged Velora package failed SHA-256 verification")
	}
	if err := verifyPackageFormat(local, pkg.PackageType, pkg.Size); err != nil {
		return Downloaded{}, err
	}
	return Downloaded{
		Release: pkg, Path: local, DownloadedAt: r.DownloadedAt, InstallInstructions: m.installInstructions(pkg.Name),
		// SHA256 verifies package integrity against official GitHub release
		// metadata. It is not an independent publisher-signature attestation.
		SignatureVerified: false, AutoInstallSupported: false,
	}, nil
}
