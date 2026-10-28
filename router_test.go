package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpstreamPath(t *testing.T) {
	cases := []struct{ protocol, base, req, want string }{
		// Anthropic：base 带 /anthropic，客户端带 /v1
		{ProtocolAnthropic, "/anthropic", "/v1/messages", "/anthropic/v1/messages"},
		{ProtocolAnthropic, "/anthropic", "/v1/messages/count_tokens", "/anthropic/v1/messages/count_tokens"},
		{ProtocolAnthropic, "/anthropic/v1", "/v1/messages", "/anthropic/v1/messages"},
		{ProtocolAnthropic, "", "/v1/messages", "/v1/messages"},
		{ProtocolAnthropic, "/v1", "/v1/messages", "/v1/messages"},
		// 客户端 ANTHROPIC_BASE_URL 不带 /v1
		{ProtocolAnthropic, "/anthropic", "/messages", "/anthropic/v1/messages"},
		{ProtocolAnthropic, "/anthropic/v1", "/messages/count_tokens", "/anthropic/v1/messages/count_tokens"},

		// Responses：base 带 /v1（MiniMax）
		{ProtocolResponses, "/v1", "/v1/responses", "/v1/responses"},
		// Responses：base 不带 /v1（火山 Ark）
		{ProtocolResponses, "/api/coding/v3", "/v1/responses", "/api/coding/v3/responses"},
		{ProtocolResponses, "", "/v1/responses", "/v1/responses"},
		{ProtocolResponses, "/v1", "/responses", "/v1/responses"},
		{ProtocolResponses, "/api/coding/v3", "/responses", "/api/coding/v3/responses"},

		// Chat
		{ProtocolChat, "/v1", "/v1/chat/completions", "/v1/chat/completions"},
		{ProtocolChat, "/api/coding/v3", "/v1/chat/completions", "/api/coding/v3/chat/completions"},
		{ProtocolChat, "", "/v1/chat/completions", "/v1/chat/completions"},
		{ProtocolChat, "/v1", "/v1/models", "/v1/models"},
		{ProtocolChat, "/v1", "", "/v1"},
	}
	for _, c := range cases {
		got := upstreamPath(c.protocol, c.base, c.req)
		if got != c.want {
			t.Errorf("upstreamPath(%q, %q, %q) = %q, want %q", c.protocol, c.base, c.req, got, c.want)
		}
	}
}

func TestDetectProtocol(t *testing.T) {
	cases := []struct {
		path   string
		header map[string]string
		want   string
	}{
		{"/v1/messages", nil, ProtocolAnthropic},
		{"/v1/messages?beta=true", nil, ProtocolAnthropic},
		{"/v1/messages/count_tokens?beta=true", nil, ProtocolAnthropic},
		{"/messages", nil, ProtocolAnthropic},
		{"/v1/responses", nil, ProtocolResponses},
		{"/responses", nil, ProtocolResponses},
		{"/v1/responses/compact", nil, ProtocolResponses},
		{"/v1/chat/completions", nil, ProtocolChat},
		{"/v1/models", map[string]string{"anthropic-version": "2023-06-01"}, ProtocolAnthropic},
		{"/v1/models", map[string]string{"anthropic-beta": "foo"}, ProtocolAnthropic},
		{"/v1/models", nil, ProtocolChat},
	}
	for _, c := range cases {
		req := httptest.NewRequest("POST", c.path, nil)
		for k, v := range c.header {
			req.Header.Set(k, v)
		}
		if got := detectProtocol(req); got != c.want {
			t.Errorf("detectProtocol(%q, %v) = %q, want %q", c.path, c.header, got, c.want)
		}
	}
}

