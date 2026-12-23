//go:build !windows

package daemon

// AttachParentConsole 在非 Windows 上无操作。
func AttachParentConsole() {}

// FlushConsole 在非 Windows 上无操作。
func FlushConsole() {}

// HasConsole 在非 Windows 上视为有终端。
func HasConsole() bool { return true }

// HideOrphanConsole 在非 Windows 上无操作。
func HideOrphanConsole() bool { return false }

// IsGUILaunch 在非 Windows 上始终为前台模式。
func IsGUILaunch() bool { return false }
