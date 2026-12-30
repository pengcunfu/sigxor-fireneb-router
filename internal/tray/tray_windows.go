//go:build windows

package tray

import (
	_ "embed"
	"os/exec"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/daemon"

	"github.com/energye/systray"
)

//go:embed icon.ico
var iconData []byte

// Options 控制托盘行为。
type Options struct {
	// Tooltip 是鼠标悬停提示。
	Tooltip string
	// OnOpenPanel 打开面板（Wails 窗口优先；未设置时回退浏览器）。
	OnOpenPanel func()
	// DashboardURL 浏览器回退地址（listen 可能被热改，但实际仍要重启才换端口）。
	DashboardURL func() string
	// CfgPath 用于切换开机自启。
	CfgPath string
	// OnExit 在托盘退出时调用（用于关闭 HTTP 服务 / Wails）。
	OnExit func()
}

// Enabled 表示当前平台支持托盘。
func Enabled() bool { return true }

// Run 显示托盘图标并阻塞，直到用户选择退出。
// 必须在独立 OS 线程调用（systray 会锁住该线程）；与 Wails 并用时请放在 goroutine 里。
func Run(opts Options) {
	runtime.LockOSThread()
	systray.Run(func() { onReady(opts) }, func() {
		if opts.OnExit != nil {
			opts.OnExit()
		}
	})
}

func onReady(opts Options) {
	systray.SetIcon(iconData)
	systray.SetTitle(brand.DisplayName)
	tip := opts.Tooltip
	if tip == "" {
		tip = brand.DisplayName
	}
	systray.SetTooltip(tip)

	// 双击会先后触发单击与双击回调，短时间内合并为一次，避免同时拉起多个面板进程。
	var lastOpen atomic.Int64
	openPanel := func() {
		now := time.Now().UnixNano()
		if last := lastOpen.Swap(now); last != 0 && time.Duration(now-last) < 400*time.Millisecond {
			return
		}
		if opts.OnOpenPanel != nil {
			opts.OnOpenPanel()
			return
		}
		url := ""
		if opts.DashboardURL != nil {
			url = opts.DashboardURL()
		}
		if url == "" {
			return
		}
		_ = OpenBrowser(url)
	}

	// 左键单击 / 双击都打开面板（任务栏旁托盘；与 Dock 二次启动互补）。
	systray.SetOnClick(func(menu systray.IMenu) {
		openPanel()
	})
	systray.SetOnDClick(func(menu systray.IMenu) {
		openPanel()
	})
	// 右键弹出菜单。
	systray.SetOnRClick(func(menu systray.IMenu) {
		_ = menu.ShowMenu()
	})

	mOpen := systray.AddMenuItem("打开面板", "打开统计与设置面板")
	mOpen.Click(openPanel)

	if daemon.AutostartSupported() {
		mAuto := systray.AddMenuItemCheckbox("开机自启动", "登录 Windows 后自动启动 "+brand.Name, daemon.AutostartEnabled())
		mAuto.Click(func() {
			if daemon.AutostartEnabled() {
				if err := daemon.Uninstall(opts.CfgPath); err != nil {
					systray.SetTooltip("取消开机自启失败: " + err.Error())
					return
				}
				mAuto.Uncheck()
				systray.SetTooltip(tip + " · 已取消开机自启")
				return
			}
			if err := daemon.Install(opts.CfgPath); err != nil {
				systray.SetTooltip("开启开机自启失败: " + err.Error())
				return
			}
			mAuto.Check()
			systray.SetTooltip(tip + " · 已开启开机自启")
		})
	}

	systray.AddSeparator()
	mQuit := systray.AddMenuItem("退出", "停止代理并退出")
	mQuit.Click(func() {
		systray.Quit()
	})
}

// OpenBrowser 用系统默认浏览器打开 URL。
// rundll32 比 cmd start 更稳；再加 CREATE_NO_WINDOW，避免偶发闪黑窗。
func OpenBrowser(url string) error {
	if url == "" {
		return nil
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd.Start()
}
