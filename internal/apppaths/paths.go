// Package apppaths 集中提供 SigxorRouter 的用户数据目录（DATA-01、DATA-03、DATA-07）。
//
// 桌面软件的数据与可执行文件分离：配置、凭证、计费规则、统计库、日志与接入快照
// 统一放在 文档\FNSoftware\SigxorRouter\ 下，安装目录只放可执行文件与静态资源。
// 环境变量 SIGXORROUTER_HOME 可覆盖数据目录，供开发调试与独立实例使用。
package apppaths

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/brand"
)

const (
	// VendorDirName 是用户「文档」目录下的厂商目录名，
	// 各产品数据统一放在 文档\FNSoftware\<产品标识> 下。
	VendorDirName = "FNSoftware"

	// HomeEnv 覆盖数据目录，供开发调试与独立实例使用。
	HomeEnv = "SIGXORROUTER_HOME"
)

// DataDir 返回用户数据目录：<文档>\FNSoftware\SigxorRouter。
// 优先环境变量 SIGXORROUTER_HOME；取不到文档目录时退回用户配置目录，
// 再不行退回用户主目录下的 .sigxor-router，避免写入可执行文件目录。
func DataDir() string {
	if v := strings.TrimSpace(os.Getenv(HomeEnv)); v != "" {
		return v
	}
	if docs := DocumentsDir(""); docs != "" {
		return filepath.Join(docs, VendorDirName, brand.Binary)
	}
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		return filepath.Join(base, brand.Binary)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".sigxor-router")
	}
	return brand.Binary
}

// ConfigPath 返回默认配置文件路径：数据目录下的 config.json。
func ConfigPath() string {
	return filepath.Join(DataDir(), "config.json")
}
