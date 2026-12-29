package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fireneb/fireneb-router/internal/config"
)

func TestDashboardConfigAPI(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "listen": "127.0.0.1:4169",
  "log_file": "fireneb-router.log",
  "stats_file": "fireneb-router-calls.jsonl",
  "default_provider": "deepseek",
  "auto_model": "auto",
  "models": {
    "deepseek-flash": { "provider": "deepseek" },
    "minimax-m3": { "provider": "minimax" }
  },
  "providers": {
    "deepseek": {
      "api_key": "sk-ds",
      "model": "deepseek-flash",
      "override_model": true,
      "protocols": {
        "chat": { "base_url": "https://api.deepseek.com" },
        "anthropic": { "base_url": "https://api.deepseek.com/anthropic" }
      }
    },
    "minimax": {
      "api_key": "sk-mm",
      "model": "MiniMax-M3",
      "override_model": true,
      "protocols": {
        "chat": { "base_url": "https://api.minimaxi.com/v1" },
        "anthropic": { "base_url": "https://api.minimaxi.com/anthropic" }
      }
    }
  },
  "windows": [
    { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" }
  ]
}
`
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

	t.Run("读取配置", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/api/config")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d", res.StatusCode)
		}
		var got map[string]any
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got["default_provider"] != "deepseek" {
			t.Errorf("default_provider = %v", got["default_provider"])
		}
		// 相对路径原样返回，不能变成绝对路径。
		if got["log_file"] != "fireneb-router.log" {
			t.Errorf("log_file = %v, want 相对路径", got["log_file"])
		}
	})

	t.Run("保存配置立即生效", func(t *testing.T) {
		var cur map[string]any
		res, err := http.Get(srv.URL + "/dashboard/api/config")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(res.Body).Decode(&cur); err != nil {
			res.Body.Close()
			t.Fatal(err)
		}
		res.Body.Close()

		cur["default_provider"] = "minimax"
		cur["default_model"] = "minimax-m3"
		windows := cur["windows"].([]any)
		windows = append(windows, map[string]any{
			"name": "午间", "start": "12:00", "end": "14:00", "provider": "deepseek",
		})
		cur["windows"] = windows

		body, _ := json.Marshal(cur)
		req, err := http.NewRequest(http.MethodPut, srv.URL+"/dashboard/api/config", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("状态码 = %d: %s", res.StatusCode, b)
		}
		var out map[string]any
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if out["ok"] != true {
			t.Errorf("ok = %v", out["ok"])
		}
		if holder.Get().DefaultProvider != "minimax" {
			t.Errorf("内存 default_provider = %q", holder.Get().DefaultProvider)
		}
		if holder.Get().DefaultModel != "minimax-m3" {
			t.Errorf("内存 default_model = %q", holder.Get().DefaultModel)
		}
		if len(holder.Get().Windows) != 2 {
			t.Errorf("windows 数 = %d, want 2", len(holder.Get().Windows))
		}
		saved, err := config.LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DefaultProvider != "minimax" || len(saved.Windows) != 2 {
			t.Errorf("文件未正确保存: provider=%s windows=%d", saved.DefaultProvider, len(saved.Windows))
		}
	})

	t.Run("非法配置还原", func(t *testing.T) {
		before, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPut, srv.URL+"/dashboard/api/config",
			strings.NewReader(`{"default_provider":"nope","providers":{},"windows":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("状态码 = %d, want 400", res.StatusCode)
		}
		after, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Errorf("非法配置后文件被改坏了")
		}
		if holder.Get().DefaultProvider != "minimax" {
			t.Errorf("内存配置被非法写入污染了")
		}
	})

	t.Run("listen 变更提示重启", func(t *testing.T) {
		var cur map[string]any
		res, err := http.Get(srv.URL + "/dashboard/api/config")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(res.Body).Decode(&cur); err != nil {
			res.Body.Close()
			t.Fatal(err)
		}
		res.Body.Close()
		cur["listen"] = "127.0.0.1:4170"
		body, _ := json.Marshal(cur)
		req, err := http.NewRequest(http.MethodPut, srv.URL+"/dashboard/api/config", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			OK              bool     `json:"ok"`
			RestartRequired []string `json:"restart_required"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if !out.OK {
			t.Fatal("ok=false")
		}
		found := false
		for _, k := range out.RestartRequired {
			if k == "listen" {
				found = true
			}
		}
		if !found {
			t.Errorf("restart_required = %v, want 含 listen", out.RestartRequired)
		}
	})

	t.Run("非本机写配置被拒绝", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/dashboard/api/config",
			strings.NewReader(`{}`))
		req.RemoteAddr = "203.0.113.7:12345"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("状态码 = %d, want 403", rr.Code)
		}
	})

	t.Run("打开配置文件位置", func(t *testing.T) {
		var got string
		h, err := NewHandler(filepath.Join(dir, "calls.jsonl"),
			WithConfig(holder),
			WithReveal(func(p string) error { got = p; return nil }))
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, "/dashboard/api/config/reveal", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("状态码 = %d: %s", rr.Code, rr.Body.String())
		}
		if got != cfgPath {
			t.Errorf("定位路径 = %q, want %q", got, cfgPath)
		}
	})

	t.Run("非本机打开配置文件位置被拒绝", func(t *testing.T) {
		called := false
		h, err := NewHandler(filepath.Join(dir, "calls.jsonl"),
			WithConfig(holder),
			WithReveal(func(string) error { called = true; return nil }))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/dashboard/api/config/reveal", nil)
		req.RemoteAddr = "203.0.113.7:12345"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("状态码 = %d, want 403", rr.Code)
		}
		if called {
			t.Error("远程请求不应触发本机文件管理器")
		}
	})
}
