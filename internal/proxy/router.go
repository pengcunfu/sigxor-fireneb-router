package proxy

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

	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/keys"
	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/stats"
	"github.com/pengcunfu/sigxor-router/internal/web"
)

type routeKey struct{}

// DirectWindowLabel 是直连指定模型时写入统计与日志的时段标签。
const DirectWindowLabel = "指定模型"

// DefaultModelLabel 是命中 config.default_model 时写入统计与日志的时段标签。
const DefaultModelLabel = "默认模型"

// chosenRoute 是单次请求选中的 provider 端点，通过 context 传给 ReverseProxy。
type chosenRoute struct {
	// ID 是本次请求的审计 ID，启动日志与完成日志用它关联。
	ID           string
	ProviderName string
	Provider     *config.Provider
	Protocol     string
	Endpoint     *config.Endpoint
	Window       *config.Window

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
	if rt.Endpoint == nil || rt.Endpoint.Base() == nil {
		return ""
	}
	return rt.Endpoint.Base().Scheme + "://" + rt.Endpoint.Base().Host + rt.upstreamPath
}

// resolveUpstreamModel 计算实际发往上游的模型名，返回空表示透传客户端 model。
//
// 直连指定模型时：models.<name>.model > 端点 model > 客户端模型名；
// 自动路由时沿用原来的规则：端点开了 override_model 才覆盖。
func resolveUpstreamModel(clientModel string, route *config.ModelRoute, ep *config.Endpoint) string {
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
	if ep != nil && ep.Overrides() {
		return ep.Model
	}
	return ""
}

// ProxyOption 用于给 NewProxy 注入可选能力。
type ProxyOption func(*proxyOptions)

// proxyOptions 汇总 NewProxy 的可选项。
type proxyOptions struct {
	stats  *stats.StatsRecorder
	dash   http.Handler
	holder *config.ConfigHolder
	keys   *keys.Store
}

// WithKeys 让代理校验客户端携带的访问凭证。
// 配置 require_key 开启（默认）且凭证文件里存在过记录时生效，
// 未携带、过期或已吊销的请求返回 401；关掉开关则直接放行。
func WithKeys(ks *keys.Store) ProxyOption {
	return func(o *proxyOptions) { o.keys = ks }
}

// WithStats 让代理把每次转发写成一条调用记录。
func WithStats(rec *stats.StatsRecorder) ProxyOption {
	return func(o *proxyOptions) { o.stats = rec }
}

// WithDashboard 在代理上挂载统计面板。
func WithDashboard(h http.Handler) ProxyOption {
	return func(o *proxyOptions) { o.dash = h }
}

// WithConfigHolder 让代理在运行中读取最新配置。
// 面板切换默认模型后立刻生效，不用重启代理。
func WithConfigHolder(h *config.ConfigHolder) ProxyOption {
	return func(o *proxyOptions) { o.holder = h }
}

// currentConfig 返回当前生效的配置。
// 配了 holder 就以 holder 里的为准，否则用启动时那份。
func (o *proxyOptions) currentConfig(fallback *config.Config) *config.Config {
	if o.holder != nil {
		if cfg := o.holder.Get(); cfg != nil {
			return cfg
		}
	}
	return fallback
}

// windowLabel 返回时段的显示名，未命中任何时段时返回"空闲"。
func windowLabel(w *config.Window) string {
	if w == nil {
		return "空闲"
	}
	if w.Name != "" {
		return w.Name
	}
	return "时段"
}

