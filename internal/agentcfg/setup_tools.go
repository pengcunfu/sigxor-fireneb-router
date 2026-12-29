package agentcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ccproxy/internal/brand"
	"ccproxy/internal/confedit"
	"gopkg.in/yaml.v3"
)

// clientModelSlugs 返回写入客户端模型目录的 slug：auto 与配置里的 auto_model。
// 与 Codex 目录一致，代理只需要客户端用 auto 选路。
func clientModelSlugs(opts SetupOptions) []string {
	seen := make(map[string]bool, 2)
	out := make([]string, 0, 2)
	for _, slug := range []string{opts.AutoModel, "auto"} {
		slug = strings.TrimSpace(slug)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, slug)
	}
	return out
}

// snapshotIfNeeded 在首次接入前保存文件快照；已接入时只更新内容，不覆盖快照。
func snapshotIfNeeded(opts SetupOptions, targetID string, f File, old string, existed, integrated bool, res *SetupResult) error {
	if integrated {
		return nil
	}
	saved, err := ensureSnapshot(opts, targetID, f, old, existed)
	if err != nil {
		return err
	}
	res.Snapshot = res.Snapshot || saved
	return nil
}

// decodeJSONMap 解析顶层 JSON 对象；空内容或非法 JSON 返回 nil。
func decodeJSONMap(data []byte) map[string]any {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil
	}
	return root
}

// setJSONPath 把 Go 值序列化成 JSON 后写入对象路径。
func setJSONPath(obj *confedit.JSONObj, path []string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return obj.SetPath(path, raw)
}

// joinKeyPath 拼接键路径，避免 append 共享底层数组。
func joinKeyPath(parts ...string) []string {
	return append([]string(nil), parts...)
}

// ==================== OpenCode ====================

// opencodeInfo 读取 opencode.json 里指向本代理的 provider 地址与默认模型。
func opencodeInfo(data []byte) (base, model string) {
	root := decodeJSONMap(data)
	if root == nil {
		return "", ""
	}
	model, _ = root["model"].(string)
	model = strings.TrimPrefix(strings.TrimPrefix(model, OpenCodeProviderKey+"/"), LegacyProviderKey+"/")
	providers, _ := root["provider"].(map[string]any)
	provider, _ := providers[OpenCodeProviderKey].(map[string]any)
	if provider == nil {
		provider, _ = providers[LegacyProviderKey].(map[string]any)
	}
	options, _ := provider["options"].(map[string]any)
	base, _ = options["baseURL"].(string)
	return base, model
}

