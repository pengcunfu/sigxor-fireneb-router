package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"ccproxy/internal/appinfo"
	"ccproxy/internal/brand"
	"ccproxy/internal/config"
	"ccproxy/internal/daemon"
	"ccproxy/internal/devmode"
	"ccproxy/internal/keys"
	"ccproxy/internal/logx"
	"ccproxy/internal/proxy"
	"ccproxy/internal/stats"
	"ccproxy/internal/tray"
	"ccproxy/internal/web"
	"ccproxy/internal/winfocus"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 是 Wails 应用：托管本地代理、统计面板与托盘。
type App struct {
	ctxMu sync.RWMutex
	ctx   context.Context

	cfgPath     string
	startHidden bool
	showOnReady bool

	mu           sync.Mutex
	holder       *config.ConfigHolder
	dash         http.Handler
	server       *http.Server
	lg           *logx.Logger
	rec          *stats.StatsRecorder
	pidFile      string
	myPID        int
	errCh        chan error
	quitting     bool
	windowPlaced bool
}

// NewApp 创建应用实例。
func NewApp(cfgPath string, startHidden, showOnReady bool) *App {
	return &App{
		cfgPath:     cfgPath,
		startHidden: startHidden,
		showOnReady: showOnReady,
		errCh:       make(chan error, 1),
	}
}

const eventShowPanel = "fireneb:show-panel"

// eventStatsUpdated 在统计库有新记录时抛给前端，前端收到后重新拉取数据。
const eventStatsUpdated = "fireneb:stats-updated"

// watchStats 订阅统计写入，把「数据已更新」事件节流后推给桌面窗口。
//
// 事件本身不带数据：前端拿到后按自己当前的筛选条件重新请求 /dashboard/api/stats，
// 这样推送与查询参数解耦，也不必把聚合结果序列化一遍。
func (a *App) watchStats(rec *stats.StatsRecorder) {
	if rec == nil {
		return
	}
	events, cancel := rec.Subscribe()
	go func() {
		defer cancel()
		// 节流而不是去抖：首次写入后 300ms 推一次，期间再来的写入合并到下一次。
		// 用去抖的话持续流量下事件会一直被推迟，面板反而收不到更新。
		const interval = 300 * time.Millisecond
		var pending <-chan time.Time
		for {
			select {
			case _, ok := <-events:
				if !ok {
					return
				}
				if pending == nil {
					pending = time.After(interval)
				}
			case <-pending:
				pending = nil
				a.emitStatsUpdated()
			}
		}
	}()
}

// emitStatsUpdated 把更新事件发给前端。未就绪时静默忽略。
func (a *App) emitStatsUpdated() {
	ctx := a.getCtx()
	if ctx == nil {
		return
	}
	runtime.EventsEmit(ctx, eventStatsUpdated)
}

// setCtx 记录 Wails 上下文。startup / domReady 在 Wails 线程回调，
// 而推送 goroutine 会并发读取，所以统一加锁。
func (a *App) setCtx(ctx context.Context) {
	a.ctxMu.Lock()
	a.ctx = ctx
	a.ctxMu.Unlock()
}

// getCtx 返回 Wails 上下文，可能为 nil（尚未启动或已退出）。
func (a *App) getCtx() context.Context {
	a.ctxMu.RLock()
	defer a.ctxMu.RUnlock()
	return a.ctx
}

// startup 在 Wails 启动时拉起代理与托盘。
func (a *App) startup(ctx context.Context) {
	a.setCtx(ctx)
	// 托盘 / 任务栏二次启动都在别的线程回调里，统一抛事件到主循环再显窗。
	runtime.EventsOn(ctx, eventShowPanel, func(_ ...interface{}) {
		a.showPanelNow()
	})
	if err := a.startProxy(); err != nil {
		runtime.LogError(ctx, err.Error())
		_, _ = runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
			Type:    runtime.ErrorDialog,
			Title:   brand.Name,
			Message: err.Error(),
		})
		runtime.Quit(ctx)
		return
	}
	a.startTray()
	if a.showOnReady {
		a.ShowPanel()
	}
}

// domReady 页面就绪后再亮一次窗口，避免启动瞬间被挡住。
func (a *App) domReady(ctx context.Context) {
	a.setCtx(ctx)
	if a.showOnReady {
		a.ShowPanel()
	}
}

// shutdown 停止代理并清理资源。
func (a *App) shutdown(_ context.Context) {
	a.stopProxy()
}

// beforeClose 点窗口关闭时隐藏到后台；真正退出使用侧边栏「退出」按钮。
// 非 Windows 平台没有托盘，隐藏后可从应用菜单再次启动唤回窗口（单实例锁）。
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	quit := a.quitting
	a.mu.Unlock()
	if quit {
		return false
	}
	runtime.WindowHide(ctx)
	return true
}

