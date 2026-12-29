package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"ccproxy/internal/appinfo"
	"ccproxy/internal/brand"
	"ccproxy/internal/config"
	"ccproxy/internal/devmode"
	"ccproxy/internal/tray"
	"ccproxy/internal/web"
	"ccproxy/internal/winfocus"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 是 Wails 面板窗口进程：只负责展示面板与窗口生命周期。
//
// 代理、统计库、托盘都在独立的后台进程中，本进程不启动 HTTP 服务；
// 面板的 /dashboard/api 请求由 AssetServer 中间件转发到后台进程。
// 窗口关闭即退出本进程，WebView 随之销毁，托盘模式下不需要保留 WebView。
type App struct {
	ctxMu   sync.RWMutex
	ctx     context.Context
	cancel  context.CancelFunc
	baseURL string
}

// NewApp 创建面板窗口实例，baseURL 指向后台代理进程（如 http://127.0.0.1:4169）。
func NewApp(baseURL string) *App {
	return &App{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/")}
}

const eventShowPanel = "fireneb:show-panel"

// eventStatsUpdated 在统计库有新记录时抛给前端，前端收到后重新拉取数据。
const eventStatsUpdated = "fireneb:stats-updated"

// startup 在 Wails 启动时连接后台进程的事件流。
func (a *App) startup(ctx context.Context) {
	a.setCtx(ctx)
	runCtx, cancel := context.WithCancel(ctx)
	a.ctxMu.Lock()
	a.cancel = cancel
	a.ctxMu.Unlock()

	// 托盘或二次启动都在别的线程回调，统一抛事件到主循环再显窗。
	runtime.EventsOn(ctx, eventShowPanel, func(_ ...interface{}) {
		a.showPanelNow()
	})
	if a.baseURL == "" {
		return
	}
	go a.relayStats(runCtx)
	go a.watchBackend(runCtx)
}

// domReady 页面就绪后记录上下文。
func (a *App) domReady(ctx context.Context) {
	a.setCtx(ctx)
}

// shutdown 取消后台事件订阅。
func (a *App) shutdown(_ context.Context) {
	a.ctxMu.Lock()
	cancel := a.cancel
	a.cancel = nil
	a.ctx = nil
	a.ctxMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// beforeClose 关闭窗口即退出面板进程（WebView 随之停止），不隐藏保留。
func (a *App) beforeClose(_ context.Context) (prevent bool) {
	return false
}

// setCtx 记录 Wails 上下文。startup / domReady 在 Wails 线程回调，
// 推送 goroutine 会并发读取，所以统一加锁。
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

// GetAbout 返回产品名与构建版本（与 GET /dashboard/api/about 一致）。
func (a *App) GetAbout() web.AboutInfo {
	return appinfo.About(versionString(), releaseDateString())
}

// OpenDevTools 打开 WebView2 开发者工具（构建需带 devtools，见 wails build -devtools）。
func (a *App) OpenDevTools() error {
	return winfocus.OpenDevTools(windowTitle())
}

// QuitApp 供前端「退出」按钮调用：通知后台进程退出，再关闭面板窗口。
func (a *App) QuitApp() {
	if a.baseURL != "" {
		req, err := http.NewRequest(http.MethodPost, a.baseURL+"/dashboard/api/quit", nil)
		if err == nil {
			req.Header.Set(web.PanelQuitHeader, "1")
			client := &http.Client{Timeout: 800 * time.Millisecond}
			if res, err := client.Do(req); err == nil {
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
			}
		}
	}
	if ctx := a.getCtx(); ctx != nil {
		runtime.Quit(ctx)
	}
}

// windowTitle 返回主窗口标题，带构建版本号（开发模式另加后缀）。
func windowTitle() string {
	return devmode.WindowTitle(versionString())
}

// ShowPanel 显示并聚焦面板窗口（二次启动调用）。
// 通过事件抛到 Wails 主循环，避免回调线程直接调 Window API 无效。
func (a *App) ShowPanel() {
	ctx := a.getCtx()
	if ctx == nil {
		return
	}
	runtime.EventsEmit(ctx, eventShowPanel)
}

func (a *App) showPanelNow() {
	ctx := a.getCtx()
	if ctx == nil {
		return
	}
	runtime.WindowShow(ctx)
	runtime.WindowUnminimise(ctx)
	winfocus.BringMainWindowToFront(windowTitle())
}

// emitStatsUpdated 把更新事件发给前端。未就绪时静默忽略。
func (a *App) emitStatsUpdated() {
	ctx := a.getCtx()
	if ctx == nil {
		return
	}
	runtime.EventsEmit(ctx, eventStatsUpdated)
}

// relayStats 订阅后台进程的 SSE 流，再通过 Wails 事件推给前端。
//
// Wails 内嵌窗口的 AssetServer 会缓冲整个响应，前端无法直接走 SSE；
// 由面板进程在 Go 侧消费 SSE 再发事件，保证托盘后台进程与界面解耦。
func (a *App) relayStats(ctx context.Context) {
	url := a.baseURL + "/dashboard/api/stream"
	client := &http.Client{}
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return
		}
		res, err := client.Do(req)
		if err != nil {
			if !sleepContext(ctx, time.Second) {
				return
			}
			continue
		}
		if res.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if !sleepContext(ctx, time.Second) {
				return
			}
			continue
		}
		// 连接建立即刷新一次，避免首屏与后台状态错位。
		a.emitStatsUpdated()
		scanner := bufio.NewScanner(res.Body)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "event: stats") {
				a.emitStatsUpdated()
			}
		}
		_ = res.Body.Close()
		if !sleepContext(ctx, time.Second) {
			return
		}
	}
}

