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

	"ccproxy/internal/brand"
	"ccproxy/internal/confedit"
)

const (
	// ClaudeTarget / CodexTarget 是支持一键接入的目标 ID。
	ClaudeTarget = "claude"
	CodexTarget  = "codex"

	// CodexProviderKey 是 Codex 配置里指向本代理的 provider 名，与启动脚本一致。
	CodexProviderKey = "fireneb-router"
)

// SetupOptions 描述一键接入需要的运行参数。
type SetupOptions struct {
	Home      string // 用户目录，空则取 os.UserHomeDir
	Listen    string // 代理监听地址，例如 127.0.0.1:4169
	AutoModel string // 自动路由模型名，默认 auto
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
	default:
		return SetupStatus{}, fmt.Errorf("未知配置目标: %s", targetID)
	}

	snaps, err := listSnapshots(opts.Home, targetID)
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
		content, err := buildClaudeConfig(old, endpoint, opts.AutoModel)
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
		modelsPath := requireFile(target, "models").Path
		content, err := buildCodexConfig(old, endpoint, opts, modelsPath)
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
	snaps, err := listSnapshots(opts.Home, targetID)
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
		_ = os.Remove(snapshotPath(opts.Home, targetID, snap.FileID))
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
func buildClaudeConfig(current, endpoint, model string) (string, error) {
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
		{"env.ANTHROPIC_AUTH_TOKEN", brand.LocalToken},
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
	out, err := obj.Marshal()
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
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
		{[]string{"model_providers", CodexProviderKey, "experimental_bearer_token"}, brand.LocalToken},
	}
	if _, err := os.Stat(modelsPath); err == nil {
		items = append(items, item{[]string{"model_catalog_json"}, modelsPath})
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
	path := snapshotPath(opts.Home, targetID, f.ID)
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
func listSnapshots(home, targetID string) ([]fileSnapshot, error) {
	dir := snapshotDir(home, targetID)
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
func snapshotDir(home, targetID string) string {
	return filepath.Join(home, ".fireneb-router", "agent-backup", targetID)
}

// snapshotPath 是单个文件的快照路径。
func snapshotPath(home, targetID, fileID string) string {
	return filepath.Join(snapshotDir(home, targetID), fileID+".json")
}
