//go:build !windows

package daemon

import "errors"

// errPlatformUnsupported 表示该能力只在 Windows 上提供。
var errPlatformUnsupported = errors.New("该命令仅支持 Windows")

// Start 在非 Windows 平台不可用。
func Start(_ string) error { return errPlatformUnsupported }

// Stop 在非 Windows 平台不可用。
func Stop(_ string) error { return errPlatformUnsupported }

// Status 在非 Windows 平台不可用。
func Status(_ string) error { return errPlatformUnsupported }
