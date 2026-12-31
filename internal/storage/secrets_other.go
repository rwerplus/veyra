//go:build !windows

package storage

import (
	"context"
	"database/sql"
	"errors"
)

func sealValue(value string) (string, error)        { return value, nil }
func openValue(string) (string, error)              { return "", errors.New("Windows DPAPI unavailable") }
func migrateSecrets(context.Context, *sql.DB) error { return nil }