// QuitApp 供前端「退出」按钮调用：标记退出并关闭应用。
func (a *App) QuitApp() {
	a.requestQuit()
}

// requestQuit 标记退出并关闭 Wails（供托盘菜单调用）。
func (a *App) requestQuit() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	ctx := a.getCtx()
	if ctx != nil {
		runtime.Quit(ctx)
	}
}

// OpenDevTools 打开 WebView2 开发者工具（构建需带 devtools，见 wails build -devtools）。
// GetAbout 返回产品名与构建版本（与 GET /dashboard/api/about 一致）。
func (a *App) GetAbout() web.AboutInfo {
	return appinfo.About(versionString(), releaseDateString())
}

func (a *App) OpenDevTools() error {
	return winfocus.OpenDevTools(windowTitle())
}

// windowTitle 返回主窗口标题，带构建版本号（开发模式另加后缀）。
func windowTitle() string {
	return devmode.WindowTitle(versionString())
}

// ShowPanel 显示并聚焦主窗口（托盘单击 / 任务栏 Dock 二次启动调用）。
// 通过事件抛到 Wails 主循环，避免托盘 OS 线程直接调 Window API 无效。
func (a *App) ShowPanel() {
	ctx := a.getCtx()
	if ctx == nil {
		a.showPanelNow()
		return
	}
	runtime.EventsEmit(ctx, eventShowPanel)
}

func (a *App) ensureWindowCentered() {
	a.mu.Lock()
	if a.windowPlaced {
		a.mu.Unlock()
		return
	}
	a.windowPlaced = true
	a.mu.Unlock()
	if ctx := a.getCtx(); ctx != nil {
		runtime.WindowCenter(ctx)
	}
}

func (a *App) showPanelNow() {
	a.ensureWindowCentered()
	if ctx := a.getCtx(); ctx != nil {
		runtime.WindowShow(ctx)
		runtime.WindowUnminimise(ctx)
	}
	winfocus.BringMainWindowToFront(windowTitle())
}

// DashboardHandler 返回挂到 AssetServer 的面板 handler（含 /dashboard/api）。
func (a *App) DashboardHandler() http.Handler {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dash
}

func (a *App) startProxy() error {
	// 已有存活实例时不抢端口：由单实例锁唤起对方窗口；这里直接失败提示。
	// 开发模式不做单实例限制，允许与正式版及多个开发实例同时运行。
	if !devmode.Enabled {
		if info, ok := daemon.LivingInstance(a.cfgPath); ok && info.PID != os.Getpid() {
			return fmt.Errorf("%s 已在运行 (PID %d)。若看不到窗口，请点托盘图标或先执行 stop 再打开", brand.Name, info.PID)
		}
	}

	cfg, err := config.LoadConfig(a.cfgPath)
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
	ks, err := keys.Load(keys.PathForConfig(a.cfgPath))
	if err != nil {
		return err
	}

	holder := config.NewConfigHolder(a.cfgPath, cfg)
	dash, err := web.NewHandler(cfg.StatsFile,
		web.WithConfig(holder),
		web.WithAbout(appinfo.About(versionString(), releaseDateString())),
		web.WithChangelog(changelogMarkdown),
		web.WithNotice(noticeText),
		web.WithAutostart(a.cfgPath),
		web.WithRecorder(rec),
		web.WithKeys(ks),
	)
	if err != nil {
		lg.Printf("警告: 初始化统计面板失败: %v", err)
	}

	// 有新调用记录时推给桌面窗口：Wails 内嵌窗口的 AssetServer 会缓冲整个响应，
	// SSE 达不到实时效果，改为把事件抛到前端，前端收到后重新拉取统计。
	a.watchStats(rec)

	// 开发模式不读写 pid 文件：既不做实例判断，也不覆盖正式版的 pid。
	pidFile := ""
	myPID := os.Getpid()
	if !devmode.Enabled {
		pidFile = daemon.PIDFilePath(a.cfgPath)
		_ = os.Remove(daemon.ResolvePIDFile(a.cfgPath))
		daemon.RemoveLegacyPIDFiles(a.cfgPath)
		if err := daemon.WritePIDFile(pidFile, myPID); err != nil {
			lg.Printf("警告: 写入 pid 文件 %s 失败: %v", pidFile, err)
		}
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           proxy.NewProxy(cfg, lg, proxy.WithStats(rec), proxy.WithDashboard(dash), proxy.WithConfigHolder(holder), proxy.WithKeys(ks)),
		ReadHeaderTimeout: 15 * time.Second,
	}

	a.logStartup(lg, cfg)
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

	a.mu.Lock()
	a.holder = holder
	a.dash = dash
	a.server = srv
	a.lg = lg
	a.rec = rec
	a.pidFile = pidFile
	a.myPID = myPID
	a.mu.Unlock()

	go func() {
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.errCh <- err
			return
		}
		a.errCh <- nil
	}()
	return nil
}

