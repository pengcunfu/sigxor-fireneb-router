package proxy

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/stats"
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
			// OpenAI 的 prompt_tokens 含缓存命中，统计时从输入扣掉，避免和缓存重复计数。
			body: `{"usage":{"prompt_tokens":100,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":64}}}`,
			want: TokenUsage{Input: 36, Output: 5, CacheRead: 64},
		},
		{
			name: "Responses 缓存明细",
			body: `{"usage":{"input_tokens":100,"output_tokens":7,"input_tokens_details":{"cached_tokens":40}}}`,
			want: TokenUsage{Input: 60, Output: 7, CacheRead: 40},
		},
		{
			name: "Anthropic 新版缓存写入明细",
			body: `{"usage":{"input_tokens":20,"output_tokens":3,"cache_read_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":6,"ephemeral_1h_input_tokens":4}}}`,
			want: TokenUsage{Input: 20, Output: 3, CacheRead: 10, CacheWrite: 10},
		},
		{
			name: "中转平铺的缓存写入字段",
			body: `{"usage":{"input_tokens":20,"output_tokens":3,"claude_cache_creation_5_m_tokens":8}}`,
			want: TokenUsage{Input: 20, Output: 3, CacheWrite: 8},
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

// TestIsFirstTokenPayload 验证首字计时只认内容增量帧，控制帧不算。
func TestIsFirstTokenPayload(t *testing.T) {
	cases := []struct {
		name string
		data string
		want bool
	}{
		{"Anthropic 内容增量", `{"type":"content_block_delta","delta":{"type":"text_delta","text":"你"}}`, true},
		{"Anthropic 思考增量", `{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"想"}}`, true},
		{"Anthropic 工具参数", `{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{\"a\":"}}`, true},
		{"Anthropic 消息开始", `{"type":"message_start","message":{"usage":{"input_tokens":10}}}`, false},
		{"Anthropic 消息结束", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`, false},
		{"Anthropic ping", `{"type":"ping"}`, false},
		{"Chat 内容增量", `{"choices":[{"delta":{"content":"你好"}}]}`, true},
		{"Chat 角色帧", `{"choices":[{"delta":{"role":"assistant","content":""}}]}`, false},
		{"Chat 结束帧", `{"choices":[{"delta":{},"finish_reason":"stop"}]}`, false},
		{"Chat 工具调用", `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"read","arguments":""}}]}}]}`, true},
		{"Responses 文本增量", `{"type":"response.output_text.delta","delta":"Hello"}`, true},
		{"Responses 创建事件", `{"type":"response.created","response":{"id":"r"}}`, false},
		{"Responses 完成事件", `{"type":"response.completed","response":{"usage":{"output_tokens":5}}}`, false},
		{"空增量", `{"type":"content_block_delta","delta":{"type":"text_delta","text":""}}`, false},
	}
	for _, c := range cases {
		if got := isFirstTokenPayload([]byte(c.data)); got != c.want {
			t.Errorf("%s: 首字判定 = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestUsageScannerFirstTokenTime 验证流式首个内容帧会记录检测时刻。
func TestUsageScannerFirstTokenTime(t *testing.T) {
	var s usageScanner
	s.begin("text/event-stream", "")
	s.feed([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10}}}\n\n"))
	if !s.firstTokenTime().IsZero() {
		t.Fatal("message_start 不应被当作首字")
	}
	s.feed([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"你好\"}}\n\n"))
	if s.firstTokenTime().IsZero() {
		t.Fatal("首个内容帧应记录首字时刻")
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

// TestUsageScannerAnthropicFinalFrameWins 复现真实上游的行为：
//
// message_start 报 input_tokens=10702（含缓存的总输入），
// message_delta 报 input_tokens=104 + cache_read_input_tokens=7936（未命中 + 缓存）。
// 计费口径是 104+7936+8=8048；旧实现按字段取最大，会得到 10702+7936+8=18646。
func TestUsageScannerAnthropicFinalFrameWins(t *testing.T) {
	var s usageScanner
	s.begin("text/event-stream", "")
	s.feed([]byte(`data: {"type":"message_start","message":{"usage":{"input_tokens":10702,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n\n"))
	s.feed([]byte(`data: {"type":"message_delta","usage":{"input_tokens":104,"output_tokens":8,"cache_read_input_tokens":7936,"cache_creation_input_tokens":0}}` + "\n\n"))

	got := s.finish()
	want := TokenUsage{Input: 104, Output: 8, CacheRead: 7936}
	if got != want {
		t.Fatalf("用量 = %+v, want %+v（总量 %d，want %d）", got, want, got.Total(), want.Total())
	}
	if got.Total() != 8048 {
		t.Errorf("总量 = %d, want 8048（与上游计费口径一致）", got.Total())
	}
}

// TestUsageScannerDeltaOnlyOutput 验证只带 output 的中间帧不会把输入清零。
func TestUsageScannerDeltaOnlyOutput(t *testing.T) {
	var s usageScanner
	s.begin("text/event-stream", "")
	s.feed([]byte(`data: {"message":{"usage":{"input_tokens":500,"cache_read_input_tokens":100}}}` + "\n\n"))
	s.feed([]byte(`data: {"usage":{"output_tokens":42}}` + "\n\n"))

	got := s.finish()
	want := TokenUsage{Input: 500, Output: 42, CacheRead: 100}
	if got != want {
		t.Errorf("用量 = %+v, want %+v", got, want)
	}
}

// TestUsageScannerGzipStream 验证 gzip 压缩的 SSE 也能解析出用量。
func TestUsageScannerGzipStream(t *testing.T) {
	payload := `data: {"type":"message_start","message":{"usage":{"input_tokens":10702,"output_tokens":0}}}` + "\n\n" +
		`data: {"type":"message_delta","usage":{"input_tokens":104,"output_tokens":8,"cache_read_input_tokens":7936}}` + "\n\n"
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(payload))
	_ = zw.Close()

	var s usageScanner
	s.begin("text/event-stream", "gzip")
	s.feed(buf.Bytes())
	got := s.finish()
	want := TokenUsage{Input: 104, Output: 8, CacheRead: 7936}
	if got != want {
		t.Errorf("gzip 流用量 = %+v, want %+v", got, want)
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

	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard), WithStats(rec))
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	records, err := stats.ReadCallRecords(statsPath)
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

	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard), WithStats(rec))
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	records, err := stats.ReadCallRecords(statsPath)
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
	records := []stats.CallRecord{
		{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 10, OutputTokens: 5},
		{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 20, OutputTokens: 7},
		{Timestamp: time.Now(), Provider: "q", Status: 200, InputTokens: 1, OutputTokens: 1},
	}
	st := stats.AggregateStats(records, 10)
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
