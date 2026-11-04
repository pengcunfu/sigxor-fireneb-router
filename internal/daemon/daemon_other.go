//go:build !windows

package daemon

import (
	"errors"
	"os"
	"syscall"
)

// errPlatformUnsupported 表示该能力只在 Windows 上提供。
var errPlatformUnsupported = errors.New("该命令仅支持 Windows")

// ProcessAlive 用 Signal(0) 判断进程是否存活。
func ProcessAlive(info PIDInfo) bool {
	if info.PID <= 0 {
		return false
	}
	p, err := os.FindProcess(info.PID)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// Start 在非 Windows 平台不可用。
func Start(_ string) error { return errPlatformUnsupported }

// Stop 在非 Windows 平台不可用。
func Stop(_ string) error { return errPlatformUnsupported }

// Status 在非 Windows 平台不可用。
func Status(_ string) error { return errPlatformUnsupported }
