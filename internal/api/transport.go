package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Endpoint struct {
	Address   string
	TokenPath string
	DataDir   string
}

func DefaultDataDir() string {
	if custom := strings.TrimSpace(os.Getenv("VEYRA_DATA_DIR")); custom != "" {
		return custom
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "veyra")
	}
	return filepath.Join(os.TempDir(), "veyra")
}

func DefaultEndpoint(dataDir string) Endpoint {
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	addr := filepath.Join(dataDir, "veyra.sock")
	if runtime.GOOS == "windows" {
		digest := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir))))
		addr = fmt.Sprintf(`\\.\pipe\veyra-daemon-%x`, digest[:12])
	}
	return Endpoint{
		Address:   addr,
		TokenPath: filepath.Join(dataDir, "ipc.token"),
		DataDir:   dataDir,
	}
}

func GenerateAndWriteToken(tokenPath string) (string, error) {
	if err := PreparePrivateDir(filepath.Dir(tokenPath)); err != nil {
		return "", fmt.Errorf("create token dir: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	token := hex.EncodeToString(buf)
	f, err := os.CreateTemp(filepath.Dir(tokenPath), ".ipc-token-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := SecurePrivateFile(tmp); err != nil {
		f.Close()
		return "", err
	}
	if _, err := f.WriteString(token); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, tokenPath); err != nil {
		return "", fmt.Errorf("replace token file: %w", err)
	}
	if err := checkPrivateRegular(tokenPath); err != nil {
		return "", err
	}
	return token, nil
}

// CheckPrivateFile verifies ownership, file type and privacy without
// changing permissions on an existing file.
func CheckPrivateFile(path string) error {
	return checkPrivateRegular(path)
}

func ReadToken(tokenPath string) (string, error) {
	if err := checkPrivateRegular(tokenPath); err != nil {
		return "", err
	}
	f, err := os.Open(tokenPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 65))
	if err != nil {
		return "", err
	}
	if len(b) != 64 {
		return "", fmt.Errorf("invalid IPC token length")
	}
	token := strings.TrimSpace(string(b))
	if len(token) != 64 {
		return "", fmt.Errorf("invalid IPC token length")
	}
	if _, err := hex.DecodeString(token); err != nil {
		return "", fmt.Errorf("invalid IPC token encoding")
	}
	return token, nil
}

func ConstantTimeTokenMatch(got, expected string) bool {
	if len(got) == 0 || len(expected) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}
