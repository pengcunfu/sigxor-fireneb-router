//go:build dev

package devmode

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/brand"
)

// Enabled 表示当前是 wails dev 开发构建。
const Enabled = true

// ListenOverride 返回开发模式实际监听的地址：环境变量优先，未设置时用默认开发端口。
// 正式构建返回空串，表示沿用配置文件里的 listen。
func ListenOverride() string {
	if v := strings.TrimSpace(os.Getenv(EnvListen)); v != "" {
		return v
	}
	return DefaultListen
}

// DefaultConfigPath 返回开发模式的默认配置文件。
//
// 优先当前目录的 config.json（make run 在项目根目录执行）；
// 否则从 wails dev 产物所在目录（build/bin）往上两层找项目根目录的 config.json；
// 都没有时也返回当前目录的 config.json，让报错信息指向正确位置。
func DefaultConfigPath() string {
	wd, _ := os.Getwd()
	if wd != "" {
		if p := filepath.Join(wd, "config.json"); isFile(p) {
			return p
		}
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "..", "..", "config.json")
		if isFile(p) {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	if wd != "" {
		return filepath.Join(wd, "config.json")
	}
	return ""
}

// WindowTitle 在正式标题基础上加「开发模式」后缀，便于和正式版窗口区分。
func WindowTitle(version string) string {
	return brand.DisplayName + versionSuffix(version) + " - 开发模式"
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
