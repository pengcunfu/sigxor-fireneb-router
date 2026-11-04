package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ccproxy/internal/brand"
	"ccproxy/internal/config"
	"ccproxy/internal/daemon"
	"ccproxy/internal/logx"
	"ccproxy/internal/proxy"
	"ccproxy/internal/stats"
	"ccproxy/internal/tray"
	"ccproxy/internal/web"
)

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

	// 双击 / 无控制台：按后台托盘模式；终端里 run 仍前台打日志。
	guiLaunch := false
	if cmd == "run" {
		guiLaunch = daemon.IsGUILaunch()
		if guiLaunch {
			_ = os.Setenv(logx.DaemonEnvKey, "1")
		}
	}

	var runErr error
	// 这些命令不接受额外参数
	switch cmd {
	case "run", "start", "stop", "status", "install", "uninstall", "gen-config", "version", "-v", "--version":
		if len(cmdArgs) > 0 {
			fmt.Fprintf(os.Stderr, "错误: 命令 %s 不接受参数: %s\n\n", cmd, strings.Join(cmdArgs, " "))
			printUsage()
			os.Exit(2)
		}
	}

	switch cmd {
	case "run":
		runErr = cmdRun(cfgPath, guiLaunch)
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

// parseArgs 支持 -c 出现在命令前后，例如：
//
//	fireneb-router start -c D:\FirenebRouter\config.json
//	fireneb-router -c D:\FirenebRouter\config.json start
//
// 第一个非选项参数是命令名，其余原样交给子命令解析。
func parseArgs(args []string) (cfgPath, cmd string, cmdArgs []string, err error) {
	cmd = "run"
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			// -- 之后的参数原样交给子命令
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
  run         运行代理（默认命令；Windows 双击无黑窗、开面板、单实例；终端里仍前台输出）
  start       后台启动（无控制台窗口；已在运行则拒绝）
  stop        停止后台进程
  status      查看运行状态、当前时段与开机自启状态
  install     开启开机自启（当前用户登录启动，无需管理员；托盘里也可开关）
  uninstall   关闭开机自启
  gen-config  生成配置模板 config.json（不覆盖已有文件）
  stats       查看模型调用统计（--json 输出 JSON，--since 过滤，--clear 清空）
  config      查看/修改 Claude Code 与 Codex 的全局配置
  web         单独启动统计面板（默认 127.0.0.1:4168）
  version     显示版本号

选项:
  -c, --config <path>   配置文件路径（默认：可执行文件同目录的 config.json）
  -h, --help            显示本帮助

统计面板:
  代理运行时托盘图标左键单击即可打开；或访问 http://127.0.0.1:4169/
`, brand.Binary)
}

func cmdRun(cfgPath string, guiLaunch bool) error {
	// 单实例：已有存活进程时，双击打开浏览器面板后退出；终端里给出明确错误。
	if info, ok := daemon.LivingInstance(cfgPath); ok {
		if guiLaunch {
			if cfg, err := config.LoadConfig(cfgPath); err == nil {
				_ = tray.OpenBrowser(tray.DashboardURL(cfg.Listen, web.Prefix))
			}
			return nil
		}
		return fmt.Errorf("%s 已在运行 (PID %d)，请先 stop 或使用托盘退出", brand.Name, info.PID)
	}

	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	lg := logx.NewLogger(cfg.LogFile)
	defer lg.Close()

	// 调用记录：每次转发写一条，供 stats 命令与统计面板读取。
	rec, err := stats.NewStatsRecorder(cfg.StatsFile)
	if err != nil {
		lg.Printf("警告: 打开调用记录文件失败: %v", err)
	}
	defer rec.Close()

	// 统计面板挂在 /dashboard/ 下，与代理共用同一个监听地址。
	// 面板改配置时通过 holder 换掉内存里的配置，代理立刻生效。
	holder := config.NewConfigHolder(cfgPath, cfg)
	dash, err := web.NewHandler(cfg.StatsFile, web.WithConfig(holder))
	if err != nil {
		lg.Printf("警告: 初始化统计面板失败: %v", err)
	}

	// 写 pid 文件，便于 start/stop/status 与开机自启（run 方式启动）统一管理。
	pidFile := daemon.PIDFilePath(cfgPath)
	myPID := os.Getpid()
	// 清理残留 pid（进程已死）后再写入，避免双击二次启动误判。
	_ = os.Remove(daemon.ResolvePIDFile(cfgPath))
	_ = os.Remove(daemon.PIDFilePath(cfgPath))
	if err := daemon.WritePIDFile(pidFile, myPID); err != nil {
		lg.Printf("警告: 写入 pid 文件 %s 失败: %v", pidFile, err)
	}
	defer daemon.RemovePIDFileIfMatches(pidFile, myPID)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           proxy.NewProxy(cfg, lg, proxy.WithStats(rec), proxy.WithDashboard(dash), proxy.WithConfigHolder(holder)),
		ReadHeaderTimeout: 15 * time.Second,
	}

	lg.Printf("%s 启动 | 监听 %s | 配置 %s", brand.Name, cfg.Listen, cfgPath)
	lg.Printf("调用记录 %s | 统计面板 http://%s%s", cfg.StatsFile, cfg.Listen, web.Prefix)
	for _, name := range cfg.ProviderNames() {
		p := cfg.Providers[name]
		for _, proto := range p.EndpointNames() {
			ep, _ := p.Endpoint(proto)
			model := ep.Model
			if ep.Overrides() {
				model = "强制=" + model
			} else if model == "" {
				model = "(透传客户端 model)"
			} else {
				model += " (不强制)"
			}
			lg.Printf("端点 %s [%s] %s%s model=%s", name, proto,
				ep.Base().Scheme+"://"+ep.Base().Host, ep.Base().Path, model)
			if ep.APIKey == "" {
				lg.Printf("警告: %s [%s] 未配置 api_key", name, proto)
			}
		}
	}
	for _, w := range cfg.Windows {
		name := w.Name
		if name == "" {
			name = "(未命名)"
		}
		lg.Printf("时段 %s %s-%s → %s", name, w.Start, w.End, w.Provider)
	}
	lg.Printf("空闲时段（默认）→ %s", cfg.DefaultProvider)
	lg.Printf("自动路由模型名 → %s", cfg.AutoModel)
	if cfg.DefaultModel != "" {
		lg.Printf("默认模型（面板可切换）→ %s", cfg.DefaultModel)
	}
	for _, name := range cfg.ModelNames() {
		route := cfg.Models[name]
		target := route.Provider
		if route.Model != "" {
			target += " (" + route.Model + ")"
		}
		lg.Printf("直连模型 %s → %s", name, target)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	// 双击启动：服务就绪后自动打开浏览器面板（无控制台黑框）。
	if guiLaunch {
		go tray.OpenDashboardWhenReady(cfg.Listen, web.Prefix)
	}

	// Windows：托盘左键打开面板，右键菜单可开关开机自启 / 退出。
	if tray.Enabled() {
		listen := cfg.Listen
		tray.Run(tray.Options{
			Tooltip: brand.Name + " · " + listen,
			CfgPath: cfgPath,
			DashboardURL: func() string {
				if c := holder.Get(); c != nil && c.Listen != "" {
					return tray.DashboardURL(c.Listen, web.Prefix)
				}
				return tray.DashboardURL(listen, web.Prefix)
			},
			OnExit: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = srv.Shutdown(ctx)
			},
		})
		err := <-errCh
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}

	err = <-errCh
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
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
