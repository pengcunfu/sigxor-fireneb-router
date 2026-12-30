// Package desktop 实现桌面版的后台服务与面板进程协调。
//
// 后台进程（service）负责代理、托盘与统计库，不启动 Wails、不创建 WebView；
// 面板窗口由它按需以独立子进程拉起。根 main 包的 Wails 绑定与窗口生命周期
// 通过 Options.RunPanel 回调注入，本包不反向依赖根 main 包。
package desktop

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/daemon"
	"github.com/pengcunfu/sigxor-router/internal/devmode"
	"github.com/pengcunfu/sigxor-router/internal/keys"
	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/proxy"
	"github.com/pengcunfu/sigxor-router/internal/stats"
	"github.com/pengcunfu/sigxor-router/internal/tray"
	"github.com/pengcunfu/sigxor-router/internal/web"
	"github.com/pengcunfu/sigxor-router/internal/winfocus"
)

const (
	// panelEnvKey 标记子进程只运行 Wails 面板窗口。
	panelEnvKey = "SIGXORROUTER_PANEL"
	// PanelURLEnv 传递后台代理地址给面板窗口进程。
	PanelURLEnv = "SIGXORROUTER_PANEL_URL"
)

// Options 是根 main 包注入的构建信息与桌面面板回调。
type Options struct {
	// Version 是构建版本号，例如 v0.1.0。
	Version string
	// About 是面板「关于」信息。
	About web.AboutInfo
	// Changelog 是随二进制内嵌的更新日志原文（Markdown）；
	// 为空时由根 main 包嵌入后传入。
	Changelog string
	// Notice 是随二进制内嵌的版权与第三方组件声明原文。
	Notice string
	// BindingsBuild 表示当前是 Wails 生成前端绑定的临时构建
	// （wails build -tags bindings），只走面板窗口，不启动后台服务。
	BindingsBuild bool
	// RunPanel 以 Wails 面板窗口进程运行；由根 main 包实现。
	RunPanel func(cfgPath string) error
}

// service 是后台代理 + 托盘进程：不启动 Wails，也不创建 WebView。
//
// 面板窗口由它按需以独立子进程拉起；窗口关闭后子进程退出，WebView 随之停止，
// 托盘模式下始终保持零 WebView。
type service struct {
	cfgPath string
	opts    Options

	mu      sync.Mutex
	holder  *config.ConfigHolder
	dash    http.Handler
	server  *http.Server
	lg      *logx.Logger
	rec     *stats.StatsRecorder
	pidFile string
	myPID   int
	listen  string

	quitCh   chan struct{}
	quitOnce sync.Once
}

func newService(cfgPath string, opts Options) *service {
	return &service{
		cfgPath: cfgPath,
		opts:    opts,
		quitCh:  make(chan struct{}),
	}
}