// watchBackend 监控后台进程是否仍存活；连续失联后关闭面板窗口。
// 例如命令行 stop / 进程被结束时，面板不会留下无法操作的空窗口。
func (a *App) watchBackend(ctx context.Context) {
	client := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		healthy := false
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/dashboard/api/health", nil)
		if err == nil {
			if res, err := client.Do(req); err == nil {
				healthy = res.StatusCode == http.StatusOK
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
			}
		}
		if healthy {
			failures = 0
			continue
		}
		if ctx.Err() != nil {
			return
		}
		failures++
		if failures >= 3 {
			if c := a.getCtx(); c != nil {
				runtime.Quit(c)
			}
			return
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// assetMiddleware 把 /dashboard/api/* 转发到后台代理进程，其余走前端静态资源。
func (a *App) assetMiddleware(next http.Handler) http.Handler {
	var proxy *httputil.ReverseProxy
	if target, err := url.Parse(a.baseURL); err == nil && target.Scheme != "" && target.Host != "" {
		proxy = &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(target)
				pr.Out.Host = target.Host
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusBadGateway)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "代理服务不可用: " + err.Error()})
			},
		}
	}
	apiPrefix := web.Prefix + "api/"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if proxy != nil && strings.HasPrefix(r.URL.Path, apiPrefix) {
			proxy.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// runPanel 以 Wails 面板窗口进程运行（由后台进程按需拉起）。
func runPanel(cfgPath string) error {
	baseURL := strings.TrimSpace(os.Getenv(panelURLEnv))
	if baseURL == "" {
		if cfg, err := config.LoadConfig(cfgPath); err == nil {
			baseURL = tray.BaseURL(cfg.Listen)
		}
	}
	app := NewApp(baseURL)

	var singleInstance *options.SingleInstanceLock
	if !devmode.Enabled {
		singleInstance = &options.SingleInstanceLock{
			// 固定 ID：再次双击 exe / 托盘菜单打开面板时唤起已有窗口。
			UniqueId: brand.AutostartKey,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowPanel()
			},
		}
	}

	return wails.Run(&options.App{
		Title:                    windowTitle(),
		Width:                    960,
		Height:                   600,
		MinWidth:                 760,
		MinHeight:                480,
		HideWindowOnClose:        false,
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
