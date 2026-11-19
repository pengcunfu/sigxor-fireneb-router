//go:build !windows

package daemon

// AutostartSupported 在非 Windows 上为 false。
func AutostartSupported() bool { return false }

// AutostartEnabled 在非 Windows 上始终为 false。
func AutostartEnabled() bool { return false }

// Install 在非 Windows 平台不可用。
func Install(_ string) error { return errPlatformUnsupported }

// Uninstall 在非 Windows 平台不可用。
func Uninstall(_ string) error { return errPlatformUnsupported }