// NewProxy 创建按时间与客户端协议路由的反向代理。
func NewProxy(baseCfg *config.Config, lg *logx.Logger, opts ...ProxyOption) http.Handler {
	var o proxyOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			rt, ok := req.Context().Value(routeKey{}).(*chosenRoute)
			if !ok || rt == nil || rt.Endpoint == nil || rt.Endpoint.Base() == nil {
				// 理论上不会发生：外层 Handler 保证 context 中存在 route。
				lg.Printf("内部错误: 请求没有选中端点 %s %s", req.Method, req.URL.Path)
				req.URL.Scheme = "http"
				req.URL.Host = "127.0.0.1:1"
				return
			}

			ep := rt.Endpoint
			origPath := req.URL.Path
			upPath := upstreamPath(rt.Protocol, ep.Base().Path, origPath)
			rt.upstreamPath = upPath
			rt.model = rt.ModelOverride

			req.URL.Scheme = ep.Base().Scheme
			req.URL.Host = ep.Base().Host
			req.URL.Path = upPath
			req.URL.RawPath = ""
			req.Host = ep.Base().Host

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
			lg.Printf("[%s] %s %s → %s [%s] [%s] %s%s%s",
				rt.ID, req.Method, origPath, rt.ProviderName, label, rt.Protocol,
				ep.Base().Scheme+"://"+ep.Base().Host, upPath, modelInfo)
		},
		ErrorLog:      log.New(lg.Writer(), "", 0),
		FlushInterval: -1, // 立即刷新，保证 SSE 流式响应不被缓冲
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			protocol := config.ProtocolChat
			if rt, ok := req.Context().Value(routeKey{}).(*chosenRoute); ok && rt != nil {
				protocol = rt.Protocol
			}
			lg.Printf("转发失败 %s %s [%s]: %v", req.Method, req.URL.Path, protocol, err)
			writeProxyError(rw, protocol, http.StatusBadGateway, "upstream request failed: "+err.Error())
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 根路径跳转面板；面板本身挂在 /dashboard/。
		if o.dash != nil {
			if web.MaybeRedirect(w, r) {
				return
			}
			if web.HandlesPath(r.URL.Path) {
				o.dash.ServeHTTP(w, r)
				return
			}
		}
		// 浏览器自动请求的图标，不是模型调用，直接挡掉以免污染统计。
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Claude Code 等 Anthropic 客户端启动时会发 HEAD /api/hello 做连接预热。
		// 这是健康探测，不是模型调用：本地直接返回 200，不转发上游、不计入统计。
		if isHelloProbe(r) {
			serveHelloProbe(w, r)
			return
		}

		start := time.Now()
		origPath := r.URL.Path
		protocol := detectProtocol(r)
		sw := newStatusWriter(w)
		sw.startedAt = start
		reqID := newRequestID()
		clientIP, peerIP := requestClient(r)
		ev := &auditEvent{
			ID:       reqID,
			ClientIP: clientIP,
			PeerIP:   peerIP,
			Protocol: protocol,
		}
		var rt *chosenRoute
		defer func() {
			lg.Printf("%s", ev.line(r, sw, start, rt))
		}()

		// 面板可能刚改过配置，每次请求都取当前生效的那份。
		cfg := o.currentConfig(baseCfg)

		// 访问凭证：require_key 开启且凭证文件里存在过记录时强制校验，
		// 本机请求也不例外。面板关闭开关后立即放行，不用重启。
		// 校验失败的请求不写入调用统计，避免无效请求污染面板。
		if o.keys != nil && cfg.RequireKeyEnabled() && o.keys.Enforced() {
			var okKey *keys.Key
			reason := keys.ReasonMissing
			for _, token := range clientTokens(r) {
				k, why := o.keys.Validate(token)
				if why == "" {
					okKey = &k
					break
				}
				if reason == keys.ReasonMissing {
					reason = why
				}
			}
			if okKey == nil {
				ev.Reason = reason
				lg.Printf("拒绝请求 %s %s [%s]: 凭证校验失败 (%s)", r.Method, origPath, protocol, reason)
				writeProxyError(sw, protocol, http.StatusUnauthorized, "访问凭证无效、已过期或已吊销")
				return
			}
			ev.KeyID = okKey.ID
			ev.KeyName = okKey.Name
			o.keys.Touch(okKey.ID)
		}

		// 模型列表由本代理直接回答：返回 config.json 里配置的全部客户端可用模型名，
		// 而不是当前选中上游的模型表，否则客户端只能看到上游自己的名字。
		if tryServeModelList(sw, r, cfg, protocol) {
			ev.Provider = "local"
			ev.Window = "模型列表"
			return
		}

		// 先读客户端 model 决定选路；读完把请求体原样放回，后续照常转发。
		clientModel, reqBody, err := readRequestModel(r)
		if err != nil {
			lg.Printf("读取请求 model 失败 %s %s: %v", r.Method, origPath, err)
		}
		sel := config.SelectRouteForModel(cfg, time.Now(), clientModel)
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
		ev.Provider = name
		ev.Window = windowName
		// 走默认模型时，上游模型名按配置里的模型名解析，
		// 不能把客户端的 "auto" 透传给上游。
		effectiveModel := clientModel
		if sel.ViaDefault {
			effectiveModel = sel.ModelName
		}

		// rt 由下面的 Director 补齐上游地址与模型，defer 里据此写调用记录。
		defer func() {
			if o.stats == nil {
				return
			}
			latencyMS := time.Since(start).Milliseconds()
			firstTokenMS := sw.FirstTokenMS()
			if !sw.Streaming() && sw.Bytes() > 0 {
				// 非流式响应整包到达，首字耗时就等于总耗时。
				firstTokenMS = latencyMS
			}
			rec := stats.CallRecord{
				Timestamp:    start,
				Provider:     name,
				Window:       windowName,
				Protocol:     protocol,
				Method:       r.Method,
				Path:         origPath,
				Status:       sw.Status(),
				LatencyMS:    latencyMS,
				FirstTokenMS: firstTokenMS,
				Bytes:        sw.Bytes(),
				ClientIP:     clientIP,
				KeyID:        ev.KeyID,
				KeyName:      ev.KeyName,
				UserAgent:    truncateUserAgent(r.UserAgent()),
				RequestID:    reqID,
			}
			if u := sw.Usage(); !u.isZero() {
				rec.InputTokens = u.Input
				rec.OutputTokens = u.Output
				rec.CacheReadTokens = u.CacheRead
				rec.CacheWriteTokens = u.CacheWrite
			}
			if rt != nil {
				rec.Model = rt.model
				rec.Upstream = rt.upstreamURL()
			}
			// 未开启 model 覆盖时 rt.model 为空，上游收到的就是客户端模型名。
			// 这里补上实际模型，价格表才能按模型匹配到这条调用。
			if rec.Model == "" {
				rec.Model = strings.TrimSpace(effectiveModel)
			}
			rec.RequestBody, rec.RequestTruncated = truncatePayload(reqBody)
			rec.ResponseBody, rec.ResponseTruncated = sw.CapturedBody()
			o.stats.Record(rec)
		}()

		if p == nil {
			ev.Model = strings.TrimSpace(effectiveModel)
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

		upstreamModel := resolveUpstreamModel(effectiveModel, modelRoute, ep)
		ev.Model = upstreamModel
		if ev.Model == "" {
			// 未开启 override 时上游收到的就是客户端模型名。
			ev.Model = strings.TrimSpace(effectiveModel)
		}
		rt = &chosenRoute{
			ID:            reqID,
			ProviderName:  name,
			Provider:      p,
			Protocol:      protocol,
			Endpoint:      ep,
			Window:        win,
			Label:         windowName,
			ModelOverride: upstreamModel,
		}
		r = r.WithContext(context.WithValue(r.Context(), routeKey{}, rt))
		proxy.ServeHTTP(sw, r)
	})
}

