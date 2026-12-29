package agentcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fireneb/fireneb-router/internal/brand"
	"github.com/fireneb/fireneb-router/internal/confedit"
)

const (
	// ClaudeTarget / CodexTarget / OpenCodeTarget / PiTarget / DSHTarget 是支持一键接入的目标 ID。
	ClaudeTarget   = "claude"
	CodexTarget    = "codex"
	OpenCodeTarget = "opencode"
	PiTarget       = "pi"
	DSHTarget      = "dsh"

	// CodexProviderKey 是 Codex 配置里指向本代理的 provider 名，与启动脚本一致。
	CodexProviderKey = "fireneb-router"
	// OpenCodeProviderKey / PiProviderKey / DSHProviderKey 是其余客户端配置里指向本代理的 provider 名。
	OpenCodeProviderKey = "fireneb-router"
	PiProviderKey       = "fireneb-router"
	DSHProviderKey      = "fireneb-router"
	// DSHCredentialRef 是 DeepSeek Harness 凭据文件里引用本代理 Token 的键名。
	DSHCredentialRef = "FIRENEB_ROUTER_API_KEY"
)

// SetupOptions 描述一键接入需要的运行参数。
type SetupOptions struct {
	Home      string // 用户目录，空则取 os.UserHomeDir
	Listen    string // 代理监听地址，例如 127.0.0.1:4169
	AutoModel string // 自动路由模型名，默认 auto
	// ContextLength 是接入后声明给客户端的上下文窗口（tokens）；
	// 0 表示不写 CLAUDE_CODE_MAX_CONTEXT_TOKENS，沿用客户端默认。
	ContextLength int
	// Token 是写入客户端配置的访问凭证。
	// 为空时退回旧版占位 token（仅用于未启用凭证校验的场景）。
	Token string
	// BackupDir 是配置快照的存放根目录，空则使用用户「文档」目录下的
	// FirenebRouter\agent-backup。
	BackupDir string
}

// SetupStatus 描述某个客户端当前的接入状态。
type SetupStatus struct {
	Target     string     `json:"target"`
	Integrated bool       `json:"integrated"`
	Endpoint   string     `json:"endpoint"`
	Current    string     `json:"current"`
	Model      string     `json:"model"`
	CanRestore bool       `json:"can_restore"`
	RestoreAt  *time.Time `json:"restore_at,omitempty"`
	// ContextLength 是接入时会写入 Claude Code 的上下文窗口（tokens），0 表示沿用默认。
	ContextLength int `json:"context_length,omitempty"`
}

// SetupResult 是一次接入或还原的结果。
type SetupResult struct {
	Changed  []string `json:"changed"`
	Snapshot bool     `json:"snapshot"`
}

// fileSnapshot 是接入前保存的单个文件快照。
type fileSnapshot struct {
	FileID  string    `json:"file_id"`
	Path    string    `json:"path"`
	Existed bool      `json:"existed"`
	Content string    `json:"content"`
	SavedAt time.Time `json:"saved_at"`
}

