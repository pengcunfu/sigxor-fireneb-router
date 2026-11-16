package agentcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupOptions(home string) SetupOptions {
	return SetupOptions{Home: home, Listen: "127.0.0.1:4169", AutoModel: "auto"}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEndpointForListen(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:4169": "http://127.0.0.1:4169",
		"0.0.0.0:4169":   "http://127.0.0.1:4169",
		":4169":          "http://127.0.0.1:4169",
		"localhost:4169": "http://localhost:4169",
		"":               "http://127.0.0.1:4169",
	}
	for in, want := range cases {
		if got := EndpointForListen(in); got != want {
			t.Fatalf("EndpointForListen(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestEndpointMatches(t *testing.T) {
	expected := "http://127.0.0.1:4169"
	if !endpointMatches("http://127.0.0.1:4169", expected) {
		t.Fatal("同一地址应匹配")
	}
	if !endpointMatches("http://localhost:4169", expected) {
		t.Fatal("localhost 应匹配回环地址")
	}
	if endpointMatches("https://127.0.0.1:4169", expected) {
		t.Fatal("协议不同不应匹配")
	}
	if endpointMatches("http://127.0.0.1:4168", expected) {
		t.Fatal("端口不同不应匹配")
	}
	if endpointMatches("https://api.anthropic.com", expected) {
		t.Fatal("外部地址不应匹配")
	}
}

func TestClaudeSetupApplyAndRestore(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "settings.json")
	original := `{
  "env": {
    "ANTHROPIC_BASE_URL": "https://api.other.com",
    "ANTHROPIC_AUTH_TOKEN": "sk-other",
    "ANTHROPIC_MODEL": "claude-other"
  },
  "theme": "dark"
}
`
	writeTestFile(t, path, original)
	opts := setupOptions(home)

	st, err := GetSetupStatus(ClaudeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Integrated || !strings.Contains(st.Current, "api.other.com") {
		t.Fatalf("初始状态 = %+v", st)
	}
	if st.CanRestore {
		t.Fatal("尚未接入时不应有可还原快照")
	}

	res, err := ApplySetup(ClaudeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Snapshot || len(res.Changed) == 0 {
		t.Fatalf("接入结果 = %+v", res)
	}

	st, err = GetSetupStatus(ClaudeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Integrated || !st.CanRestore {
		t.Fatalf("接入后状态 = %+v", st)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	env, _ := root["env"].(map[string]any)
	checks := map[string]string{
		"ANTHROPIC_BASE_URL":             "http://127.0.0.1:4169",
		"ANTHROPIC_AUTH_TOKEN":           "fireneb-router-local",
		"ANTHROPIC_MODEL":                "auto",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  "auto",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "auto",
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   "auto",
	}
	for k, want := range checks {
		if got, _ := env[k].(string); got != want {
			t.Fatalf("env.%s = %q，期望 %q", k, got, want)
		}
	}
	if root["theme"] != "dark" {
		t.Fatal("接入不应丢掉无关配置")
	}

	// 再次接入不应覆盖第一次保存的快照。
	res, err = ApplySetup(ClaudeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Snapshot {
		t.Fatal("重复接入不应新建快照")
	}
	if len(res.Changed) != 0 {
		t.Fatalf("配置已一致时不应再写文件: %+v", res)
	}

	res, err = RestoreSetup(ClaudeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changed) == 0 {
		t.Fatal("还原应报告变更文件")
	}
	restored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != original {
		t.Fatalf("还原内容 = %q", restored)
	}
	st, err = GetSetupStatus(ClaudeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Integrated || st.CanRestore {
		t.Fatalf("还原后状态 = %+v", st)
	}
}

func TestCodexSetupApplyAndRestore(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "config.toml")
	modelsPath := filepath.Join(home, ".codex", "models.json")
	writeTestFile(t, modelsPath, `{"models": []}`)
	original := `model = "gpt-5"
model_provider = "other"

[model_providers.other]
name = "Other"
base_url = "https://other.example/v1"

# 保留这段注释
[windows]
sandbox = "unelevated"
`
	writeTestFile(t, path, original)
	opts := setupOptions(home)

	st, err := GetSetupStatus(CodexTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Integrated || !strings.Contains(st.Current, "other") {
		t.Fatalf("初始状态 = %+v", st)
	}

	res, err := ApplySetup(CodexTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Snapshot || len(res.Changed) == 0 {
		t.Fatalf("接入结果 = %+v", res)
	}

	st, err = GetSetupStatus(CodexTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Integrated || !st.CanRestore {
		t.Fatalf("接入后状态 = %+v", st)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		`model = "auto"`,
		`model_provider = "fireneb-router"`,
		`base_url = "http://127.0.0.1:4169/v1"`,
		`wire_api = "responses"`,
		`name = "Fireneb Router"`,
		`experimental_bearer_token = "fireneb-router-local"`,
		`# 保留这段注释`,
		`[model_providers.other]`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("配置缺少 %q：\n%s", want, text)
		}
	}
	if !strings.Contains(text, `model_catalog_json = "`+strings.ReplaceAll(modelsPath, `\`, `\\`)+`"`) {
		t.Fatalf("未写入 models.json 目录：\n%s", text)
	}

	// 再次接入不重复保存快照。
	res, err = ApplySetup(CodexTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Snapshot {
		t.Fatal("重复接入不应新建快照")
	}

	if _, err := RestoreSetup(CodexTarget, opts); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != original {
		t.Fatalf("还原内容 = %q", restored)
	}
}

func TestSetupRestoreDeletesCreatedFile(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "settings.json")
	opts := setupOptions(home)

	if _, err := ApplySetup(ClaudeTarget, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("接入后应创建 settings.json: %v", err)
	}
	if _, err := RestoreSetup(ClaudeTarget, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("还原后应删除原先不存在的文件: %v", err)
	}
}

func TestRestoreWithoutSnapshot(t *testing.T) {
	home := t.TempDir()
	if _, err := RestoreSetup(ClaudeTarget, setupOptions(home)); err == nil {
		t.Fatal("没有快照时还原应报错")
	}
}

func TestSetupStatusUnknownTarget(t *testing.T) {
	if _, err := GetSetupStatus("nope", setupOptions(t.TempDir())); err == nil {
		t.Fatal("未知目标应报错")
	}
}