// buildOpenCodeConfig 在原有 opencode.json 上补齐本代理 provider，保留其他配置。
func buildOpenCodeConfig(current, endpoint string, opts SetupOptions) (string, error) {
	text := strings.TrimSpace(current)
	if text == "" {
		text = "{}"
	}
	obj, err := confedit.ParseJSONObj([]byte(text))
	if err != nil {
		return "", fmt.Errorf("解析 opencode.json 失败: %w", err)
	}
	if _, ok := obj.Get(joinKeyPath("$schema")); !ok {
		if err := setJSONPath(obj, joinKeyPath("$schema"), "https://opencode.ai/config.json"); err != nil {
			return "", err
		}
	}
	items := []struct {
		path  []string
		value any
	}{
		{joinKeyPath("model"), OpenCodeProviderKey + "/" + opts.AutoModel},
		{joinKeyPath("provider", OpenCodeProviderKey, "npm"), "@ai-sdk/openai-compatible"},
		{joinKeyPath("provider", OpenCodeProviderKey, "name"), brand.Name},
		{joinKeyPath("provider", OpenCodeProviderKey, "options", "baseURL"), strings.TrimRight(endpoint, "/") + "/v1"},
		{joinKeyPath("provider", OpenCodeProviderKey, "options", "apiKey"), integrationToken(opts.Token)},
	}
	for _, it := range items {
		if err := setJSONPath(obj, it.path, it.value); err != nil {
			return "", err
		}
	}
	for _, slug := range clientModelSlugs(opts) {
		if err := setJSONPath(obj, joinKeyPath("provider", OpenCodeProviderKey, "models", slug, "name"), slug); err != nil {
			return "", err
		}
		if opts.ContextLength > 0 {
			if err := setJSONPath(obj, joinKeyPath("provider", OpenCodeProviderKey, "models", slug, "limit", "context"), opts.ContextLength); err != nil {
				return "", err
			}
		}
	}
	out, err := obj.Marshal()
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

// ==================== Pi ====================

// piProviderInfo 读取 ~/.pi/agent/models.json 里本代理 provider 的地址。
func piProviderInfo(data []byte) (base, api string) {
	root := decodeJSONMap(data)
	if root == nil {
		return "", ""
	}
	providers, _ := root["providers"].(map[string]any)
	provider, _ := providers[PiProviderKey].(map[string]any)
	if provider == nil {
		provider, _ = providers[LegacyProviderKey].(map[string]any)
	}
	base, _ = provider["baseUrl"].(string)
	api, _ = provider["api"].(string)
	return base, api
}

// piDefaults 读取 ~/.pi/agent/settings.json 的默认 provider 与模型。
func piDefaults(data []byte) (provider, model string) {
	root := decodeJSONMap(data)
	if root == nil {
		return "", ""
	}
	provider, _ = root["defaultProvider"].(string)
	model, _ = root["defaultModel"].(string)
	return provider, model
}

// piFallbackContextWindow 是模型条目没有配置上下文时的兜底窗口。
const piFallbackContextWindow = 200000

// piMaxTokens 是模型条目声明的单次最大输出 token 数。
const piMaxTokens = 32000

// buildPiModelsConfig 在原有 models.json 上补齐本代理 provider，保留其他 provider。
func buildPiModelsConfig(current, endpoint string, opts SetupOptions) (string, error) {
	text := strings.TrimSpace(current)
	if text == "" {
		text = "{}"
	}
	obj, err := confedit.ParseJSONObj([]byte(text))
	if err != nil {
		return "", fmt.Errorf("解析 models.json 失败: %w", err)
	}
	ctx := opts.ContextLength
	if ctx <= 0 {
		ctx = piFallbackContextWindow
	}
	maxTokens := piMaxTokens
	if ctx < maxTokens {
		maxTokens = ctx
	}
	models := make([]any, 0, 2)
	for _, slug := range clientModelSlugs(opts) {
		models = append(models, map[string]any{
			"id":            slug,
			"name":          slug,
			"reasoning":     false,
			"input":         []string{"text"},
			"cost":          map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
			"contextWindow": ctx,
			"maxTokens":     maxTokens,
		})
	}
	items := []struct {
		path  []string
		value any
	}{
		{joinKeyPath("providers", PiProviderKey, "baseUrl"), strings.TrimRight(endpoint, "/") + "/v1"},
		{joinKeyPath("providers", PiProviderKey, "apiKey"), integrationToken(opts.Token)},
		{joinKeyPath("providers", PiProviderKey, "api"), "openai-completions"},
		{joinKeyPath("providers", PiProviderKey, "models"), models},
	}
	for _, it := range items {
		if err := setJSONPath(obj, it.path, it.value); err != nil {
			return "", err
		}
	}
	out, err := obj.Marshal()
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

// buildPiSettingsConfig 在原有 settings.json 上设置默认 provider 与模型。
func buildPiSettingsConfig(current string, opts SetupOptions) (string, error) {
	text := strings.TrimSpace(current)
	if text == "" {
		text = "{}"
	}
	obj, err := confedit.ParseJSONObj([]byte(text))
	if err != nil {
		return "", fmt.Errorf("解析 settings.json 失败: %w", err)
	}
	if err := setJSONPath(obj, joinKeyPath("defaultProvider"), PiProviderKey); err != nil {
		return "", err
	}
	if err := setJSONPath(obj, joinKeyPath("defaultModel"), opts.AutoModel); err != nil {
		return "", err
	}
	out, err := obj.Marshal()
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

// ==================== DeepSeek Harness ====================

// parseYAMLRoot 解析 YAML 文档并返回根节点；空内容返回 nil。
func parseYAMLRoot(text string) (*yaml.Node, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		return doc.Content[0], nil
	}
	return nil, nil
}

// marshalYAML 以 2 空格缩进输出 YAML。
func marshalYAML(root *yaml.Node) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func yamlScalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func yamlMapping() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func yamlSequence() *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
}

// yamlMapGet 按 key 取映射节点的值。
func yamlMapGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// yamlMapSet 设置映射节点的一个键，键已存在时保留位置。
func yamlMapSet(m *yaml.Node, key string, val *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = val
			return
		}
	}
	m.Content = append(m.Content, yamlScalar(key), val)
}

// yamlMapEnsure 取出映射节点下的子映射，不存在或类型不对时创建。
func yamlMapEnsure(m *yaml.Node, key string) *yaml.Node {
	if v := yamlMapGet(m, key); v != nil && v.Kind == yaml.MappingNode {
		return v
	}
	v := yamlMapping()
	yamlMapSet(m, key, v)
	return v
}

