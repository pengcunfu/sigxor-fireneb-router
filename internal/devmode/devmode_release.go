//go:build !dev

package devmode

import (
	"github.com/fireneb/fireneb-router/internal/brand"
)

// Enabled 在正式构建里为 false。
const Enabled = false

// ListenOverride 在正式构建里不覆盖配置的 listen。
func ListenOverride() string { return "" }

// DefaultConfigPath 在正式构建里不使用，由调用方按可执行文件目录解析。
func DefaultConfigPath() string { return "" }

// WindowTitle 返回正式版窗口标题：产品名后附加构建版本号（dev 或空则不附加）。
func WindowTitle(version string) string {
	return brand.Name + versionSuffix(version)
}
