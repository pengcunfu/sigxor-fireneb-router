package web

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ccproxy/internal/stats"
)

func TestDashboardServesPageAndAPI(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.jsonl")

	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	rec.Record(stats.CallRecord{
		Timestamp: time.Now(),
		Provider:  "minimax",
		Window:    "早高峰",
		Protocol:  "anthropic",
		Model:     "MiniMax-M3",
		Method:    "POST",
		Path:      "/v1/messages",
		Status:    200,
		LatencyMS: 812,
		Bytes:     100,
	})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	handler, err := NewHandler(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	t.Run("页面", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		body, _ := io.ReadAll(res.Body)
		if !strings.Contains(string(body), "SigXorRouter 燧岚路由") {
			t.Errorf("返回的不是面板页面: %s", body[:min(200, len(body))])
		}
	})

	t.Run("根路径跳转", func(t *testing.T) {
		client := &http.Client{
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		res, err := client.Get(srv.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusFound {
			t.Fatalf("状态码 = %d, want 302", res.StatusCode)
		}
		if loc := res.Header.Get("Location"); loc != Prefix {
			t.Errorf("Location = %q, want %q", loc, Prefix)
		}
	})

	t.Run("旧前缀跳转", func(t *testing.T) {
		client := &http.Client{
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		res, err := client.Get(srv.URL + "/_ccproxy/api/health")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusMovedPermanently {
			t.Fatalf("状态码 = %d, want 301", res.StatusCode)
		}
		if loc := res.Header.Get("Location"); loc != "/dashboard/api/health" {
			t.Errorf("Location = %q, want /dashboard/api/health", loc)
		}
	})

	t.Run("统计接口", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/api/stats")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var st stats.Stats
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		if st.Total != 1 {
			t.Errorf("总调用 = %d, want 1", st.Total)
		}
		if len(st.ByProvider) != 1 || st.ByProvider[0].Name != "minimax" {
			t.Errorf("provider 分组不对: %+v", st.ByProvider)
		}
		if len(st.ByModel) != 1 || st.ByModel[0].Name != "MiniMax-M3" {
			t.Errorf("模型分组不对: %+v", st.ByModel)
		}
	})

	t.Run("健康检查", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/api/health")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var got map[string]any
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got["ok"] != true {
			t.Errorf("健康检查返回 %v", got)
		}
	})

	// 浏览器入口改为桌面应用提示页；完整面板在 Wails Vue 前端。
	t.Run("桌面提示页", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		body, _ := io.ReadAll(res.Body)
		if !strings.Contains(string(body), "桌面应用") {
			t.Errorf("提示页内容不符合预期: %s", body[:min(200, len(body))])
		}
	})
}

func TestDashboardDoesNotInterceptAPIPaths(t *testing.T) {
	if HandlesPath("/v1/messages") {
		t.Errorf("/v1/messages 不该被当成面板路径")
	}
	if HandlesPath("/v1/chat/completions") {
		t.Errorf("/v1/chat/completions 不该被当成面板路径")
	}
	if HandlesPath("/") {
		t.Errorf("/ 应由 MaybeRedirect 处理，不算 HandlesPath")
	}
	if !HandlesPath("/dashboard/") {
		t.Errorf("/dashboard/ 应该是面板路径")
	}
	if !HandlesPath("/dashboard/api/stats") {
		t.Errorf("/dashboard/api/stats 应该是面板路径")
	}
}

// TestDashboardStreamPushesOnRecord 验证 SSE 在写入新记录后会推送事件。
func TestDashboardStreamPushesOnRecord(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.db")

	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	handler, err := NewHandler(statsPath, WithRecorder(rec))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	// 先读到 ready。
	deadline := time.After(3 * time.Second)
	ready := false
	for !ready {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("连接提前关闭")
			}
			ready = strings.Contains(line, "ready")
		case <-deadline:
			t.Fatal("等待 ready 超时")
		}
	}

	rec.Record(stats.CallRecord{Timestamp: time.Now(), Provider: "p", Status: 200})

	deadline = time.After(3 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("记录写入后连接关闭")
			}
			if strings.Contains(line, "event: stats") {
				return
			}
		case <-deadline:
			t.Fatal("等待推送事件超时")
		}
	}
}

// TestDashboardStreamWithoutRecorder 验证未注入 recorder 时返回 501，前端可据此回退轮询。
func TestDashboardStreamWithoutRecorder(t *testing.T) {
	handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/dashboard/api/stream", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotImplemented {
		t.Errorf("状态码 = %d, want 501", rr.Code)
	}
}
