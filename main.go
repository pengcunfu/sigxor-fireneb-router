package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ccproxy/internal/brand"
	"ccproxy/internal/config"
	"ccproxy/internal/daemon"
	"ccproxy/internal/logx"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// windowsgui 子系统双击无控制台；挂到父终端后，cmd 里仍能看到 CLI 输出。
	daemon.AttachParentConsole()

	cfgPath, cmd, cmdArgs, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n\n", err)
		printUsage()
		os.Exit(2)
	}
	if cfgPath == "" {
		cfgPath = defaultConfigPath()
	}
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}

	guiLaunch := false
	if cmd == "run" {
		guiLaunch = daemon.IsGUILaunch()
		if guiLaunch {
			_ = os.Setenv(logx.DaemonEnvKey, "1")
		}
	}

	switch cmd {
	case "run", "start", "stop", "status", "install", "uninstall", "gen-config", "version", "-v", "--version":
		if len(cmdArgs) > 0 {
			fmt.Fprintf(os.Stderr, "错误: 命令 %s 不接受参数: %s\n\n", cmd, strings.Join(cmdArgs, " "))
			printUsage()
			os.Exit(2)
		}
	}

	var runErr error
	switch cmd {
	case "run":
		runErr = cmdRunWails(cfgPath, guiLaunch)
	case "start":
		runErr = daemon.Start(cfgPath)
	case "stop":
		runErr = daemon.Stop(cfgPath)
	case "status":
		runErr = daemon.Status(cfgPath)
	case "install":
		runErr = daemon.Install(cfgPath)
	case "uninstall":
		runErr = daemon.Uninstall(cfgPath)
	case "gen-config":
		runErr = cmdGenConfig(cfgPath)
	case "stats":
		runErr = cmdStats(cfgPath, cmdArgs)
	case "config":
		runErr = cmdConfig(cfgPath, cmdArgs)
	case "web":
		runErr = cmdWeb(cfgPath, cmdArgs)
	case "version", "-v", "--version":
		fmt.Println(versionString())
		return
	case "help", "-h", "--help":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %q\n\n", cmd)
		printUsage()
		os.Exit(2)
	}

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", runErr)
		os.Exit(1)
	}
}

// parseArgs 支持 -c 出现在命令前后。
func parseArgs(args []string) (cfgPath, cmd string, cmdArgs []string, err error) {
	cmd = "run"
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		switch {
		case a == "-c" || a == "--config":
			if i+1 >= len(args) {
				return "", "", nil, fmt.Errorf("%s 需要一个参数", a)
			}
			cfgPath = args[i+1]
			i++
		case strings.HasPrefix(a, "--config="):
			cfgPath = strings.TrimPrefix(a, "--config=")
		case strings.HasPrefix(a, "-c="):
			cfgPath = strings.TrimPrefix(a, "-c=")
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) > 0 {
		cmd = rest[0]
		cmdArgs = rest[1:]
	}
	return cfgPath, cmd, cmdArgs, nil
}

func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(filepath.Dir(exe), "config.json")
}

func printUsage() {
	fmt.Printf("%s %s —— 按时段自动切换、也可按模型名直连的本地多协议代理\n\n", brand.Name, versionString())
	fmt.Printf(`用法:
  %s [命令] [-c 配置文件]

命令:
  run         运行代理（默认；Windows 双击打开桌面面板 + 托盘；终端里可看日志）
  start       后台启动（无窗口；已在运行则拒绝）
  stop        停止后台进程
  status      查看运行状态、当前时段与开机自启状态
  install     开启开机自启（当前用户登录启动，无需管理员；托盘里也可开关）
  uninstall   关闭开机自启
  gen-config  生成配置模板 config.json（不覆盖已有文件）
  stats       查看模型调用统计（--json 输出 JSON，--since 过滤，--clear 清空）
  config      查看/修改 Claude Code 与 Codex 的全局配置
  web         单独启动统计面板（默认 127.0.0.1:4168；浏览器访问）
  version     显示版本号

选项:
  -c, --config <path>   配置文件路径（默认：可执行文件同目录的 config.json）
  -h, --help            显示本帮助

统计面板:
  代理运行时托盘左键打开桌面窗口；浏览器亦可访问 http://127.0.0.1:4169/
`, brand.Binary)
}

func cmdGenConfig(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("配置文件已存在: %s（如需重新生成请先删除）", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建目录失败: %w", err)
	}
	if err := os.WriteFile(path, []byte(config.Template), 0o644); err != nil {
		return fmt.Errorf("写入配置失败: %w", err)
	}
	fmt.Printf("已生成配置模板: %s\n请填写 providers 中的 api_key，然后运行:\n  %s run -c \"%s\"\n", path, brand.Binary, path)
	return nil
}

// cmdRunWails 以 Wails 桌面应用方式运行代理。
//
// 普通打开（双击 / 终端 run）一律显示桌面窗口。
// 仅 daemon.Start / 开机自启（DaemonEnvKey 且非 GUI 双击）才静默托盘。
// 二次启动走单实例锁，唤起已有窗口，不再打开浏览器。
func cmdRunWails(cfgPath string, guiLaunch bool) error {
	daemonOnly := os.Getenv(logx.DaemonEnvKey) == "1" && !guiLaunch
	startHidden := daemonOnly
	showOnReady := !daemonOnly

	app := NewApp(cfgPath, startHidden, showOnReady)

	err := wails.Run(&options.App{
		Title:             brand.Name,
		Width:             960,
		Height:            600,
		MinWidth:          760,
		MinHeight:         480,
		StartHidden:       startHidden,
		HideWindowOnClose:              true,
		EnableDefaultContextMenu:       false,
		BackgroundColour:               &options.RGBA{R: 243, G: 244, B: 246, A: 255},
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: app.assetMiddleware,
		},
		OnStartup:     app.startup,
		OnDomReady:    app.domReady,
		OnShutdown:    app.shutdown,
		OnBeforeClose: app.beforeClose,
		Bind:          []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			// 固定 ID：任务栏 / Dock 钉住的图标再次单击走二次启动，唤起已有窗口。
			UniqueId: brand.AutostartKey,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowPanel()
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisablePinchZoom:     true,
		},
	})
	if err != nil {
		return err
	}
	return nil
}
