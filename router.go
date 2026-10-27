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

// chosenRoute 是单次请求选中的 provider 端点，通过 context 传给 ReverseProxy。
type chosenRoute struct {
	ProviderName string
	Provider     *Provider
	Protocol     string
	Endpoint     *Endpoint
	Window       *Window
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

// NewProxy 创建按时间与客户端协议路由的反向代理。
func NewProxy(cfg *Config, lg *Logger) http.Handler {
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

			req.URL.Scheme = ep.base.Scheme
			req.URL.Host = ep.base.Host
			req.URL.Path = upPath
			req.URL.RawPath = ""
			req.Host = ep.base.Host

			applyAuth(req, ep)

			if ep.override {
				if err := rewriteModel(req, ep.Model); err != nil {
					lg.Printf("改写 model 失败 %s %s: %v", req.Method, origPath, err)
				}
			}

			label := "空闲"
			if rt.Window != nil {
				label = rt.Window.Name
				if label == "" {
					label = "时段"
				}
			}
			lg.Printf("%s %s → %s [%s] [%s] %s%s",
				req.Method, origPath, rt.ProviderName, label, rt.Protocol,
				ep.base.Scheme+"://"+ep.base.Host, upPath)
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
		protocol := detectProtocol(r)
		name, p, win := SelectRoute(cfg, time.Now())
		if p == nil {
			writeProxyError(w, protocol, http.StatusBadGateway, "没有可用的 provider")
			return
		}
		ep, ok := p.Endpoint(protocol)
		if !ok {
			msg := fmt.Sprintf("provider %q 未配置 %s 协议端点", name, protocol)
			lg.Printf("%s %s → %s: %s", r.Method, r.URL.Path, name, msg)
			writeProxyError(w, protocol, http.StatusBadGateway, msg)
			return
		}

		rt := &chosenRoute{
			ProviderName: name,
			Provider:     p,
			Protocol:     protocol,
			Endpoint:     ep,
			Window:       win,
		}
		r = r.WithContext(context.WithValue(r.Context(), routeKey{}, rt))
		proxy.ServeHTTP(w, r)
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

// rewriteModel 把请求体 JSON 里的 model 字段改写为指定模型。
// 仅处理 Content-Type 为 application/json 且含 model 字段的请求，其余原样透传。
func rewriteModel(req *http.Request, model string) error {
	if req.Body == nil || req.ContentLength == 0 {
		return nil
	}
	if !strings.Contains(strings.ToLower(req.Header.Get("Content-Type")), "application/json") {
		return nil
	}

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return err
	}
	_ = req.Body.Close()

	reset := func(b []byte) {
		req.Body = io.NopCloser(bytes.NewReader(b))
		req.ContentLength = int64(len(b))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(b)), nil
		}
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		// 不是 JSON 对象，原样透传
		reset(body)
		return nil
	}
	if _, ok := m["model"]; !ok {
		reset(body)
		return nil
	}
	quoted, err := json.Marshal(model)
	if err != nil {
		reset(body)
		return err
	}
	m["model"] = quoted
	out, err := json.Marshal(m)
	if err != nil {
		reset(body)
		return err
	}
	reset(out)
	return nil
}