func TestSelectRoute(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-chat" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": [
	    { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" },
	    { "name": "晚高峰", "start": "14:00", "end": "18:00", "provider": "minimax" },
	    { "name": "夜间",   "start": "22:00", "end": "06:00", "provider": "minimax" }
	  ]
	}`)

	at := func(h, m int) time.Time {
		return time.Date(2026, 10, 27, h, m, 0, 0, time.Local)
	}
	cases := []struct {
		h, m int
		want string
	}{
		{6, 0, "deepseek"},
		{8, 59, "deepseek"},
		{9, 0, "minimax"},
		{11, 59, "minimax"},
		{12, 0, "deepseek"},
		{13, 59, "deepseek"},
		{14, 0, "minimax"},
		{17, 59, "minimax"},
		{18, 0, "deepseek"},
		{21, 59, "deepseek"},
		{22, 0, "minimax"},
		{23, 59, "minimax"},
		{0, 0, "minimax"},
		{5, 59, "minimax"},
	}
	for _, c := range cases {
		got, p, _ := SelectRoute(cfg, at(c.h, c.m))
		if got != c.want {
			t.Errorf("%02d:%02d 选择 %q，期望 %q", c.h, c.m, got, c.want)
		}
		if p == nil {
			t.Errorf("%02d:%02d 返回了 nil provider", c.h, c.m)
		}
	}
}

func TestConfigModels(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "models": {
	    "MiniMax-M3": "minimax",
	    "deepseek-pro": { "provider": "deepseek", "model": "deepseek-pro-0901" }
	  },
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": []
	}`)

	if cfg.AutoModel != DefaultAutoModel {
		t.Errorf("auto_model 默认值 = %q, want %q", cfg.AutoModel, DefaultAutoModel)
	}
	if r, _, ok := cfg.LookupModel("minimax-m3"); !ok || r.Provider != "minimax" {
		t.Errorf("大小写不敏感查找失败: %+v, ok=%v", r, ok)
	}
	if r, _, ok := cfg.LookupModel("DEEPSEEK-PRO"); !ok || r.Provider != "deepseek" || r.Model != "deepseek-pro-0901" {
		t.Errorf("对象写法解析失败: %+v, ok=%v", r, ok)
	}
	if _, _, ok := cfg.LookupModel("nope"); ok {
		t.Errorf("未配置的模型不应命中")
	}
	if got := cfg.ModelNames(); len(got) != 2 || got[0] != "MiniMax-M3" || got[1] != "deepseek-pro" {
		t.Errorf("ModelNames = %v", got)
	}
}

func TestSelectRouteForModel(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "auto_model": "router",
	  "models": {
	    "deepseek-flash": "deepseek",
	    "minimax-m3": { "provider": "minimax" }
	  },
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-chat" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": [
	    { "name": "高峰", "start": "09:00", "end": "12:00", "provider": "minimax" }
	  ]
	}`)
	at := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local) // 落在高峰时段

	cases := []struct {
		model      string
		wantName   string
		wantDirect bool
	}{
		{"", "minimax", false},
		{"auto", "minimax", false},
		{"AUTO", "minimax", false},
		{"router", "minimax", false},
		{"ROUTER", "minimax", false},
		{"deepseek-flash", "deepseek", true},
		{"DeepSeek-Flash", "deepseek", true},
		{"minimax-m3", "minimax", true},
		{"gpt-unknown", "minimax", false},
	}
	for _, c := range cases {
		sel := SelectRouteForModel(cfg, at, c.model)
		name, p, w, route := sel.ProviderName, sel.Provider, sel.Window, sel.ModelRoute
		if name != c.wantName || p == nil {
			t.Errorf("model=%q 路由到 %q, want %q", c.model, name, c.wantName)
		}
		if (route != nil) != c.wantDirect {
			t.Errorf("model=%q direct=%v, want %v", c.model, route != nil, c.wantDirect)
		}
		if c.wantDirect && w != nil {
			t.Errorf("model=%q 直连时不应带时段", c.model)
		}
		if !c.wantDirect && w == nil {
			t.Errorf("model=%q 自动路由应带时段", c.model)
		}
	}
}

// 配置了 default_model 时，auto 请求应该走默认模型，
// 客户端自己写的模型名仍然优先。
func TestSelectRouteForDefaultModel(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "default_model": "minimax-m3",
	  "models": {
	    "deepseek-flash": "deepseek",
	    "minimax-m3": "minimax"
	  },
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-chat" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": [
	    { "name": "高峰", "start": "09:00", "end": "12:00", "provider": "minimax" }
	  ]
	}`)
	at := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local) // 落在高峰时段

	// auto 请求忽略时段，改走默认模型。
	sel := SelectRouteForModel(cfg, at, "auto")
	if sel.ProviderName != "minimax" || sel.ModelRoute == nil || !sel.ViaDefault {
		t.Errorf("auto 路由 = %+v, want minimax + ViaDefault", sel)
	}
	if sel.ModelName != "minimax-m3" {
		t.Errorf("默认模型名 = %q, want minimax-m3", sel.ModelName)
	}
	if sel.Window != nil {
		t.Errorf("默认模型路由不应带时段")
	}

	// 客户端显式指定的模型优先于默认模型。
	sel = SelectRouteForModel(cfg, at, "deepseek-flash")
	if sel.ProviderName != "deepseek" || sel.ViaDefault {
		t.Errorf("显式模型路由 = %+v, want deepseek", sel)
	}

	// 未配置的模型名等同于 auto，也走默认模型。
	sel = SelectRouteForModel(cfg, at, "gpt-unknown")
	if sel.ProviderName != "minimax" || !sel.ViaDefault {
		t.Errorf("未配置模型名路由 = %+v, want minimax + ViaDefault", sel)
	}
}

