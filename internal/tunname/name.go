// Package tunname shares the managed interface naming rules between settings
// and the core without loading the network stack into storage.
package tunname

import (
	"errors"
	"regexp"
)

const Default = "velora-tun"

var valid = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,14}$`)

func Validate(name string) error {
	if !valid.MatchString(name) {
		return errors.New("TUN 网卡名称须以英文字母开头，只能包含英文字母、数字、下划线和短横线，最多 15 个字符")
	}
	return nil
}
