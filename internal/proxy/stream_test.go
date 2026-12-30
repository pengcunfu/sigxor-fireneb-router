package proxy

import (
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

func TestStatusWriterRecordsStatusAndBytes(t *testing.T) {
	rr := httptest.NewRecorder()
	sw := newStatusWriter(rr)

	sw.WriteHeader(http.StatusCreated)
	_, _ = sw.Write([]byte("hello"))

	if sw.Status() != http.StatusCreated {
		t.Errorf("状态码 = %d, want %d", sw.Status(), http.StatusCreated)
	}
	if sw.Bytes() != 5 {
		t.Errorf("字节数 = %d, want 5", sw.Bytes())
	}
}

func TestStatusWriterDefaultsToOK(t *testing.T) {
	rr := httptest.NewRecorder()
	sw := newStatusWriter(rr)
	_, _ = sw.Write([]byte("x"))
	if sw.Status() != http.StatusOK {
		t.Errorf("状态码 = %d, want 200", sw.Status())
	}
}

// TestStatusWriterFirstTokenMS 验证流式首字按内容帧计时，非流式退回首个字节时刻。
func TestStatusWriterFirstTokenMS(t *testing.T) {
	rr := httptest.NewRecorder()
	sw := newStatusWriter(rr)
	sw.Header().Set("Content-Type", "text/event-stream")
	sw.WriteHeader(http.StatusOK)
	sw.startedAt = time.Now().Add(-200 * time.Millisecond)
	sw.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1}}}\n\n"))
	if !sw.usage.firstTokenTime().IsZero() {
		t.Fatal("message_start 控制帧不应算作首字")
	}
	sw.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"你好\"}}\n\n"))
	if !sw.Streaming() {
		t.Fatal("SSE 响应应识别为流式")
	}
	got := sw.FirstTokenMS()
	if got < 150 || got > 350 {
		t.Errorf("流式首字应在 150~350ms 之间, got %d", got)
	}

	rr2 := httptest.NewRecorder()
	sw2 := newStatusWriter(rr2)
	sw2.startedAt = time.Now().Add(-200 * time.Millisecond)
	_, _ = sw2.Write([]byte("hello"))
	if got := sw2.FirstTokenMS(); got < 150 || got > 350 {
		t.Errorf("首个字节到达时间应接近 200ms, got %d", got)
	}

	empty := newStatusWriter(httptest.NewRecorder())
	empty.startedAt = time.Now().Add(-time.Second)
	if got := empty.FirstTokenMS(); got != 0 {
		t.Errorf("没有响应体时首字应为 0, got %d", got)
	}
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	flushed int
}

func (f *flushRecorder) Flush() {
	f.flushed++
	f.ResponseRecorder.Flush()
}

func TestStatusWriterForwardsFlush(t *testing.T) {
	rr := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	sw := newStatusWriter(rr)

	sw.Flush()
	sw.Flush()

	if rr.flushed != 2 {
		t.Errorf("Flush 没有透传到底层, 调用 %d 次, want 2", rr.flushed)
	}
}

// TestProxyStreamsResponseIncrementally 验证统计用的 ResponseWriter 包装器
// 没有破坏 SSE 流式响应。
//
// httputil.ReverseProxy 在 FlushInterval 不为 0 时会把目标 writer 断言成
// http.Flusher，断言失败就不 flush，流式响应会被缓冲到结束才一次性吐出。
// 代理把 FlushInterval 设成 -1，所以包装器必须实现 Flush()。
func TestProxyStreamsResponseIncrementally(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: first\n\n"))
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write([]byte("data: second\n\n"))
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
	  },
	  "windows": [
	    { "name": "全天", "start": "00:00", "end": "24:00", "provider": "p" }
	  ]
	}`, upstream.URL))

	proxy := httptest.NewServer(NewProxy(cfg, logx.NewWriterLogger(io.Discard)))
	defer proxy.Close()

	res, err := http.Get(proxy.URL + "/v1/chat/completions")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	first := make([]byte, len("data: first\n\n"))
	type readResult struct {
		n   int
		err error
	}
	ch := make(chan readResult, 1)
	go func() {
		n, err := io.ReadFull(res.Body, first)
		ch <- readResult{n, err}
	}()

	select {
	case got := <-ch:
		if got.err != nil {
			close(release)
			t.Fatalf("读取首个数据块失败: %v", got.err)
		}
		if string(first) != "data: first\n\n" {
			close(release)
			t.Errorf("首个数据块 = %q, want %q", first, "data: first\n\n")
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("首个数据块没有及时到达，流式响应被缓冲了")
	}

	close(release)
	rest, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(rest), "data: second") {
		t.Errorf("后续数据块缺失: %q", rest)
	}
}

// TestProxyRecordsCallStats 验证代理会把每次转发写成调用记录。
func TestProxyRecordsCallStats(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.jsonl")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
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
	  },
	  "windows": [
	    { "name": "全天", "start": "00:00", "end": "24:00", "provider": "p" }
	  ]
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

	if rr.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rr.Code)
	}

	records, err := stats.ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("写了 %d 条记录, want 1", len(records))
	}
	got := records[0]
	if got.Provider != "p" {
		t.Errorf("provider = %q, want p", got.Provider)
	}
	if got.Protocol != "chat" {
		t.Errorf("protocol = %q, want chat", got.Protocol)
	}
	if got.Model != "m" {
		t.Errorf("model = %q, want m", got.Model)
	}
	if got.Status != 200 {
		t.Errorf("status = %d, want 200", got.Status)
	}
	if got.Window != "全天" {
		t.Errorf("window = %q, want 全天", got.Window)
	}
	if got.Path != "/v1/chat/completions" {
		t.Errorf("path = %q, want /v1/chat/completions", got.Path)
	}
	if got.Bytes != int64(len(`{"ok":true}`)) {
		t.Errorf("bytes = %d, want %d", got.Bytes, len(`{"ok":true}`))
	}
	if got.Upstream == "" {
		t.Errorf("上游地址没有记录")
	}
}

// TestDashboardServesPageAndAPI 验证统计面板的页面与接口都能正常响应。
