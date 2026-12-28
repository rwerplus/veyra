package sysproxy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"veyra/internal/api"
)

// Recoverable is initialized once by the daemon after it owns the IPC
// endpoint. Injected, in-memory managers have no OS state to recover.
type Recoverable interface {
	Manager
	Recover(dataDir string) error
}

const maxJournalSize = 1 << 20

// The desktop waits eight seconds for daemon IPC. Share one shorter
// deadline across all startup commands, including readback and rollback.
const startupRecoveryBudget = 5 * time.Second

func proxyCommandTimeout(recoverBy time.Time) time.Duration {
	const perCommand = 10 * time.Second
	if recoverBy.IsZero() {
		return perCommand
	}
	return min(perCommand, time.Until(recoverBy))
}

type journal struct {
	path    string
	pending bool // don't allow a fresh Apply to replace an unreadable baseline
}

type journalFile struct {
	Version int             `json:"version"`
	OS      string          `json:"os"`
	Data    json.RawMessage `json:"data"`
	Digest  [32]byte        `json:"sha256"`
}

func newJournal(dir string) journal {
	if dir == "" {
		return journal{pending: true}
	}
	return journal{path: filepath.Join(dir, "sysproxy-"+runtime.GOOS+".json"), pending: true}
}

var errInvalidJournal = errors.New("系统代理恢复记录损坏，未修改系统代理")

// Each platform defines recoveryRecord using its native, reversible values.
// A missing record must not trigger a registry read or a desktop command.
func (j *journal) load() (*recoveryRecord, error) {
	if !j.pending {
		return nil, nil
	}
	if j.path == "" {
		return nil, errors.New("系统代理恢复目录为空")
	}
	if err := api.PreparePrivateDir(filepath.Dir(j.path)); err != nil {
		return nil, err
	}
	if err := api.CheckPrivateFile(j.path); errors.Is(err, os.ErrNotExist) {
		j.pending = false
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	f, err := os.Open(j.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxJournalSize+1))
	if err != nil {
		return nil, err
	}
	var file journalFile
	if len(raw) > maxJournalSize || json.Unmarshal(raw, &file) != nil ||
		file.Version != 1 || file.OS != runtime.GOOS || sha256.Sum256(file.Data) != file.Digest {
		return nil, errInvalidJournal
	}
	var rec recoveryRecord
	if json.Unmarshal(file.Data, &rec) != nil {
		return nil, errInvalidJournal
	}
	// Reject missing, duplicate and unknown fields, including an empty
	// baseline decoded from a different version of a native record.
	canonical, err := json.Marshal(rec)
	if err != nil || !bytes.Equal(canonical, file.Data) || !rec.valid() {
		return nil, errInvalidJournal
	}
	return &rec, nil
}

func (j *journal) save(rec recoveryRecord) error {
	if j.path == "" {
		return nil
	}
	if j.pending || !rec.valid() {
		return errInvalidJournal
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(journalFile{Version: 1, OS: runtime.GOOS, Data: data, Digest: sha256.Sum256(data)})
	if err != nil || len(raw) > maxJournalSize {
		return errors.New("无法保存系统代理恢复记录")
	}
	dir := filepath.Dir(j.path)
	f, err := os.CreateTemp(dir, ".sysproxy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = api.SecurePrivateFile(f.Name()); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), j.path); err != nil {
		return fmt.Errorf("replace system proxy journal: %w", err)
	}
	return j.syncDir()
}

func (j *journal) clear() error {
	if j.path == "" {
		return nil
	}
	err := os.Remove(j.path)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	} else if err == nil {
		err = j.syncDir()
	}
	j.pending = err != nil
	return err
}

func (j *journal) syncDir() error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(filepath.Dir(j.path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
