package web

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ccproxy/internal/brand"
	"ccproxy/internal/config"
	"ccproxy/internal/daemon"
	"ccproxy/internal/stats"
)

// AboutInfo 是「关于 / 版本」面板展示用的构建信息。
type AboutInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Tagline string `json:"tagline"`
}

// Prefix 是统计面板在代理上的挂载前缀。
const Prefix = "/dashboard/"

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
}

// WithConfig 让面板能读写模型选择与完整配置。
func WithConfig(h *config.ConfigHolder) dashOption {
	return func(o *dashOptions) { o.holder = h }
}

// WithAbout 注入版本号等产品信息；未设置时 version 为 dev。
func WithAbout(info AboutInfo) dashOption {
	return func(o *dashOptions) { o.about = info }
}

// WithAutostart 让面板能查看并切换当前用户的开机自启。
// cfgPath 会写进自启命令，供登录后以同一份配置后台启动；为空时面板视为不支持。
func WithAutostart(cfgPath string) dashOption {
	return func(o *dashOptions) { o.autostartCfg = cfgPath }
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
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /dashboard/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
		writeJSON(w, http.StatusOK, info)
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
		path := statsPath
		if cfg := o.currentConfig(); cfg != nil && strings.TrimSpace(cfg.StatsFile) != "" {
			path = cfg.StatsFile
		}
		since, err := stats.ParseSince(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		records, err := stats.ReadCallRecordsSince(path, since)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		top := queryInt(r, "top", 20)
		st := stats.AggregateStats(records, queryInt(r, "recent", 50))
		if top > 0 {
			st.ByProvider = stats.LimitBuckets(st.ByProvider, top)
			st.ByModel = stats.LimitBuckets(st.ByModel, top)
			st.ByProtocol = stats.LimitBuckets(st.ByProtocol, top)
			st.ByStatus = stats.LimitBuckets(st.ByStatus, top)
			st.ByWindow = stats.LimitBuckets(st.ByWindow, top)
		}
		writeJSON(w, http.StatusOK, st)
	})

	// Claude Code / Codex 配置文件读写与一键接入。
	registerAgentConfigRoutes(mux, &o)

	mux.HandleFunc("GET /dashboard/api/calls", func(w http.ResponseWriter, r *http.Request) {
		path := statsPath
		if cfg := o.currentConfig(); cfg != nil && strings.TrimSpace(cfg.StatsFile) != "" {
			path = cfg.StatsFile
		}
		since, err := stats.ParseSince(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		records, err := stats.ReadCallRecordsSince(path, since)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, stats.RecentCalls(records, queryInt(r, "limit", 100)))
	})

	mux.HandleFunc("GET /dashboard/", func(w http.ResponseWriter, r *http.Request) {
		// 未实现的 /dashboard/api/* 必须返回 JSON 404，不能回落到 index.html（否则前端 JSON 解析会得到 null）。
		if strings.HasPrefix(r.URL.Path, "/dashboard/api/") {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "接口不存在"})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if MaybeRedirect(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}

// writeJSON 输出 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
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
	Window          windowInfo  `json:"window"`
	DefaultProvider string      `json:"default_provider"`
}

// buildModelState 汇总模型列表与当前路由状态。
func buildModelState(cfg *config.Config) modelState {
	st := modelState{
		AutoModel:       cfg.AutoModel,
		DefaultProvider: cfg.DefaultProvider,
		Current:         cfg.DefaultModel,
	}
	for _, name := range cfg.ModelNames() {
		route := cfg.Models[name]
		if route == nil {
			continue
		}
		info := modelInfo{Name: name, Provider: route.Provider}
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