func (a *App) stopProxy() {
	a.mu.Lock()
	srv := a.server
	lg := a.lg
	rec := a.rec
	pidFile := a.pidFile
	myPID := a.myPID
	a.server = nil
	a.mu.Unlock()

	if pidFile != "" {
		daemon.RemovePIDFileIfMatches(pidFile, myPID)
	}
	// 先关统计记录器：它会给所有订阅者（SSE 长连接、Wails 推送）发「结束」信号，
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

func (a *App) startTray() {
	if !tray.Enabled() {
		return
	}
	listen := ""
	a.mu.Lock()
	if a.holder != nil {
		if c := a.holder.Get(); c != nil {
			listen = c.Listen
		}
	}
	cfgPath := a.cfgPath
	a.mu.Unlock()

	go tray.Run(tray.Options{
		Tooltip: windowTitle() + " · " + listen,
		CfgPath: cfgPath,
		OnOpenPanel: func() {
			a.ShowPanel()
		},
		DashboardURL: func() string {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.holder != nil {
				if c := a.holder.Get(); c != nil && c.Listen != "" {
					return tray.DashboardURL(c.Listen, web.Prefix)
				}
			}
			return tray.DashboardURL(listen, web.Prefix)
		},
		OnExit: func() {
			a.requestQuit()
		},
	})
}

// retentionLabel 把保留天数转成日志里的可读文案。
func retentionLabel(days int) string {
	if days <= 0 {
		return "永久"
	}
	return fmt.Sprintf("%d 天", days)
}

// statsRetentionLabel 把调用记录保留天数转成日志文案（0 表示永久）。
func statsRetentionLabel(days int) string {
	if days <= 0 {
		return "永久"
	}
	return fmt.Sprintf("%d 天", days)
}

func (a *App) logStartup(lg *logx.Logger, cfg *config.Config) {
	lg.Printf("%s 启动 | 监听 %s | 配置 %s", brand.Name, cfg.Listen, a.cfgPath)
	lg.Printf("调用记录 %s | 统计面板 http://%s%s", cfg.StatsFile, cfg.Listen, web.Prefix)
	lg.Printf("运行日志 %s | 保留 %s | 调用记录保留 %s | 调用详情保留 %s",
		cfg.LogFile, retentionLabel(cfg.RetentionDays()), statsRetentionLabel(cfg.CallRecordRetentionDays()),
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

// assetMiddleware 把 /dashboard/* 交给面板 handler，其余走前端静态资源。
func (a *App) assetMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if web.HandlesPath(r.URL.Path) {
			if h := a.DashboardHandler(); h != nil {
				// Wails 会把进程内请求的 RemoteAddr 伪造成 192.0.2.1，
				// 这里显式打标，面板才能放行切换模型、保存配置。
				h.ServeHTTP(w, r.WithContext(web.WithLocalRequest(r.Context())))
				return
			}
			http.Error(w, "dashboard unavailable", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// runDesktop 以 Wails 桌面应用方式运行代理（由 CLI 的 run 命令调用）。
//
// 普通打开（双击 / 终端 run）一律显示桌面窗口。
// 仅 daemon.Start / 开机自启（DaemonEnvKey 且非 GUI 双击）才静默托盘。
// 二次启动走单实例锁，唤起已有窗口，不再打开浏览器；
// 开发模式（wails dev）不启用单实例锁，窗口标题加「开发模式」后缀以便区分。
func runDesktop(cfgPath string, guiLaunch bool) error {
	daemonOnly := os.Getenv(logx.DaemonEnvKey) == "1" && !guiLaunch
	startHidden := daemonOnly
	showOnReady := !daemonOnly

	app := NewApp(cfgPath, startHidden, showOnReady)

	var singleInstance *options.SingleInstanceLock
	if !devmode.Enabled {
		singleInstance = &options.SingleInstanceLock{
			// 固定 ID：任务栏 / Dock 钉住的图标再次单击走二次启动，唤起已有窗口。
			UniqueId: brand.AutostartKey,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowPanel()
			},
		}
	}

	err := wails.Run(&options.App{
		Title:                    windowTitle(),
		Width:                    960,
		Height:                   600,
		MinWidth:                 760,
		MinHeight:                480,
		StartHidden:              startHidden,
		HideWindowOnClose:        true,
		EnableDefaultContextMenu: false,
		BackgroundColour:         &options.RGBA{R: 243, G: 244, B: 246, A: 255},
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: app.assetMiddleware,
		},
		OnStartup:          app.startup,
		OnDomReady:         app.domReady,
		OnShutdown:         app.shutdown,
		OnBeforeClose:      app.beforeClose,
		Bind:               []interface{}{app},
		SingleInstanceLock: singleInstance,
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisablePinchZoom:     true,
		},
	})
	return err
}
