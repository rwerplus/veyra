//go:build !windows

package reactshell

import "errors"

func AwaitTUNRestart([]string) (<-chan struct{}, error) { return nil, nil }

func requestTUNRestart(int64, func() error) error {
	return errors.New("当前平台不支持以管理员身份重启")
}
