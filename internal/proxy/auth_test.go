package proxy

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ccproxy/internal/keys"
	"ccproxy/internal/logx"
)

func TestProxyRequiresAccessToken(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "p",
	  "providers": {
	    "p": { "model": "m", "protocols": { "chat": { "base_url": "%s/v1", "api_key": "up-key" } } }
	  },
	  "windows": []
	}`, upstream.URL))

	ks, err := keys.Load(filepath.Join(t.TempDir(), "keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard), WithKeys(ks))

	do := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"auto"}`))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// 尚未创建凭证时不鉴权，保持升级前的一键接入可用。
	if rr := do(""); rr.Code != http.StatusOK {
		t.Fatalf("无凭证时 status = %d, body = %s", rr.Code, rr.Body.String())
	}

	k, err := ks.Create("测试", nil)
	if err != nil {
		t.Fatal(err)
	}

	if rr := do(""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("缺少凭证 status = %d, want 401", rr.Code)
	}
	if rr := do("fbr_wrong"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("错误凭证 status = %d, want 401", rr.Code)
	}
	if rr := do(k.Token); rr.Code != http.StatusOK {
		t.Fatalf("有效凭证 status = %d, body = %s", rr.Code, rr.Body.String())
	}

	// x-api-key 方式同样可用（Anthropic 客户端）。
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"auto"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", k.Token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("x-api-key status = %d, body = %s", rr.Code, rr.Body.String())
	}

	// 同时带两个头时，只要其中一个有效就应放行。
	req = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"auto"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "fbr_wrong")
	req.Header.Set("Authorization", "Bearer "+k.Token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("双头 status = %d, body = %s", rr.Code, rr.Body.String())
	}

	if _, err := ks.Revoke(k.ID); err != nil {
		t.Fatal(err)
	}
	if rr := do(k.Token); rr.Code != http.StatusUnauthorized {
		t.Fatalf("吊销后 status = %d, want 401", rr.Code)
	}
}
