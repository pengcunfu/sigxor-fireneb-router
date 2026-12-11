package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func staticTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	fsys := fstest.MapFS{
		"index.html":     {Data: []byte("<!doctype html><title>web-panel</title>")},
		"assets/app.js":  {Data: []byte("console.log('panel')")},
		"assets/app.css": {Data: []byte("body{color:#111}")},
		"favicon.svg":    {Data: []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")},
	}
	handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"), WithStaticFS(fsys))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestStaticFrontend(t *testing.T) {
	srv := staticTestServer(t)

	get := func(t *testing.T, path string) (*http.Response, string) {
		t.Helper()
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res, string(data)
	}

	t.Run("根路径返回前端首页", func(t *testing.T) {
		res, body := get(t, "/dashboard/")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		if !strings.Contains(body, "web-panel") {
			t.Errorf("返回的不是前端首页: %s", body)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", res.Header.Get("Cache-Control"))
		}
	})

	t.Run("JS 使用模块类型且长期缓存", func(t *testing.T) {
		res, body := get(t, "/dashboard/assets/app.js")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
			t.Errorf("Content-Type = %q", ct)
		}
		if !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
			t.Errorf("Cache-Control = %q, want immutable", res.Header.Get("Cache-Control"))
		}
		if !strings.Contains(body, "console.log") {
			t.Errorf("JS 内容不对: %s", body)
		}
	})

	t.Run("CSS 类型", func(t *testing.T) {
		res, _ := get(t, "/dashboard/assets/app.css")
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
			t.Errorf("Content-Type = %q", ct)
		}
	})

	t.Run("favicon", func(t *testing.T) {
		res, body := get(t, "/dashboard/favicon.svg")
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "<svg") {
			t.Errorf("favicon = %d %s", res.StatusCode, body)
		}
		if ct := res.Header.Get("Content-Type"); ct != "image/svg+xml" {
			t.Errorf("Content-Type = %q", ct)
		}
	})

	t.Run("未知无扩展名路径回退首页", func(t *testing.T) {
		res, body := get(t, "/dashboard/some-route")
		if res.StatusCode != http.StatusOK || !strings.Contains(body, "web-panel") {
			t.Errorf("回退失败: %d %s", res.StatusCode, body)
		}
	})

	t.Run("缺失的静态文件返回 404", func(t *testing.T) {
		res, _ := get(t, "/dashboard/assets/missing.js")
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("状态码 = %d, want 404", res.StatusCode)
		}
	})

	t.Run("未知 API 返回 JSON 404 不回退首页", func(t *testing.T) {
		res, body := get(t, "/dashboard/api/not-exist")
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("状态码 = %d, want 404", res.StatusCode)
		}
		if !strings.Contains(res.Header.Get("Content-Type"), "application/json") || !strings.Contains(body, "接口不存在") {
			t.Errorf("响应不是 JSON 404: %s", body)
		}
	})
}
