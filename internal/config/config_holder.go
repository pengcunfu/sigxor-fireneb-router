package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"ccproxy/internal/confedit"
)

// ConfigHolder 保存当前生效的配置，支持运行中重载。
//
// 面板切换默认模型后要立刻生效，所以配置不能只在启动时读一次。
// 这里用读写锁保证每个请求读到的是一份完整配置。
type ConfigHolder struct {
	mu   sync.RWMutex
	path string
	cfg  *Config
	// mod 是最后一次成功读盘时配置文件的修改时间，用来判断文件有没有被改过。
	mod time.Time
}

// NewConfigHolder 创建一个配置持有者。cfg 可以为 nil，表示配置还没读到。
func NewConfigHolder(path string, cfg *Config) *ConfigHolder {
	return &ConfigHolder{path: path, cfg: cfg, mod: configModTime(path)}
}

// Path 返回配置文件的路径。
func (h *ConfigHolder) Path() string {
	return h.path
}

// Get 返回当前生效的配置，可能为 nil。
//
// 配置文件被外部改过（手工编辑、另一个面板实例）时会先重新读盘，
// 这样运行中的代理不用重启也能跟上配置变化。
func (h *ConfigHolder) Get() *Config {
	h.mu.RLock()
	has := h.cfg != nil
	h.mu.RUnlock()
	if has {
		h.reloadIfChanged()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg
}

// reloadIfChanged 在配置文件被改过时重新读盘。读坏了继续用旧配置。
func (h *ConfigHolder) reloadIfChanged() {
	st, err := os.Stat(h.path)
	if err != nil {
		return
	}
	h.mu.RLock()
	mod := h.mod
	h.mu.RUnlock()
	if !st.ModTime().After(mod) {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if !st.ModTime().After(h.mod) {
		return
	}
	cfg, err := LoadConfig(h.path)
	if err != nil {
		// 配置写坏了就用旧的，并记下这次修改时间，
		// 免得每个请求都去重试一次坏配置。
		h.mod = st.ModTime()
		return
	}
	h.cfg = cfg
	h.mod = st.ModTime()
}

// Reload 从磁盘重新读取配置。失败时保留原配置并返回错误。
func (h *ConfigHolder) Reload() error {
	cfg, err := LoadConfig(h.path)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.cfg = cfg
	h.mod = configModTime(h.path)
	h.mu.Unlock()
	return nil
}

// configModTime 读取配置文件的修改时间，失败时返回零值。
func configModTime(path string) time.Time {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// Raw 返回配置文件的磁盘原文。面板编辑要用原文，避免把
// 已解析成绝对路径的 log_file / stats_file 写回文件。
func (h *ConfigHolder) Raw() ([]byte, error) {
	return os.ReadFile(h.path)
}

// Replace 用一整份 JSON 覆盖配置文件并立即生效。
//
// 写入前先备份，写入后 LoadConfig 校验；校验失败则还原旧文件。
// 返回需要重启才能生效的字段名（listen / log_file / stats_file）。
func (h *ConfigHolder) Replace(data []byte) (restart []string, err error) {
	if !json.Valid(data) {
		return nil, fmt.Errorf("请求体不是合法 JSON")
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	oldRaw, err := os.ReadFile(h.path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	oldCfg := h.cfg

	// 规范化缩进，末尾补换行，跟 gen-config / 保序编辑器风格一致。
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, data, "", "  "); err != nil {
		return nil, fmt.Errorf("格式化配置失败: %w", err)
	}
	out := append(pretty.Bytes(), '\n')

	_ = os.WriteFile(h.path+".bak", oldRaw, 0o644)
	if err := confedit.WriteFileAtomic(h.path, out); err != nil {
		return nil, fmt.Errorf("写入配置文件失败: %w", err)
	}

	newCfg, err := LoadConfig(h.path)
	if err != nil {
		_ = confedit.WriteFileAtomic(h.path, oldRaw)
		return nil, fmt.Errorf("配置校验失败，已还原: %w", err)
	}

	restart = restartRequired(oldCfg, newCfg)
	h.cfg = newCfg
	h.mod = configModTime(h.path)
	return restart, nil
}

// restartRequired 对比新旧配置，列出改了但进程内无法热切换的字段。
func restartRequired(old, neu *Config) []string {
	if old == nil || neu == nil {
		return nil
	}
	var out []string
	if old.Listen != neu.Listen {
		out = append(out, "listen")
	}
	if old.LogFile != neu.LogFile {
		out = append(out, "log_file")
	}
	if old.StatsFile != neu.StatsFile {
		out = append(out, "stats_file")
	}
	return out
}

// SetDefaultModel 切换全局默认模型：写进配置文件并立即生效。
//
// 配置文件用保序 JSON 编辑器改写，只动 default_model 一个键，
// 其余字段原样保留，避免把用户写在 config.json 里的东西丢掉。
// 名字留空表示回到按时段自动路由。
func (h *ConfigHolder) SetDefaultModel(name string) error {
	name = strings.TrimSpace(name)

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.cfg == nil {
		return fmt.Errorf("配置未加载，无法切换模型")
	}
	if name != "" {
		key, ok := h.cfg.lookupModelKey(name)
		if !ok {
			return fmt.Errorf("模型 %q 不在 models 中", name)
		}
		name = key
	}

	raw, err := os.ReadFile(h.path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	obj, err := confedit.ParseJSONObj(raw)
	if err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	if name == "" {
		obj.RemovePath([]string{"default_model"})
	} else {
		value, err := json.Marshal(name)
		if err != nil {
			return err
		}
		if err := obj.SetPath([]string{"default_model"}, value); err != nil {
			return err
		}
	}
	out, err := obj.Marshal()
	if err != nil {
		return err
	}
	out = append(out, '\n')

	// 留一份滚动备份，切换模型写坏了还能找回来。
	_ = os.WriteFile(h.path+".bak", raw, 0o644)

	if err := confedit.WriteFileAtomic(h.path, out); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	// 回读校验：配置写坏了就还原，代理继续用旧配置。
	newCfg, err := LoadConfig(h.path)
	if err != nil {
		_ = confedit.WriteFileAtomic(h.path, raw)
		return fmt.Errorf("配置校验失败，已还原: %w", err)
	}
	h.cfg = newCfg
	h.mod = configModTime(h.path)
	return nil
}

// SetRequireKey 开启或关闭强制凭证校验：写进配置文件并立即生效。
//
// 与切换默认模型一样只改 require_key 一个键，用户手写的其他字段原样保留。
func (h *ConfigHolder) SetRequireKey(enabled bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	raw, err := os.ReadFile(h.path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	obj, err := confedit.ParseJSONObj(raw)
	if err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	value, err := json.Marshal(enabled)
	if err != nil {
		return err
	}
	if err := obj.SetPath([]string{"require_key"}, value); err != nil {
		return err
	}
	out, err := obj.Marshal()
	if err != nil {
		return err
	}
	out = append(out, '\n')

	_ = os.WriteFile(h.path+".bak", raw, 0o644)
	if err := confedit.WriteFileAtomic(h.path, out); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	// 回读校验：写坏了就还原，代理继续用旧配置。
	newCfg, err := LoadConfig(h.path)
	if err != nil {
		_ = confedit.WriteFileAtomic(h.path, raw)
		return fmt.Errorf("配置校验失败，已还原: %w", err)
	}
	h.cfg = newCfg
	h.mod = configModTime(h.path)
	return nil
}
