// Package brand 集中存放产品对外名称与标识，避免文案散落各处。
package brand

import "path/filepath"

const (
	// Name 是英文产品标识，用于面板、托盘、帮助、配置与文档。
	Name = "SigxorRouter"

	// DisplayName 是面向用户的中文显示名，用于窗口标题、托盘提示、关于页与安装程序。
	DisplayName = "燧岚路由"

	// Website / Email 是「关于」页展示的官网与联系邮箱。
	Website = "https://fireneb.com"
	Email   = "contact@fireneb.com"

	// Binary 是可执行文件主名（不含扩展名）。
	Binary = "SigxorRouter"

	// AutostartKey 是当前用户开机自启注册表项名。
	AutostartKey = "SigxorRouter"

	// LegacyAutostartKey 是改名前的开机自启注册表项名，用于清理（BRAND-08）。
	LegacyAutostartKey = "FirenebRouter"

	// PIDPrefix 是 pid 文件名前缀，例如 sigxor-router-config.pid。
	PIDPrefix = "sigxor-router"

	// LegacyPIDPrefix 是改名前的 pid 文件名前缀，用于识别与清理旧文件。
	LegacyPIDPrefix = "fireneb-router"

	// DefaultLogFile / DefaultStatsFile 是新配置模板里的默认相对路径。
	// DefaultStatsFile 相对路径解析到配置文件同目录的 data 目录下。
	DefaultLogFile   = "logs/sigxor-router.log"
	DefaultStatsFile = "sigxor-router-stats.db"

	// LegacyLogFile 是改名前的默认日志文件路径，配置里仍写着旧值时自动改用新路径。
	LegacyLogFile = "logs/fireneb-router.log"

	// LegacyStatsFile 是改名前的默认统计库文件名，用于只读导入旧数据。
	LegacyStatsFile = "fireneb-router-stats.db"

	// DataDirName 是配置同目录下的运行数据子目录名：统计数据库、pid 文件等
	// 放在配置文件同目录的 data 目录下。
	DataDirName = "data"

	// CodexProvider 是 Codex 启动器里的 model_provider 名。
	CodexProvider = "sigxor-router"

	// LocalToken 是未启用访问凭证校验时的兼容占位 token。
	// 启用凭证后，一键接入会改写为凭证页生成的真实 token。
	LocalToken = "sigxor-router-local"
)

// DataDir 返回配置文件所在目录下的 data 目录。
// 默认配置文件位于用户数据目录（文档\FNSoftware\SigxorRouter），因此 data 在其下。
func DataDir(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), DataDirName)
}