// default_model 必须指向 models 里已有的模型，也不能占用自动路由的保留名。
func TestConfigDefaultModelErrors(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
		want string
	}{
		{
			name: "模型不存在",
			cfg: `{
			  "default_provider": "deepseek",
			  "default_model": "nope",
			  "models": { "deepseek-flash": "deepseek" },
			  "providers": { "deepseek": { "base_url": "https://api.deepseek.com" } },
			  "windows": []
			}`,
			want: "不在 models 中",
		},
		{
			name: "占用保留名",
			cfg: `{
			  "default_provider": "deepseek",
			  "default_model": "auto",
			  "models": { "deepseek-flash": "deepseek" },
			  "providers": { "deepseek": { "base_url": "https://api.deepseek.com" } },
			  "windows": []
			}`,
			want: "保留名",
		},
	}
	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(c.cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 错误 = %v, want 包含 %q", c.name, err, c.want)
		}
	}
}

func TestConfigFlatCompat(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "providers": {
	    "deepseek": {
	      "base_url": "https://api.deepseek.com",
	      "api_key": "sk-test",
	      "model": "deepseek-chat",
	      "override_model": true
	    }
	  },
	  "windows": []
	}`)
	p := cfg.Providers["deepseek"]
	ep, ok := p.Endpoint(ProtocolChat)
	if !ok {
		t.Fatalf("旧版扁平配置没有归一化为 chat 端点")
	}
	if ep.base.Host != "api.deepseek.com" || ep.APIKey != "sk-test" || ep.Model != "deepseek-chat" {
		t.Errorf("归一化结果不对: %+v", ep)
	}
	if !ep.override {
		t.Errorf("override_model 应为 true")
	}
	if ep.auth != AuthBearer {
		t.Errorf("默认 auth = %q, want bearer", ep.auth)
	}
	if _, ok := p.Endpoint(ProtocolAnthropic); ok {
		t.Errorf("旧版配置不应凭空产生 anthropic 端点")
	}
}

func TestConfigEndpointFallback(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "api_key": "provider-key",
	      "model": "provider-model",
	      "override_model": true,
	      "auth_header": "both",
	      "protocols": {
	        "anthropic": { "base_url": "https://a.example/anthropic" },
	        "responses": {
	          "base_url": "https://r.example/v1",
	          "model": "responses-model",
	          "override_model": false,
	          "auth_header": "x-api-key"
	        }
	      }
	    }
	  },
	  "windows": []
	}`)
	p := cfg.Providers["p"]

	a, ok := p.Endpoint(ProtocolAnthropic)
	if !ok {
		t.Fatal("缺少 anthropic 端点")
	}
	if a.APIKey != "provider-key" || a.Model != "provider-model" || !a.override || a.auth != AuthBoth {
		t.Errorf("anthropic 端点回退结果不对: %+v", a)
	}

	r, ok := p.Endpoint(ProtocolResponses)
	if !ok {
		t.Fatal("缺少 responses 端点")
	}
	if r.APIKey != "provider-key" || r.Model != "responses-model" || r.override || r.auth != AuthXAPIKey {
		t.Errorf("responses 端点覆盖结果不对: %+v", r)
	}
}

