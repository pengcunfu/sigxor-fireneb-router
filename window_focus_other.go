//go:build !windows

package main

import "errors"

func nativeBringMainWindowToFront() {}

func openApplicationDevTools() error {
	return errors.New("开发者工具仅在 Windows 桌面版可用")
}
