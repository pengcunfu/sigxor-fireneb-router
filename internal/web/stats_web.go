package web

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"ccproxy/internal/brand"
	"ccproxy/internal/config"
	"ccproxy/internal/daemon"
	"ccproxy/internal/keys"
	"ccproxy/internal/pricing"
	"ccproxy/internal/reveal"
	"ccproxy/internal/stats"
)

// AboutInfo 是「关于 / 版本」面板展示用的构建信息。
type AboutInfo struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	ReleaseDate string `json:"release_date,omitempty"`
	Tagline     string `json:"tagline"`
	Website     string `json:"website,omitempty"`
	Email       string `json:"email,omitempty"`
}

// Prefix 是统计面板在代理上的挂载前缀。
const Prefix = "/dashboard/"

// PanelQuitHeader 是桌面面板窗口请求关闭后台进程时携带的标记头。
// 自定义请求头会触发跨域预检，避免网页用简单请求误触退出。
const PanelQuitHeader = "X-Fireneb-Panel"

// legacyPrefix 是旧面板前缀，访问时 301 到 Prefix。
const legacyPrefix = "/_ccproxy"

//go:embed assets/index.html
var assetsFS embed.FS

// HandlesPath 判断请求是否属于统计面板（不含根路径与旧前缀跳转）。
func HandlesPath(path string) bool {
	return path == strings.TrimSuffix(Prefix, "/") || strings.HasPrefix(path, Prefix)
}

// MaybeRedirect 处理根路径跳转到面板，以及旧 /_ccproxy 前缀的永久重定向。
// 返回 true 表示已经写完响应，调用方不要再继续处理。
func MaybeRedirect(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path == "" || path == "/" {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, Prefix, http.StatusFound)
			return true
		}
		return false
	}
	if path == legacyPrefix || strings.HasPrefix(path, legacyPrefix+"/") {
		rest := strings.TrimPrefix(path, legacyPrefix)
		if rest == "" {
			rest = "/"
		}
		target := strings.TrimSuffix(Prefix, "/") + rest
		if q := r.URL.RawQuery; q != "" {
			target += "?" + q
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return true
	}
	return false
}

// dashOption 用于给统计面板注入可选能力。
type dashOption func(*dashOptions)

// dashOptions 汇总统计面板的可选项。
type dashOptions struct {
	holder       *config.ConfigHolder
	about        AboutInfo
	autostartCfg string
	recorder     *stats.StatsRecorder
	// keys 是访问凭证集合；未注入时凭证页只展示不可用状态。
	keys *keys.Store
	// reveal 在文件管理器中定位配置文件；未注入时用 internal/reveal 的平台实现。
	reveal func(path string) error
	// statsPathFallback 是 NewHandler 传入的统计库路径，配置读不到时使用。
	statsPathFallback string

	// page 是内置的提示页，未注入前端产物时使用。
	page []byte
	// static 是注入的面板前端构建产物（Vite dist）；为 nil 时使用提示页。
	static fs.FS
	// adminToken 非空时保护面板数据接口，供 Web 远程部署使用。
	adminToken string
	// changelog 是随二进制内嵌的更新日志原文（Markdown）。
	changelog string
	// notice 是随二进制内嵌的版权与第三方组件声明原文。
	notice string
	// quit 由桌面后台进程注入，供面板窗口的「退出」按钮请求整体退出。
	quit func()

	// aggMu 缓存最近的聚合结果：同一份数据反复刷新时直接命中，不必重扫统计库。
	// 原始记录与历史汇总都由 stats.QueryStats 流式读取，不在进程里常驻全量记录。
	aggMu    sync.Mutex
	aggKey   string
	aggStats stats.Stats
	aggValid bool
}

// WithConfig 让面板能读写模型选择与完整配置。
func WithConfig(h *config.ConfigHolder) dashOption {
	return func(o *dashOptions) { o.holder = h }
}

// WithRecorder 让面板能在有新调用记录时主动推送到前端（SSE）。
// 未注入时前端退回轮询。
func WithRecorder(rec *stats.StatsRecorder) dashOption {
	return func(o *dashOptions) { o.recorder = rec }
}