func TestConfigOverrideDefault(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "protocols": {
	        "chat": { "base_url": "https://x.example/v1", "model": "real-model" },
	        "responses": { "base_url": "https://y.example/v1" }
	      }
	    }
	  },
	  "windows": []
	}`)
	p := cfg.Providers["p"]
	if ep, _ := p.Endpoint(ProtocolChat); !ep.override {
		t.Errorf("配置了 model 时应默认 override=true")
	}
	if ep, _ := p.Endpoint(ProtocolResponses); ep.override {
		t.Errorf("没有 model 时应默认 override=false")
	}
}

func TestConfigErrors(t *testing.T) {
	cases := []struct {
		name string
		json string
		want string
	}{
		{
			name: "缺失 base_url",
			json: `{"default_provider":"p","providers":{"p":{"protocols":{"chat":{}}}},"windows":[]}`,
			want: "缺少 base_url",
		},
		{
			name: "未知协议",
			json: `{"default_provider":"p","providers":{"p":{"protocols":{"unknown":{"base_url":"https://x.example"}}}},"windows":[]}`,
			want: "未知协议",
		},
		{
			name: "override 但没有 model",
			json: `{"default_provider":"p","providers":{"p":{"override_model":true,"protocols":{"chat":{"base_url":"https://x.example"}}}},"windows":[]}`,
			want: "model 为空",
		},
		{
			name: "非法 auth",
			json: `{"default_provider":"p","providers":{"p":{"protocols":{"chat":{"base_url":"https://x.example","auth_header":"token"}}}},"windows":[]}`,
			want: "auth_header 无效",
		},
		{
			name: "没有 protocols 也没有 base_url",
			json: `{"default_provider":"p","providers":{"p":{}},"windows":[]}`,
			want: "至少需要配置一个协议端点",
		},
		{
			name: "default_provider 不存在",
			json: `{"default_provider":"nope","providers":{"p":{"base_url":"https://x.example"}},"windows":[]}`,
			want: "不在 providers 中",
		},
		{
			name: "models 引用不存在的 provider",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":{"provider":"nope"}},"windows":[]}`,
			want: "不存在的 provider",
		},
		{
			name: "models 为空对象",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":null},"windows":[]}`,
			want: "为空",
		},
		{
			name: "models 未指定 provider",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":{}},"windows":[]}`,
			want: "未指定 provider",
		},
		{
			name: "models 使用保留名 auto",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"AUTO":{"provider":"p"}},"windows":[]}`,
			want: "保留名冲突",
		},
		{
			name: "models 大小写重名",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"M":{"provider":"p"},"m":{"provider":"p"}},"windows":[]}`,
			want: "重名",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, []byte(c.json), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("错误 = %v, 期望包含 %q", err, c.want)
			}
		})
	}
}

func TestApplyAuth(t *testing.T) {
	cases := []struct {
		name       string
		ep         *Endpoint
		wantAuth   string
		wantAPIKey string
	}{
		{"bearer", &Endpoint{APIKey: "up", auth: AuthBearer}, "Bearer up", ""},
		{"x-api-key", &Endpoint{APIKey: "up", auth: AuthXAPIKey}, "", "up"},
		{"both", &Endpoint{APIKey: "up", auth: AuthBoth}, "Bearer up", "up"},
		{"empty key", &Endpoint{APIKey: "", auth: AuthBearer}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/messages", nil)
			req.Header.Set("Authorization", "Bearer client-dummy")
			req.Header.Set("x-api-key", "client-dummy")
			applyAuth(req, c.ep)
			if got := req.Header.Get("Authorization"); got != c.wantAuth {
				t.Errorf("Authorization = %q, want %q", got, c.wantAuth)
			}
			if got := req.Header.Get("x-api-key"); got != c.wantAPIKey {
				t.Errorf("x-api-key = %q, want %q", got, c.wantAPIKey)
			}
		})
	}
}

