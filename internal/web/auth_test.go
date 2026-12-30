package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pengcunfu/sigxor-router/internal/config"
)

func newAdminTestServer(t *testing.T, opts ...dashOption) *httptest.Server {
	t.Helper()
	handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"), opts...)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func doJSON(t *testing.T, method, url string, body string, headers map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.NewDecoder(res.Body).Decode(&got)
	res.Body.Close()
	return res, got
}

func TestAdminTokenGuardsPanelAPI(t *testing.T) {
	srv := newAdminTestServer(t, WithAdminToken("secret-token"))
	auth := map[string]string{AdminTokenHeader: "secret-token"}

	t.Run("无令牌拒绝", func(t *testing.T) {
		res, body := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/stats", "", nil)
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d, want 401", res.StatusCode)
		}
		if body["code"] != "admin_token_required" {
			t.Errorf("code = %v, want admin_token_required", body["code"])
		}
	})

	t.Run("令牌头放行", func(t *testing.T) {
		res, _ := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/stats", "", auth)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
	})

	t.Run("Bearer 放行", func(t *testing.T) {
		res, _ := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/stats", "", map[string]string{
			"Authorization": "Bearer secret-token",
		})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
	})

	t.Run("错误令牌拒绝", func(t *testing.T) {
		res, _ := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/stats", "", map[string]string{
			AdminTokenHeader: "wrong",
		})
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d, want 401", res.StatusCode)
		}
	})

	t.Run("会话匿名可探测", func(t *testing.T) {
		res, body := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/session", "", nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		if body["admin_required"] != true || body["admin_ok"] != false {
			t.Errorf("session = %v, want required=true ok=false", body)
		}
	})

	t.Run("会话带令牌已登录", func(t *testing.T) {
		_, body := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/session", "", auth)
		if body["admin_required"] != true || body["admin_ok"] != true {
			t.Errorf("session = %v, want required=true ok=true", body)
		}
	})

	t.Run("健康检查匿名", func(t *testing.T) {
		res, body := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/health", "", nil)
		if res.StatusCode != http.StatusOK || body["ok"] != true {
			t.Errorf("健康检查 = %d %v", res.StatusCode, body)
		}
	})

	t.Run("SSE 匿名", func(t *testing.T) {
		// 未注入 recorder 时应得到 501，而不是鉴权层的 401。
		res, _ := doJSON(t, http.MethodGet, srv.URL+"/dashboard/api/stream", "", nil)
		if res.StatusCode != http.StatusNotImplemented {
			t.Fatalf("状态码 = %d, want 501", res.StatusCode)
		}
	})

	t.Run("静态页匿名", func(t *testing.T) {
		res, _ := doJSON(t, http.MethodGet, srv.URL+"/dashboard/", "", nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
	})
}

// TestAdminTokenAllowsRemoteWrites 验证令牌校验通过后，远程请求可以执行写操作。
func TestAdminTokenAllowsRemoteWrites(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(config.Template), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("加载配置模板失败: %v", err)
	}
	holder := config.NewConfigHolder(cfgPath, cfg)

	handler, err := NewHandler(filepath.Join(dir, "calls.db"),
		WithAdminToken("secret-token"),
		WithConfig(holder),
	)
	if err != nil {
		t.Fatal(err)
	}

	do := func(headers map[string]string) int {
		req := httptest.NewRequest(http.MethodPost, "/dashboard/api/model", strings.NewReader(`{"model":""}`))
		req.Header.Set("Content-Type", "application/json")
		// 模拟公网来源：本机规则本来会拒绝这类写操作。
		req.RemoteAddr = "203.0.113.9:54321"
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr.Code
	}

	if code := do(nil); code != http.StatusUnauthorized {
		t.Errorf("无令牌写操作状态码 = %d, want 401", code)
	}
	if code := do(map[string]string{AdminTokenHeader: "secret-token"}); code != http.StatusOK {
		t.Errorf("带令牌写操作状态码 = %d, want 200", code)
	}
}

// TestNoAdminTokenKeepsLoopbackOnly 验证未配置令牌时保持原有的本机限制。
func TestNoAdminTokenKeepsLoopbackOnly(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(config.Template), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("加载配置模板失败: %v", err)
	}
	handler, err := NewHandler(filepath.Join(dir, "calls.db"), WithConfig(config.NewConfigHolder(cfgPath, cfg)))
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/dashboard/api/model", strings.NewReader(`{"model":""}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.9:54321"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("远程写操作状态码 = %d, want 403", rr.Code)
	}

	// 未配置令牌时会话接口应直接报告无需登录。
	sessReq := httptest.NewRequest(http.MethodGet, "/dashboard/api/session", nil)
	sessRR := httptest.NewRecorder()
	handler.ServeHTTP(sessRR, sessReq)
	if sessRR.Code != http.StatusOK || !strings.Contains(sessRR.Body.String(), `"admin_required": false`) {
		t.Errorf("session = %d %s", sessRR.Code, sessRR.Body.String())
	}
}