// Start 拉起代理 HTTP 服务并写入 pid 文件。
func (s *service) Start() error {
	// 已有存活实例时不抢端口：由单实例锁唤起对方窗口；这里直接失败提示。
	// 开发模式不做单实例限制，允许与正式版及多个开发实例同时运行。
	if !devmode.Enabled {
		if info, ok := daemon.LivingInstance(s.cfgPath); ok && info.PID != os.Getpid() {
			return fmt.Errorf("%s 已在运行 (PID %d)。若看不到窗口，请点托盘图标或先执行 stop 再打开", brand.Name, info.PID)
		}
	}

	cfg, err := config.LoadConfig(s.cfgPath)
	if err != nil {
		return err
	}
	lg := logx.NewLoggerWithRetention(cfg.LogFile, cfg.RetentionDays())
	rec, err := stats.NewStatsRecorder(cfg.StatsFile,
		stats.WithRetentionDays(cfg.CallRecordRetentionDays()),
		stats.WithPayloadRetentionDays(cfg.CallPayloadRetentionDays()))
	if err != nil {
		lg.Printf("警告: 打开调用记录文件失败: %v", err)
	}
	// 凭证文件损坏时拒绝启动，避免静默退回无鉴权状态。
	ks, err := keys.Load(keys.PathForConfig(s.cfgPath))
	if err != nil {
		if rec != nil {
			rec.Close()
		}
		lg.Close()
		return err
	}

	holder := config.NewConfigHolder(s.cfgPath, cfg)
	dash, err := web.NewHandler(cfg.StatsFile,
		web.WithConfig(holder),
		web.WithAbout(s.opts.About),
		web.WithChangelog(s.opts.Changelog),
		web.WithNotice(s.opts.Notice),
		web.WithAutostart(s.cfgPath),
		web.WithRecorder(rec),
		web.WithKeys(ks),
		web.WithQuit(s.requestQuit),
	)
	if err != nil {
		lg.Printf("警告: 初始化统计面板失败: %v", err)
	}

	// 开发模式不读写 pid 文件：既不做实例判断，也不覆盖正式版的 pid。
	pidFile := ""
	myPID := os.Getpid()
	if !devmode.Enabled {
		pidFile = daemon.PIDFilePath(s.cfgPath)
		_ = os.Remove(daemon.ResolvePIDFile(s.cfgPath))
		daemon.RemoveLegacyPIDFiles(s.cfgPath)
		if err := daemon.WritePIDFile(pidFile, myPID); err != nil {
			lg.Printf("警告: 写入 pid 文件 %s 失败: %v", pidFile, err)
		}
	}

	srv := &http.Server{
		Handler:           proxy.NewProxy(cfg, lg, proxy.WithStats(rec), proxy.WithDashboard(dash), proxy.WithConfigHolder(holder), proxy.WithKeys(ks)),
		ReadHeaderTimeout: 15 * time.Second,
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		if pidFile != "" {
			daemon.RemovePIDFileIfMatches(pidFile, myPID)
		}
		if rec != nil {
			rec.Close()
		}
		lg.Close()
		return fmt.Errorf("监听 %s 失败: %w", cfg.Listen, err)
	}

	s.mu.Lock()
	s.holder = holder
	s.dash = dash
	s.server = srv
	s.lg = lg
	s.rec = rec
	s.pidFile = pidFile
	s.myPID = myPID
	s.listen = cfg.Listen
	s.mu.Unlock()

	s.logStartup(lg, cfg)
	if devmode.Enabled {
		lg.Printf("开发模式：监听 %s（已忽略配置里的 listen），不限制多实例；可用 %s 换端口",
			cfg.Listen, devmode.EnvListen)
	}
	switch {
	case !cfg.RequireKeyEnabled():
		lg.Printf("访问凭证 %s（强制校验已在配置中关闭，模型调用不校验）", ks.Path())
	case ks.Enforced():
		lg.Printf("访问凭证 %s（已开启强制校验）", ks.Path())
	default:
		lg.Printf("访问凭证 %s（尚未创建凭证，强制校验暂不生效）", ks.Path())
	}

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			lg.Printf("代理服务异常退出: %v", err)
			s.requestQuit()
		}
	}()
	return nil
}

