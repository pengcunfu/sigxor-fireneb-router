package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestChangelogEndpoint(t *testing.T) {
	handler, err := NewHandler(filepath.Join(t.TempDir(), "calls.db"), WithChangelog("## [v1.0.0] - 2026-12-11\n\n### 功能\n\n- 测试条目\n"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/changelog")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", res.StatusCode)
	}
	var body struct {
		Markdown string `json:"markdown"`
	}
	raw, _ := io.ReadAll(res.Body)
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, raw)
	}
	if body.Markdown == "" {
		t.Fatal("markdown 为空")
	}
}