func TestProxyRoutesByProtocol(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"path":      r.URL.Path,
			"query":     r.URL.RawQuery,
			"auth":      r.Header.Get("Authorization"),
			"x_api_key": r.Header.Get("x-api-key"),
			"model":     m["model"],
		})
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "override_model": true,
	      "protocols": {
	        "chat":      { "base_url": "%[1]s/v1",             "api_key": "chat-key",      "model": "chat-model" },
	        "anthropic": { "base_url": "%[1]s/anthropic",      "api_key": "anthropic-key", "model": "anthropic-model" },
	        "responses": { "base_url": "%[1]s/api/coding/v3",  "api_key": "responses-key", "model": "responses-model" }
	      }
	    }
	  },
	  "windows": [
	    { "name": "全天", "start": "00:00", "end": "24:00", "provider": "p" }
	  ]
	}`, upstream.URL))
	h := NewProxy(cfg, &Logger{out: io.Discard})

	cases := []struct {
		name      string
		method    string
		path      string
		headers   map[string]string
		body      string
		wantPath  string
		wantQuery string
		wantAuth  string
		wantModel string
	}{
		{
			name: "anthropic messages", method: "POST", path: "/v1/messages?beta=true",
			headers:  map[string]string{"Content-Type": "application/json", "anthropic-version": "2023-06-01"},
			body:     `{"model":"claude-x","max_tokens":1}`,
			wantPath: "/anthropic/v1/messages", wantQuery: "beta=true",
			wantAuth: "Bearer anthropic-key", wantModel: "anthropic-model",
		},
		{
			name: "anthropic count_tokens", method: "POST", path: "/v1/messages/count_tokens?beta=true",
			headers:  map[string]string{"Content-Type": "application/json", "anthropic-version": "2023-06-01"},
			body:     `{"model":"claude-x","messages":[]}`,
			wantPath: "/anthropic/v1/messages/count_tokens", wantQuery: "beta=true",
			wantAuth: "Bearer anthropic-key", wantModel: "anthropic-model",
		},
		{
			name: "responses with ark-style base", method: "POST", path: "/v1/responses",
			headers:  map[string]string{"Content-Type": "application/json"},
			body:     `{"model":"gpt-x","input":"hi"}`,
			wantPath: "/api/coding/v3/responses",
			wantAuth: "Bearer responses-key", wantModel: "responses-model",
		},
		{
			name: "chat completions", method: "POST", path: "/v1/chat/completions",
			headers:  map[string]string{"Content-Type": "application/json"},
			body:     `{"model":"gpt-x","messages":[]}`,
			wantPath: "/v1/chat/completions",
			wantAuth: "Bearer chat-key", wantModel: "chat-model",
		},
		{
			name: "models with anthropic header", method: "GET", path: "/v1/models",
			headers:  map[string]string{"anthropic-version": "2023-06-01"},
			wantPath: "/anthropic/v1/models", wantAuth: "Bearer anthropic-key",
		},
		{
			name: "models without anthropic header", method: "GET", path: "/v1/models",
			wantPath: "/v1/models", wantAuth: "Bearer chat-key",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			// 客户端 dummy 凭据不应泄漏到上游
			req.Header.Set("Authorization", "Bearer client-dummy")
			req.Header.Set("x-api-key", "client-dummy")
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			var got map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatalf("响应不是 JSON: %v (%s)", err, rr.Body.String())
			}
			if got["path"] != c.wantPath {
				t.Errorf("上游 path = %v, want %s", got["path"], c.wantPath)
			}
			if got["query"] != c.wantQuery {
				t.Errorf("上游 query = %v, want %q", got["query"], c.wantQuery)
			}
			if got["auth"] != c.wantAuth {
				t.Errorf("上游 Authorization = %v, want %s", got["auth"], c.wantAuth)
			}
			if got["x_api_key"] != "" {
				t.Errorf("客户端 x-api-key 泄漏到上游: %v", got["x_api_key"])
			}
			if c.wantModel != "" && got["model"] != c.wantModel {
				t.Errorf("上游 model = %v, want %s", got["model"], c.wantModel)
			}
		})
	}
}

func TestProxyRoutesBySelectedModel(t *testing.T) {
	newUpstream := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(body, &m)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"server": name,
				"model":  m["model"],
				"marker": m["marker"],
				"path":   r.URL.Path,
			})
		}))
	}
	ds := newUpstream("deepseek")
	defer ds.Close()
	mm := newUpstream("minimax")
	defer mm.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "deepseek",
	  "auto_model": "auto",
	  "models": {
	    "deepseek-flash": "deepseek",
	    "minimax-m3": { "provider": "minimax" },
	    "deepseek-pro": { "provider": "deepseek", "model": "deepseek-pro-0901" }
	  },
	  "providers": {
	    "deepseek": {
	      "protocols": {
	        "anthropic": { "base_url": "%[1]s/anthropic", "api_key": "ds-key", "model": "deepseek-flash" },
	        "responses": { "base_url": "%[1]s/ark",       "api_key": "ark-key", "model": "deepseek-ark" }
	      }
	    },
	    "minimax": {
	      "protocols": {
	        "anthropic": { "base_url": "%[2]s/anthropic", "api_key": "mm-key", "model": "MiniMax-M3" }
	      }
	    }
	  },
	  "windows": [
	    { "name": "全天高峰", "start": "00:00", "end": "24:00", "provider": "minimax" }
	  ]
	}`, ds.URL, mm.URL))
	h := NewProxy(cfg, &Logger{out: io.Discard})

	anthropicHeaders := map[string]string{
		"Content-Type":      "application/json",
		"anthropic-version": "2023-06-01",
	}
	cases := []struct {
		name       string
		model      string
		path       string
		headers    map[string]string
		wantServer string
		wantModel  string
		wantPath   string
	}{
		{"auto 按时间窗走 minimax", "auto", "/v1/messages", anthropicHeaders,
			"minimax", "MiniMax-M3", "/anthropic/v1/messages"},
		{"直接选 deepseek-flash", "deepseek-flash", "/v1/messages", anthropicHeaders,
			"deepseek", "deepseek-flash", "/anthropic/v1/messages"},
		{"模型名大小写不敏感", "MINIMAX-M3", "/v1/messages", anthropicHeaders,
			"minimax", "MiniMax-M3", "/anthropic/v1/messages"},
		{"models 指定上游模型", "deepseek-pro", "/v1/messages", anthropicHeaders,
			"deepseek", "deepseek-pro-0901", "/anthropic/v1/messages"},
		{"未知模型回退 auto", "gpt-unknown", "/v1/messages", anthropicHeaders,
			"minimax", "MiniMax-M3", "/anthropic/v1/messages"},
		{"responses 直连用端点模型", "deepseek-flash", "/v1/responses",
			map[string]string{"Content-Type": "application/json"},
			"deepseek", "deepseek-ark", "/ark/responses"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":%q,"marker":"keep","max_tokens":8}`, c.model)
			req := httptest.NewRequest("POST", c.path, strings.NewReader(body))
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			var got map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatalf("响应不是 JSON: %v (%s)", err, rr.Body.String())
			}
			if got["server"] != c.wantServer {
				t.Errorf("上游 = %v, want %s", got["server"], c.wantServer)
			}
			if got["model"] != c.wantModel {
				t.Errorf("上游 model = %v, want %s", got["model"], c.wantModel)
			}
			if got["path"] != c.wantPath {
				t.Errorf("上游 path = %v, want %s", got["path"], c.wantPath)
			}
			if got["marker"] != "keep" {
				t.Errorf("请求体其他字段丢失: %v", got)
			}
		})
	}
}

