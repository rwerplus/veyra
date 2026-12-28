package reactshell

import (
	"errors"
	"golang.org/x/sys/windows/registry"
	"os"
	"strings"
)

// Only a deliberate toggle may write the current user's Velora entry.
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const runValue = "Velora"

func startupStatus() *bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return new(bool)
	}
	if err != nil {
		return nil
	}
	defer key.Close()
	current, _, err := key.GetStringValue(runValue)
	if errors.Is(err, registry.ErrNotExist) {
		return new(bool)
	}
	if err != nil {
		return nil
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(current, `"`+exe+`"`) {
		return nil
	}
	enabled := true
	return &enabled
}

func (b *Bridge) SetAutoStart(next bool) error {
	current := startupStatus()
	if current == nil {
		return errors.New("无法确认此版本的开机自启状态，请检查 Windows 启动应用")
	}
	if *current == next {
		return nil
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if !next {
		return key.DeleteValue(runValue)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return key.SetStringValue(runValue, `"`+exe+`"`)
}
