package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ccproxy/internal/config"
	"ccproxy/internal/stats"
)

// Prefix 是统计面板在代理上的挂载前缀。
const Prefix = "/_ccproxy/"

//go:embed assets/index.html assets/echarts.min.js
var assetsFS embed.FS

// HandlesPath 判断请求是否属于统计面板。
func HandlesPath(path string) bool {
	return path == strings.TrimSuffix(Prefix, "/") || strings.HasPrefix(path, Prefix)
}

// dashOption 用于给统计面板注入可选能力。
type dashOption func(*dashOptions)

// dashOptions 汇总统计面板的可选项。
type dashOptions struct {
	holder *config.ConfigHolder
}

// WithConfig 让面板能读写模型选择（读列表、切默认模型）。
func WithConfig(h *config.ConfigHolder) dashOption {
	return func(o *dashOptions) { o.holder = h }
}

// NewHandler 返回统计面板的 HTTP handler。
//
// statsPath 是调用记录文件路径，面板每次请求都重新读盘，
// 所以代理运行中产生的记录能立刻看到。
func NewHandler(statsPath string, opts ...dashOption) (http.Handler, error) {
	page, err := assetsFS.ReadFile("assets/index.html")
	if err != nil {
		return nil, fmt.Errorf("读取面板页面失败: %w", err)
	}
	// 图表库也内嵌在二进制里，面板不依赖任何外网资源。
	echartsJS, err := assetsFS.ReadFile("assets/echarts.min.js")
	if err != nil {
		return nil, fmt.Errorf("读取图表库失败: %w", err)
	}

	var o dashOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /_ccproxy/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /_ccproxy/api/models", func(w http.ResponseWriter, r *http.Request) {
		cfg := o.currentConfig()
		if cfg == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载"})
			return
		}
		writeJSON(w, http.StatusOK, buildModelState(cfg))
	})

	mux.HandleFunc("POST /_ccproxy/api/model", func(w http.ResponseWriter, r *http.Request) {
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

	mux.HandleFunc("GET /_ccproxy/api/stats", func(w http.ResponseWriter, r *http.Request) {
		records, err := stats.ReadCallRecords(statsPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		since, err := stats.ParseSince(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		records = stats.FilterSince(records, since)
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

	mux.HandleFunc("GET /_ccproxy/api/calls", func(w http.ResponseWriter, r *http.Request) {
		records, err := stats.ReadCallRecords(statsPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		since, err := stats.ParseSince(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		records = stats.FilterSince(records, since)
		writeJSON(w, http.StatusOK, stats.RecentCalls(records, queryInt(r, "limit", 100)))
	})

	mux.HandleFunc("GET /_ccproxy/echarts.min.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(echartsJS)
	})

	mux.HandleFunc("GET /_ccproxy/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	})

	return mux, nil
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

// isLoopbackRequest 判断请求是否来自本机。
// 切换模型要改配置文件，所以只放行本机发起的请求。
func isLoopbackRequest(r *http.Request) bool {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