// EndpointForListen 把监听地址换成客户端可访问的基础 URL。
func EndpointForListen(listen string) string {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		listen = "127.0.0.1:4169"
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// GetSetupStatus 读取客户端配置，判断是否已接入本代理以及能否还原。
func GetSetupStatus(targetID string, opts SetupOptions) (SetupStatus, error) {
	opts, err := opts.resolve()
	if err != nil {
		return SetupStatus{}, err
	}
	st := SetupStatus{Target: targetID, Endpoint: EndpointForListen(opts.Listen)}
	target, err := requireTarget(opts.Home, targetID)
	if err != nil {
		return SetupStatus{}, err
	}

	switch targetID {
	case ClaudeTarget:
		f := requireFile(target, "settings")
		data, err := readMaybe(f.Path)
		if err != nil {
			return SetupStatus{}, err
		}
		base := claudeEnv(data, "ANTHROPIC_BASE_URL")
		st.Model = claudeEnv(data, "ANTHROPIC_MODEL")
		st.Current = describeCurrent(base, st.Model)
		st.Integrated = endpointMatches(base, st.Endpoint)
		st.ContextLength = opts.ContextLength
	case CodexTarget:
		f := requireFile(target, "config")
		data, err := readMaybe(f.Path)
		if err != nil {
			return SetupStatus{}, err
		}
		provider, base, model := codexInfo(data)
		st.Model = model
		st.Current = describeCurrent(provider, base, model)
		st.Integrated = provider == CodexProviderKey && endpointMatches(base, st.Endpoint)
	case OpenCodeTarget:
		f := requireFile(target, "config")
		data, err := readMaybe(f.Path)
		if err != nil {
			return SetupStatus{}, err
		}
		base, model := opencodeInfo(data)
		st.Model = model
		st.Current = describeCurrent(base, model)
		st.Integrated = endpointMatches(base, st.Endpoint)
	case PiTarget:
		modelsF := requireFile(target, "models")
		settingsF := requireFile(target, "settings")
		modelsData, err := readMaybe(modelsF.Path)
		if err != nil {
			return SetupStatus{}, err
		}
		settingsData, err := readMaybe(settingsF.Path)
		if err != nil {
			return SetupStatus{}, err
		}
		base, _ := piProviderInfo(modelsData)
		provider, model := piDefaults(settingsData)
		st.Model = model
		st.Current = describeCurrent(provider, base, model)
		st.Integrated = provider == PiProviderKey && endpointMatches(base, st.Endpoint)
	case DSHTarget:
		f := requireFile(target, "patch")
		data, err := readMaybe(f.Path)
		if err != nil {
			return SetupStatus{}, err
		}
		provider, base, model := dshInfo(data)
		st.Model = model
		st.Current = describeCurrent(provider, base, model)
		st.Integrated = provider == DSHProviderKey && endpointMatches(base, st.Endpoint)
	default:
		return SetupStatus{}, fmt.Errorf("未知配置目标: %s", targetID)
	}

	snaps, err := listSnapshots(opts, targetID)
	if err != nil {
		return SetupStatus{}, err
	}
	for _, s := range snaps {
		if !st.CanRestore || s.SavedAt.After(*st.RestoreAt) {
			at := s.SavedAt
			st.RestoreAt = &at
		}
		st.CanRestore = true
	}
	return st, nil
}

// ApplySetup 把客户端配置指向本代理，首次接入前保存原配置快照。
func ApplySetup(targetID string, opts SetupOptions) (SetupResult, error) {
	opts, err := opts.resolve()
	if err != nil {
		return SetupResult{}, err
	}
	st, err := GetSetupStatus(targetID, opts)
	if err != nil {
		return SetupResult{}, err
	}
	target, err := requireTarget(opts.Home, targetID)
	if err != nil {
		return SetupResult{}, err
	}
	endpoint := EndpointForListen(opts.Listen)
	res := SetupResult{}

	switch targetID {
	case ClaudeTarget:
		f := requireFile(target, "settings")
		old, existed, err := readForSetup(f.Path)
		if err != nil {
			return res, err
		}
		content, err := buildClaudeConfig(old, endpoint, opts.AutoModel, opts.Token, opts.ContextLength)
		if err != nil {
			return res, err
		}
		if !st.Integrated {
			saved, err := ensureSnapshot(opts, targetID, f, old, existed)
			if err != nil {
				return res, err
			}
			res.Snapshot = res.Snapshot || saved
		}
		if err := writeChanged(f, content, &res); err != nil {
			return res, err
		}
	case CodexTarget:
		f := requireFile(target, "config")
		old, existed, err := readForSetup(f.Path)
		if err != nil {
			return res, err
		}
		// 先补齐 models.json 里客户端会用的 slug，再让 config.toml 指向这份目录。
		modelsFile := requireFile(target, "models")
		catalogChanged, catalogSnapshot, err := ensureCodexCatalog(opts, targetID, modelsFile)
		if err != nil {
			return res, err
		}
		res.Snapshot = res.Snapshot || catalogSnapshot
		if catalogChanged {
			res.Changed = append(res.Changed, modelsFile.Label)
		}
		content, err := buildCodexConfig(old, endpoint, opts, modelsFile.Path)
		if err != nil {
			return res, err
		}
		if !st.Integrated {
			saved, err := ensureSnapshot(opts, targetID, f, old, existed)
			if err != nil {
				return res, err
			}
			res.Snapshot = res.Snapshot || saved
		}
		if err := writeChanged(f, content, &res); err != nil {
			return res, err
		}
	case OpenCodeTarget:
		f := requireFile(target, "config")
		old, existed, err := readForSetup(f.Path)
		if err != nil {
			return res, err
		}
		content, err := buildOpenCodeConfig(old, endpoint, opts)
		if err != nil {
			return res, err
		}
		if err := snapshotIfNeeded(opts, targetID, f, old, existed, st.Integrated, &res); err != nil {
			return res, err
		}
		if err := writeChanged(f, content, &res); err != nil {
			return res, err
		}
	case PiTarget:
		modelsF := requireFile(target, "models")
		settingsF := requireFile(target, "settings")
		modelsOld, modelsExisted, err := readForSetup(modelsF.Path)
		if err != nil {
			return res, err
		}
		settingsOld, settingsExisted, err := readForSetup(settingsF.Path)
		if err != nil {
			return res, err
		}
		modelsContent, err := buildPiModelsConfig(modelsOld, endpoint, opts)
		if err != nil {
			return res, err
		}
		settingsContent, err := buildPiSettingsConfig(settingsOld, opts)
		if err != nil {
			return res, err
		}
		for _, snap := range []struct {
			f       File
			old     string
			existed bool
		}{{modelsF, modelsOld, modelsExisted}, {settingsF, settingsOld, settingsExisted}} {
			if err := snapshotIfNeeded(opts, targetID, snap.f, snap.old, snap.existed, st.Integrated, &res); err != nil {
				return res, err
			}
		}
		if err := writeChanged(modelsF, modelsContent, &res); err != nil {
			return res, err
		}
		if err := writeChanged(settingsF, settingsContent, &res); err != nil {
			return res, err
		}
	case DSHTarget:
		patchF := requireFile(target, "patch")
		credF := requireFile(target, "credentials")
		patchOld, patchExisted, err := readForSetup(patchF.Path)
		if err != nil {
			return res, err
		}
		credOld, credExisted, err := readForSetup(credF.Path)
		if err != nil {
			return res, err
		}
		patchContent, err := buildDSHPatchConfig(patchOld, endpoint, opts)
		if err != nil {
			return res, err
		}
		credContent, err := buildDSHCredentialsConfig(credOld, opts.Token)
		if err != nil {
			return res, err
		}
		for _, snap := range []struct {
			f       File
			old     string
			existed bool
		}{{patchF, patchOld, patchExisted}, {credF, credOld, credExisted}} {
			if err := snapshotIfNeeded(opts, targetID, snap.f, snap.old, snap.existed, st.Integrated, &res); err != nil {
				return res, err
			}
		}
		if err := writeChanged(patchF, patchContent, &res); err != nil {
			return res, err
		}
		if err := writeChanged(credF, credContent, &res); err != nil {
			return res, err
		}
		restrictCredentials(credF.Path)
	default:
		return res, fmt.Errorf("未知配置目标: %s", targetID)
	}
	return res, nil
}

// RestoreSetup 把首次接入前保存的快照写回，并清理快照。
func RestoreSetup(targetID string, opts SetupOptions) (SetupResult, error) {
	opts, err := opts.resolve()
	if err != nil {
		return SetupResult{}, err
	}
	target, err := requireTarget(opts.Home, targetID)
	if err != nil {
		return SetupResult{}, err
	}
	snaps, err := listSnapshots(opts, targetID)
	if err != nil {
		return SetupResult{}, err
	}
	if len(snaps) == 0 {
		return SetupResult{}, fmt.Errorf("没有可还原的配置快照")
	}

	res := SetupResult{}
	for _, snap := range snaps {
		f, ok := findFile(target, snap.FileID)
		if !ok {
			continue
		}
		if snap.Existed {
			if err := writeChanged(f, snap.Content, &res); err != nil {
				return res, err
			}
		} else {
			if _, err := os.Stat(f.Path); err == nil {
				if _, err := confedit.BackupFile(f.Path); err != nil {
					return res, fmt.Errorf("备份 %s 失败: %w", f.Path, err)
				}
				if err := os.Remove(f.Path); err != nil {
					return res, fmt.Errorf("删除 %s 失败: %w", f.Path, err)
				}
			}
			res.Changed = append(res.Changed, f.Label)
		}
		_ = os.Remove(snapshotPath(opts, targetID, snap.FileID))
	}
	return res, nil
}

// resolve 补齐缺省参数。
func (o SetupOptions) resolve() (SetupOptions, error) {
	if strings.TrimSpace(o.Home) == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return o, fmt.Errorf("获取用户目录失败: %w", err)
		}
		o.Home = home
	}
	if strings.TrimSpace(o.Listen) == "" {
		o.Listen = "127.0.0.1:4169"
	}
	if strings.TrimSpace(o.AutoModel) == "" {
		o.AutoModel = "auto"
	}
	return o, nil
}

