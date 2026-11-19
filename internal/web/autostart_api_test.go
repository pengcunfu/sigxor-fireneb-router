package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestAutostartAPIState 验证注入配置路径后面板能读到开机自启状态。
func TestAutostartAPIState(t *testing.T) {
	dir := t.TempDir()
	handler, err := NewHandler(filepath.Join(dir, "calls.jsonl"), WithAutostart(filepath.Join(dir, "config.json")))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/autostart")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d", res.StatusCode)
	}
	var got struct {
		Supported bool `json:"supported"`
		Enabled   bool `json:"enabled"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	wantSupported := runtime.GOOS == "windows"
	if got.Supported != wantSupported {
		t.Errorf("supported = %v, want %v", got.Supported, wantSupported)
	}
	if !got.Supported && got.Enabled {
		t.Errorf("不支持自启时 enabled 应为 false，实际 %v", got.Enabled)
	}
}

// TestAutostartAPIWithoutConfigPath 验证未注入配置路径时视为不支持，避免写错自启命令。
func TestAutostartAPIWithoutConfigPath(t *testing.T) {
	dir := t.TempDir()
	handler, err := NewHandler(filepath.Join(dir, "calls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/autostart")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		Supported bool `json:"supported"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Supported {
		t.Error("未注入配置路径时 supported 应为 false")
	}
}

// TestAutostartAPIPostRejectsRemote 验证非本机请求不能修改开机自启。
func TestAutostartAPIPostRejectsRemote(t *testing.T) {
	dir := t.TempDir()
	handler, err := NewHandler(filepath.Join(dir, "calls.jsonl"), WithAutostart(filepath.Join(dir, "config.json")))
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/dashboard/api/autostart", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.5:4567"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d, want 403", rec.Code)
	}
}
