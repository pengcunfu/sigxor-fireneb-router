//go:build !windows

package tray

// Enabled 在非 Windows 上不启托盘。
func Enabled() bool { return false }

// Options 与 Windows 版字段对齐，便于调用方无条件编译。
type Options struct {
	Tooltip      string
	OnOpenPanel  func()
	DashboardURL func() string
	CfgPath      string
	OnExit       func()
}

// Run 在非 Windows 上立即返回（由调用方继续阻塞在 HTTP 服务 / Wails 上）。
func Run(_ Options) {}

// OpenBrowser 在非 Windows 上不实现（双击开面板仅 Windows GUI 启动会用到）。
func OpenBrowser(_ string) error { return nil }