// yamlScalarValue 返回标量节点的值，非标量返回空串。
func yamlScalarValue(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

// yamlFindEntry 在 cordis.patch.yml 的插件列表里按 id 找条目。
func yamlFindEntry(root *yaml.Node, id string) *yaml.Node {
	if root == nil || root.Kind != yaml.SequenceNode {
		return nil
	}
	for _, item := range root.Content {
		if item.Kind == yaml.MappingNode && yamlScalarValue(yamlMapGet(item, "id")) == id {
			return item
		}
	}
	return nil
}

// yamlEntry 查找或创建指定 id 的插件条目。
func yamlEntry(root *yaml.Node, id, name string) *yaml.Node {
	if entry := yamlFindEntry(root, id); entry != nil {
		return entry
	}
	entry := yamlMapping()
	yamlMapSet(entry, "id", yamlScalar(id))
	if name != "" {
		yamlMapSet(entry, "name", yamlScalar(name))
	}
	root.Content = append(root.Content, entry)
	return entry
}

// dshInfo 读取 cordis.patch.yml 里本代理的 provider 地址与默认模型。
func dshInfo(data []byte) (provider, base, model string) {
	root, err := parseYAMLRoot(string(data))
	if err != nil || root == nil || root.Kind != yaml.SequenceNode {
		return "", "", ""
	}
	var providers *yaml.Node
	if entry := yamlFindEntry(root, "llm-pi-ai"); entry != nil {
		cfg := yamlMapGet(entry, "config")
		providers = yamlMapGet(cfg, "providers")
	}
	if entry := yamlFindEntry(root, "agent-default-model"); entry != nil {
		cfg := yamlMapGet(entry, "config")
		provider = yamlScalarValue(yamlMapGet(cfg, "provider"))
		model = yamlScalarValue(yamlMapGet(cfg, "model"))
	}
	// 未设置默认模型时，用列表里的第一个 provider 描述当前配置。
	if provider == "" && providers != nil && providers.Kind == yaml.MappingNode && len(providers.Content) > 0 {
		provider = providers.Content[0].Value
	}
	if provider != "" && providers != nil {
		p := yamlMapGet(providers, provider)
		base = yamlScalarValue(yamlMapGet(p, "baseURL"))
	}
	return provider, base, model
}

// buildDSHPatchConfig 在原有 cordis.patch.yml 上补齐本代理 provider 与默认模型。
func buildDSHPatchConfig(current, endpoint string, opts SetupOptions) (string, error) {
	root, err := parseYAMLRoot(current)
	if err != nil {
		return "", fmt.Errorf("解析 cordis.patch.yml 失败: %w", err)
	}
	if root == nil {
		root = yamlSequence()
	}
	if root.Kind != yaml.SequenceNode {
		return "", fmt.Errorf("cordis.patch.yml 顶层应为列表")
	}

	entry := yamlEntry(root, "llm-pi-ai", "@deepseek-ai/dsh-llm-pi-ai")
	cfg := yamlMapEnsure(entry, "config")
	providers := yamlMapEnsure(cfg, "providers")
	provider := yamlMapEnsure(providers, DSHProviderKey)
	yamlMapSet(provider, "displayName", yamlScalar(brand.Name))
	yamlMapSet(provider, "apiKeyEnv", yamlScalar(DSHCredentialRef))
	yamlMapSet(provider, "api", yamlScalar("openai-completions"))
	yamlMapSet(provider, "baseURL", yamlScalar(strings.TrimRight(endpoint, "/")+"/v1"))
	compat := yamlMapEnsure(provider, "compat")
	yamlMapSet(compat, "maxTokensField", yamlScalar("max_tokens"))
	models := yamlSequence()
	for _, slug := range clientModelSlugs(opts) {
		m := yamlMapping()
		yamlMapSet(m, "id", yamlScalar(slug))
		models.Content = append(models.Content, m)
	}
	yamlMapSet(provider, "models", models)

	modelEntry := yamlEntry(root, "agent-default-model", "@deepseek-ai/dsh-agent-default-model")
	mcfg := yamlMapEnsure(modelEntry, "config")
	yamlMapSet(mcfg, "provider", yamlScalar(DSHProviderKey))
	yamlMapSet(mcfg, "model", yamlScalar(opts.AutoModel))

	out, err := marshalYAML(root)
	if err != nil {
		return "", err
	}
	return out, nil
}

// buildDSHCredentialsConfig 在原有 .credentials.yaml 上写入本代理 Token。
func buildDSHCredentialsConfig(current, token string) (string, error) {
	root, err := parseYAMLRoot(current)
	if err != nil {
		return "", fmt.Errorf("解析 .credentials.yaml 失败: %w", err)
	}
	if root == nil {
		root = yamlMapping()
	}
	if root.Kind != yaml.MappingNode {
		return "", fmt.Errorf(".credentials.yaml 顶层应为键值映射")
	}
	yamlMapSet(root, DSHCredentialRef, yamlScalar(integrationToken(token)))
	return marshalYAML(root)
}

// restrictCredentials 收紧 DeepSeek Harness 凭据文件权限，满足客户端启动时的校验。
func restrictCredentials(path string) {
	_ = os.Chmod(path, 0o600)
	_ = os.Chmod(filepath.Dir(path), 0o700)
}
