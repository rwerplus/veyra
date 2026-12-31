package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func dpapi(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 || uint64(len(data)) > 1<<32-1 {
		return nil, errors.New("配置字段长度无效")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, int(out.Size))
	defer clear(buf)
	return append([]byte(nil), buf...), nil
}

func sealValue(value string) (string, error) {
	buf, err := dpapi([]byte(value), true)
	if err != nil {
		return "", err
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(buf), nil
}
func openValue(encoded string) (string, error) {
	blob, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	data, err := dpapi(blob, false)
	if err != nil {
		return "", err
	}
	defer clear(data)
	return string(data), nil
}

func migrateSecrets(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	changed := false
	for _, field := range []struct{ column, table, where string }{
		{"config_json", "profiles", "1"},
		{"sub_url", "groups", "1"},
		{"value_json", "settings", "key='global_settings'"},
	} {
		// Use bounded batches and close each cursor before updating its table.
		col := field.column
		for {
			rows, err := tx.QueryContext(ctx, "SELECT rowid, "+col+" FROM "+field.table+" WHERE "+field.where+" AND "+col+"<>'' AND substr("+col+",1,?)<>? LIMIT 256", len(secretPrefix), secretPrefix)
			if err != nil {
				return err
			}
			batch := make(map[int64]protectedValue)
			for rows.Next() {
				var id int64
				var raw string
				if err := rows.Scan(&id, &raw); err != nil {
					rows.Close()
					return err
				}
				batch[id] = protectedValue(raw)
			}
			if err := errors.Join(rows.Err(), rows.Close()); err != nil {
				return err
			}
			if len(batch) == 0 {
				break
			}
			changed = true
			for id, raw := range batch {
				if _, err := tx.ExecContext(ctx, "UPDATE "+field.table+" SET "+col+"=? WHERE rowid=?", raw, id); err != nil {
					return err
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if changed {
		_, err = db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	}
	return err
}
