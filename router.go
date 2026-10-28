package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"
)

type routeKey struct{}

// DirectWindowLabel 是直连指定模型时写入统计与日志的时段标签。
const DirectWindowLabel = "指定模型"

// DefaultModelLabel 是命中 config.default_model 时写入统计与日志的时段标签。
const DefaultModelLabel = "默认模型"

// routeSelection 是一次请求的选路结果。
type routeSelection struct {
	ProviderName string
	Provider     *Provider
	Window       *Window

	// ModelRoute 非 nil 表示这次请求直连某个模型（客户端指定或配置里的默认模型）。
	ModelRoute *ModelRoute
	// ModelName 是实际生效的模型名（models 中的键）；按时段自动路由时为空。
	ModelName string
	// ViaDefault 为真表示路由来自 config.default_model，而不是客户端指定的模型。
	ViaDefault bool
}

// chosenRoute 是单次请求选中的 provider 端点，通过 context 传给 ReverseProxy。
type chosenRoute struct {
	ProviderName string
	Provider     *Provider
	Protocol     string
	Endpoint     *Endpoint
	Window       *Window

	// Label 是写入统计与日志的时段标签。
	Label string
	// ModelOverride 是最终发往上游的模型；空表示透传客户端 model。
	ModelOverride string

	// 下面两个字段由 Director 在转发前填写，供调用统计使用。
	upstreamPath string
	model        string
}

// upstreamURL 返回本次请求实际发往的上游地址。
func (rt *chosenRoute) upstreamURL() string {
	if rt.Endpoint == nil || rt.Endpoint.base == nil {
		return ""
	}
	return rt.Endpoint.base.Scheme + "://" + rt.Endpoint.base.Host + rt.upstreamPath
}

// SelectRoute 根据当前时刻选择上游。未命中任何时段时使用 default_provider。
func SelectRoute(cfg *Config, now time.Time) (string, *Provider, *Window) {
	minutes := now.Hour()*60 + now.Minute()
	for i := range cfg.Windows {
		w := &cfg.Windows[i]
		var hit bool
		switch {
		case w.startMin < w.endMin:
			hit = minutes >= w.startMin && minutes < w.endMin
		case w.startMin > w.endMin:
			// 跨天，例如 22:00-06:00
			hit = minutes >= w.startMin || minutes < w.endMin
		}
		if hit {
			if p, ok := cfg.Providers[w.Provider]; ok {
				return w.Provider, p, w
			}
		}
	}
	return cfg.DefaultProvider, cfg.Providers[cfg.DefaultProvider], nil
}

// SelectRouteForModel 按客户端模型名选路：
//
//  1. 客户端写的模型名命中 models 时，直连对应 provider；
//  2. 没命中但配置了 default_model 时，直连 default_model；
//  3. 其余情况（空、auto、未配置的模型名）按时段自动路由。
func SelectRouteForModel(cfg *Config, now time.Time, clientModel string) routeSelection {
	if !cfg.IsAutoModel(clientModel) {
		if route, key, ok := cfg.LookupModel(clientModel); ok {
			if p, ok := cfg.Providers[route.Provider]; ok {
				return routeSelection{
					ProviderName: route.Provider,
					Provider:     p,
					ModelRoute:   route,
					ModelName:    key,
				}
			}
		}
	}
	// 客户端没指定可识别的模型：优先用配置里的默认模型，再按时段路由。
	if def := cfg.DefaultModel; def != "" {
		if route, key, ok := cfg.LookupModel(def); ok {
			if p, ok := cfg.Providers[route.Provider]; ok {
				return routeSelection{
					ProviderName: route.Provider,
					Provider:     p,
					ModelRoute:   route,
					ModelName:    key,
					ViaDefault:   true,
				}
			}
		}
	}
	name, p, w := SelectRoute(cfg, now)
	return routeSelection{ProviderName: name, Provider: p, Window: w}
}

// resolveUpstreamModel 计算实际发往上游的模型名，返回空表示透传客户端 model。
//
// 直连指定模型时：models.<name>.model > 端点 model > 客户端模型名；
// 自动路由时沿用原来的规则：端点开了 override_model 才覆盖。
func resolveUpstreamModel(clientModel string, route *ModelRoute, ep *Endpoint) string {
	if route != nil {
		switch {
		case strings.TrimSpace(route.Model) != "":
			return strings.TrimSpace(route.Model)
		case ep != nil && strings.TrimSpace(ep.Model) != "":
			return strings.TrimSpace(ep.Model)
		default:
			return strings.TrimSpace(clientModel)
		}
	}
	if ep != nil && ep.override {
		return ep.Model
	}
	return ""
}

// ProxyOption 用于给 NewProxy 注入可选能力。
type ProxyOption func(*proxyOptions)

