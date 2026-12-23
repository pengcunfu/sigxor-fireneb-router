//go:build !windows

package winfocus

import "errors"

func BringMainWindowToFront(title string) {}

func OpenDevTools(title string) error {
	return errors.New("开发者工具仅在 Windows 桌面版可用")
}
