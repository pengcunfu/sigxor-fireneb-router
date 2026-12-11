//go:build !windows

package winfocus

import "errors"

func BringMainWindowToFront() {}

func OpenDevTools() error {
	return errors.New("开发者工具仅在 Windows 桌面版可用")
}
