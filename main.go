package main

import (
	"embed"
	"os"

	"github.com/pengcunfu/sigxor-router/internal/appinfo"
	"github.com/pengcunfu/sigxor-router/internal/cli"
	"github.com/pengcunfu/sigxor-router/internal/daemon"
	"github.com/pengcunfu/sigxor-router/internal/desktop"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed CHANGELOG.md
var changelogMarkdown string

//go:embed NOTICE
var noticeText string

// main 只做接线：嵌入前端产物、挂接父控制台，然后把控制权交给 CLI。
//
// 桌面壳保留在根 main 包（Wails v2 要求入口包在项目根，且绑定命名空间固定为
// main.App，前端 wailsjs 依赖这一点）；其余子命令实现见 internal/cli。
func main() {
	// windowsgui 子系统双击无控制台；挂到父终端后，cmd 里仍能看到 CLI 输出。
	daemon.AttachParentConsole()

	version := versionString()
	about := appinfo.About(version, releaseDateString())
	desktopOpts := desktop.Options{
		Version:       version,
		About:         about,
		Changelog:     changelogMarkdown,
		Notice:        noticeText,
		BindingsBuild: bindingsBuild,
		RunPanel:      runPanel,
	}
	code := cli.Run(os.Args[1:], cli.Options{
		Assets:    assets,
		Version:   version,
		About:     about,
		Changelog: changelogMarkdown,
		Notice:    noticeText,
		RunDesktop: func(cfgPath string, guiLaunch bool) error {
			return desktop.Run(cfgPath, guiLaunch, desktopOpts)
		},
	})
	// 排空控制台输出泵，避免最后几行中文在进程退出前丢失。
	daemon.FlushConsole()
	os.Exit(code)
}
