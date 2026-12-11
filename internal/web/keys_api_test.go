package web

import (
	"net/http/httptest"
	"testing"
)

func TestPublicBaseDesktopShell(t *testing.T) {
	// 桌面壳会把 Host 伪造成 wails.localhost；即使标记了本机请求，
	// 也不能把这个伪主机名当成客户端可访问地址。
	r := httptest.NewRequest("GET", "http://wails.localhost/dashboard/api/keys", nil)
	r = r.WithContext(WithLocalRequest(r.Context()))
	if host, scheme, ok := publicBase(r, "127.0.0.1:4169"); ok {
		t.Fatalf("桌面壳请求不应覆盖 Base URL: %s://%s", scheme, host)
	}
}

func TestPublicBaseWailsHostWithoutMarker(t *testing.T) {
	r := httptest.NewRequest("GET", "http://wails.localhost/dashboard/api/keys", nil)
	if host, scheme, ok := publicBase(r, "127.0.0.1:4169"); ok {
		t.Fatalf("wails.localhost 应视为本机: %s://%s", scheme, host)
	}
}

func TestPublicBaseRemoteHost(t *testing.T) {
	r := httptest.NewRequest("GET", "http://router.example.com/dashboard/api/keys", nil)
	host, scheme, ok := publicBase(r, "127.0.0.1:4169")
	if !ok || host != "router.example.com" || scheme != "http" {
		t.Fatalf("外部域名 Base = %s://%s (ok=%v), want http://router.example.com", scheme, host, ok)
	}
}

func TestPublicBaseForwardedProto(t *testing.T) {
	r := httptest.NewRequest("GET", "http://router.example.com/dashboard/api/keys", nil)
	r.Header.Set("X-Forwarded-Host", "api.example.com")
	r.Header.Set("X-Forwarded-Proto", "https")
	host, scheme, ok := publicBase(r, "127.0.0.1:4169")
	if !ok || host != "api.example.com" || scheme != "https" {
		t.Fatalf("反代 Base = %s://%s (ok=%v), want https://api.example.com", scheme, host, ok)
	}
}
