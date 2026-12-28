//go:build !windows

package reactshell

import "errors"

func startupStatus() *bool                { return nil }
func (b *Bridge) SetAutoStart(bool) error { return errors.New("当前平台暂不支持开机自启") }
