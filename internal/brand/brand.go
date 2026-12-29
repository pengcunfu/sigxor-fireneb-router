// Package brand 集中存放产品对外名称与标识，避免文案散落各处。
package brand

import "path/filepath"

const (
	// Name 是产品全称，用于面板、托盘、帮助与文档。
	Name = "SigXorRouter 燧岚路由"

	// Website / Email 是「关于」页展示的官网与联系邮箱。
	Website = "https://fireneb.com"
	Email   = "contact@fireneb.com"

	// Binary 是可执行文件主名（不含扩展名）。
	Binary = "SigXorRouter"

	// AutostartKey 是当前用户开机自启注册表项名。
	AutostartKey = "SigXorRouter"

	// LegacyAutostartRun 是上一版注册表 Run 值名，install/uninstall 时迁移删除。
	LegacyAutostartRun = "FirenebRouter"

	// OlderAutostartRun 是更早版本 ccproxy 的注册表 Run 值名。
	OlderAutostartRun = "CCProxy"

	// LegacyAutostartTask 是旧版计划任务名，install/uninstall 时迁移删除。
	LegacyAutostartTask = "CCProxy"

	// PIDPrefix 是 pid 文件名前缀，例如 sigxor-router-config.pid。
	PIDPrefix = "sigxor-router"

	// LegacyPIDPrefix 是上一版 pid 前缀，stop/status 仍会识别。
	LegacyPIDPrefix = "fireneb-router"

	// OlderPIDPrefix 是更早版本 ccproxy 的 pid 前缀。
	OlderPIDPrefix = "ccproxy"

	// DefaultLogFile / DefaultStatsFile 是新配置模板里的默认相对路径。
	// DefaultStatsFile 相对路径解析到配置文件同目录的 data 目录下。
	DefaultLogFile   = "logs/sigxor-router.log"
	DefaultStatsFile = "sigxor-router-stats.db"

	// DataDirName 是运行数据目录名：统计数据库、pid 文件等放在
	// 配置文件同目录（通常即可执行文件同目录）的 data 目录下。
	DataDirName = "data"

	// CodexProvider 是 Codex 启动器里的 model_provider 名。
	CodexProvider = "sigxor-router"

	// LocalToken 是未启用访问凭证校验时的兼容占位 token。
	// 启用凭证后，一键接入会改写为凭证页生成的真实 token。
	LocalToken = "sigxor-router-local"
)

// DataDir 返回配置文件所在目录下的 data 目录。
// 默认配置文件与可执行文件同目录，因此 data 即位于可执行目录下。
func DataDir(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), DataDirName)
}
