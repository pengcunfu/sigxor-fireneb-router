// Package cli 实现 SigxorRouter 的命令行入口：参数解析、命令分发与帮助。
//
// 桌面壳（Wails）仍留在根 main 包，这里通过 Options.RunDesktop 回调进入桌面模式；
// 其余子命令（serve / stats / config / web / gen-config 等）与平台无关。
package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/apppaths"
	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/daemon"
	"github.com/pengcunfu/sigxor-router/internal/devmode"
	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/web"
)

// adminTokenEnv 是面板管理令牌的环境变量名，优先级低于 --admin-token。
//
// 推荐用 systemd 的 EnvironmentFile 注入，避免令牌出现在进程命令行里。
const adminTokenEnv = "SIGXORROUTER_ADMIN_TOKEN"

// Options 是根 main 包注入的运行时依赖。
type Options struct {
	// Assets 是内嵌的前端构建产物（frontend/dist）。
	Assets fs.FS
	// Version 是构建版本号，例如 v0.1.0。
	Version string
	// About 是面板「关于」信息。
	About web.AboutInfo
	// Changelog 是随二进制内嵌的更新日志原文（Markdown），供「关于」页展示。
	Changelog string
	// Notice 是随二进制内嵌的版权与第三方组件声明原文，首次进入面板时弹窗展示。
	Notice string
	// RunDesktop 以 Wails 桌面窗口运行代理；为 nil 时 run 命令不可用。
	RunDesktop func(cfgPath string, guiLaunch bool) error
}

// Run 解析命令行并执行对应命令，返回进程退出码。
func Run(args []string, opts Options) int {
	cfgPath, cmd, cmdArgs, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n\n", err)
		printUsage(opts.Version)
		return 2
	}
	if cfgPath == "" {
		cfgPath = defaultConfigPath()
		// 旧版把配置、凭证、统计库与日志放在可执行文件同目录；首次访问时
		// 只读导入到用户数据目录（不修改、不删除旧文件，失败不阻塞启动）。
		if !devmode.Enabled {
			_ = apppaths.ImportLegacy(filepath.Dir(cfgPath))
		}
	}
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}

	switch cmd {
	case "run", "start", "stop", "status", "install", "uninstall", "gen-config", "version", "-v", "--version":
		if len(cmdArgs) > 0 {
			fmt.Fprintf(os.Stderr, "错误: 命令 %s 不接受参数: %s\n\n", cmd, strings.Join(cmdArgs, " "))
			printUsage(opts.Version)
			return 2
		}
	}

	var runErr error
	switch cmd {
	case "run":
		guiLaunch := daemon.IsGUILaunch()
		if guiLaunch {
			_ = os.Setenv(logx.DaemonEnvKey, "1")
		}
		if opts.RunDesktop == nil {
			runErr = fmt.Errorf("桌面模式不可用")
		} else {
			runErr = opts.RunDesktop(cfgPath, guiLaunch)
		}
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
		runErr = cmdWeb(cfgPath, opts, cmdArgs)
	case "serve":
		runErr = cmdServe(cfgPath, opts, cmdArgs)
	case "version", "-v", "--version":
		fmt.Println(opts.Version)
		return 0
	case "help", "-h", "--help":
		printUsage(opts.Version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %q\n\n", cmd)
		printUsage(opts.Version)
		return 2
	}

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", runErr)
		return 1
	}
	return 0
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

// defaultConfigPath 返回默认配置路径。
//
// 正式构建是用户数据目录（<文档>\FNSoftware\SigxorRouter）下的 config.json；
// wails dev 的开发产物在 build/bin 下，开发模式改为读取项目根目录的 config.json。
func defaultConfigPath() string {
	if p := devmode.DefaultConfigPath(); p != "" {
		return p
	}
	return apppaths.ConfigPath()
}

// printUsage 打印命令帮助。
func printUsage(version string) {
	fmt.Printf("%s %s —— 按时段自动切换、也可按模型名直连的本地多协议代理\n\n", brand.Name, version)
	if devmode.Enabled {
		fmt.Printf("开发构建：默认配置为当前目录 config.json，监听 %s（可用 %s 覆盖），不限制多实例。\n\n",
			devmode.ListenOverride(), devmode.EnvListen)
	}
	fmt.Printf(`用法:
  %s [命令] [-c 配置文件]

命令:
  run         运行代理（默认；Windows 双击打开桌面面板 + 托盘；终端里可看日志）
  serve       以纯 HTTP 服务运行代理 + Web 面板（部署到服务器；无桌面窗口）
  start       后台启动（无窗口；已在运行则拒绝）
  stop        停止后台进程
  status      查看运行状态、当前时段与开机自启状态
  install     开启开机自启（当前用户登录启动，无需管理员；托盘里也可开关）
  uninstall   关闭开机自启
  gen-config  生成配置模板 config.json（不覆盖已有文件）
  stats       查看模型调用统计（--json 输出 JSON，--since 过滤，--clear 清空，--compact 压缩库文件）
  config      查看/修改 Claude Code 与 Codex 的全局配置
  web         单独启动统计面板（默认 127.0.0.1:4168；浏览器访问）
  version     显示版本号

选项:
  -c, --config <path>   配置文件路径（默认：%s 下的 config.json）
  -h, --help            显示本帮助

数据目录:
  配置、凭证与计费规则文件、统计库（data\）、日志（logs\）与接入快照（agent-backup\）
  统一存放在 %s；可用环境变量 %s 覆盖。
  旧版放在可执行文件同目录的配置与数据会在首次访问时只读导入。

serve 选项（放在 serve 之后）:
  --addr <host:port>        覆盖配置里的 listen，例如 0.0.0.0:4169
  --admin-token <token>     面板管理令牌；也可用环境变量 %s

统计面板:
  代理运行时托盘左键打开桌面窗口；浏览器亦可访问 http://127.0.0.1:4169/
  serve 模式直接访问 http://<host>:4169/ 即可打开 Web 面板。
`, brand.Binary, apppaths.DataDir(), apppaths.DataDir(), apppaths.HomeEnv, adminTokenEnv)
}

// cmdGenConfig 生成配置模板。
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
