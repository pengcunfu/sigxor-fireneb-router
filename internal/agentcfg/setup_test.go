package agentcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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

func TestClaudeSetupContextLength(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude", "settings.json")
	writeTestFile(t, path, `{"env":{"CLAUDE_CODE_MAX_CONTEXT_TOKENS":100000}}`)

	opts := setupOptions(home)
	opts.ContextLength = 200000
	if _, err := ApplySetup(ClaudeTarget, opts); err != nil {
		t.Fatal(err)
	}
	if got := readEnvString(t, path, "CLAUDE_CODE_MAX_CONTEXT_TOKENS"); got != "200000" {
		t.Fatalf("context tokens = %q，期望 \"200000\"", got)
	}

	// 配置里去掉上下文长度后，再次接入应清掉旧值，避免沿用过期窗口。
	opts.ContextLength = 0
	if _, err := ApplySetup(ClaudeTarget, opts); err != nil {
		t.Fatal(err)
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
	if _, ok := env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"]; ok {
		t.Fatal("未配置上下文长度时应删除 CLAUDE_CODE_MAX_CONTEXT_TOKENS")
	}
}

func readEnvString(t *testing.T, path, key string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	env, _ := root["env"].(map[string]any)
	s, _ := env[key].(string)
	return s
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
	opts.ContextLength = 1048576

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

	// models.json 只需要补齐 auto 的 slug，并写入上下文窗口。
	catalog, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	var cat struct {
		Models []struct {
			Slug          string `json:"slug"`
			DisplayName   string `json:"display_name"`
			Description   string `json:"description"`
			ContextWindow int    `json:"context_window"`
		} `json:"models"`
	}
	if err := json.Unmarshal(catalog, &cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Models) != 1 || cat.Models[0].Slug != "auto" {
		t.Fatalf("models.json 应只新增 auto：%+v", cat.Models)
	}
	if cat.Models[0].DisplayName != "auto" {
		t.Fatalf("display_name = %q，期望 auto", cat.Models[0].DisplayName)
	}
	if cat.Models[0].Description != "Fireneb Router · auto" {
		t.Fatalf("description = %q，不能借用上游模型名", cat.Models[0].Description)
	}
	if cat.Models[0].ContextWindow != 1048576 {
		t.Fatalf("models.json auto 上下文 = %d，期望 1048576", cat.Models[0].ContextWindow)
	}
	// 覆盖前必须先备份原模型目录。
	if backups, _ := filepath.Glob(modelsPath + ".bak-*"); len(backups) == 0 {
		t.Fatal("models.json 修改前没有生成备份")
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
	restoredCatalog, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restoredCatalog) != `{"models": []}` {
		t.Fatalf("models.json 未还原 = %q", restoredCatalog)
	}
}

func TestCodexSetupPrunesCatalogToAuto(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	modelsPath := filepath.Join(home, ".codex", "models.json")
	writeTestFile(t, cfgPath, "model = \"auto\"\n")
	original := `{"models":[{"slug":"other","display_name":"Other","context_window":128000},{"slug":"auto","display_name":"auto","context_window":1048576}]}`
	writeTestFile(t, modelsPath, original)

	opts := setupOptions(home)
	opts.ContextLength = 1048576
	res, err := ApplySetup(CodexTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Snapshot {
		t.Fatal("改写模型目录前应保存快照")
	}
	if !containsString(res.Changed, "models.json") {
		t.Fatalf("变更列表应包含 models.json：%+v", res.Changed)
	}

	data, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	var cat struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Models) != 1 || cat.Models[0].Slug != "auto" {
		t.Fatalf("目录应只剩 auto：%+v", cat.Models)
	}
	if backups, _ := filepath.Glob(modelsPath + ".bak-*"); len(backups) == 0 {
		t.Fatal("models.json 改写前没有生成备份")
	}

	if _, err := RestoreSetup(CodexTarget, opts); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != original {
		t.Fatalf("还原后 models.json = %q", restored)
	}
}

func containsString(list []string, want string) bool {
	return slices.Contains(list, want)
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

func TestSetupWritesProvidedToken(t *testing.T) {
	home := t.TempDir()
	token := "fbr_test_token_123"
	opts := setupOptions(home)
	opts.Token = token

	if _, err := ApplySetup(ClaudeTarget, opts); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	env, _ := root["env"].(map[string]any)
	if got, _ := env["ANTHROPIC_AUTH_TOKEN"].(string); got != token {
		t.Fatalf("ANTHROPIC_AUTH_TOKEN = %q，期望 %q", got, token)
	}

	if _, err := ApplySetup(CodexTarget, opts); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `experimental_bearer_token = "`+token+`"`) {
		t.Fatalf("config.toml 未写入真实 token:\n%s", data)
	}
}
