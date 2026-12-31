package storage

import (
	"database/sql/driver"
	"errors"
	"strings"
)

const secretPrefix = "velora-dpapi:v1:"

// Keep protection at the SQL boundary, including subscription updates and
// backup restore. Backups remain portable and are explicitly user-initiated.
type protectedValue string

func (v protectedValue) Value() (driver.Value, error) {
	if v == "" {
		return "", nil
	}
	return sealValue(string(v))
}

type secretText string

func (v *secretText) Scan(src any) error {
	raw, ok := src.(string)
	if !ok {
		return errors.New("无法读取本地配置字段")
	}
	if encoded, encrypted := strings.CutPrefix(raw, secretPrefix); encrypted {
		var err error
		raw, err = openValue(encoded)
		if err != nil {
			return errors.New("无法解密本地配置，请使用原 Windows 账户或恢复备份")
		}
	}
	*v = secretText(raw)
	return nil
}

func settingInput(key, value string) any {
	if key == globalSettingsKey {
		return protectedValue(value)
	}
	return value
}
func settingOutput(key string, value *string) any {
	if key == globalSettingsKey {
		return (*secretText)(value)
	}
	return value
}