// proxyOptions 汇总 NewProxy 的可选项。
type proxyOptions struct {
	stats  *StatsRecorder
	dash   http.Handler
	holder *configHolder
}

// WithStats 让代理把每次转发写成一条调用记录。
func WithStats(rec *StatsRecorder) ProxyOption {
	return func(o *proxyOptions) { o.stats = rec }
}

// WithDashboard 在代理上挂载统计面板。
func WithDashboard(h http.Handler) ProxyOption {
	return func(o *proxyOptions) { o.dash = h }
}

// WithConfigHolder 让代理在运行中读取最新配置。
// 面板切换默认模型后立刻生效，不用重启代理。
func WithConfigHolder(h *configHolder) ProxyOption {
	return func(o *proxyOptions) { o.holder = h }
}

// currentConfig 返回当前生效的配置。
// 配了 holder 就以 holder 里的为准，否则用启动时那份。
func (o *proxyOptions) currentConfig(fallback *Config) *Config {
	if o.holder != nil {
		if cfg := o.holder.Get(); cfg != nil {
			return cfg
		}
	}
	return fallback
}

// windowLabel 返回时段的显示名，未命中任何时段时返回"空闲"。
func windowLabel(w *Window) string {
	if w == nil {
		return "空闲"
	}
	if w.Name != "" {
		return w.Name
	}
	return "时段"
}

// NewProxy 创建按时间与客户端协议路由的反向代理。
func NewProxy(baseCfg *Config, lg *Logger, opts ...ProxyOption) http.Handler {
	var o proxyOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			rt, ok := req.Context().Value(routeKey{}).(*chosenRoute)
			if !ok || rt == nil || rt.Endpoint == nil || rt.Endpoint.base == nil {
				// 理论上不会发生：外层 Handler 保证 context 中存在 route。
				lg.Printf("内部错误: 请求没有选中端点 %s %s", req.Method, req.URL.Path)
				req.URL.Scheme = "http"
				req.URL.Host = "127.0.0.1:1"
				return
			}

			ep := rt.Endpoint
			origPath := req.URL.Path
			upPath := upstreamPath(rt.Protocol, ep.base.Path, origPath)
			rt.upstreamPath = upPath
			rt.model = rt.ModelOverride

			req.URL.Scheme = ep.base.Scheme
			req.URL.Host = ep.base.Host
			req.URL.Path = upPath
			req.URL.RawPath = ""
			req.Host = ep.base.Host

			applyAuth(req, ep)

			if rt.ModelOverride != "" {
				if err := rewriteModel(req, rt.ModelOverride); err != nil {
					lg.Printf("改写 model 失败 %s %s: %v", req.Method, origPath, err)
				}
			}

			label := rt.Label
			if label == "" {
				label = windowLabel(rt.Window)
			}
			modelInfo := ""
			if rt.ModelOverride != "" {
				modelInfo = " model=" + rt.ModelOverride
			}
			lg.Printf("%s %s → %s [%s] [%s] %s%s%s",
				req.Method, origPath, rt.ProviderName, label, rt.Protocol,
				ep.base.Scheme+"://"+ep.base.Host, upPath, modelInfo)
		},
		ErrorLog:      log.New(logWriter{lg}, "", 0),
		FlushInterval: -1, // 立即刷新，保证 SSE 流式响应不被缓冲
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			protocol := ProtocolChat
			if rt, ok := req.Context().Value(routeKey{}).(*chosenRoute); ok && rt != nil {
				protocol = rt.Protocol
			}
			lg.Printf("转发失败 %s %s [%s]: %v", req.Method, req.URL.Path, protocol, err)
			writeProxyError(rw, protocol, http.StatusBadGateway, "upstream request failed: "+err.Error())
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 统计面板挂在固定前缀下，走独立 handler，不参与协议识别。
		if o.dash != nil && isDashboardPath(r.URL.Path) {
			o.dash.ServeHTTP(w, r)
			return
		}
		// 浏览器自动请求的图标，不是模型调用，直接挡掉以免污染统计。
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		start := time.Now()
		origPath := r.URL.Path
		protocol := detectProtocol(r)

		// 面板可能刚改过配置，每次请求都取当前生效的那份。
		cfg := o.currentConfig(baseCfg)

		// 先读客户端 model 决定选路；读完把请求体原样放回，后续照常转发。
		clientModel, err := readRequestModel(r)
		if err != nil {
			lg.Printf("读取请求 model 失败 %s %s: %v", r.Method, origPath, err)
		}
		sel := SelectRouteForModel(cfg, time.Now(), clientModel)
		name, p, win, modelRoute := sel.ProviderName, sel.Provider, sel.Window, sel.ModelRoute
		if modelRoute == nil && !cfg.IsAutoModel(clientModel) {
			lg.Printf("模型 %q 未在 models 中配置，按 auto 路由", clientModel)
		}
		windowName := windowLabel(win)
		switch {
		case sel.ViaDefault:
			windowName = DefaultModelLabel
		case modelRoute != nil:
			windowName = DirectWindowLabel
		}
		// 走默认模型时，上游模型名按配置里的模型名解析，
		// 不能把客户端的 "auto" 透传给上游。
		effectiveModel := clientModel
		if sel.ViaDefault {
			effectiveModel = sel.ModelName
		}
		sw := newStatusWriter(w)

		// rt 由下面的 Director 补齐上游地址与模型，defer 里据此写调用记录。
		var rt *chosenRoute
		defer func() {
			if o.stats == nil {
				return
			}
			rec := CallRecord{
				Timestamp: start,
				Provider:  name,
				Window:    windowName,
				Protocol:  protocol,
				Method:    r.Method,
				Path:      origPath,
				Status:    sw.Status(),
				LatencyMS: time.Since(start).Milliseconds(),
				Bytes:     sw.Bytes(),
			}
			if u := sw.Usage(); u != (TokenUsage{}) {
				rec.InputTokens = u.Input
				rec.OutputTokens = u.Output
				rec.CacheReadTokens = u.CacheRead
				rec.CacheWriteTokens = u.CacheWrite
			}
			if rt != nil {
				rec.Model = rt.model
				rec.Upstream = rt.upstreamURL()
			}
			o.stats.Record(rec)
		}()

		if p == nil {
			writeProxyError(sw, protocol, http.StatusBadGateway, "没有可用的 provider")
			return
		}
		ep, ok := p.Endpoint(protocol)
		if !ok {
			msg := fmt.Sprintf("provider %q 未配置 %s 协议端点", name, protocol)
			lg.Printf("%s %s → %s: %s", r.Method, origPath, name, msg)
			writeProxyError(sw, protocol, http.StatusBadGateway, msg)
			return
		}

		rt = &chosenRoute{
			ProviderName:  name,
			Provider:      p,
			Protocol:      protocol,
			Endpoint:      ep,
			Window:        win,
			Label:         windowName,
			ModelOverride: resolveUpstreamModel(effectiveModel, modelRoute, ep),
		}
		r = r.WithContext(context.WithValue(r.Context(), routeKey{}, rt))
		proxy.ServeHTTP(sw, r)
	})
}

