// Package backup implements encrypted, app-local configuration archives.
// It does not export IPC tokens, OS credential stores or arbitrary filesystem
// contents. Archive validation and user confirmation precede restore.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/scrypt"
	"veyra/internal/api"
	"veyra/internal/storage"
)

const (
	Version         = 1
	MaxArchiveBytes = 32 << 20
	kdfN            = 1 << 15
)

var magic = []byte("CORE-BACKUP\x01")
var validName = regexp.MustCompile(`^(backup|rollback)-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{16}\.enc$`)
var nativeKinds = []string{"sing-box", "mihomo", "xray"}

type Archive struct {
	Version   int                    `json:"version"`
	CreatedAt int64                  `json:"created_at"`
	DB        storage.BackupSnapshot `json:"database"`
	Native    map[string]string      `json:"native_configs"`
}
type Entry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}
type Counts struct {
	Groups          int      `json:"groups"`
	Nodes           int      `json:"nodes"`
	RoutingProfiles int      `json:"routing_profiles"`
	Rules           int      `json:"rules"`
	IPLists         int      `json:"ip_lists"`
	PolicyGroups    int      `json:"policy_groups"`
	PolicyRules     int      `json:"policy_rules"`
	NativeKinds     []string `json:"native_kinds"`
}

func (a Archive) Counts() Counts {
	c := Counts{Groups: len(a.DB.Groups), Nodes: len(a.DB.Profiles), RoutingProfiles: len(a.DB.RoutingProfiles), Rules: len(a.DB.RoutingRules), IPLists: len(a.DB.IPLists), NativeKinds: []string{}}
	if p, e := a.DB.Policy(); e == nil {
		c.PolicyGroups = len(p.Groups)
		c.PolicyRules = len(p.Rules)
	}
	for _, kind := range nativeKinds {
		if a.Native[kind] != "" {
			c.NativeKinds = append(c.NativeKinds, kind)
		}
	}
	return c
}
func validateNative(native map[string]string) error {
	if len(native) != len(nativeKinds) {
		return errors.New("备份原生配置不完整")
	}
	for _, kind := range nativeKinds {
		v, ok := native[kind]
		if !ok || len(v) > 1<<20 || !utf8.ValidString(v) {
			return errors.New("备份原生配置无效")
		}
	}
	return nil
}
func Validate(a Archive) error {
	if a.Version != Version || a.CreatedAt <= 0 {
		return errors.New("不支持此备份版本")
	}
	if e := storage.ValidateBackup(a.DB); e != nil {
		return e
	}
	return validateNative(a.Native)
}
func passKey(pass string, salt []byte) (cipher.AEAD, error) {
	if utf8.RuneCountInString(pass) < 12 || len(pass) > 1024 || !utf8.ValidString(pass) {
		return nil, errors.New("备份口令至少 12 字符，且不超过 1024 字节")
	}
	key, e := scrypt.Key([]byte(pass), salt, kdfN, 8, 1, 32)
	if e != nil {
		return nil, errors.New("备份密钥生成失败")
	}
	defer clear(key)
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(block)
}
func Seal(a Archive, pass string) ([]byte, error) {
	if e := Validate(a); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(a)
	if e != nil || len(raw) > MaxArchiveBytes {
		return nil, errors.New("备份内容过大或编码失败")
	}
	defer clear(raw)
	salt := make([]byte, 16)
	nonce := make([]byte, 12)
	if _, e = rand.Read(salt); e != nil {
		return nil, e
	}
	if _, e = rand.Read(nonce); e != nil {
		return nil, e
	}
	gcm, e := passKey(pass, salt)
	if e != nil {
		return nil, e
	}
	header := append(append(append([]byte{}, magic...), salt...), nonce...)
	return append(header, gcm.Seal(nil, nonce, raw, header)...), nil
}
func rejectDuplicates(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	count := 0
	var walk func(int) error
	walk = func(depth int) error {
		count++
		if depth > 64 || count > 2000000 {
			return errors.New("备份结构过大")
		}
		t, e := d.Token()
		if e != nil {
			return e
		}
		delim, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		if delim == '{' {
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return e
				}
				key, ok := k.(string)
				if !ok {
					return errors.New("备份字段错误")
				}
				fold := strings.ToLower(key)
				if seen[fold] {
					return errors.New("备份包含重复字段")
				}
				seen[fold] = true
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		} else if delim == '[' {
			for d.More() {
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		} else {
			return errors.New("备份结构错误")
		}
		_, e = d.Token()
		return e
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("备份含额外数据")
	}
	return nil
}
func Open(data []byte, pass string) (Archive, error) {
	var a Archive
	head := len(magic) + 16 + 12
	if len(data) < head+16 || len(data) > MaxArchiveBytes+head+16 || !bytes.Equal(data[:len(magic)], magic) {
		return a, errors.New("备份文件格式无效或版本不支持")
	}
	gcm, e := passKey(pass, data[len(magic):len(magic)+16])
	if e != nil {
		return a, e
	}
	raw, e := gcm.Open(nil, data[head-12:head], data[head:], data[:head])
	if e != nil {
		return a, errors.New("备份口令错误或文件已损坏")
	}
	defer clear(raw)
	if !utf8.Valid(raw) || rejectDuplicates(raw) != nil {
		return a, errors.New("备份结构无效")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&a); e != nil {
		return Archive{}, errors.New("备份结构无效或版本不支持")
	}
	if e = dec.Decode(new(any)); e != io.EOF {
		return Archive{}, errors.New("备份含额外数据")
	}
	if e = Validate(a); e != nil {
		return Archive{}, e
	}
	return a, nil
}
func fingerprint(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func Fingerprint(a Archive) (string, error) {
	// State fingerprint excludes wall-clock creation time.
	a.CreatedAt = 1
	b, e := json.Marshal(a)
	if e != nil {
		return "", e
	}
	defer clear(b)
	return fingerprint(b), nil
}
func Create(dir string, a Archive, pass string, rollback bool) (Entry, error) {
	var zero Entry
	payload, e := Seal(a, pass)
	if e != nil {
		return zero, e
	}
	defer clear(payload)
	if e = api.PreparePrivateDir(dir); e != nil {
		return zero, e
	}
	var suffix [8]byte
	if _, e = rand.Read(suffix[:]); e != nil {
		return zero, e
	}
	prefix := "backup"
	if rollback {
		prefix = "rollback"
	}
	name := fmt.Sprintf("%s-%s-%x.enc", prefix, time.Now().UTC().Format("20060102T150405Z"), suffix)
	path := filepath.Join(dir, name)
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return zero, e
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()
	if e = api.SecurePrivateFile(path); e != nil {
		return zero, e
	}
	if _, e = f.Write(payload); e != nil {
		return zero, e
	}
	if e = f.Sync(); e != nil {
		return zero, e
	}
	if e = f.Close(); e != nil {
		return zero, e
	}
	ok = true
	return Entry{Name: name, Size: int64(len(payload)), Modified: time.Now().Unix()}, nil
}
func List(dir string) ([]Entry, error) {
	if e := api.PreparePrivateDir(dir); e != nil {
		return nil, e
	}
	files, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	out := make([]Entry, 0)
	for _, f := range files {
		if !validName.MatchString(f.Name()) || f.Type()&os.ModeSymlink != 0 {
			continue
		}
		st, e := f.Info()
		if e != nil {
			return nil, e
		}
		if st.Mode().IsRegular() {
			out = append(out, Entry{f.Name(), st.Size(), st.ModTime().Unix()})
		}
	}
	return out, nil
}
func Read(dir, name, pass string) (Archive, string, error) {
	if !validName.MatchString(name) {
		return Archive{}, "", errors.New("无效备份文件名")
	}
	if e := api.PreparePrivateDir(dir); e != nil {
		return Archive{}, "", e
	}
	path := filepath.Join(dir, name)
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 || st.Size() > MaxArchiveBytes+128 {
		return Archive{}, "", errors.New("备份文件不存在或无效")
	}
	if e = api.SecurePrivateFile(path); e != nil {
		return Archive{}, "", e
	}
	f, e := os.Open(path)
	if e != nil {
		return Archive{}, "", e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, MaxArchiveBytes+129))
	if e != nil {
		return Archive{}, "", e
	}
	defer clear(data)
	a, e := Open(data, pass)
	if e != nil {
		return Archive{}, "", e
	}
	return a, fingerprint(data), nil
}

