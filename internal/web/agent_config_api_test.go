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

	"github.com/fireneb/fireneb-router/internal/config"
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
	content := "model = \"auto\"\nmodel_provider = \"fireneb-router\"\n"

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
		if len(body.Targets) != 5 {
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

func TestAgentSetupClaudeContextLength(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfgPath := filepath.Join(home, "config.json")
	raw := `{
  "listen": "127.0.0.1:4169",
  "default_provider": "a",
  "providers": {
    "a": {
      "api_key": "sk-a",
      "model": "m",
      "context_length": 200000,
      "protocols": { "anthropic": { "base_url": "https://a.example" } }
    }
  },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(filepath.Join(home, "stats.db"), WithConfig(config.NewConfigHolder(cfgPath, cfg)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/dashboard/api/agent-setup/claude")
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		ContextLength int `json:"context_length"`
	}
	if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
		res.Body.Close()
		t.Fatal(err)
	}
	res.Body.Close()
	if st.ContextLength != 200000 {
		t.Fatalf("status.context_length = %d，期望 200000", st.ContextLength)
	}

	res, err = http.Post(srv.URL+"/dashboard/api/agent-setup/claude/apply", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("接入状态码 = %d: %s", res.StatusCode, body)
	}

	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	if got := root.Env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"]; got != "200000" {
		t.Fatalf("CLAUDE_CODE_MAX_CONTEXT_TOKENS = %q，期望 \"200000\"", got)
	}
}

func TestAgentSetupCodexWritesCatalogSlugs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfgPath := filepath.Join(home, "config.json")
	raw := `{
  "listen": "127.0.0.1:4169",
  "default_provider": "a",
  "providers": {
    "a": {
      "api_key": "sk-a",
      "model": "m",
      "context_length": 1048576,
      "protocols": { "responses": { "base_url": "https://a.example" } }
    }
  },
  "models": {
    "deepseek-flash": { "provider": "a" },
    "minimax-m3": { "provider": "a", "context_length": 128000 }
  },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(filepath.Join(home, "stats.db"), WithConfig(config.NewConfigHolder(cfgPath, cfg)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := http.Post(srv.URL+"/dashboard/api/agent-setup/codex/apply", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("接入状态码 = %d: %s", res.StatusCode, body)
	}

	data, err := os.ReadFile(filepath.Join(home, ".codex", "models.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cat struct {
		Models []struct {
			Slug          string `json:"slug"`
			ContextWindow int    `json:"context_window"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &cat); err != nil {
		t.Fatal(err)
	}
	got := make(map[string]int, len(cat.Models))
	for _, m := range cat.Models {
		got[m.Slug] = m.ContextWindow
	}
	if len(cat.Models) != 1 || got["auto"] != 1048576 {
		t.Errorf("models.json 应只包含 auto（1048576）：%+v", cat.Models)
	}

	tomlData, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tomlData), "model_catalog_json") {
		t.Fatalf("config.toml 未指向 models.json：\n%s", tomlData)
	}
}

func TestAgentSetupAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfgPath := filepath.Join(home, ".codex", "config.toml")
	original := "model = \"gpt-5\"\nmodel_provider = \"other\"\n\n[model_providers.other]\nname = \"Other\"\nbase_url = \"https://other.example/v1\"\n"
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	handler, err := NewHandler(filepath.Join(home, "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	type status struct {
		Integrated bool   `json:"integrated"`
		Endpoint   string `json:"endpoint"`
		CanRestore bool   `json:"can_restore"`
		Current    string `json:"current"`
	}

	readStatus := func(t *testing.T) status {
		t.Helper()
		res, err := http.Get(srv.URL + "/dashboard/api/agent-setup/codex")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d", res.StatusCode)
		}
		var st status
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	st := readStatus(t)
	if st.Integrated || st.CanRestore || !strings.Contains(st.Current, "other") {
		t.Fatalf("初始状态 = %+v", st)
	}
	if st.Endpoint != "http://127.0.0.1:4169" {
		t.Fatalf("接入地址 = %q", st.Endpoint)
	}

	res, err := http.Post(srv.URL+"/dashboard/api/agent-setup/codex/apply", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("接入状态码 = %d: %s", res.StatusCode, body)
	}

	st = readStatus(t)
	if !st.Integrated || !st.CanRestore {
		t.Fatalf("接入后状态 = %+v", st)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `model_provider = "fireneb-router"`) {
		t.Fatalf("接入后配置 = %s", data)
	}

	res2, err := http.Post(srv.URL+"/dashboard/api/agent-setup/codex/restore", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res2.Body)
		t.Fatalf("还原状态码 = %d: %s", res2.StatusCode, body)
	}
	restored, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != original {
		t.Fatalf("还原后配置 = %s", restored)
	}
	st = readStatus(t)
	if st.Integrated || st.CanRestore {
		t.Fatalf("还原后状态 = %+v", st)
	}

	// 重复还原应返回 400，而不是 200 空操作。
	res3, err := http.Post(srv.URL+"/dashboard/api/agent-setup/codex/restore", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res3.Body.Close()
	if res3.StatusCode != http.StatusBadRequest {
		t.Fatalf("重复还原状态码 = %d", res3.StatusCode)
	}
}
