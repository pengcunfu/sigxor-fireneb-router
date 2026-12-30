package proxy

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

	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/stats"
)

func TestUpstreamPath(t *testing.T) {
	cases := []struct{ protocol, base, req, want string }{
		// Anthropic：base 带 /anthropic，客户端带 /v1
		{config.ProtocolAnthropic, "/anthropic", "/v1/messages", "/anthropic/v1/messages"},
		{config.ProtocolAnthropic, "/anthropic", "/v1/messages/count_tokens", "/anthropic/v1/messages/count_tokens"},
		{config.ProtocolAnthropic, "/anthropic/v1", "/v1/messages", "/anthropic/v1/messages"},
		{config.ProtocolAnthropic, "", "/v1/messages", "/v1/messages"},
		{config.ProtocolAnthropic, "/v1", "/v1/messages", "/v1/messages"},
		// 客户端 ANTHROPIC_BASE_URL 不带 /v1
		{config.ProtocolAnthropic, "/anthropic", "/messages", "/anthropic/v1/messages"},
		{config.ProtocolAnthropic, "/anthropic/v1", "/messages/count_tokens", "/anthropic/v1/messages/count_tokens"},

		// Responses：base 带 /v1（MiniMax）
		{config.ProtocolResponses, "/v1", "/v1/responses", "/v1/responses"},
		// Responses：base 不带 /v1（火山 Ark）
		{config.ProtocolResponses, "/api/coding/v3", "/v1/responses", "/api/coding/v3/responses"},
		{config.ProtocolResponses, "", "/v1/responses", "/v1/responses"},
		{config.ProtocolResponses, "/v1", "/responses", "/v1/responses"},
		{config.ProtocolResponses, "/api/coding/v3", "/responses", "/api/coding/v3/responses"},

		// Chat
		{config.ProtocolChat, "/v1", "/v1/chat/completions", "/v1/chat/completions"},
		{config.ProtocolChat, "/api/coding/v3", "/v1/chat/completions", "/api/coding/v3/chat/completions"},
		{config.ProtocolChat, "", "/v1/chat/completions", "/v1/chat/completions"},
		{config.ProtocolChat, "/v1", "/v1/models", "/v1/models"},
		{config.ProtocolChat, "/v1", "", "/v1"},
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
		{"/v1/messages", nil, config.ProtocolAnthropic},
		{"/v1/messages?beta=true", nil, config.ProtocolAnthropic},
		{"/v1/messages/count_tokens?beta=true", nil, config.ProtocolAnthropic},
		{"/messages", nil, config.ProtocolAnthropic},
		{"/v1/responses", nil, config.ProtocolResponses},
		{"/responses", nil, config.ProtocolResponses},
		{"/v1/responses/compact", nil, config.ProtocolResponses},
		{"/v1/chat/completions", nil, config.ProtocolChat},
		{"/v1/models", map[string]string{"anthropic-version": "2023-06-01"}, config.ProtocolAnthropic},
		{"/v1/models", map[string]string{"anthropic-beta": "foo"}, config.ProtocolAnthropic},
		{"/v1/models", nil, config.ProtocolChat},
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

func TestApplyAuth(t *testing.T) {
	// auth_header 的口径由配置校验决定，这里直接用 JSON 配置构造端点。
	providerJSON := func(extra string) string {
		return `{"default_provider":"p","providers":{"p":{"protocols":{"chat":{"base_url":"http://up"` + extra + `}}}}}`
	}
	cases := []struct {
		name       string
		cfgJSON    string
		wantAuth   string
		wantAPIKey string
	}{
		{"bearer", providerJSON(`, "api_key":"up"`), "Bearer up", ""},
		{"x-api-key", providerJSON(`, "api_key":"up", "auth_header":"x-api-key"`), "", "up"},
		{"both", providerJSON(`, "api_key":"up", "auth_header":"both"`), "Bearer up", "up"},
		{"empty key", providerJSON(""), "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := loadTestConfig(t, c.cfgJSON)
			ep, ok := cfg.Providers["p"].Endpoint(config.ProtocolChat)
			if !ok {
				t.Fatal("配置里缺少 chat 端点")
			}
			req := httptest.NewRequest("POST", "/v1/messages", nil)
			req.Header.Set("Authorization", "Bearer client-dummy")
			req.Header.Set("x-api-key", "client-dummy")
			applyAuth(req, ep)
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
	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard))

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
	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard))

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

	got, captured, err := readRequestModel(req)
	if err != nil {
		t.Fatalf("readRequestModel: %v", err)
	}
	if got != "deepseek-flash" {
		t.Errorf("model = %q, want deepseek-flash", got)
	}
	if string(captured) != body {
		t.Errorf("captured body = %q, want %q", captured, body)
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
	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard))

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

