// Package devmode 集中描述「开发模式」（wails dev）与正式构建的差异。
//
// wails dev 编译应用时会自动加上 dev 构建标签（OutputType 为 dev），
// wails build / go build / go test 都不会带，因此这里用构建标签区分，
// 调用方直接使用同一组导出符号，不必自己判断是怎么构建的。
//
// 开发模式用于和已安装的正式版同时运行：
//   - 监听地址固定为开发端口（默认 127.0.0.1:4179），不占用正式版的 4169；
//   - 默认读取项目根目录的 config.json（wails dev 产物在 build/bin 下）；
//   - 关闭 Wails 单实例锁与 pid 文件实例检查；
//   - 不提供开机自启切换，避免把 build/bin 下的临时产物写进启动项。
package devmode

import (
	"strings"
)

const (
	// EnvListen 可临时覆盖开发模式监听地址，例如 make run DEV_LISTEN=127.0.0.1:4179。
	EnvListen = "FIRENEB_ROUTER_DEV_LISTEN"

	// DefaultListen 是开发模式默认监听地址，避开正式版默认的 127.0.0.1:4169
	// 以及面板「web」命令默认的 4168。
	DefaultListen = "127.0.0.1:4179"
)

// versionSuffix 返回「 v0.8.22」形式的版本后缀，无有效版本时返回空串。
func versionSuffix(version string) string {
	v := strings.TrimSpace(version)
	if v == "" || v == "dev" {
		return ""
	}
	return " " + v
}
