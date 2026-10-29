//go:build !windows

package daemon

const autostartTaskName = "CCProxy"

func autostartInstalled() bool { return false }

// Install 在非 Windows 平台不可用。
func Install(_ string) error { return errPlatformUnsupported }

// Uninstall 在非 Windows 平台不可用。
func Uninstall(_ string) error { return errPlatformUnsupported }