// requireTarget 取出一个目标，目标不存在时返回错误。
func requireTarget(home, targetID string) (Target, error) {
	for _, t := range TargetsFor(home) {
		if t.ID == targetID {
			return t, nil
		}
	}
	return Target{}, fmt.Errorf("未知配置目标: %s", targetID)
}

// requireFile 取出目标下的一个文件；缺失时返回零值，由调用方按路径处理。
func requireFile(t Target, fileID string) File {
	for _, f := range t.Files {
		if f.ID == fileID {
			return f
		}
	}
	return File{ID: fileID}
}

// findFile 在目标里按 ID 找文件。
func findFile(t Target, fileID string) (File, bool) {
	for _, f := range t.Files {
		if f.ID == fileID {
			return f, true
		}
	}
	return File{}, false
}

// readMaybe 读取文件，不存在时返回 nil。
func readMaybe(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return data, nil
}

// readForSetup 读取文件并返回是否存在。
func readForSetup(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return string(data), true, nil
}

// writeChanged 写入内容并把发生变化的文件记到结果里。
func writeChanged(f File, content string, res *SetupResult) error {
	wr, err := Write(f, content)
	if err != nil {
		return err
	}
	if !wr.Unchanged {
		res.Changed = append(res.Changed, f.Label)
	}
	return nil
}