func TestReadRequestModelRestoresBody(t *testing.T) {
	body := `{"model":" deepseek-flash ","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	got, err := readRequestModel(req)
	if err != nil {
		t.Fatalf("readRequestModel: %v", err)
	}
	if got != "deepseek-flash" {
		t.Errorf("model = %q, want deepseek-flash", got)
	}
	after, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != body {
		t.Errorf("请求体被改变: %q", after)
	}
	if req.ContentLength != int64(len(body)) {
		t.Errorf("ContentLength = %d, want %d", req.ContentLength, len(body))
	}
}

func TestProxyMissingProtocolEndpoint(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {
	    "p": { "protocols": { "chat": { "base_url": "https://chat.example/v1", "api_key": "k", "model": "m" } } }
	  },
	  "windows": []
	}`)
	h := NewProxy(cfg, &Logger{out: io.Discard})

	t.Run("anthropic", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)

		if rr.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rr.Code)
		}
		var got map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got["type"] != "error" {
			t.Errorf("Anthropic 错误结构不对: %s", rr.Body.String())
		}
	})

	t.Run("responses", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)

		if rr.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rr.Code)
		}
		var got map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["error"]; !ok {
			t.Errorf("OpenAI 错误结构不对: %s", rr.Body.String())
		}
	})
}

func TestRewriteModel(t *testing.T) {
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"client-model","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")

	if err := rewriteModel(req, "deepseek-chat"); err != nil {
		t.Fatalf("rewriteModel: %v", err)
	}
	b, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("结果不是合法 JSON: %v (%s)", err, b)
	}
	if m["model"] != "deepseek-chat" {
		t.Errorf("model = %v, want deepseek-chat", m["model"])
	}
	if _, ok := m["messages"]; !ok {
		t.Errorf("其他字段丢失: %s", b)
	}
	if req.ContentLength != int64(len(b)) {
		t.Errorf("ContentLength = %d, want %d", req.ContentLength, len(b))
	}
}

func TestRewriteModelSkipsNonJSON(t *testing.T) {
	body := "not json"
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/plain")
	if err := rewriteModel(req, "x"); err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(req.Body)
	if string(got) != body {
		t.Errorf("非 JSON 请求被修改: %q", got)
	}
}

func TestParseClock(t *testing.T) {
	good := map[string]int{"00:00": 0, "9:05": 545, "23:59": 1439, "24:00": 1440}
	for in, want := range good {
		got, err := parseClock(in)
		if err != nil || got != want {
			t.Errorf("parseClock(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	bad := []string{"", "24:01", "25:00", "12:60", "abc", "12"}
	for _, in := range bad {
		if _, err := parseClock(in); err == nil {
			t.Errorf("parseClock(%q) 应当报错", in)
		}
	}
}

func loadTestConfig(t *testing.T, s string) *Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return cfg
}
