package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPanelAssetMiddlewareProxiesDashboardAPI(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dashboard/api/health" {
			t.Errorf("后端收到路径 = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer backend.Close()

	app := NewApp(backend.URL)
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("asset:" + r.URL.Path))
	})
	handler := app.assetMiddleware(fallback)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/dashboard/api/health", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != `{"ok":true}` {
		t.Errorf("响应 = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	handler.ServeHTTP(rec, req)
	if rec.Body.String() != "asset:/assets/app.js" {
		t.Errorf("静态资源应走 Wails 资源处理，响应 = %q", rec.Body.String())
	}
}
