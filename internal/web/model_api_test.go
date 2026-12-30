package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pengcunfu/sigxor-router/internal/config"
)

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
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := config.NewConfigHolder(cfgPath, cfg)

	handler, err := NewHandler(filepath.Join(dir, "calls.jsonl"), WithConfig(holder))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	t.Run("模型列表", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/api/models")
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
		res, err := http.Post(srv.URL+"/dashboard/api/model", "application/json",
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
		saved, err := config.LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DefaultModel != "minimax-m3" {
			t.Errorf("配置文件里的 default_model = %q, want minimax-m3", saved.DefaultModel)
		}
		if holder.Get().DefaultModel != "minimax-m3" {
			t.Errorf("内存里的 default_model = %q, want minimax-m3", holder.Get().DefaultModel)
		}
		if len(saved.Models) != 2 || saved.DefaultProvider != "deepseek" {
			t.Errorf("配置文件被改坏了: %+v", saved)
		}
	})

	t.Run("切回自动路由", func(t *testing.T) {
		res, err := http.Post(srv.URL+"/dashboard/api/model", "application/json",
			strings.NewReader(`{"model":""}`))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		saved, err := config.LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DefaultModel != "" {
			t.Errorf("default_model = %q, want 空", saved.DefaultModel)
		}
	})

	t.Run("未知模型", func(t *testing.T) {
		res, err := http.Post(srv.URL+"/dashboard/api/model", "application/json",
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
		req := httptest.NewRequest("POST", "/dashboard/api/model",
			strings.NewReader(`{"model":"minimax-m3"}`))
		req.RemoteAddr = "203.0.113.7:12345"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("状态码 = %d, want 403", rr.Code)
		}
	})

	t.Run("桌面壳请求被放行", func(t *testing.T) {
		// Wails AssetServer 会把进程内请求的 RemoteAddr 伪造成 192.0.2.1，
		// 中间件用 WithLocalRequest 打标后应放行。
		req := httptest.NewRequest("POST", "/dashboard/api/model",
			strings.NewReader(`{"model":"minimax-m3"}`))
		req.RemoteAddr = "192.0.2.1:1234"
		req = req.WithContext(WithLocalRequest(req.Context()))
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200: %s", rr.Code, rr.Body.String())
		}
		var st modelState
		if err := json.NewDecoder(rr.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		if st.Current != "minimax-m3" {
			t.Errorf("切换后默认模型 = %q, want minimax-m3", st.Current)
		}
	})
}