// buildClaudeConfig 在原有 settings.json 上补齐接入相关键，保留其他配置。
func buildClaudeConfig(current, endpoint, model, token string, contextLength int) (string, error) {
	text := strings.TrimSpace(current)
	if text == "" {
		text = "{}"
	}
	obj, err := confedit.ParseJSONObj([]byte(text))
	if err != nil {
		return "", fmt.Errorf("解析 settings.json 失败: %w", err)
	}
	pairs := [][2]string{
		{"env.ANTHROPIC_BASE_URL", endpoint},
		{"env.ANTHROPIC_AUTH_TOKEN", integrationToken(token)},
		{"env.ANTHROPIC_MODEL", model},
		{"env.ANTHROPIC_DEFAULT_HAIKU_MODEL", model},
		{"env.ANTHROPIC_DEFAULT_SONNET_MODEL", model},
		{"env.ANTHROPIC_DEFAULT_OPUS_MODEL", model},
	}
	for _, pair := range pairs {
		parts, err := confedit.SplitKeyPath(pair[0])
		if err != nil {
			return "", err
		}
		raw, err := confedit.FormatJSONValue(pair[1], "string")
		if err != nil {
			return "", err
		}
		if err := obj.SetPath(parts, raw); err != nil {
			return "", err
		}
	}
	// Claude Code 对不认识的模型名默认按 200k 计算上下文；
	// 配置了真实窗口时显式告知，未配置时清掉旧值，避免沿用上一次的配置。
	// env 的值统一写成字符串，与 settings.json 里的其他环境变量保持一致。
	contextKey := []string{"env", "CLAUDE_CODE_MAX_CONTEXT_TOKENS"}
	if contextLength > 0 {
		raw, err := confedit.FormatJSONValue(strconv.Itoa(contextLength), "string")
		if err != nil {
			return "", err
		}
		if err := obj.SetPath(contextKey, raw); err != nil {
			return "", err
		}
	} else {
		obj.RemovePath(contextKey)
	}
	out, err := obj.Marshal()
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

// codexFallbackContextWindow 是 models.json 条目没有配置上下文时的兜底窗口。
const codexFallbackContextWindow = 200000

// codexCatalogEntry 是 Codex 模型目录里需要存在的一个 slug。
type codexCatalogEntry struct {
	Slug    string
	Context int
}

// ensureCodexCatalog 保证 models.json 里存在客户端会用的 slug，并同步上下文窗口。
//
// Codex 只认模型目录（model_catalog_json）里出现过的 slug。走代理时客户端只需要
// auto（或配置里的 auto_model），所以这里把目录收敛成只含这些条目；
// 被移除的其他条目会先备份，接入前的内容可以通过备份或「还原」找回。
func ensureCodexCatalog(opts SetupOptions, targetID string, f File) (changed, snapshotted bool, err error) {
	old, existed, err := readForSetup(f.Path)
	if err != nil {
		return false, false, err
	}
	root := map[string]any{}
	if strings.TrimSpace(old) != "" {
		if err := json.Unmarshal([]byte(old), &root); err != nil {
			return false, false, fmt.Errorf("解析 models.json 失败: %w", err)
		}
	}
	models, _ := root["models"].([]any)
	bySlug := make(map[string]map[string]any, len(models))
	for _, m := range models {
		obj, ok := m.(map[string]any)
		if !ok {
			continue
		}
		if slug, ok := obj["slug"].(string); ok && slug != "" {
			bySlug[slug] = obj
		}
	}
	desired := codexCatalogEntries(opts)
	if codexCatalogMatches(models, desired) {
		return false, false, nil
	}
	template := codexCatalogTemplate(models)

	newModels := make([]any, 0, len(desired))
	for _, e := range desired {
		// 优先保留同 slug 的现有条目（通常就是 auto 的完整元数据）。
		src := bySlug[e.Slug]
		if src == nil {
			src = template
		}
		obj := cloneJSONMap(src)
		if obj == nil {
			obj = map[string]any{}
		}
		applyCodexCatalogEntry(obj, e)
		newModels = append(newModels, obj)
	}

	root["models"] = newModels
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return false, false, err
	}
	out = append(out, '\n')
	snapshotted, err = ensureSnapshot(opts, targetID, f, old, existed)
	if err != nil {
		return false, false, err
	}
	// Write 会先备份成 models.json.bak-<时间戳> 再原子写入，和配置文件行为一致。
	if _, err := Write(f, string(out)); err != nil {
		return false, false, fmt.Errorf("写入 models.json 失败: %w", err)
	}
	return true, snapshotted, nil
}