// loadTestConfig 把一段 JSON 写进临时配置文件再加载，返回校验过的配置。
func loadTestConfig(t *testing.T, s string) *config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return cfg
}

// TestHelloProbeHandledLocally 验证 Claude Code 的 HEAD /api/hello 探活
// 由代理本地应答：不转发上游、不写入调用统计，并留下审计日志。
func TestHelloProbeHandledLocally(t *testing.T) {
	var upstreamHits int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		w.WriteHeader(http.StatusNotFound)
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {"p": {"protocols": {"chat": {"base_url": "`+upstream.URL+`"}}}}
	}`)

	statsPath := filepath.Join(t.TempDir(), "calls.db")
	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	var logs strings.Builder
	h := NewProxy(cfg, logx.NewWriterLogger(&logs), WithStats(rec))

	req := httptest.NewRequest(http.MethodHead, "/api/hello", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("探活状态码 = %d, want 200", rr.Code)
	}
	if upstreamHits != 0 {
		t.Errorf("探活被转发到上游 %d 次", upstreamHits)
	}
	records, err := stats.ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Errorf("探活写入了 %d 条调用记录", len(records))
	}
	if logs.Len() != 0 {
		t.Errorf("探活不应写入审计日志: %s", logs.String())
	}
}

// TestAuditLogContainsClientAndResult 验证完成日志包含客户端来源与结果字段。
func TestAuditLogContainsClientAndResult(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"usage":{"input_tokens":5,"output_tokens":2}}`))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "models": {"m": {"provider": "p", "model": "upstream-model"}},
	  "providers": {"p": {"protocols": {"anthropic": {"base_url": "`+upstream.URL+`"}}}}
	}`)

	var logs strings.Builder
	h := NewProxy(cfg, logx.NewWriterLogger(&logs))

	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"m"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	req.Header.Set("User-Agent", "claude-cli/9.9")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body=%s", rr.Code, rr.Body.String())
	}

	line := lastAuditLine(logs.String())
	for _, want := range []string{
		"审计", "client=203.0.113.9", "peer=192.0.2.1",
		"proto=anthropic", "provider=p", "model=upstream-model",
		"status=200", "tokens=5/2", `ua="claude-cli/9.9"`,
	} {
		if !strings.Contains(line, want) {
			t.Errorf("审计日志缺少 %q: %s", want, line)
		}
	}
}

// TestProxyCapturesPayload 验证请求与响应内容会随调用记录写入统计库，
// 面板详情接口可以按 id 读回。
func TestProxyCapturesPayload(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"你好，世界"}}]}`))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {"p": {"protocols": {"chat": {"base_url": "`+upstream.URL+`"}}}}
	}`)

	statsPath := filepath.Join(t.TempDir(), "calls.db")
	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	var logs strings.Builder
	h := NewProxy(cfg, logx.NewWriterLogger(&logs), WithStats(rec))

	reqBody := `{"model":"x","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body=%s", rr.Code, rr.Body.String())
	}

	records, err := stats.ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID == 0 {
		t.Fatalf("调用记录或 id 不对: %+v", records)
	}
	payload, found, err := stats.ReadCallPayload(statsPath, records[0].ID)
	if err != nil || !found {
		t.Fatalf("读取详情失败: found=%v err=%v", found, err)
	}
	if !strings.Contains(payload.RequestBody, `"content":"hi"`) {
		t.Errorf("请求内容不完整: %q", payload.RequestBody)
	}
	if !strings.Contains(payload.ResponseBody, "你好，世界") {
		t.Errorf("响应内容不完整: %q", payload.ResponseBody)
	}
}

// TestTruncatePayloadKeepsTail 验证极端超长请求体保留开头与结尾，
// 不丢最新一轮消息。
func TestTruncatePayloadKeepsTail(t *testing.T) {
	body := strings.Repeat("A", 2048) + "TAIL-MARKER"
	got, truncated := truncatePayloadTo([]byte(body), 1024)
	if !truncated {
		t.Fatal("超长请求体应标记为已截断")
	}
	if !strings.HasPrefix(got, "A") || !strings.HasSuffix(got, "TAIL-MARKER") {
		t.Errorf("截断后应同时保留开头和结尾: head=%q tail=%q", got[:8], got[len(got)-12:])
	}
	if _, truncated := truncatePayloadTo([]byte("short"), 1024); truncated {
		t.Error("短请求体不应标记为已截断")
	}
}

// lastAuditLine 返回最后一条审计日志，方便断言。
func lastAuditLine(s string) string {
	var last string
	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		if strings.Contains(line, "审计") {
			last = line
		}
	}
	return last
}
