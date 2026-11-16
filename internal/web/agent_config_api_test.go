package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentConfigAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	handler, err := NewHandler(filepath.Join(home, "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	docPath := filepath.Join(home, ".codex", "config.toml")
	content := "model = \"auto\"\nmodel_provider = \"ccproxy\"\n"

	t.Run("列出目标", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/api/agent-configs")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d", res.StatusCode)
		}
		var body struct {
			Targets []struct {
				ID   string `json:"id"`
				Path string `json:"path"`
			} `json:"targets"`
		}
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Targets) != 2 {
			t.Fatalf("目标数量 = %d", len(body.Targets))
		}
	})

	t.Run("保存并读取 TOML", func(t *testing.T) {
		res := putAgentConfig(t, srv.URL, "codex", "config", content)
		if res.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(res.Body)
			t.Fatalf("状态码 = %d: %s", res.StatusCode, body)
		}
		res.Body.Close()

		got, err := os.ReadFile(docPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != content {
			t.Fatalf("磁盘内容 = %q", got)
		}

		res, err = http.Get(srv.URL + "/dashboard/api/agent-configs/codex/config")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var snap struct {
			Path    string `json:"path"`
			Content string `json:"content"`
			Exists  bool   `json:"exists"`
		}
		if err := json.NewDecoder(res.Body).Decode(&snap); err != nil {
			t.Fatal(err)
		}
		if !snap.Exists || snap.Content != content || snap.Path != docPath {
			t.Fatalf("快照 = %+v", snap)
		}
	})

	t.Run("非法 JSON 被拒绝", func(t *testing.T) {
		res := putAgentConfig(t, srv.URL, "codex", "models", `{"models": [}`)
		defer res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("状态码 = %d", res.StatusCode)
		}
		body, _ := io.ReadAll(res.Body)
		if !strings.Contains(string(body), "JSON") {
			t.Fatalf("错误信息 = %s", body)
		}
	})

	t.Run("未知文件返回 404", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/dashboard/api/agent-configs/codex/passwd")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("状态码 = %d", res.StatusCode)
		}
	})
}

func putAgentConfig(t *testing.T, base, target, file, content string) *http.Response {
	t.Helper()
	body, err := json.Marshal(map[string]string{"content": content})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPut, base+"/dashboard/api/agent-configs/"+target+"/"+file, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
