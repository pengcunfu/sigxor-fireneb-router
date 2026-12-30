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
	return SetupOptions{
		Home:      home,
		Listen:    "127.0.0.1:4169",
		AutoModel: "auto",
		BackupDir: filepath.Join(home, "Documents", "FNSoftware", "SigxorRouter", "agent-backup"),
	}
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
		"ANTHROPIC_AUTH_TOKEN":           "sigxor-router-local",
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
		`model_provider = "sigxor-router"`,
		`base_url = "http://127.0.0.1:4169/v1"`,
		`wire_api = "responses"`,
		`name = "SigxorRouter"`,
		`experimental_bearer_token = "sigxor-router-local"`,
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
	if cat.Models[0].Description != "SigxorRouter · auto" {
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
	token := "sxr_test_token_123"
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

func TestOpenCodeSetupApplyAndRestore(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "opencode", "opencode.json")
	original := `{
  "theme": "dark",
  "provider": {
    "other": {
      "npm": "@ai-sdk/openai-compatible",
      "options": { "baseURL": "https://other.example/v1" }
    }
  }
}
`
	writeTestFile(t, path, original)
	opts := setupOptions(home)
	opts.Token = "sxr_test_token"
	opts.ContextLength = 128000

	st, err := GetSetupStatus(OpenCodeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Integrated {
		t.Fatalf("初始状态不应为已接入: %+v", st)
	}

	res, err := ApplySetup(OpenCodeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Snapshot || len(res.Changed) == 0 {
		t.Fatalf("接入结果 = %+v", res)
	}
	st, err = GetSetupStatus(OpenCodeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Integrated || !st.CanRestore || st.Model != "auto" {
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
	if root["model"] != "sigxor-router/auto" || root["theme"] != "dark" {
		t.Fatalf("顶层字段 = %+v", root)
	}
	providers, _ := root["provider"].(map[string]any)
	if _, ok := providers["other"]; !ok {
		t.Fatal("接入不应删除其他 provider")
	}
	ours, _ := providers["sigxor-router"].(map[string]any)
	options, _ := ours["options"].(map[string]any)
	if options["baseURL"] != "http://127.0.0.1:4169/v1" || options["apiKey"] != "sxr_test_token" {
		t.Fatalf("provider options = %+v", options)
	}
	models, _ := ours["models"].(map[string]any)
	auto, _ := models["auto"].(map[string]any)
	limit, _ := auto["limit"].(map[string]any)
	if limit["context"] != float64(128000) {
		t.Fatalf("auto limit = %+v", auto)
	}

	// 重复接入不新建快照，内容一致时不再写盘。
	res, err = ApplySetup(OpenCodeTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Snapshot || len(res.Changed) != 0 {
		t.Fatalf("重复接入结果 = %+v", res)
	}

	if _, err := RestoreSetup(OpenCodeTarget, opts); err != nil {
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

func TestPiSetupApplyAndRestore(t *testing.T) {
	home := t.TempDir()
	modelsPath := filepath.Join(home, ".pi", "agent", "models.json")
	settingsPath := filepath.Join(home, ".pi", "agent", "settings.json")
	originalModels := `{
  "providers": {
    "other": { "baseUrl": "https://other.example/v1", "api": "openai-completions", "models": [] }
  }
}
`
	originalSettings := `{
  "theme": "dark",
  "defaultProvider": "other",
  "defaultModel": "other-model"
}
`
	writeTestFile(t, modelsPath, originalModels)
	writeTestFile(t, settingsPath, originalSettings)
	opts := setupOptions(home)
	opts.Token = "sxr_test_token"
	opts.ContextLength = 200000

	st, err := GetSetupStatus(PiTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Integrated || !strings.Contains(st.Current, "other") {
		t.Fatalf("初始状态 = %+v", st)
	}

	res, err := ApplySetup(PiTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Snapshot || !containsString(res.Changed, "models.json") || !containsString(res.Changed, "settings.json") {
		t.Fatalf("接入结果 = %+v", res)
	}
	st, err = GetSetupStatus(PiTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Integrated || !st.CanRestore || st.Model != "auto" {
		t.Fatalf("接入后状态 = %+v", st)
	}

	var modelsRoot map[string]any
	data, err := os.ReadFile(modelsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &modelsRoot); err != nil {
		t.Fatal(err)
	}
	providers, _ := modelsRoot["providers"].(map[string]any)
	if _, ok := providers["other"]; !ok {
		t.Fatal("接入不应删除其他 provider")
	}
	ours, _ := providers["sigxor-router"].(map[string]any)
	if ours["baseUrl"] != "http://127.0.0.1:4169/v1" || ours["api"] != "openai-completions" || ours["apiKey"] != "sxr_test_token" {
		t.Fatalf("pi provider = %+v", ours)
	}
	models, _ := ours["models"].([]any)
	if len(models) != 1 {
		t.Fatalf("pi models = %+v", models)
	}
	first, _ := models[0].(map[string]any)
	if first["id"] != "auto" || first["contextWindow"] != float64(200000) {
		t.Fatalf("pi model 条目 = %+v", first)
	}

	var settingsRoot map[string]any
	data, err = os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &settingsRoot); err != nil {
		t.Fatal(err)
	}
	if settingsRoot["defaultProvider"] != "sigxor-router" || settingsRoot["defaultModel"] != "auto" || settingsRoot["theme"] != "dark" {
		t.Fatalf("settings = %+v", settingsRoot)
	}

	if _, err := RestoreSetup(PiTarget, opts); err != nil {
		t.Fatal(err)
	}
	restoredModels, _ := os.ReadFile(modelsPath)
	restoredSettings, _ := os.ReadFile(settingsPath)
	if string(restoredModels) != originalModels || string(restoredSettings) != originalSettings {
		t.Fatalf("还原内容 = %q / %q", restoredModels, restoredSettings)
	}
}

func TestDSHSetupApplyAndRestore(t *testing.T) {
	home := t.TempDir()
	patchPath := filepath.Join(home, ".dsh", "cordis.patch.yml")
	credPath := filepath.Join(home, ".dsh", ".credentials.yaml")
	originalPatch := `- id: llm-pi-ai
  config:
    providers:
      other:
        apiKeyEnv: OTHER_KEY
        api: openai-completions
        baseURL: https://other.example/v1
        models:
          - id: other-model
`
	originalCred := "OTHER_KEY: sk-other\n"
	writeTestFile(t, patchPath, originalPatch)
	writeTestFile(t, credPath, originalCred)
	opts := setupOptions(home)
	opts.Token = "sxr_test_token"

	st, err := GetSetupStatus(DSHTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Integrated || !strings.Contains(st.Current, "other") {
		t.Fatalf("初始状态 = %+v", st)
	}

	res, err := ApplySetup(DSHTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Snapshot || len(res.Changed) == 0 {
		t.Fatalf("接入结果 = %+v", res)
	}
	st, err = GetSetupStatus(DSHTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Integrated || !st.CanRestore || st.Model != "auto" {
		t.Fatalf("接入后状态 = %+v", st)
	}

	patchData, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	patchText := string(patchData)
	for _, want := range []string{
		"other:",
		"apiKeyEnv: OTHER_KEY",
		"sigxor-router:",
		"apiKeyEnv: SIGXORROUTER_API_KEY",
		"baseURL: http://127.0.0.1:4169/v1",
		"api: openai-completions",
		"maxTokensField: max_tokens",
		"id: agent-default-model",
		"provider: sigxor-router",
		"model: auto",
	} {
		if !strings.Contains(patchText, want) {
			t.Fatalf("cordis.patch.yml 缺少 %q：\n%s", want, patchText)
		}
	}
	credData, err := os.ReadFile(credPath)
	if err != nil {
		t.Fatal(err)
	}
	credText := string(credData)
	if !strings.Contains(credText, "OTHER_KEY: sk-other") || !strings.Contains(credText, "SIGXORROUTER_API_KEY: sxr_test_token") {
		t.Fatalf("凭据文件内容 = %q", credText)
	}

	// 重复接入不新建快照，内容一致时不再写盘。
	res, err = ApplySetup(DSHTarget, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Snapshot || len(res.Changed) != 0 {
		t.Fatalf("重复接入结果 = %+v", res)
	}

	if _, err := RestoreSetup(DSHTarget, opts); err != nil {
		t.Fatal(err)
	}
	restoredPatch, _ := os.ReadFile(patchPath)
	restoredCred, _ := os.ReadFile(credPath)
	if string(restoredPatch) != originalPatch || string(restoredCred) != originalCred {
		t.Fatalf("还原内容 = %q / %q", restoredPatch, restoredCred)
	}
}

func TestSnapshotImportsLegacyDirsReadOnly(t *testing.T) {
	home := t.TempDir()
	docs := filepath.Join(home, "Documents")
	// 不指定 BackupDir，验证默认快照目录落在 文档\FNSoftware\SigxorRouter 下。
	opts := SetupOptions{Home: home}
	wantRoot := filepath.Join(docs, "FNSoftware", "SigxorRouter", "agent-backup")

	// 旧版留在文档目录（迁入 FNSoftware 前与改名前的 FirenebRouter）与用户主目录下的快照。
	legacyFlat := filepath.Join(docs, "SigxorRouter", "agent-backup", ClaudeTarget)
	writeTestFile(t, filepath.Join(legacyFlat, "settings.json"), `{"content":"old-flat"}`)
	legacyDocs := filepath.Join(docs, "FirenebRouter", "agent-backup", CodexTarget)
	writeTestFile(t, filepath.Join(legacyDocs, "config.toml"), `{"content":"old-docs"}`)
	legacyHome := filepath.Join(home, ".fireneb-router", "agent-backup", OpenCodeTarget)
	writeTestFile(t, filepath.Join(legacyHome, "config.json"), `{"content":"old-home"}`)

	got := snapshotDir(opts, ClaudeTarget)
	want := filepath.Join(wantRoot, ClaudeTarget)
	if got != want {
		t.Fatalf("快照目录 = %q，期望 %q", got, want)
	}
	data, err := os.ReadFile(filepath.Join(want, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"content":"old-flat"}` {
		t.Fatalf("导入内容 = %q", data)
	}

	gotCodex := snapshotDir(opts, CodexTarget)
	wantCodex := filepath.Join(wantRoot, CodexTarget)
	if gotCodex != wantCodex {
		t.Fatalf("快照目录 = %q，期望 %q", gotCodex, wantCodex)
	}
	if _, err := os.Stat(filepath.Join(wantCodex, "config.toml")); err != nil {
		t.Fatalf("旧文档目录快照未导入: %v", err)
	}

	gotOpenCode := snapshotDir(opts, OpenCodeTarget)
	wantOpenCode := filepath.Join(wantRoot, OpenCodeTarget)
	if gotOpenCode != wantOpenCode {
		t.Fatalf("快照目录 = %q，期望 %q", gotOpenCode, wantOpenCode)
	}
	if _, err := os.Stat(filepath.Join(wantOpenCode, "config.json")); err != nil {
		t.Fatalf("旧主目录快照未导入: %v", err)
	}

	// 只读导入：旧目录保持原样。
	for _, legacy := range []struct{ dir, file string }{
		{legacyFlat, "settings.json"},
		{legacyDocs, "config.toml"},
		{legacyHome, "config.json"},
	} {
		if _, err := os.Stat(filepath.Join(legacy.dir, legacy.file)); err != nil {
			t.Fatalf("旧快照目录应保持原样: %v", err)
		}
	}
}

func TestImportDirReadOnlyAndIdempotent(t *testing.T) {
	src := filepath.Join(t.TempDir(), "old")
	writeTestFile(t, filepath.Join(src, ClaudeTarget, "settings.json"), `{"content":"x"}`)
	dst := filepath.Join(t.TempDir(), "new")
	if err := importDir(src, dst); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dst, ClaudeTarget, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"content":"x"}` {
		t.Fatalf("导入内容 = %q", data)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("导入后旧目录应保持原样: %v", err)
	}
	// 目标已存在时不覆盖，重复调用幂等。
	if err := os.WriteFile(filepath.Join(dst, ClaudeTarget, "settings.json"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := importDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dst, ClaudeTarget, "settings.json")); string(got) != "new" {
		t.Fatalf("重复导入覆盖了目标文件: %q", got)
	}
}
