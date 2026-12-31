package rulesets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/sagernet/sing-box/common/srs"
)

const maxBytes = 16 << 20
const Lifetime = 24 * time.Hour
const manifestName = "current.json"
const ownerFile = "velora-managed"

type fileRecord struct {
	Count  int    `json:"count"`
	Source string `json:"source_sha256"`
	Binary string `json:"srs_sha256"`
}
type manifest struct {
	Folder  string                `json:"folder"`
	Updated int64                 `json:"updated"`
	Bundled bool                  `json:"bundled,omitempty"`
	Files   map[string]fileRecord `json:"files"`
}

var folderPattern = regexp.MustCompile(`^set-[0-9]{1,12}$`)

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func readFile(dir, name string, limit int64) ([]byte, error) {
	f, err := os.OpenInRoot(dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("无效规则文件")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != st.Size() {
		return nil, errors.New("读取规则文件失败")
	}
	return data, nil
}

func readChecked(dir, name, sum string) ([]byte, error) {
	data, err := readFile(dir, name, maxBytes)
	if err != nil || digest(data) != sum {
		return nil, fmt.Errorf("%s 文件缺失或校验失败", name)
	}
	return data, nil
}

// Existing installations have two additional blacklist files. Validate
// the required eleven and leave the older cache intact for rollback.
func validManifestFiles(files map[string]fileRecord) bool {
	for _, p := range providers {
		if _, ok := files[p.Tag]; !ok {
			return false
		}
	}
	for tag := range files {
		if !Known(tag) && tag != "gfw" && tag != "tld-not-cn" {
			return false
		}
	}
	return true
}

func readManifest(dir string) (manifest, error) {
	var m manifest
	b, err := readFile(dir, manifestName, 32<<10)
	if err != nil {
		return m, err
	}
	if json.Unmarshal(b, &m) != nil || !folderPattern.MatchString(m.Folder) || !validManifestFiles(m.Files) || m.Updated <= 0 || m.Updated > time.Now().Add(time.Hour).Unix() {
		return m, errors.New("本地规则清单无效")
	}
	return m, nil
}

func Load(dir string) (*Collection, error) {
	m, err := readManifest(dir)
	if err != nil {
		return nil, err
	}
	return load(dir, m)
}

func load(dir string, m manifest) (*Collection, error) {
	base := filepath.Join(dir, m.Folder)
	if st, err := os.Lstat(base); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("规则集目录无效")
	}
	c := &Collection{Directory: base, Updated: m.Updated, Bundled: m.Bundled, lists: make(map[string]list)}
	for _, p := range providers {
		record := m.Files[p.Tag]
		if record.Count <= 0 {
			return nil, fmt.Errorf("%s 尚未下载", p.Tag)
		}
		if _, err := readChecked(base, p.Tag+".yaml", record.Source); err != nil {
			return nil, err
		}
		raw, err := readChecked(base, p.Tag+".srs", record.Binary)
		if err != nil {
			return nil, err
		}
		data, err := srs.Read(bytes.NewReader(raw), false)
		if err != nil {
			return nil, fmt.Errorf("读取 %s 规则失败", p.Tag)
		}
		plain, err := data.Upgrade()
		if err != nil || len(plain.Rules) != 1 {
			return nil, fmt.Errorf("无法识别 %s 规则", p.Tag)
		}
		c.lists[p.Tag] = list{record, plain.Rules[0].DefaultOptions}
	}
	return c, nil
}