// codexCatalogMatches 判断目录是否已经只剩需要的条目且上下文一致。
func codexCatalogMatches(models []any, desired []codexCatalogEntry) bool {
	if len(models) != len(desired) {
		return false
	}
	for i, e := range desired {
		obj, ok := models[i].(map[string]any)
		if !ok {
			return false
		}
		if slug, _ := obj["slug"].(string); slug != e.Slug {
			return false
		}
		if name, _ := obj["display_name"].(string); name != e.Slug {
			return false
		}
		if desc, _ := obj["description"].(string); desc != codexCatalogDescription(e.Slug) {
			return false
		}
		if e.Context > 0 && contextValue(obj["context_window"]) != e.Context {
			return false
		}
	}
	return true
}

// codexCatalogEntries 返回 Codex 目录里必须存在的 slug。
// 代理只需要客户端用 auto 选路，其余直连模型名不是必需项。
func codexCatalogEntries(opts SetupOptions) []codexCatalogEntry {
	seen := make(map[string]bool, 2)
	out := make([]codexCatalogEntry, 0, 2)
	add := func(slug string, ctx int) {
		slug = strings.TrimSpace(slug)
		if slug == "" || seen[slug] {
			return
		}
		seen[slug] = true
		out = append(out, codexCatalogEntry{Slug: slug, Context: ctx})
	}
	add(opts.AutoModel, opts.ContextLength)
	// auto 在代理里永远是自动路由的保留名，即使用户改了 auto_model 也可以直接写 auto。
	add("auto", opts.ContextLength)
	return out
}

