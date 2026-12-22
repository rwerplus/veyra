package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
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
		addr = `\\.\pipe\veyra-daemon`
	}
	return Endpoint{
		Address:   addr,
		TokenPath: filepath.Join(dataDir, "ipc.token"),
		DataDir:   dataDir,
	}
}

func GenerateAndWriteToken(tokenPath string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		return "", fmt.Errorf("create token dir: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	token := hex.EncodeToString(buf)
	if err := os.WriteFile(tokenPath, []byte(token), 0o600); err != nil {
		return "", fmt.Errorf("write token file: %w", err)
	}
	return token, nil
}

func ReadToken(tokenPath string) (string, error) {
	b, err := os.ReadFile(tokenPath)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func ConstantTimeTokenMatch(got, expected string) bool {
	if len(got) == 0 || len(expected) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}
