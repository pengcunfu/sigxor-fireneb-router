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

// TestExtractTokenUsage 覆盖三种协议以及各家不同的字段叫法。
func TestExtractTokenUsage(t *testing.T) {
	cases := []struct {
		name string
		body string
		want TokenUsage
	}{
		{
			name: "Anthropic 非流式",
			body: `{"id":"x","usage":{"input_tokens":120,"output_tokens":35,"cache_read_input_tokens":8,"cache_creation_input_tokens":4}}`,
			want: TokenUsage{Input: 120, Output: 35, CacheRead: 8, CacheWrite: 4},
		},
		{
			name: "Chat Completions",
			body: `{"choices":[],"usage":{"prompt_tokens":50,"completion_tokens":12,"total_tokens":62}}`,
			want: TokenUsage{Input: 50, Output: 12},
		},
		{
			name: "Responses 非流式",
			body: `{"object":"response","usage":{"input_tokens":30,"output_tokens":9,"total_tokens":39}}`,
			want: TokenUsage{Input: 30, Output: 9},
		},
		{
			name: "Responses 流式",
			body: `{"type":"response.completed","response":{"id":"r","usage":{"input_tokens":70,"output_tokens":21}}}`,
			want: TokenUsage{Input: 70, Output: 21},
		},
		{
			name: "缓存命中放在明细里",
			body: `{"usage":{"prompt_tokens":100,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":64}}}`,
			want: TokenUsage{Input: 100, Output: 5, CacheRead: 64},
		},
		{
			name: "没有用量",
			body: `{"choices":[{"message":{"content":"hi"}}]}`,
			want: TokenUsage{},
		},
	}
	for _, c := range cases {
		got, ok := extractTokenUsage([]byte(c.body))
		if ok != (c.want != TokenUsage{}) {
			t.Errorf("%s: ok = %v, want %v", c.name, ok, c.want != TokenUsage{})
			continue
		}
		if got != c.want {
			t.Errorf("%s: 用量 = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestUsageScannerStream 验证 SSE 流里能把分散的用量合并起来。
func TestUsageScannerStream(t *testing.T) {
	var s usageScanner
	s.begin("text/event-stream", "")
	s.feed([]byte("event: message_start\n"))
	s.feed([]byte(`data: {"type":"message_start","message":{"usage":{"input_tokens":100,"output_tokens":1}}}` + "\n\n"))
	s.feed([]byte("event: message_delta\n"))
	s.feed([]byte(`data: {"type":"message_delta","usage":{"output_tokens":256}}` + "\n\n"))
	s.feed([]byte("data: [DONE]\n\n"))

	got := s.finish()
	want := TokenUsage{Input: 100, Output: 256}
	if got != want {
		t.Errorf("流式用量 = %+v, want %+v", got, want)
	}
}

// TestUsageScannerBody 验证普通 JSON 响应体也能取到用量。
func TestUsageScannerBody(t *testing.T) {
	var s usageScanner
	s.begin("application/json", "")
	s.feed([]byte(`{"usage":{"input_tokens":11,"output_tokens":22}}`))
	got := s.finish()
	want := TokenUsage{Input: 11, Output: 22}
	if got != want {
		t.Errorf("用量 = %+v, want %+v", got, want)
	}
}

// TestProxyRecordsTokenUsage 验证代理会把上游返回的 token 用量记进调用记录。
func TestProxyRecordsTokenUsage(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.jsonl")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"input_tokens":123,"output_tokens":45}}`))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "override_model": true,
	      "protocols": {
	        "chat": { "base_url": "%[1]s/v1", "api_key": "k", "model": "m" }
	      }
	    }
	  }
	}`, upstream.URL))

	rec, err := NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	h := NewProxy(cfg, &Logger{out: io.Discard}, WithStats(rec))
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	records, err := ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("写了 %d 条记录, want 1", len(records))
	}
	if records[0].InputTokens != 123 || records[0].OutputTokens != 45 {
		t.Errorf("token 用量 = %d/%d, want 123/45", records[0].InputTokens, records[0].OutputTokens)
	}
}

// TestProxyRecordsTokenUsageFromStream 验证流式响应里的用量也能统计到。
func TestProxyRecordsTokenUsageFromStream(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.jsonl")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":200,\"output_tokens\":1}}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":310}}\n\n"))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "override_model": true,
	      "protocols": {
	        "anthropic": { "base_url": "%[1]s", "api_key": "k", "model": "m" }
	      }
	    }
	  }
	}`, upstream.URL))

	rec, err := NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	h := NewProxy(cfg, &Logger{out: io.Discard}, WithStats(rec))
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	records, err := ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("写了 %d 条记录, want 1", len(records))
	}
	if records[0].InputTokens != 200 || records[0].OutputTokens != 310 {
		t.Errorf("token 用量 = %d/%d, want 200/310", records[0].InputTokens, records[0].OutputTokens)
	}
}