func download(ctx context.Context, client *http.Client, base, tag string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+tag+".txt", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("规则源响应异常 (HTTP %d)", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(b) > maxBytes {
		return nil, errors.New("下载不完整或文件过大")
	}
	return b, nil
}

// Update stages a complete generation and switches one manifest only after all
// sources have compiled and the local sing-box reader has loaded every binary.
func Update(ctx context.Context, dir string) (*Collection, error) {
	return UpdateVia(ctx, dir, netip.AddrPort{})
}

// UpdateVia only accepts a verified local mixed listener. With no active
// listener, go directly to the fixed HTTPS sources, ignoring proxy env vars.
func UpdateVia(ctx context.Context, dir string, proxy netip.AddrPort) (*Collection, error) {
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxIdleConnsPerHost: 4}
	if proxy != (netip.AddrPort{}) {
		if !proxy.Addr().IsLoopback() || proxy.Port() == 0 || proxy.Addr().Zone() != "" {
			return nil, errors.New("无效的本地规则更新代理")
		}
		transport.Proxy = http.ProxyURL(&url.URL{Scheme: "socks5", Host: proxy.String()})
	}
	client := &http.Client{
		Timeout:       18 * time.Second,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	return update(ctx, dir, func(ctx context.Context, tag string) ([]byte, error) {
		var last error
		for _, base := range []string{
			"https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/",
			"https://fastly.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/",
			"https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/",
		} {
			b, e := download(ctx, client, base, tag)
			if e == nil && bytes.HasPrefix(b, []byte("payload:")) {
				return b, nil
			}
			last = e
			if last == nil {
				last = errors.New("响应不是规则文件")
			}
			if ctx.Err() != nil {
				break
			}
		}
		return nil, last
	})
}

type fetch func(context.Context, string) ([]byte, error)

func update(ctx context.Context, dir string, get fetch) (*Collection, error) {
	return publish(ctx, dir, 0, get)
}

func publish(ctx context.Context, dir string, snapshotTime int64, get fetch) (*Collection, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(dir, "set-")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(stage, ownerFile), []byte(filepath.Base(stage)), 0600); err != nil {
		_ = os.Remove(stage)
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			removeGeneration(stage)
		}
	}()
	m := manifest{Folder: filepath.Base(stage), Files: make(map[string]fileRecord)}
	var previous manifest
	if snapshotTime == 0 {
		previous, _ = readManifest(dir)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var mu sync.Mutex
	var first error
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, p := range providers {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			record, err := stageFile(ctx, get, stage, p.Tag)
			mu.Lock()
			defer mu.Unlock()
			if err == nil && record.Count*2 < previous.Files[p.Tag].Count {
				err = errors.New("条目骤减，请稍后重试")
			}
			if err != nil && first == nil {
				first = fmt.Errorf("%s 规则集更新失败：%w", p.Tag, err)
				cancel()
			}
			m.Files[p.Tag] = record
		})
	}
	wg.Wait()
	if first != nil {
		return nil, first
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.Updated = snapshotTime
	m.Bundled = snapshotTime != 0
	if m.Updated == 0 {
		m.Updated = time.Now().Unix()
	}
	c, err := load(dir, m)
	if err != nil {
		return nil, err
	}
	// Reuse the old generation when nothing changed, but repair damaged caches.
	if sameFiles(previous, m) {
		if old, e := load(dir, previous); e == nil {
			m.Folder = previous.Folder
			c.Directory = old.Directory
		}
	}
	if err := writeManifest(dir, m); err != nil {
		return nil, err
	}
	committed = m.Folder == filepath.Base(stage)
	return c, nil
}

func sameFiles(a, b manifest) bool {
	for tag, record := range b.Files {
		if a.Files[tag] != record {
			return false
		}
	}
	return true
}

func stageFile(ctx context.Context, get fetch, dir, tag string) (fileRecord, error) {
	var record fileRecord
	data, err := get(ctx, tag)
	if err != nil {
		return record, err
	}
	raw, n, err := compile(tag, data)
	if err != nil {
		return record, err
	}
	if err = os.WriteFile(filepath.Join(dir, tag+".yaml"), data, 0600); err != nil {
		return record, err
	}
	if err = os.WriteFile(filepath.Join(dir, tag+".srs"), raw, 0600); err != nil {
		return record, err
	}
	return fileRecord{Count: n, Source: digest(data), Binary: digest(raw)}, nil
}

func writeManifest(dir string, m manifest) error {
	f, err := os.CreateTemp(dir, ".manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(m)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, manifestName))
}

// Only delete the specific managed files in old generations at daemon startup,
// when no engine still references them. Never remove arbitrary extra files.
func CleanOld(dir string, active *Collection) {
	if active == nil {
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if entry.IsDir() && folderPattern.MatchString(entry.Name()) && entry.Name() != filepath.Base(active.Directory) {
			removeGeneration(filepath.Join(dir, entry.Name()))
		}
	}
}
func removeGeneration(path string) {
	owner, err := readFile(path, ownerFile, 32)
	if err != nil || string(owner) != filepath.Base(path) || !folderPattern.MatchString(filepath.Base(path)) {
		return
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return
	}
	for _, p := range providers {
		for _, suffix := range []string{".yaml", ".srs"} {
			_ = root.Remove(p.Tag + suffix)
		}
	}
	_ = root.Remove(ownerFile)
	_ = root.Close()
	_ = os.Remove(path)
}
