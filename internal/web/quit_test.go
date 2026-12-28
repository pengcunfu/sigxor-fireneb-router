package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestQuitEndpoint(t *testing.T) {
	t.Run("未注入回调时不存在", func(t *testing.T) {
		srv := newAdminTestServer(t)
		res, _ := doJSON(t, http.MethodPost, srv.URL+"/dashboard/api/quit", "", map[string]string{PanelQuitHeader: "1"})
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("状态码 = %d, want 404", res.StatusCode)
		}
	})

	t.Run("缺少面板标记头拒绝", func(t *testing.T) {
		srv := newAdminTestServer(t, WithQuit(func() {}))
		res, _ := doJSON(t, http.MethodPost, srv.URL+"/dashboard/api/quit", "", nil)
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("状态码 = %d, want 403", res.StatusCode)
		}
	})

	t.Run("非本机请求拒绝", func(t *testing.T) {
		called := false
		handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"), WithQuit(func() { called = true }))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/dashboard/api/quit", nil)
		req.RemoteAddr = "203.0.113.9:54321"
		req.Header.Set(PanelQuitHeader, "1")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, want 403", rec.Code)
		}
		if called {
			t.Fatal("非本机请求不应触发退出回调")
		}
	})

	t.Run("本机面板请求触发退出", func(t *testing.T) {
		done := make(chan struct{})
		srv := newAdminTestServer(t, WithQuit(func() { close(done) }))
		res, _ := doJSON(t, http.MethodPost, srv.URL+"/dashboard/api/quit", "", map[string]string{PanelQuitHeader: "1"})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("未触发退出回调")
		}
	})
}