// Stop 停止代理并清理资源。
func (s *service) Stop() {
	s.mu.Lock()
	srv := s.server
	lg := s.lg
	rec := s.rec
	pidFile := s.pidFile
	myPID := s.myPID
	s.server = nil
	s.mu.Unlock()

	if pidFile != "" {
		daemon.RemovePIDFileIfMatches(pidFile, myPID)
	}
	// 先关统计记录器：它会给所有订阅者（SSE 长连接、面板转发）发「结束」信号，
	// 否则 server.Shutdown 要等 SSE 连接自然断开，直到 3 秒超时才返回。
	if rec != nil {
		rec.Close()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
	if lg != nil {
		lg.Close()
	}
}

// requestQuit 请求主循环退出（托盘退出 / 面板退出 / 服务异常）。
func (s *service) requestQuit() {
	s.quitOnce.Do(func() {
		close(s.quitCh)
	})
}

func (s *service) BaseURL() string {
	s.mu.Lock()
	listen := s.listen
	s.mu.Unlock()
	return tray.BaseURL(listen)
}

func (s *service) DashboardURL() string {
	s.mu.Lock()
	listen := s.listen
	s.mu.Unlock()
	return tray.DashboardURL(listen, web.Prefix)
}

func (s *service) logf(format string, args ...any) {
	s.mu.Lock()
	lg := s.lg
	s.mu.Unlock()
	if lg != nil {
		lg.Printf(format, args...)
	}
}

func (s *service) startTray() {
	if !tray.Enabled() {
		return
	}
	cfgPath := s.cfgPath
	go tray.Run(tray.Options{
		Tooltip: windowTitle(s.opts.Version) + " · " + s.listen,
		CfgPath: cfgPath,
		OnOpenPanel: func() {
			if err := launchPanel(cfgPath, s.BaseURL()); err != nil {
				s.logf("打开面板窗口失败: %v", err)
			}
		},
		DashboardURL: func() string {
			return s.DashboardURL()
		},
		OnExit: func() {
			s.requestQuit()
		},
	})
}

// Run 运行桌面版：后台进程负责代理与托盘，面板窗口按需启动。
//
// 普通打开（双击 / 终端 run）在后台进程就绪后拉起面板窗口；
// 仅 daemon.Start / 开机自启（DaemonEnvKey 且非 GUI 双击）只驻留托盘，不加载 WebView。
// 再次双击 exe 时通过 pid 文件发现已有实例，直接打开面板窗口。
func Run(cfgPath string, guiLaunch bool, opts Options) error {
	// Wails 生成绑定时会运行带 bindings 标签的临时二进制，只走 wails.Run，不加载配置。
	if opts.BindingsBuild || os.Getenv(panelEnvKey) == "1" {
		if opts.RunPanel == nil {
			return fmt.Errorf("桌面面板不可用")
		}
		return opts.RunPanel(cfgPath)
	}
	daemonOnly := os.Getenv(logx.DaemonEnvKey) == "1" && !guiLaunch

	if !devmode.Enabled {
		if info, ok := daemon.LivingInstance(cfgPath); ok && info.PID != os.Getpid() {
			if guiLaunch {
				return openPanelAgainst(cfgPath)
			}
			return fmt.Errorf("%s 已在运行 (PID %d)。若看不到窗口，请点托盘图标或先执行 stop 再打开", brand.Name, info.PID)
		}
	}
	return startService(cfgPath, !daemonOnly, guiLaunch, opts)
}

// openPanelAgainst 针对已在运行的实例打开面板窗口。
func openPanelAgainst(cfgPath string) error {
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	return launchPanel(cfgPath, tray.BaseURL(cfg.Listen))
}

// startService 在当前进程运行后台服务与托盘，并按需拉起面板窗口。
func startService(cfgPath string, showPanel, guiLaunch bool, opts Options) error {
	s := newService(cfgPath, opts)
	if err := s.Start(); err != nil {
		if guiLaunch {
			winfocus.ShowError(windowTitle(opts.Version), err.Error())
		}
		return err
	}
	defer s.Stop()

	s.startTray()
	if showPanel {
		if err := launchPanel(cfgPath, s.BaseURL()); err != nil {
			s.logf("启动面板窗口失败: %v", err)
			if guiLaunch {
				winfocus.ShowError(windowTitle(opts.Version), "启动面板窗口失败: "+err.Error())
			}
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	select {
	case <-s.quitCh:
	case <-sigCh:
	}
	// 后台退出时一并关闭面板窗口；面板的健康检查也会兜底自行退出。
	winfocus.CloseWindow(windowTitle(opts.Version))
	return nil
}

func (s *service) logStartup(lg *logx.Logger, cfg *config.Config) {
	lg.Printf("%s 启动 | 监听 %s | 配置 %s", brand.Name, cfg.Listen, s.cfgPath)
	lg.Printf("调用记录 %s | 统计面板 http://%s%s", cfg.StatsFile, cfg.Listen, web.Prefix)
	lg.Printf("运行日志 %s | 保留 %s | 调用记录保留 %s | 调用详情保留 %s",
		cfg.LogFile, retentionLabel(cfg.RetentionDays()), retentionLabel(cfg.CallRecordRetentionDays()),
		retentionLabel(cfg.CallPayloadRetentionDays()))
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
}

// windowTitle 返回主窗口标题，带构建版本号（开发模式另加后缀）。
func windowTitle(version string) string {
	return devmode.WindowTitle(version)
}

// retentionLabel 把保留天数转成日志里的可读文案。
func retentionLabel(days int) string {
	if days <= 0 {
		return "永久"
	}
	return fmt.Sprintf("%d 天", days)
}