// Journal coordinates filesystem config replacement with the database's
// transaction epoch. It contains only the same native configs already stored
// locally (no passphrase), protected by the app-owned private directory/ACL.
type Journal struct {
	Marker string            `json:"marker"`
	Before map[string]string `json:"before"`
	After  map[string]string `json:"after"`
}

var markerPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func NewMarker() (string, error) {
	var b [16]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}
func (j Journal) validate() error {
	if !markerPattern.MatchString(j.Marker) {
		return errors.New("恢复标记无效")
	}
	if e := validateNative(j.Before); e != nil {
		return e
	}
	return validateNative(j.After)
}

const journalName = "restore-journal.json"

func WriteJournal(dir string, j Journal) error {
	if e := j.validate(); e != nil {
		return e
	}
	if e := api.PreparePrivateDir(dir); e != nil {
		return e
	}
	path := filepath.Join(dir, journalName)
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		return errors.New("仍有未完成的备份恢复，请先恢复")
	}
	raw, e := json.Marshal(j)
	if e != nil {
		return e
	}
	defer clear(raw)
	f, e := os.CreateTemp(dir, ".restore-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = api.SecurePrivateFile(tmp); e == nil {
		_, e = f.Write(raw)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
func ReadJournal(dir string) (*Journal, error) {
	path := filepath.Join(dir, journalName)
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 || st.Size() > MaxArchiveBytes {
		return nil, errors.New("恢复事务记录损坏")
	}
	if e = api.PreparePrivateDir(dir); e != nil {
		return nil, e
	}
	if e = api.SecurePrivateFile(path); e != nil {
		return nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, MaxArchiveBytes+1))
	if e != nil || len(data) > MaxArchiveBytes || rejectDuplicates(data) != nil {
		return nil, errors.New("恢复事务记录损坏")
	}
	defer clear(data)
	var j Journal
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if e = d.Decode(&j); e != nil {
		return nil, errors.New("恢复事务记录损坏")
	}
	if e = j.validate(); e != nil {
		return nil, e
	}
	return &j, nil
}
func RemoveJournal(dir string) error { return os.Remove(filepath.Join(dir, journalName)) }