// TestStatsAggregateTokens 验证统计汇总会把 token 用量加起来。
func TestStatsAggregateTokens(t *testing.T) {
	records := []CallRecord{
		{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 10, OutputTokens: 5},
		{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 20, OutputTokens: 7},
		{Timestamp: time.Now(), Provider: "q", Status: 200, InputTokens: 1, OutputTokens: 1},
	}
	st := aggregateStats(records, 10)
	if st.InputTokens != 31 || st.OutputTokens != 13 || st.TotalTokens != 44 {
		t.Errorf("汇总用量 = %d/%d/%d, want 31/13/44", st.InputTokens, st.OutputTokens, st.TotalTokens)
	}
	if len(st.ByProvider) != 2 {
		t.Fatalf("provider 分组数 = %d, want 2", len(st.ByProvider))
	}
	top := st.ByProvider[0]
	if top.Name != "p" || top.InputTokens != 30 || top.TotalTokens() != 42 {
		t.Errorf("provider %q 的用量 = %d/%d, want p/30/42", top.Name, top.InputTokens, top.TotalTokens())
	}
}

// TestConfigHolderReloadsOnExternalChange 验证配置文件被外部改过后，
// 运行中的代理会跟着更新，不用重启。
func TestConfigHolderReloadsOnExternalChange(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	base := `{
  "default_provider": "deepseek",
  "models": { "deepseek-flash": "deepseek" },
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := newConfigHolder(cfgPath, cfg)
	if holder.Get().DefaultModel != "" {
		t.Fatalf("初始默认模型 = %q, want 空", holder.Get().DefaultModel)
	}

	// 手工改配置文件（另一个面板实例或直接编辑）。
	time.Sleep(10 * time.Millisecond)
	edited := strings.Replace(base, `"default_provider": "deepseek",`,
		`"default_provider": "deepseek", "default_model": "deepseek-flash",`, 1)
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := holder.Get().DefaultModel; got != "deepseek-flash" {
		t.Errorf("外部改配置后默认模型 = %q, want deepseek-flash", got)
	}
}

// TestDashboardModelAPI 验证面板能列出模型并切换默认模型。
func TestDashboardModelAPI(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "default_provider": "deepseek",
  "models": {
    "deepseek-flash": "deepseek",
    "minimax-m3": "minimax"
  },
  "providers": {
    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" },
    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
  },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := newConfigHolder(cfgPath, cfg)

	handler, err := newDashboardHandler(filepath.Join(dir, "calls.jsonl"), WithDashConfig(holder))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	t.Run("模型列表", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/_ccproxy/api/models")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var st modelState
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		if st.Current != "" {
			t.Errorf("当前默认模型 = %q, want 空", st.Current)
		}
		if len(st.Models) != 2 {
			t.Fatalf("模型数 = %d, want 2", len(st.Models))
		}
		if st.Models[0].Name != "deepseek-flash" || st.Models[0].Provider != "deepseek" {
			t.Errorf("模型列表不对: %+v", st.Models)
		}
		if st.Models[1].UpstreamModel != "MiniMax-M3" {
			t.Errorf("上游模型名 = %q, want MiniMax-M3", st.Models[1].UpstreamModel)
		}
	})

	t.Run("切换模型", func(t *testing.T) {
		res, err := http.Post(srv.URL+"/_ccproxy/api/model", "application/json",
			strings.NewReader(`{"model":"minimax-m3"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(res.Body)
			t.Fatalf("状态码 = %d, want 200: %s", res.StatusCode, body)
		}
		var st modelState
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		if st.Current != "minimax-m3" {
			t.Errorf("切换后默认模型 = %q, want minimax-m3", st.Current)
		}
		// 配置已经写进文件。
		saved, err := LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DefaultModel != "minimax-m3" {
			t.Errorf("配置文件里的 default_model = %q, want minimax-m3", saved.DefaultModel)
		}
		// 内存里的配置也跟着换了。
		if holder.Get().DefaultModel != "minimax-m3" {
			t.Errorf("内存里的 default_model = %q, want minimax-m3", holder.Get().DefaultModel)
		}
		// 其他字段没被改坏。
		if len(saved.Models) != 2 || saved.DefaultProvider != "deepseek" {
			t.Errorf("配置文件被改坏了: %+v", saved)
		}
	})

	t.Run("切回自动路由", func(t *testing.T) {
		res, err := http.Post(srv.URL+"/_ccproxy/api/model", "application/json",
			strings.NewReader(`{"model":""}`))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		saved, err := LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DefaultModel != "" {
			t.Errorf("default_model = %q, want 空", saved.DefaultModel)
		}
	})

	t.Run("未知模型", func(t *testing.T) {
		res, err := http.Post(srv.URL+"/_ccproxy/api/model", "application/json",
			strings.NewReader(`{"model":"nope"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("状态码 = %d, want 400", res.StatusCode)
		}
	})

	t.Run("非本机请求被拒绝", func(t *testing.T) {
		// 直接打 handler，把来源地址换成本机以外。
		req := httptest.NewRequest("POST", "/_ccproxy/api/model",
			strings.NewReader(`{"model":"minimax-m3"}`))
		req.RemoteAddr = "203.0.113.7:12345"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("状态码 = %d, want 403", rr.Code)
		}
	})
}