// applyAuth 覆盖客户端鉴权头，避免 dummy token 泄漏到上游。
func applyAuth(req *http.Request, ep *Endpoint) {
	req.Header.Del("Authorization")
	req.Header.Del("x-api-key")
	if ep.APIKey == "" {
		return
	}
	switch ep.auth {
	case AuthXAPIKey:
		req.Header.Set("x-api-key", ep.APIKey)
	case AuthBoth:
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
		req.Header.Set("x-api-key", ep.APIKey)
	default: // AuthBearer
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
	}
}

func writeProxyError(w http.ResponseWriter, protocol string, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if protocol == ProtocolAnthropic {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "error",
			"error": map[string]any{
				"type":    "api_error",
				"message": msg,
			},
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "upstream_error",
			"code":    status,
		},
	})
}

// isJSONRequest 判断请求体是否按 JSON 处理。
// Content-Type 缺省时也尝试解析，兼容不带该头的客户端。
func isJSONRequest(req *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(req.Header.Get("Content-Type")))
	return ct == "" || strings.Contains(ct, "application/json")
}

// setRequestBody 把读过的请求体放回，并同步 ContentLength / GetBody。
func setRequestBody(req *http.Request, body []byte) {
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
}

// readRequestModel 读取请求体顶层的 model 字段，并把请求体复位供后续转发。
// 非 JSON、无 model、解析失败都返回空字符串。
func readRequestModel(req *http.Request) (string, error) {
	if req.Body == nil || req.Body == http.NoBody || !isJSONRequest(req) {
		return "", nil
	}
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	setRequestBody(req, body)
	if err != nil {
		return "", err
	}
	var payload struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", nil
	}
	return strings.TrimSpace(payload.Model), nil
}

// rewriteModel 把请求体 JSON 里的 model 字段改写为指定模型。
// 仅处理 JSON 且含 model 字段的请求，其余原样透传。
func rewriteModel(req *http.Request, model string) error {
	if req.Body == nil || req.Body == http.NoBody || req.ContentLength == 0 {
		return nil
	}
	if !isJSONRequest(req) {
		return nil
	}

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return err
	}
	_ = req.Body.Close()
	setRequestBody(req, body)

	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		// 不是 JSON 对象，原样透传
		return nil
	}
	if _, ok := m["model"]; !ok {
		return nil
	}
	quoted, err := json.Marshal(model)
	if err != nil {
		return err
	}
	m["model"] = quoted
	out, err := json.Marshal(m)
	if err != nil {
		return err
	}
	setRequestBody(req, out)
	return nil
}
