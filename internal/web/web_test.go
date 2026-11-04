package web

import (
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
		if !strings.Contains(string(body), "Fireneb Router") {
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

	// 图表库随二进制内嵌，面板不依赖外网 CDN。
	t.Run("图表库", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/echarts.min.js")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Errorf("Content-Type = %q, want javascript", ct)
		}
		body, _ := io.ReadAll(res.Body)
		if len(body) < 1024 {
			t.Fatalf("图表库内容过短: %d 字节", len(body))
		}
		if !strings.Contains(string(body[:2048]), "ECharts") {
			t.Errorf("返回的不是 ECharts 产物: %s", body[:min(200, len(body))])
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
