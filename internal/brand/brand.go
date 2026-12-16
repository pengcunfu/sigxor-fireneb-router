// Package brand 集中存放产品对外名称与标识，避免文案散落各处。
package brand

const (
	// Name 是产品全称，用于面板、托盘、帮助与文档。
	Name = "Fireneb Router"

	// Website / Email 是「关于」页展示的官网与联系邮箱。
	Website = "https://fireneb.com"
	Email   = "contact@fireneb.com"

	// Binary 是可执行文件主名（不含扩展名）。
	Binary = "FirenebRouter"

	// AutostartKey 是当前用户开机自启注册表项名。
	AutostartKey = "FirenebRouter"

	// LegacyAutostartTask 是旧版计划任务名，install/uninstall 时迁移删除。
	LegacyAutostartTask = "CCProxy"

	// LegacyAutostartRun 是旧版注册表 Run 值名。
	LegacyAutostartRun = "CCProxy"

	// PIDPrefix 是 pid 文件名前缀，例如 fireneb-router-config.pid。
	PIDPrefix = "fireneb-router"

	// LegacyPIDPrefix 是旧版 pid 前缀，stop/status 仍会识别。
	LegacyPIDPrefix = "ccproxy"

	// DefaultLogFile / DefaultStatsFile 是新配置模板里的默认相对路径。
	DefaultLogFile   = "logs/fireneb-router.log"
	DefaultStatsFile = "fireneb-router-stats.db"

	// CodexProvider 是 Codex 启动器里的 model_provider 名。
	CodexProvider = "fireneb-router"

	// LocalToken 是未启用访问凭证校验时的兼容占位 token。
	// 启用凭证后，一键接入会改写为凭证页生成的真实 token。
	LocalToken = "fireneb-router-local"
)
