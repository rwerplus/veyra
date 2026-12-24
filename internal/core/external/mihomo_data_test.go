package external

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veyra/internal/core/manager"
)

func TestMihomoRuleEditCopiesOnlyFreshPublicData(t *testing.T) {
	const raw = `mode: rule
rule-providers:
  apple:
    type: http
    format: yaml
    proxy: DIRECT
    behavior: domain
    interval: 86400
    url: https://fastly.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/apple.txt
    path: ./rulesets/loyalsoldier/apple.yaml
rules: ["RULE-SET,apple,DIRECT", "MATCH,DIRECT"]
`
	info := manager.Installed{Kind: "mihomo", Version: "v1", SHA256: "fixture"}
	s := &session{info: info, raw: []byte(raw), dir: t.TempDir(), state: State{Running: true}, done: make(chan struct{})}
	const rules = "rulesets/loyalsoldier/"
	fresh := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, name := range []string{"geoip.metadb", "GeoSite.dat", "config.yaml", "cache.db", rules + "apple.yaml", rules + "google.yaml", rules + "unknown.yaml"} {
		path := filepath.Join(s.dir, name)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte(name), 0600); e != nil {
			t.Fatal(e)
		}
		when := fresh
		if name == "GeoSite.dat" {
			when = when.Add(-24 * time.Hour)
		}
		if e := os.Chtimes(path, when, when); e != nil {
			t.Fatal(e)
		}
	}
	dst := t.TempDir()
	seedMihomoData(s, info, []byte(raw), dst)
	for _, name := range []string{"geoip.metadb", rules + "apple.yaml"} {
		path := filepath.Join(dst, name)
		got, e := os.ReadFile(path)
		if e != nil || string(got) != name {
			t.Fatalf("missing data %s: %v", name, e)
		}
		fi, e := os.Stat(path)
		if e != nil || !fi.ModTime().Equal(fresh) {
			t.Fatal("expiry time reset")
		}
		original, e := os.Stat(filepath.Join(s.dir, name))
		if e != nil || os.SameFile(original, fi) {
			t.Fatal("mutable file shared")
		}
	}
	for _, name := range []string{"GeoSite.dat", "config.yaml", "cache.db", rules + "google.yaml", rules + "unknown.yaml"} {
		if _, e := os.Stat(filepath.Join(dst, name)); !os.IsNotExist(e) {
			t.Fatalf("unexpected copy %s", name)
		}
	}
	checkEmpty := func(version manager.Installed, raw string) {
		t.Helper()
		dir := t.TempDir()
		seedMihomoData(s, version, []byte(raw), dir)
		files, e := os.ReadDir(dir)
		if e != nil || len(files) != 0 {
			t.Fatal("unexpected reuse")
		}
	}
	other := info
	other.SHA256 = "changed"
	checkEmpty(other, raw)
	checkEmpty(info, strings.ReplaceAll(raw, "fastly.jsdelivr.net", "example.invalid"))
	checkEmpty(info, "mode: rule\nrules: [\"MATCH,DIRECT\"]")
	close(s.done)
	checkEmpty(info, raw)
}

func TestMihomoDataSkipsLinksAndOversize(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	root, e := os.OpenRoot(src)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	target := filepath.Join(src, "config.yaml")
	if e = os.WriteFile(target, []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if copyFreshData(root, dst, "config.yaml", 3) != 0 {
		t.Fatal("budget ignored")
	}
	if e = os.Symlink(target, filepath.Join(src, "geoip.metadb")); e == nil {
		if copyFreshData(root, dst, "geoip.metadb", 1024) != 0 {
			t.Fatal("link followed")
		}
	}
	if files, e := os.ReadDir(dst); e != nil || len(files) != 0 {
		t.Fatal("unexpected files")
	}
}