// clientTokens 从请求头里取出客户端携带的全部候选访问凭证。
//
// 兼容 Anthropic 的 x-api-key、OpenAI 的 Authorization: Bearer，
// 以及少数直接写 Authorization: <token> 的客户端。
// 有些客户端会同时带两个头，这里都返回，任一有效即可通过校验。
func clientTokens(r *http.Request) []string {
	var out []string
	if v := strings.TrimSpace(r.Header.Get("x-api-key")); v != "" {
		out = append(out, v)
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth != "" {
		if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			auth = strings.TrimSpace(auth[7:])
		}
		if auth != "" {
			out = append(out, auth)
		}
	}
	return out
}

// applyAuth 覆盖客户端鉴权头，避免 dummy token 泄漏到上游。
func applyAuth(req *http.Request, ep *config.Endpoint) {
	req.Header.Del("Authorization")
	req.Header.Del("x-api-key")
	if ep.APIKey == "" {
		return
	}
	switch ep.Auth() {
	case config.AuthXAPIKey:
		req.Header.Set("x-api-key", ep.APIKey)
	case config.AuthBoth:
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
		req.Header.Set("x-api-key", ep.APIKey)
	default: // config.AuthBearer
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
	}
}

func writeProxyError(w http.ResponseWriter, protocol string, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if protocol == config.ProtocolAnthropic {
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
// 同时返回原始请求体，供面板「调用详情」展示；非 JSON、无 model、解析失败时
// body 仍按原样返回（能读到时），model 为空字符串。
func readRequestModel(req *http.Request) (string, []byte, error) {
	if req.Body == nil || req.Body == http.NoBody || !isJSONRequest(req) {
		return "", nil, nil
	}
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	setRequestBody(req, body)
	if err != nil {
		return "", body, err
	}
	var payload struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", body, nil
	}
	return strings.TrimSpace(payload.Model), body, nil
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
