package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestNoticeEndpoint(t *testing.T) {
	handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"),
		WithNotice("SigXorRouter 燧岚路由\nNOTICE / 声明\n"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/notice")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", res.StatusCode)
	}
	var body struct {
		Text string `json:"text"`
	}
	raw, _ := io.ReadAll(res.Body)
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, raw)
	}
	if body.Text == "" {
		t.Fatal("声明内容为空")
	}
}

// 声明属于首次进入面板时展示的公共文案，启用管理令牌后也应匿名可读。
func TestNoticeEndpointAnonymousWithAdminToken(t *testing.T) {
	handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"),
		WithNotice("NOTICE / 声明\n"),
		WithAdminToken("secret"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/notice")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", res.StatusCode)
	}
}
