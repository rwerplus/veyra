package manager

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"veyra/internal/api"
)

const (
	maxExpanded = 512 << 20
	maxFile     = 256 << 20
	maxEntries  = 256
)

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Never use archive names as filesystem paths. The only extracted outputs
// have fixed names. Nonetheless reject unsafe members, links and huge archives.
func safeArchiveName(name string, directory bool) (string, error) {
	if directory {
		name = strings.TrimSuffix(name, "/")
	}
	if name == "" || strings.ContainsAny(name, "\\:\x00") ||
		strings.HasPrefix(name, "/") || name != path.Clean(name) ||
		name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return "", errors.New("unsafe name in official core archive")
	}
	return name, nil
}

func wantedMember(release Release, name string) string {
	leaf := path.Base(name)
	if strings.Count(name, "/") > 1 {
		return ""
	}
	output := executableName(release.Kind)
	if leaf == output {
		return output
	}
	if release.Kind == Mihomo && strings.HasSuffix(output, ".exe") {
		// Older Windows ZIPs name the executable after the official asset;
		// only a single regular Mihomo executable is accepted and its binary
		// module and architecture are verified separately.
		if strings.HasPrefix(leaf, "mihomo-windows-") && strings.HasSuffix(leaf, ".exe") {
			return output
		}
	}
	if release.Kind == Xray && (leaf == "geoip.dat" || leaf == "geosite.dat") {
		return leaf
	}
	return ""
}

func writeFile(ctx context.Context, dest string, contents io.Reader, limit int64, executable bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := api.SecurePrivateFile(dest); err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(contextReader{ctx, contents}, limit+1))
	if err != nil {
		return "", err
	}
	if n <= 0 || n > limit {
		return "", errors.New("core archive entry empty or exceeds size limit")
	}
	if executable {
		if err := f.Chmod(0700); err != nil {
			return "", err
		}
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extract(ctx context.Context, release Release, archive, stage string) (map[string]string, error) {
	files := make(map[string]string)
	seen := make(map[string]bool)
	var total int64
	size := func(n int64) error {
		if n < 0 || n > maxFile || total > maxExpanded-n {
			return errors.New("core archive expanded size exceeds limit")
		}
		total += n
		return nil
	}
	record := func(name string, r io.Reader, expected int64) error {
		if _, ok := files[name]; ok {
			return errors.New("duplicate executable or data member in core archive")
		}
		digest, err := writeFile(ctx, filepath.Join(stage, name), r, expected, name == executableName(release.Kind))
		if err != nil {
			return err
		}
		info, err := os.Stat(filepath.Join(stage, name))
		if err != nil || info.Size() != expected {
			return errors.New("core archive entry size mismatch")
		}
		files[name] = digest
		return nil
	}
	member := func(raw string, directory bool) (string, error) {
		name, err := safeArchiveName(raw, directory)
		if err != nil {
			return "", err
		}
		key := strings.ToLower(name)
		if seen[key] {
			return "", errors.New("duplicate archive path")
		}
		seen[key] = true
		if len(seen) > maxEntries {
			return "", errors.New("too many archive entries")
		}
		return name, nil
	}

	switch {
	case strings.HasSuffix(release.AssetName, ".zip"):
		z, err := zip.OpenReader(archive)
		if err != nil {
			if z != nil {
				z.Close()
			}
			return nil, errors.New("invalid official ZIP archive")
		}
		defer z.Close()
		if len(z.File) > maxEntries {
			return nil, errors.New("too many archive entries")
		}
		for _, entry := range z.File {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			mode := entry.Mode()
			name, err := member(entry.Name, mode.IsDir())
			if err != nil {
				return nil, err
			}
			if mode.IsDir() {
				continue
			}
			if !mode.IsRegular() || entry.UncompressedSize64 > maxFile {
				return nil, errors.New("unsafe or oversized ZIP entry")
			}
			if err := size(int64(entry.UncompressedSize64)); err != nil {
				return nil, err
			}
			out := wantedMember(release, name)
			if out == "" {
				continue
			}
			reader, err := entry.Open()
			if err != nil {
				return nil, err
			}
			err = record(out, reader, int64(entry.UncompressedSize64))
			reader.Close()
			if err != nil {
				return nil, err
			}
		}
	case strings.HasSuffix(release.AssetName, ".tar.gz"):
		f, err := os.Open(archive)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(contextReader{ctx, f})
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		t := tar.NewReader(io.LimitReader(contextReader{ctx, gz}, maxExpanded+(1<<20)))
		for {
			entry, err := t.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			name, err := member(entry.Name, entry.Typeflag == tar.TypeDir)
			if err != nil {
				return nil, err
			}
			if entry.Typeflag == tar.TypeDir {
				continue
			}
			if entry.Typeflag != tar.TypeReg && entry.Typeflag != tar.TypeRegA {
				return nil, errors.New("unsafe non-regular tar entry")
			}
			if err := size(entry.Size); err != nil {
				return nil, err
			}
			out := wantedMember(release, name)
			if out == "" {
				continue
			}
			if err := record(out, t, entry.Size); err != nil {
				return nil, err
			}
		}
	case strings.HasSuffix(release.AssetName, ".gz") && release.Kind == Mihomo:
		f, err := os.Open(archive)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(contextReader{ctx, f})
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		out := executableName(release.Kind)
		digest, err := writeFile(ctx, filepath.Join(stage, out), gz, maxFile, true)
		if err != nil {
			return nil, err
		}
		files[out] = digest
	default:
		return nil, errors.New("unsupported official archive type")
	}
	if _, ok := files[executableName(release.Kind)]; !ok {
		return nil, fmt.Errorf("official archive contains no matching %s executable", release.Kind)
	}
	if release.Kind == Xray && (!validDigest(files["geoip.dat"]) || !validDigest(files["geosite.dat"])) {
		return nil, errors.New("official Xray package missing expected geodata")
	}
	return files, nil
}

func hashFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxFile+1))
	if err != nil {
		return "", err
	}
	if n <= 0 || n > maxFile {
		return "", errors.New("installed core file exceeds size limit")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