// WithAbout 注入版本号等产品信息；未设置时 version 为 dev。
func WithAbout(info AboutInfo) dashOption {
	return func(o *dashOptions) { o.about = info }
}

// WithChangelog 注入更新日志原文（Markdown），供「关于」页展示。
func WithChangelog(text string) dashOption {
	return func(o *dashOptions) { o.changelog = text }
}

// WithNotice 注入版权与第三方组件声明原文，首次进入面板时弹窗展示。
func WithNotice(text string) dashOption {
	return func(o *dashOptions) { o.notice = text }
}

// WithAutostart 让面板能查看并切换当前用户的开机自启。
// cfgPath 会写进自启命令，供登录后以同一份配置后台启动；为空时面板视为不支持。
func WithAutostart(cfgPath string) dashOption {
	return func(o *dashOptions) { o.autostartCfg = cfgPath }
}

// WithKeys 让面板管理访问凭证。
func WithKeys(ks *keys.Store) dashOption {
	return func(o *dashOptions) { o.keys = ks }
}

// WithQuit 注入桌面版「退出」回调：面板窗口请求后台代理进程整体退出。
// 未注入（serve / web 模式）时不注册退出口，避免远程误关服务。
func WithQuit(fn func()) dashOption {
	return func(o *dashOptions) { o.quit = fn }
}

// WithReveal 替换「在文件管理器中定位配置文件」的实现。
// 未注入时用 internal/reveal；测试里注入桩函数，避免真的弹出资源管理器。
func WithReveal(fn func(path string) error) dashOption {
	return func(o *dashOptions) {
		if fn != nil {
			o.reveal = fn
		}
	}
}