// codexCatalogTemplate 挑一个已有条目作为新条目的元数据模板。
// 优先选带 base_instructions 的条目，避免新模型完全没有系统提示词。
func codexCatalogTemplate(models []any) map[string]any {
	var first map[string]any
	for _, m := range models {
		obj, ok := m.(map[string]any)
		if !ok {
			continue
		}
		if first == nil {
			first = obj
		}
		if s, _ := obj["base_instructions"].(string); strings.TrimSpace(s) != "" {
			return obj
		}
	}
	return first
}

// applyCodexCatalogEntry 把 slug 与上下文写入目录条目，缺失的必填字段补默认值。
// 展示名与描述统一成中性文案，不再借用任何上游模型的名称。
func applyCodexCatalogEntry(obj map[string]any, e codexCatalogEntry) {
	obj["slug"] = e.Slug
	obj["display_name"] = e.Slug
	obj["description"] = codexCatalogDescription(e.Slug)
	defaults := map[string]any{
		"supported_reasoning_levels":   []any{},
		"shell_type":                   "shell_command",
		"visibility":                   "list",
		"supported_in_api":             true,
		"priority":                     1,
		"experimental_supported_tools": []any{},
		"base_instructions":            "",
		"support_verbosity":            false,
		"truncation_policy":            map[string]any{"mode": "tokens", "limit": 10000},
		"supports_parallel_tool_calls": true,
		"use_responses_lite":           false,
	}
	for k, v := range defaults {
		if _, ok := obj[k]; !ok {
			obj[k] = v
		}
	}
	ctx := e.Context
	if ctx > 0 {
		obj["context_window"] = ctx
		obj["max_context_window"] = ctx
		return
	}
	if contextValue(obj["context_window"]) <= 0 {
		obj["context_window"] = codexFallbackContextWindow
		obj["max_context_window"] = codexFallbackContextWindow
	}
}

// codexCatalogDescription 是 FirenebRouter 生成的模型条目描述。
func codexCatalogDescription(slug string) string {
	return brand.Name + " · " + slug
}

// contextValue 读取目录条目里的 token 数（JSON 解码后是 float64）。
func contextValue(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

// cloneJSONMap 深拷贝一个 JSON 对象，用于复制模型目录条目的元数据。
func cloneJSONMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	data, err := json.Marshal(src)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return out
}

