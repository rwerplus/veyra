package external

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"veyra/internal/core/drivers/mihomo"
	"veyra/internal/core/manager"
)

// A rule edit stages a fresh directory twice (preflight, then launch).
// Reuse only public data from the running, validated version. Never share
// mutable files, credentials, the controller config, or the core's database.
// A cache miss leaves the normal download and readiness checks in place.
func seedMihomoData(old *session, info manager.Installed, raw []byte, dst string) {
	if old == nil || !old.state.Running || old.info.Kind != "mihomo" || info.Kind != "mihomo" ||
		info.SHA256 == "" || old.info.SHA256 != info.SHA256 || old.info.Version != info.Version {
		return
	}
	select {
	case <-old.done:
		return
	default:
	}
	providers, err := mihomo.BuiltinProviderNames(raw)
	if err != nil || len(providers) == 0 {
		return
	}
	prior, err := mihomo.BuiltinProviderNames(old.raw)
	if err != nil || len(prior) == 0 {
		return
	}
	src, err := os.OpenRoot(old.dir)
	if err != nil {
		return
	}
	defer src.Close()
	budget := int64(96 << 20)
	for _, name := range []string{"geoip.metadb", "GeoSite.dat"} {
		budget -= copyFreshData(src, dst, name, budget)
	}
	for _, dir := range []string{"rulesets", filepath.Join("rulesets", "loyalsoldier")} {
		fi, err := src.Lstat(dir)
		if err != nil || !fi.IsDir() {
			return
		}
	}
	for name := range providers {
		if prior[name] {
			budget -= copyFreshData(src, dst, filepath.Join("rulesets", "loyalsoldier", name+".yaml"), budget)
		}
	}
}

// Keep the original mtime so repeated changes cannot postpone a daily update.
func copyFreshData(src *os.Root, dst, name string, budget int64) int64 {
	fi, err := src.Lstat(name)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > 32<<20 || fi.Size() > budget {
		return 0
	}
	if age := time.Since(fi.ModTime()); age < 0 || age >= 24*time.Hour {
		return 0
	}
	f, err := src.Open(name)
	if err != nil {
		return 0
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(fi, opened) {
		return 0
	}
	path := filepath.Join(dst, name)
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return 0
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return 0
	}
	n, err := io.Copy(out, io.LimitReader(f, fi.Size()+1))
	closeErr := out.Close()
	end, statErr := f.Stat()
	if err != nil || closeErr != nil || n != fi.Size() || statErr != nil ||
		!end.ModTime().Equal(fi.ModTime()) || end.Size() != n || os.Chtimes(path, fi.ModTime(), fi.ModTime()) != nil {
		_ = os.Remove(path)
	}
	return n
}
