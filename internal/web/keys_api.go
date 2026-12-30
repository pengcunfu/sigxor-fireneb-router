package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/agentcfg"
	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/keys"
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

	// 运行快速接入里的 curl：服务端代发一次真实的 chat completions 请求并返回结果，
	// 避免桌面壳或浏览器跨域直连代理端口。
	mux.HandleFunc("POST /dashboard/api/keys/test", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机运行测试请求"})
			return
		}
		if o.keys == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "凭证存储未启用"})
			return
		}
		var body struct {
			KeyID  string `json:"key_id"`
			Model  string `json:"model"`
			Prompt string `json:"prompt"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, maxKeyBodyBytes)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		keyID := strings.TrimSpace(body.KeyID)
		if keyID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 key_id"})
			return
		}
		token := ""
		for _, k := range o.keys.List() {
			if k.ID == keyID {
				token = k.Token
				break
			}
		}
		if token == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "凭证不存在"})
			return
		}
		model := strings.TrimSpace(body.Model)
		if model == "" {
			model = config.DefaultAutoModel
			if cfg := o.currentConfig(); cfg != nil && strings.TrimSpace(cfg.AutoModel) != "" {
				model = strings.TrimSpace(cfg.AutoModel)
			}
		}
		prompt := strings.TrimSpace(body.Prompt)
		if prompt == "" {
			prompt = "你好"
		}
		writeJSON(w, http.StatusOK, o.runKeyTest(r, token, model, prompt))
	})
}

// keyTestResult 是「运行 curl」返回给面板的结果。
type keyTestResult struct {
	OK         bool   `json:"ok"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Model      string `json:"model"`
	URL        string `json:"url"`
	Content    string `json:"content,omitempty"`
	Body       string `json:"body,omitempty"`
	Error      string `json:"error,omitempty"`
}

// runKeyTest 用指定凭证向本地代理发一次 chat completions 请求。
// 上游返回非 2xx 时仍然返回 HTTP 200，把状态码与响应体交给前端展示。
func (o *dashOptions) runKeyTest(r *http.Request, token, model, prompt string) keyTestResult {
	listen := "127.0.0.1:4169"
	if cfg := o.currentConfig(); cfg != nil && strings.TrimSpace(cfg.Listen) != "" {
		listen = cfg.Listen
	}
	target := localTestBase(listen) + "/v1/chat/completions"
	payload, err := json.Marshal(map[string]any{
		"model":    model,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	if err != nil {
		return keyTestResult{Model: model, URL: target, Error: "构造请求失败: " + err.Error()}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return keyTestResult{Model: model, URL: target, Error: "构造请求失败: " + err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 180 * time.Second}
	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return keyTestResult{Model: model, URL: target, DurationMS: elapsed, Error: "请求失败: " + err.Error()}
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	res := keyTestResult{
		OK:         resp.StatusCode >= 200 && resp.StatusCode < 300,
		Status:     resp.StatusCode,
		DurationMS: elapsed,
		Model:      model,
		URL:        target,
		Body:       strings.TrimSpace(string(raw)),
		Content:    extractChatContent(raw),
	}
	if readErr != nil {
		res.Error = "读取响应失败: " + readErr.Error()
	} else if !res.OK {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return res
}

// localTestBase 把监听地址转成服务端可直连的本地代理地址。
// 监听通配地址时改连 127.0.0.1，避免连 0.0.0.0 失败。
func localTestBase(listen string) string {
	listen = strings.TrimSpace(listen)
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		if strings.HasPrefix(listen, ":") {
			host, port = "", strings.TrimPrefix(listen, ":")
		} else {
			host, port = "127.0.0.1", "4169"
		}
	}
	if port == "" {
		port = "4169"
	}
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "" || h == "0.0.0.0" || h == "::" {
		h = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(h, port)
}

// extractChatContent 从 OpenAI Chat Completions 响应里取出助手回复文本。
// 解析不出时返回空字符串，由前端展示原始响应。
func extractChatContent(raw []byte) string {
	var v struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
		OutputText string `json:"output_text"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Choices) == 0 {
		return v.OutputText
	}
	choice := v.Choices[0]
	if s, ok := choice.Message.Content.(string); ok && s != "" {
		return s
	}
	if parts, ok := choice.Message.Content.([]any); ok {
		var b strings.Builder
		for _, p := range parts {
			if m, ok := p.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					b.WriteString(text)
				}
			}
		}
		if b.Len() > 0 {
			return b.String()
		}
	}
	return choice.Text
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
