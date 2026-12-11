package web

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"ccproxy/internal/agentcfg"
	"ccproxy/internal/config"
	"ccproxy/internal/keys"
)

// maxKeyBodyBytes 是凭证接口的请求体上限。
const maxKeyBodyBytes = 64 << 10

// keyView 是面板展示一张凭证需要的字段。
//
// Token 会完整返回给本机面板，方便随时再次复制；
// 接口只接受本机请求。
type keyView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Token      string     `json:"token"`
	Local      bool       `json:"local,omitempty"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// connectInfo 是「快速接入」要复制的调用参数。
type connectInfo struct {
	// Listen 是实际监听地址，可能是 0.0.0.0:4169。
	Listen string `json:"listen"`
	// BaseURL 是客户端可访问的根地址（Claude Code 直接填它）。
	BaseURL string `json:"base_url"`
	// OpenAIBaseURL 是 OpenAI / Codex 客户端使用的 /v1 地址。
	OpenAIBaseURL string `json:"openai_base_url"`
	// Models 是推荐给客户端填写的模型名，第一个是自动路由名。
	Models       []string `json:"models"`
	AutoModel    string   `json:"auto_model"`
	DefaultModel string   `json:"default_model,omitempty"`
}

// keyState 是凭证页一次拉取到的全部状态。
type keyState struct {
	Available bool `json:"available"`
	// RequireKey 是配置里的强制校验开关，用户可以直接在凭证页切换。
	RequireKey bool `json:"require_key"`
	// Enforced 表示当前是否真的会拦截调用：开关开启且凭证文件里存在过记录。
	Enforced bool        `json:"enforced"`
	Keys     []keyView   `json:"keys"`
	Connect  connectInfo `json:"connect"`
}

func newKeyView(k keys.Key, now time.Time) keyView {
	return keyView{
		ID:         k.ID,
		Name:       k.Name,
		Token:      k.Token,
		Local:      k.Local,
		Status:     k.Status(now),
		CreatedAt:  k.CreatedAt,
		ExpiresAt:  k.ExpiresAt,
		RevokedAt:  k.RevokedAt,
		LastUsedAt: k.LastUsedAt,
	}
}

// registerKeyRoutes 注册访问凭证管理与快速接入信息接口。
//
// 凭证就是调用模型的密钥，全部接口只允许本机访问。
func registerKeyRoutes(mux *http.ServeMux, o *dashOptions) {
	mux.HandleFunc("GET /dashboard/api/keys", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机查看访问凭证"})
			return
		}
		writeJSON(w, http.StatusOK, o.keyState(r))
	})

	mux.HandleFunc("POST /dashboard/api/keys", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机创建访问凭证"})
			return
		}
		if o.keys == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "凭证存储未启用"})
			return
		}
		var body struct {
			Name      string     `json:"name"`
			ExpiresAt *time.Time `json:"expires_at"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, maxKeyBodyBytes))
		if err := dec.Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		k, err := o.keys.Create(body.Name, body.ExpiresAt)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"key":   newKeyView(k, time.Now()),
			"state": o.keyState(r),
		})
	})

	mux.HandleFunc("PUT /dashboard/api/keys/enforcement", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改强制校验开关"})
			return
		}
		if o.holder == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "配置未加载，无法修改强制校验开关"})
			return
		}
		var body struct {
			RequireKey *bool `json:"require_key"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, maxKeyBodyBytes))
		if err := dec.Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		if body.RequireKey == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 require_key"})
			return
		}
		if err := o.holder.SetRequireKey(*body.RequireKey); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"state": o.keyState(r),
		})
	})

	mux.HandleFunc("POST /dashboard/api/keys/{id}/revoke", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机吊销访问凭证"})
			return
		}
		if o.keys == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "凭证存储未启用"})
			return
		}
		k, err := o.keys.Revoke(r.PathValue("id"))
		if err != nil {
			status := http.StatusBadRequest
			if err == keys.ErrNotFound {
				status = http.StatusNotFound
			}
			writeJSON(w, status, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"key":   newKeyView(k, time.Now()),
			"state": o.keyState(r),
		})
	})
}

// keyState 汇总凭证列表、鉴权状态与快速接入参数。
func (o *dashOptions) keyState(r *http.Request) keyState {
	st := keyState{Available: o.keys != nil, Keys: []keyView{}, Connect: o.connectInfo(r)}
	if o.keys == nil {
		return st
	}
	st.RequireKey = o.currentConfig().RequireKeyEnabled()
	// 开关开启但还没有任何凭证记录时不会拦截，提示前端给出明确说明。
	st.Enforced = st.RequireKey && o.keys.Enforced()
	now := time.Now()
	for _, k := range o.keys.List() {
		st.Keys = append(st.Keys, newKeyView(k, now))
	}
	return st
}

// connectInfo 从当前配置生成客户端要填写的 URL 与模型名。
//
// 监听通配地址（0.0.0.0 / ::）时，用本次请求的 Host 推断客户端可访问地址：
// Web 部署后快速接入要显示域名，而不是服务器本机的 127.0.0.1。
func (o *dashOptions) connectInfo(r *http.Request) connectInfo {
	listen := "127.0.0.1:4169"
	autoModel := config.DefaultAutoModel
	var models []string
	defaultModel := ""
	if cfg := o.currentConfig(); cfg != nil {
		if strings.TrimSpace(cfg.Listen) != "" {
			listen = cfg.Listen
		}
		if strings.TrimSpace(cfg.AutoModel) != "" {
			autoModel = cfg.AutoModel
		}
		defaultModel = cfg.DefaultModel
		models = append(models, autoModel)
		for _, name := range cfg.ModelNames() {
			if !strings.EqualFold(name, autoModel) {
				models = append(models, name)
			}
		}
	}
	if len(models) == 0 {
		models = []string{autoModel}
	}
	base := agentcfg.EndpointForListen(listen)
	if host, scheme, ok := publicBase(r, listen); ok {
		base = scheme + "://" + host
	}
	return connectInfo{
		Listen:        listen,
		BaseURL:       base,
		OpenAIBaseURL: strings.TrimRight(base, "/") + "/v1",
		Models:        models,
		AutoModel:     autoModel,
		DefaultModel:  defaultModel,
	}
}

// publicBase 在监听通配地址，或请求经反向代理转发时，
// 用请求 Host 推断外部可访问的基础地址。
//
// 反向代理下要求设置 Host / X-Forwarded-Host 与 X-Forwarded-Proto，
// 否则面板只能拿到代理自身看到的地址。
func publicBase(r *http.Request, listen string) (host, scheme string, ok bool) {
	if r == nil {
		return "", "", false
	}
	// 桌面壳（Wails AssetServer）会把进程内请求的 Host 伪造成 wails.localhost，
	// 它不代表客户端实际访问地址，直接沿用配置里的监听地址。
	if isLocalRequest(r) {
		return "", "", false
	}
	forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")) != ""
	host = strings.TrimSpace(r.Host)
	if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
		host = strings.TrimSpace(strings.Split(fh, ",")[0])
	}
	// 监听通配地址、经反代转发、或请求本身来自外部域名时才替换；
	// 本机浏览器直接访问 127.0.0.1 时保持配置里的地址。
	if !wildcardListen(listen) && !forwarded && hostIsLoopback(host) {
		return "", "", false
	}
	if host == "" || host == "0.0.0.0" || host == "[::]" || host == "::" {
		return "", "", false
	}
	scheme = "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		proto = strings.ToLower(strings.TrimSpace(strings.Split(proto, ",")[0]))
		if proto == "http" || proto == "https" {
			scheme = proto
		}
	}
	return host, scheme, true
}

// hostIsLoopback 判断请求 Host 是否指向本机。
func hostIsLoopback(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	}
	name = strings.Trim(name, "[]")
	if strings.EqualFold(name, "localhost") {
		return true
	}
	// Wails 桌面壳的伪主机名，语义上等同于本机。
	if strings.EqualFold(name, "wails.localhost") {
		return true
	}
	if ip := net.ParseIP(name); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// wildcardListen 判断监听地址是否绑定了全部网卡。
func wildcardListen(listen string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return false
	}
	switch strings.TrimSpace(host) {
	case "", "0.0.0.0", "::", "[::]":
		return true
	}
	return false
}