// buildCodexConfig 在原有 config.toml 上补齐接入相关键，保留注释与其他厂商。
func buildCodexConfig(current, endpoint string, opts SetupOptions, modelsPath string) (string, error) {
	doc := confedit.NewTOMLDoc(current)
	type item struct {
		path  []string
		value string
	}
	items := []item{
		{[]string{"model"}, opts.AutoModel},
		{[]string{"model_provider"}, CodexProviderKey},
		{[]string{"model_providers", CodexProviderKey, "name"}, brand.Name},
		{[]string{"model_providers", CodexProviderKey, "base_url"}, strings.TrimRight(endpoint, "/") + "/v1"},
		{[]string{"model_providers", CodexProviderKey, "wire_api"}, "responses"},
		{[]string{"model_providers", CodexProviderKey, "experimental_bearer_token"}, integrationToken(opts.Token)},
		{[]string{"model_catalog_json"}, modelsPath},
	}
	for _, it := range items {
		if err := confedit.SetTOMLValue(doc, it.path, it.value, "string"); err != nil {
			return "", err
		}
	}
	out := strings.Join(doc.Lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out, nil
}

// integrationToken 返回写入客户端配置的 token，未提供时退回旧版占位值。
func integrationToken(token string) string {
	if t := strings.TrimSpace(token); t != "" {
		return t
	}
	return brand.LocalToken
}

// claudeEnv 读取 Claude Code settings.json 里 env 下的字符串配置。
func claudeEnv(data []byte, key string) string {
	if len(bytes.TrimSpace(data)) == 0 {
		return ""
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return ""
	}
	env, _ := root["env"].(map[string]any)
	v, _ := env[key].(string)
	return v
}

// codexInfo 读取 Codex config.toml 的顶层模型与 provider 信息。
func codexInfo(data []byte) (provider, base, model string) {
	doc := confedit.NewTOMLDoc(string(data))
	if v, ok, err := confedit.GetTOMLValue(doc, []string{"model_provider"}); err == nil && ok {
		provider = tomlScalar(v)
	}
	if v, ok, err := confedit.GetTOMLValue(doc, []string{"model"}); err == nil && ok {
		model = tomlScalar(v)
	}
	if provider != "" {
		if v, ok, err := confedit.GetTOMLValue(doc, []string{"model_providers", provider, "base_url"}); err == nil && ok {
			base = tomlScalar(v)
		}
	}
	return provider, base, model
}

// tomlScalar 去掉 TOML 标量两侧的引号。
func tomlScalar(v string) string {
	s := strings.TrimSpace(v)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if unq, err := strconv.Unquote(s); err == nil {
			return unq
		}
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

// describeCurrent 生成面板展示用的当前配置摘要。
func describeCurrent(parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return "未配置"
	}
	return strings.Join(out, " · ")
}

// endpointMatches 判断客户端配置的地址是否指向本代理。
//
// 端口必须一致；主机相同，或客户端写的是 localhost / 回环地址时视为匹配。
func endpointMatches(raw, expected string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	a, err := url.Parse(raw)
	if err != nil {
		return false
	}
	b, err := url.Parse(expected)
	if err != nil {
		return false
	}
	if !strings.EqualFold(a.Scheme, b.Scheme) || a.Port() != b.Port() {
		return false
	}
	host := a.Hostname()
	if strings.EqualFold(host, b.Hostname()) || strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ensureSnapshot 保存首次接入前的文件快照；已存在快照时不覆盖。
func ensureSnapshot(opts SetupOptions, targetID string, f File, content string, existed bool) (bool, error) {
	path := snapshotPath(opts, targetID, f.ID)
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, fmt.Errorf("创建快照目录失败: %w", err)
	}
	snap := fileSnapshot{
		FileID:  f.ID,
		Path:    f.Path,
		Existed: existed,
		Content: content,
		SavedAt: time.Now(),
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return false, err
	}
	data = append(data, '\n')
	if err := confedit.WriteFileAtomic(path, data); err != nil {
		return false, fmt.Errorf("保存配置快照失败: %w", err)
	}
	return true, nil
}

// listSnapshots 读取某个目标下的全部配置快照。
func listSnapshots(opts SetupOptions, targetID string) ([]fileSnapshot, error) {
	dir := snapshotDir(opts, targetID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取快照目录失败: %w", err)
	}
	var out []fileSnapshot
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var snap fileSnapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			continue
		}
		out = append(out, snap)
	}
	return out, nil
}

// snapshotDir 是某个目标的快照目录。
// 旧版放在用户主目录 `.fireneb-router` 下的快照会在首次访问时
// 自动迁移到文档目录。
func snapshotDir(opts SetupOptions, targetID string) string {
	dir := filepath.Join(backupRoot(opts), targetID)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		for _, legacyRoot := range legacyBackupRoots(opts.Home) {
			legacy := filepath.Join(legacyRoot, targetID)
			if _, err := os.Stat(legacy); err != nil {
				continue
			}
			if err := migrateDir(legacy, dir); err == nil {
				cleanupEmptyDirs(legacyRoot)
				break
			}
		}
	}
	return dir
}

// snapshotPath 是单个文件的快照路径。
func snapshotPath(opts SetupOptions, targetID, fileID string) string {
	return filepath.Join(snapshotDir(opts, targetID), fileID+".json")
}
