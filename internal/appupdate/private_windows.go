//go:build windows

package appupdate

import (
	"errors"
	"os"
	"veyra/internal/api"
)

func validatePrivateFile(file string) error {
	st, err := os.Lstat(file)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("staged Velora file is not regular")
	}
	return api.SecurePrivateFile(file)
}