// NewHandler 返回统计面板的 HTTP handler。
//
// statsPath 是统计库路径（SQLite）；每次请求查库，与 log_file 无关。
func NewHandler(statsPath string, opts ...dashOption) (http.Handler, error) {
	page, err := assetsFS.ReadFile("assets/index.html")
	if err != nil {
		return nil, fmt.Errorf("读取面板页面失败: %w", err)
	}

	var o dashOptions
	o.statsPathFallback = statsPath
	o.page = page
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /dashboard/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// 桌面面板窗口的「退出」按钮：仅允许本机并携带面板标记头的请求。
	mux.HandleFunc("POST /dashboard/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if o.quit == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "接口不存在"})
			return
		}
		if !isLoopbackRequest(r) || r.Header.Get(PanelQuitHeader) != "1" {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "仅允许本机面板窗口调用"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		go func() {
			// 稍等响应写完再关服务，避免面板收到连接重置。
			time.Sleep(30 * time.Millisecond)
			o.quit()
		}()
	})

	// 会话：前端据此判断是否需要先输入管理令牌。
	mux.HandleFunc("GET /dashboard/api/session", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, o.sessionState(r))
	})

	mux.HandleFunc("GET /dashboard/api/about", func(w http.ResponseWriter, r *http.Request) {
		info := o.about
		if info.Name == "" {
			info.Name = brand.Name
		}
		if info.Version == "" {
			info.Version = "dev"
		}
		if info.Tagline == "" {
			info.Tagline = "本地多协议代理"
		}
		if info.Website == "" {
			info.Website = brand.Website
		}
		if info.Email == "" {
			info.Email = brand.Email
		}
		writeJSON(w, http.StatusOK, info)
	})

	// 更新日志随二进制内嵌，前端「关于」页直接展示，不再依赖仓库文件。
	mux.HandleFunc("GET /dashboard/api/changelog", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"markdown": o.changelog})
	})

	// 声明随二进制内嵌，首次进入面板时弹窗展示，不依赖可执行文件旁的 NOTICE 文件。
	mux.HandleFunc("GET /dashboard/api/notice", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"text": o.notice})
	})

	mux.HandleFunc("GET /dashboard/api/models", func(w http.ResponseWriter, r *http.Request) {
		cfg := o.currentConfig()
		if cfg == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		writeJSON(w, http.StatusOK, buildModelState(cfg))
	})

	mux.HandleFunc("POST /dashboard/api/model", func(w http.ResponseWriter, r *http.Request) {
		// 切换模型会改写 config.json，只允许本机操作。
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机切换模型"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		if err := o.holder.SetDefaultModel(body.Model); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, buildModelState(o.holder.Get()))
	})

	mux.HandleFunc("GET /dashboard/api/config", func(w http.ResponseWriter, r *http.Request) {
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		raw, err := o.holder.Raw()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取配置失败: " + err.Error()})
			return
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "解析配置失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, v)
	})

	mux.HandleFunc("PUT /dashboard/api/config", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改配置"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		restart, err := o.holder.Replace(body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"restart_required": restart,
			"models":           buildModelState(o.holder.Get()),
		})
	})

	// 计费规则独立存放在与 config.json 同目录的 pricing.json。
	mux.HandleFunc("GET /dashboard/api/pricing", func(w http.ResponseWriter, r *http.Request) {
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		raw, err := o.holder.PricingJSON()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取计费规则失败: " + err.Error()})
			return
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "解析计费规则失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, v)
	})

	mux.HandleFunc("PUT /dashboard/api/pricing", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改计费规则"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		if err := o.holder.ReplacePricing(body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"models": buildModelState(o.holder.Get()),
		})
	})

	mux.HandleFunc("POST /dashboard/api/pricing/reveal", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机打开计费规则位置"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		path := o.holder.PricingPath()
		if _, err := os.Stat(path); os.IsNotExist(err) {
			_ = os.WriteFile(path, []byte("{\n  \"rules\": []\n}\n"), 0o644)
		}
		fn := o.reveal
		if fn == nil {
			fn = reveal.InFolder
		}
		if err := fn(path); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "path": path})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
	})

	mux.HandleFunc("PUT /dashboard/api/model-pricing", func(w http.ResponseWriter, r *http.Request) {
		// 会改写 config.json，只允许本机操作。
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改模型计费规则"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		var body struct {
			Model   string `json:"model"`
			Pricing string `json:"pricing"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		if err := o.holder.SetModelPricing(body.Model, body.Pricing); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, buildModelState(o.holder.Get()))
	})

	mux.HandleFunc("POST /dashboard/api/config/reveal", func(w http.ResponseWriter, r *http.Request) {
		// 会在本机拉起文件管理器，只允许本机操作。
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机打开配置文件位置"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		path := o.holder.Path()
		fn := o.reveal
		if fn == nil {
			fn = reveal.InFolder
		}
		if err := fn(path); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "path": path})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
	})

	mux.HandleFunc("GET /dashboard/api/autostart", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, o.autostartState())
	})

	mux.HandleFunc("POST /dashboard/api/autostart", func(w http.ResponseWriter, r *http.Request) {
		// 会写当前用户注册表，只允许本机操作。
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改开机自启"})
			return
		}
		if !o.autostartAvailable() {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "当前平台或运行方式不支持开机自启"})
			return
		}
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		var err error
		if body.Enabled {
			err = daemon.Install(o.autostartCfg)
		} else {
			err = daemon.Uninstall(o.autostartCfg)
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, o.autostartState())
	})

	mux.HandleFunc("GET /dashboard/api/stats", func(w http.ResponseWriter, r *http.Request) {
		if _, err := stats.ParseRange(r.URL.Query().Get("since")); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, o.buildStats(r))
	})

	// 推送：有新调用记录时发一条 SSE 事件，前端收到后重新拉取 /stats。
	// Wails 内嵌窗口的 AssetServer 会缓冲整个响应，SSE 只对浏览器生效；
	// 桌面窗口改用 Wails 的 EventsEmit 事件（见 app.go）。
	mux.HandleFunc("GET /dashboard/api/stream", func(w http.ResponseWriter, r *http.Request) {
		if o.recorder == nil {
			writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "实时推送未启用"})
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "当前连接不支持流式响应"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no") // 关掉反向代理缓冲
		w.WriteHeader(http.StatusOK)

		// 先发一条 ready，让前端知道连接已建立，可停止轮询。
		_, _ = io.WriteString(w, "event: ready\ndata: {}\n\n")
		flusher.Flush()

		events, cancel := o.recorder.Subscribe()
		defer cancel()

		// 心跳：空闲时不发数据会让中间设备断开连接。
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case _, ok := <-events:
				if !ok {
					return
				}
				// 合并短时间内的多次写入，避免一次请求刷屏。
				select {
				case <-time.After(200 * time.Millisecond):
				case <-r.Context().Done():
					return
				}
				if _, err := io.WriteString(w, "event: stats\ndata: {}\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case <-ticker.C:
				if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})

	// Claude Code / Codex 配置文件读写与一键接入。
	registerAgentConfigRoutes(mux, &o)

	// 访问凭证管理与快速接入信息。
	registerKeyRoutes(mux, &o)

	mux.HandleFunc("GET /dashboard/api/calls", func(w http.ResponseWriter, r *http.Request) {
		rng, err := stats.ParseRange(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		filter, err := parseCallFilter(r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		offset := queryInt(r, "offset", 0)
		if offset < 0 {
			offset = 0
		}
		calls, total, err := stats.PageCallRecords(o.statsPath(), rng, filter, offset, queryInt(r, "limit", 100))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取调用记录失败: " + err.Error()})
			return
		}
		o.annotateCosts(calls)
		// with_total=1 时返回 {calls, total} 供分页组件使用；否则保持旧版数组响应。
		if r.URL.Query().Get("with_total") == "1" {
			writeJSON(w, http.StatusOK, map[string]any{"calls": calls, "total": total})
			return
		}
		writeJSON(w, http.StatusOK, calls)
	})

	// 调用筛选下拉框的可选值：按时间范围汇总记录里出现过的厂商、模型等。
	mux.HandleFunc("GET /dashboard/api/calls/facets", func(w http.ResponseWriter, r *http.Request) {
		rng, err := stats.ParseRange(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		facets, err := stats.QueryCallFacets(o.statsPath(), rng)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取筛选条件失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, facets)
	})

	// 单条调用的请求 / 响应详情。列表接口不带大字段，点开详情时才按 id 读取。
	mux.HandleFunc("GET /dashboard/api/call", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("id")), 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id 无效"})
			return
		}
		payload, found, err := stats.ReadCallPayload(o.statsPath(), id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取调用详情失败: " + err.Error()})
			return
		}
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "该调用没有详情记录（可能是旧数据或已超过详情保留期）"})
			return
		}
		writeJSON(w, http.StatusOK, payload)
	})

	mux.HandleFunc("GET /dashboard/", o.serveDashboard)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if MaybeRedirect(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
	})
	return o.guardAPI(handler), nil
}

// statsPath 返回当前生效的统计库路径：配置里写了 stats_file 就以它为准。
func (o *dashOptions) statsPath() string {
	if cfg := o.currentConfig(); cfg != nil && strings.TrimSpace(cfg.StatsFile) != "" {
		return cfg.StatsFile
	}
	return o.statsPathFallback
}

// buildStats 读取并聚合当前统计。since 参数由调用方校验后再调用。
//
// 聚合数据由 stats.QueryStats 从 SQLite 流式读取（原始记录 + 历史汇总），
// 结果按「路径 + 查询参数 + 写入版本 + 库签名 + 价格表 + 当天日期」缓存，
// 数据没变时重复刷新不再查库。
func (o *dashOptions) buildStats(r *http.Request) stats.Stats {
	cfg := o.currentConfig()
	path := o.statsPath()
	rng, _ := stats.ParseRange(r.URL.Query().Get("since"))
	top := queryInt(r, "top", 20)
	recent := queryInt(r, "recent", 50)

	var ver uint64
	if o.recorder != nil {
		ver = o.recorder.Version()
	}
	// 自然日范围（今天 / 昨天）的结果会随时间跨天变化，把当天日期并入缓存键，
	// 避免跨过零点后仍命中昨天的聚合结果。
	key := path + "|" + r.URL.Query().Get("since") + "|" + strconv.Itoa(top) + "|" + strconv.Itoa(recent) +
		"|" + strconv.FormatUint(ver, 10) + "|" + stats.StoreSignature(path) +
		"|" + pricingKey(cfg) +
		"|" + time.Now().Local().Format("2006-01-02")
	o.aggMu.Lock()
	if o.aggValid && o.aggKey == key {
		st := o.aggStats
		o.aggMu.Unlock()
		return st
	}
	o.aggMu.Unlock()

	st, err := stats.QueryStats(path, rng, recent, stats.WithCostFunc(pricing.Func(cfg)))
	if err != nil {
		// 库暂时读不到时保留上次结果，避免面板闪成空。
		o.aggMu.Lock()
		if o.aggValid {
			st = o.aggStats
		} else {
			st = stats.Stats{}
		}
		o.aggMu.Unlock()
	} else if top > 0 {
		st.ByProvider = stats.LimitBuckets(st.ByProvider, top)
		st.ByModel = stats.LimitBuckets(st.ByModel, top)
		st.ByProtocol = stats.LimitBuckets(st.ByProtocol, top)
		st.ByStatus = stats.LimitBuckets(st.ByStatus, top)
		st.ByWindow = stats.LimitBuckets(st.ByWindow, top)
	}

	o.aggMu.Lock()
	o.aggKey = key
	o.aggStats = st
	o.aggValid = true
	o.aggMu.Unlock()
	return st
}

// pricingKey 生成价格表与模型绑定关系的指纹，价格调整或模型改绑规则后让聚合缓存立即失效。
func pricingKey(cfg *config.Config) string {
	if cfg == nil || cfg.Pricing == nil {
		return ""
	}
	b, err := json.Marshal(cfg.Pricing)
	if err != nil {
		return fmt.Sprintf("%p", cfg.Pricing)
	}
	bindings := make(map[string]string, len(cfg.Models))
	for name, route := range cfg.Models {
		if route != nil && strings.TrimSpace(route.Pricing) != "" {
			bindings[name] = strings.TrimSpace(route.Pricing)
		}
	}
	bb, err := json.Marshal(bindings)
	if err != nil {
		return string(b)
	}
	return string(b) + "|" + string(bb)
}

// annotateCosts 给调用列表补上费用。RecentCalls 返回的是副本，可安全修改。
func (o *dashOptions) annotateCosts(calls []stats.CallRecord) {
	cfg := o.currentConfig()
	fn := pricing.Func(cfg)
	if fn == nil {
		return
	}
	for i := range calls {
		if cost, currency, ok := fn(&calls[i]); ok {
			calls[i].Cost = cost
			calls[i].Priced = true
			calls[i].Currency = currency
		}
	}
}

// writeJSON 输出 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// parseCallFilter 从查询参数读取调用筛选条件。
// 各字段为空表示不限制；状态与耗时格式非法时返回错误。
func parseCallFilter(r *http.Request) (stats.CallFilter, error) {
	q := r.URL.Query()
	f := stats.CallFilter{
		Status:   strings.TrimSpace(q.Get("status")),
		Provider: strings.TrimSpace(q.Get("provider")),
		Model:    strings.TrimSpace(q.Get("model")),
		Protocol: strings.TrimSpace(q.Get("protocol")),
		Window:   strings.TrimSpace(q.Get("window")),
		KeyName:  strings.TrimSpace(q.Get("key")),
		Query:    strings.TrimSpace(q.Get("q")),
	}
	if f.Status != "" {
		if code, err := strconv.Atoi(f.Status); err != nil {
			lower := strings.ToLower(f.Status)
			if lower != "ok" && lower != "fail" {
				return stats.CallFilter{}, fmt.Errorf("状态筛选无效: %q（支持 ok / fail 或状态码）", f.Status)
			}
		} else if code <= 0 {
			return stats.CallFilter{}, fmt.Errorf("状态筛选无效: %q", f.Status)
		}
	}
	if s := strings.TrimSpace(q.Get("min_latency_ms")); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return stats.CallFilter{}, fmt.Errorf("耗时筛选无效: %q", s)
		}
		f.MinLatencyMS = n
	}
	return f, nil
}

// queryInt 读取整数查询参数，缺省或非法时返回 def。
func queryInt(r *http.Request, name string, def int) int {
	s := strings.TrimSpace(r.URL.Query().Get(name))
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// config 返回当前生效的配置，没有配置时返回 nil。
func (o *dashOptions) currentConfig() *config.Config {
	if o.holder == nil {
		return nil
	}
	return o.holder.Get()
}

// autostartState 是设置页「开机自启」开关需要的状态。
type autostartState struct {
	Supported bool `json:"supported"`
	Enabled   bool `json:"enabled"`
}

// autostartAvailable 表示面板能否切换开机自启：平台支持且已注入配置路径。
func (o *dashOptions) autostartAvailable() bool {
	return daemon.AutostartSupported() && o.autostartCfg != ""
}

func (o *dashOptions) autostartState() autostartState {
	return autostartState{
		Supported: o.autostartAvailable(),
		Enabled:   o.autostartAvailable() && daemon.AutostartEnabled(),
	}
}

// modelInfo 是面板里可选的一个模型。
type modelInfo struct {
	Name          string   `json:"name"`
	Provider      string   `json:"provider"`
	UpstreamModel string   `json:"upstream_model,omitempty"`
	Protocols     []string `json:"protocols"`
	Pricing       string   `json:"pricing,omitempty"`
}

// windowInfo 是当前命中的时段。
type windowInfo struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Start    string `json:"start,omitempty"`
	End      string `json:"end,omitempty"`
}

// modelState 是模型下拉框需要的全部状态。
type modelState struct {
	// Current 是当前选中的默认模型，空表示按时段自动路由。
	Current         string      `json:"current"`
	AutoModel       string      `json:"auto_model"`
	Models          []modelInfo `json:"models"`
	PricingRules    []string    `json:"pricing_rules"`
	Window          windowInfo  `json:"window"`
	DefaultProvider string      `json:"default_provider"`
}

// buildModelState 汇总模型列表与当前路由状态。
func buildModelState(cfg *config.Config) modelState {
	st := modelState{
		AutoModel:       cfg.AutoModel,
		DefaultProvider: cfg.DefaultProvider,
		Current:         cfg.DefaultModel,
		PricingRules:    cfg.Pricing.RuleNames(),
	}
	for _, name := range cfg.ModelNames() {
		route := cfg.Models[name]
		if route == nil {
			continue
		}
		info := modelInfo{Name: name, Provider: route.Provider, Pricing: route.Pricing}
		if p, ok := cfg.Providers[route.Provider]; ok {
			info.Protocols = p.EndpointNames()
			info.UpstreamModel = route.Model
			if info.UpstreamModel == "" {
				info.UpstreamModel = p.Model
			}
		}
		st.Models = append(st.Models, info)
	}

	provider, _, w := config.SelectRoute(cfg, time.Now())
	st.Window = windowInfo{Name: "空闲", Provider: provider}
	if w != nil {
		st.Window = windowInfo{Name: w.Name, Provider: provider, Start: w.Start, End: w.End}
		if st.Window.Name == "" {
			st.Window.Name = "时段"
		}
	}
	return st
}

// localRequestKey 是请求上下文里「来自桌面壳」的标记键。
type localRequestKey struct{}

// WithLocalRequest 把请求标记为来自本机桌面壳（Wails AssetServer 中间件）。
//
// Wails 的 AssetServer 会把进程内请求的 RemoteAddr 伪造成 192.0.2.1:1234
// （RFC 5737 TEST-NET），靠地址判断会把桌面窗口错当成远程请求拒掉，
// 所以由中间件显式打标，不再依赖 RemoteAddr 猜。
func WithLocalRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, localRequestKey{}, true)
}

// isLocalRequest 判断请求是否被 WithLocalRequest 标记过。
func isLocalRequest(r *http.Request) bool {
	if r == nil {
		return true
	}
	marked, _ := r.Context().Value(localRequestKey{}).(bool)
	return marked
}

// isLoopbackRequest 判断请求是否来自本机。
// 切换模型 / 保存配置要改配置文件，所以只放行本机发起的请求。
// RemoteAddr 为空（进程内调用）或带本机标记（桌面壳）时同样放行。
func isLoopbackRequest(r *http.Request) bool {
	if r == nil || strings.TrimSpace(r.RemoteAddr) == "" || isLocalRequest(r) {
		return true
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
