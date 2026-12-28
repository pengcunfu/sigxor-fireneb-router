//go:build !windows

package winfocus

import (
	"errors"
	"fmt"
	"os"
)

func BringMainWindowToFront(title string) {}

func OpenDevTools(title string) error {
	return errors.New("开发者工具仅在 Windows 桌面版可用")
}

func CloseWindow(title string) {}

func ShowError(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}
