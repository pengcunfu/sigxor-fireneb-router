package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/devmode"
)

const (
	ProtocolChat      = "chat"
	ProtocolAnthropic = "anthropic"
	ProtocolResponses = "responses"

	AuthBearer  = "bearer"
	AuthXAPIKey = "x-api-key"
	AuthBoth    = "both"

	// DefaultAutoModel 是客户端选择"自动路由"时使用的模型名。
	DefaultAutoModel = "auto"

	// 上下文长度（tokens）允许范围：上限对齐 Claude Code 模型目录的 10M。
	MinContextLength = 1024
	MaxContextLength = 10_000_000

	// DefaultStatsFileName 是调用记录文件的默认名，位于配置文件同目录的 data 下。
	DefaultStatsFileName = brand.DefaultStatsFile

	// DefaultLogRetentionDays 是运行日志与调用记录的默认保留天数。
	DefaultLogRetentionDays = 7
	// KeepForever 表示日志与调用记录不自动清理。
	KeepForever = -1

	// DefaultPricingFileName 是计费规则文件的默认名，与配置文件同目录。
	DefaultPricingFileName = "pricing.json"
)

// Endpoint 是某个 Provider 在一种客户端协议下的上游端点。
type Endpoint struct {
	BaseURL       string `json:"base_url"`
	APIKey        string `json:"api_key,omitempty"`
	Model         string `json:"model,omitempty"`
	OverrideModel *bool  `json:"override_model,omitempty"`
	AuthHeader    string `json:"auth_header,omitempty"`

	base     *url.URL
	override bool
	auth     string
}

// Provider 是一个模型厂商。为了同时服务不同客户端协议，
// 它可以为 chat / anthropic / responses 分别配置端点。
//
// 旧版配置只有扁平字段（base_url/api_key/model/override_model），
// 加载时会自动归一化为 protocols.chat，保持向后兼容。
type Provider struct {
	BaseURL       string               `json:"base_url,omitempty"`
	APIKey        string               `json:"api_key,omitempty"`
	Model         string               `json:"model,omitempty"`
	OverrideModel *bool                `json:"override_model,omitempty"`
	AuthHeader    string               `json:"auth_header,omitempty"`
	ContextLength int                  `json:"context_length,omitempty"`
	Protocols     map[string]*Endpoint `json:"protocols,omitempty"`

	endpoints map[string]*Endpoint
}

// ModelRoute 把一个客户端可见的模型名映射到某个 provider。
//
// 客户端在 Claude Code / Codex 里写 "minimax-m3" 时，代理直接走
// Provider 指定的 provider，不再按时间窗路由。
//
// Model 为空时按协议端点配置的 model 解析，这样同一个 provider
// 在不同协议下使用不同上游模型名（例如 DeepSeek 官方 vs 火山 Ark）
// 也能正确工作。JSON 里也可以直接写 provider 名字符串作为简写：
//
//	"minimax-m3": "minimax"
//	"deepseek-flash": { "provider": "deepseek", "model": "deepseek-flash" }
type ModelRoute struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	// Pricing 是模型使用的计费规则名称，对应 pricing.json 里 rules[].name。
	// 留空表示不绑定规则（兼容旧版按 provider + model 匹配）。
	Pricing string `json:"pricing,omitempty"`
	// ContextLength 是客户端直连该模型时的上下文窗口（tokens）。
	// 留空（0）继承 provider 的 context_length。
	ContextLength int `json:"context_length,omitempty"`
	// Multiplier 是该模型的计费倍率，用于中转站折扣或加价；省略时为 1（原价）。
	Multiplier *float64 `json:"multiplier,omitempty"`
}

// MultiplierValue 返回模型映射配置的计费倍率；未配置时为 1。
func (m *ModelRoute) MultiplierValue() float64 {
	if m == nil || m.Multiplier == nil {
		return 1
	}
	return *m.Multiplier
}

// UnmarshalJSON 允许 models 的值写成 provider 字符串或对象。
func (m *ModelRoute) UnmarshalJSON(data []byte) error {
	var provider string
	if err := json.Unmarshal(data, &provider); err == nil {
		*m = ModelRoute{Provider: provider}
		return nil
	}
	type plain ModelRoute
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*m = ModelRoute(p)
	return nil
}

// Window 是一个时段，命中时把请求路由到指定 provider。
// End 早于 Start 表示跨天（例如 22:00-06:00）。
type Window struct {
	Name     string `json:"name"`
	Start    string `json:"start"` // HH:MM
	End      string `json:"end"`   // HH:MM，可为 24:00
	Provider string `json:"provider"`

	startMin int
	endMin   int
}

// Config 是 SigxorRouter 的全部配置。
type Config struct {
	Listen          string `json:"listen"`
	LogFile         string `json:"log_file"`
	StatsFile       string `json:"stats_file"`
	DefaultProvider string `json:"default_provider"`
	// DefaultModel 是全局默认模型：客户端没指定可识别的模型
	// （auto、空、或未在 models 中配置的名字）时统一直连这个模型。
	// 留空表示按时段自动路由。
	DefaultModel string `json:"default_model,omitempty"`
	// RequireKey 控制是否强制校验访问凭证，省略时默认开启。
	// 关闭后即使已经创建凭证也不校验，适合仅在本机使用的场景。
	RequireKey *bool `json:"require_key,omitempty"`
	// AutoModel 是触发按时段自动路由的客户端模型名，默认 "auto"。
	AutoModel string                 `json:"auto_model,omitempty"`
	Models    map[string]*ModelRoute `json:"models,omitempty"`
	Providers map[string]*Provider   `json:"providers"`
	Windows   []Window               `json:"windows"`
	// Pricing 是调用费用估算的价格表；未配置时面板不显示费用。
	// 运行时优先读取与配置文件同目录的 pricing.json，不存在时回退到
	// config.json 里旧版内嵌的 pricing 字段。
	Pricing *Pricing `json:"pricing,omitempty"`
	// LogRetentionDays 是运行日志文件的保留天数。
	// 省略或为 0 时使用默认值 7；-1 表示永久保留。
	LogRetentionDays int `json:"log_retention_days,omitempty"`
	// StatsRetentionDays 是调用记录（SQLite）的保留天数。
	// 省略、0 或 -1 表示永久保留；正整数表示只保留最近 N 天。
	StatsRetentionDays int `json:"stats_retention_days,omitempty"`
	// PayloadRetentionDays 是调用详情（请求 / 响应内容）的保留天数。
	// 省略或为 0 时默认 7 天；-1 表示永久保留。
	PayloadRetentionDays int `json:"payload_retention_days,omitempty"`
}

// RequireKeyEnabled 返回是否强制校验访问凭证。
//
// 未配置 require_key 时视为开启，与引入开关之前的行为保持一致：
// 凭证文件里存在过记录就校验。真正是否拦截还取决于凭证存储里有没有记录。
func (c *Config) RequireKeyEnabled() bool {
	if c == nil || c.RequireKey == nil {
		return true
	}
	return *c.RequireKey
}

// RetentionDays 返回运行日志文件的保留天数。
// 未配置时为默认的 7 天；-1 表示永久保留。
func (c *Config) RetentionDays() int {
	if c == nil || c.LogRetentionDays == 0 {
		return DefaultLogRetentionDays
	}
	return c.LogRetentionDays
}

// CallRecordRetentionDays 返回调用记录的保留天数。
// 未配置、0 或 -1 都表示永久保留，避免统计历史被运行日志的保留策略误删。
func (c *Config) CallRecordRetentionDays() int {
	if c == nil || c.StatsRetentionDays <= 0 {
		return 0
	}
	return c.StatsRetentionDays
}

// CallPayloadRetentionDays 返回调用详情（请求 / 响应内容）的保留天数。
// 未配置时为默认的 7 天；-1 表示永久保留。
func (c *Config) CallPayloadRetentionDays() int {
	if c == nil || c.PayloadRetentionDays == 0 {
		return DefaultLogRetentionDays
	}
	if c.PayloadRetentionDays < 0 {
		return 0
	}
	return c.PayloadRetentionDays
}

const Template = `{
  "listen": "127.0.0.1:4169",
  "log_file": "logs/sigxor-router.log",
  "stats_file": "sigxor-router-stats.db",
  "default_provider": "deepseek",
  "require_key": true,
  "auto_model": "auto",
  "log_retention_days": 7,
  "stats_retention_days": 30,
  "payload_retention_days": 7,
  "models": {
    "deepseek-flash": { "provider": "deepseek" },
    "minimax-m3": { "provider": "minimax" }
  },
  "providers": {
    "deepseek": {
      "api_key": "sk-请替换为 DeepSeek 官方 Key",
      "model": "deepseek-flash",
      "override_model": true,
      "protocols": {
        "chat": {
          "base_url": "https://api.deepseek.com"
        },
        "anthropic": {
          "base_url": "https://api.deepseek.com/anthropic"
        },
        "responses": {
          "base_url": "https://ark.cn-beijing.volces.com/api/coding/v3",
          "api_key": "ark-请替换为火山 Ark Key",
          "model": "deepseek-v4-1-flash-260910"
        }
      }
    },
    "minimax": {
      "api_key": "sk-cp-请替换为 MiniMax 订阅 Key",
      "model": "MiniMax-M3",
      "override_model": true,
      "protocols": {
        "chat": {
          "base_url": "https://api.minimaxi.com/v1"
        },
        "anthropic": {
          "base_url": "https://api.minimaxi.com/anthropic"
        },
        "responses": {
          "base_url": "https://api.minimax.cn/v1"
        }
      }
    }
  },
  "windows": [
    { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" },
    { "name": "晚高峰", "start": "14:00", "end": "18:00", "provider": "minimax" }
  ]
}
`

// PricingPathForConfig 返回与配置文件同目录的计费规则文件路径。
func PricingPathForConfig(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), DefaultPricingFileName)
}

// loadPricingFile 读取与配置文件同目录的 pricing.json。
//
// 文件不存在时保留 config.json 里旧版内嵌的 pricing 字段；
// 文件存在时以 pricing.json 为准（即使规则为空）。
func loadPricingFile(cfgPath string, cfg *Config) error {
	path := PricingPathForConfig(cfgPath)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取计费规则失败: %w", err)
	}
	var p Pricing
	if err := json.Unmarshal(data, &p); err != nil {
		return fmt.Errorf("解析计费规则失败 %s: %w", path, err)
	}
	cfg.Pricing = &p
	return nil
}

// LoadConfig 读取并校验配置。
// 相对 log_file 按配置文件所在目录解析；相对 stats_file 按配置文件同目录的
// data 目录解析，旧版放在配置文件同目录的统计库会自动迁移进 data。
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("配置文件不存在: %s（先运行 %s gen-config 生成模板）", path, brand.Binary)
		}
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败 %s: %w", path, err)
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:4169"
	}
	// 开发模式固定使用开发端口，只改内存不写回文件，避免和已安装的正式版抢端口。
	// 每次重载配置都会再次应用，面板展示的接入地址也始终指向开发端口。
	if addr := devmode.ListenOverride(); addr != "" {
		cfg.Listen = addr
	}
	if cfg.LogFile == "" || cfg.LogFile == brand.LegacyLogFile {
		cfg.LogFile = brand.DefaultLogFile
	}
	if !filepath.IsAbs(cfg.LogFile) {
		cfg.LogFile = filepath.Join(filepath.Dir(path), cfg.LogFile)
	}
	if cfg.StatsFile == "" {
		cfg.StatsFile = DefaultStatsFileName
	} else if cfg.StatsFile == brand.LegacyStatsFile {
		cfg.StatsFile = brand.DefaultStatsFile
	}
	if !filepath.IsAbs(cfg.StatsFile) {
		cfg.StatsFile = resolveStatsFile(path, cfg.StatsFile)
	}
	if err := loadPricingFile(path, &cfg); err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// resolveStatsFile 把相对 stats_file 解析到配置文件同目录的 data 目录下。
// 升级前放在配置文件同目录的统计库与改名前的统计库会只读导入到 data，
// 避免历史数据丢失。
func resolveStatsFile(cfgPath, name string) string {
	cfgDir := filepath.Dir(cfgPath)
	dst := filepath.Join(brand.DataDir(cfgPath), name)
	candidates := []string{filepath.Join(cfgDir, name)}
	if name == brand.DefaultStatsFile {
		candidates = append(candidates,
			filepath.Join(brand.DataDir(cfgPath), brand.LegacyStatsFile),
			filepath.Join(cfgDir, brand.LegacyStatsFile),
		)
	}
	for _, old := range candidates {
		importLegacyStats(old, dst)
	}
	return dst
}

// statsStorePath 与 stats 包保持一致：.jsonl 配置实际使用同名 .db。
func statsStorePath(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		return strings.TrimSuffix(path, filepath.Ext(path)) + ".db"
	}
	return path
}

// importLegacyStats 尽力把旧版统计库（含 WAL/SHM 伴生文件与旧 JSONL）只读复制到
// 目标位置。目标已存在或源文件不可读时跳过，不修改、不删除旧文件，不影响配置加载。
func importLegacyStats(oldPath, newPath string) {
	oldDB, newDB := statsStorePath(oldPath), statsStorePath(newPath)
	if filepath.Clean(oldDB) != filepath.Clean(newDB) && fileExists(oldDB) && !fileExists(newDB) {
		if copyFile(oldDB, newDB) == nil {
			for _, suffix := range []string{"-wal", "-shm"} {
				if fileExists(oldDB+suffix) && !fileExists(newDB+suffix) {
					_ = copyFile(oldDB+suffix, newDB+suffix)
				}
			}
		}
	}
	if filepath.Clean(oldPath) != filepath.Clean(newPath) && fileExists(oldPath) && !fileExists(newPath) {
		_ = copyFile(oldPath, newPath)
	}
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (c *Config) validate() error {
	if len(c.Providers) == 0 {
		return errors.New("配置错误: providers 不能为空")
	}
	if c.DefaultProvider == "" {
		return errors.New("配置错误: default_provider 不能为空")
	}
	c.AutoModel = strings.TrimSpace(c.AutoModel)
	if c.AutoModel == "" {
		c.AutoModel = DefaultAutoModel
	}

	for name, p := range c.Providers {
		if p == nil {
			return fmt.Errorf("配置错误: provider %q 为空", name)
		}
		if err := validateContextLength("providers."+name, p.ContextLength); err != nil {
			return err
		}
		if err := p.normalize(name); err != nil {
			return err
		}
	}

	if _, ok := c.Providers[c.DefaultProvider]; !ok {
		return fmt.Errorf("配置错误: default_provider %q 不在 providers 中", c.DefaultProvider)
	}

	// models 是客户端模型名到 provider 的直连映射，键名不区分大小写。
	seenModels := make(map[string]string, len(c.Models))
	for name, r := range c.Models {
		key := strings.TrimSpace(name)
		if key == "" {
			return errors.New("配置错误: models 中存在空模型名")
		}
		if key != name {
			return fmt.Errorf("配置错误: models 中的模型名 %q 首尾不能有空白", name)
		}
		if r == nil {
			return fmt.Errorf("配置错误: models.%s 为空", key)
		}
		if strings.EqualFold(key, c.AutoModel) || strings.EqualFold(key, DefaultAutoModel) {
			return fmt.Errorf("配置错误: models 中的 %q 与自动路由保留名冲突（auto / auto_model）", key)
		}
		r.Provider = strings.TrimSpace(r.Provider)
		r.Model = strings.TrimSpace(r.Model)
		r.Pricing = strings.TrimSpace(r.Pricing)
		if r.Provider == "" {
			return fmt.Errorf("配置错误: models.%s 未指定 provider", key)
		}
		if _, ok := c.Providers[r.Provider]; !ok {
			return fmt.Errorf("配置错误: models.%s 引用了不存在的 provider %q", key, r.Provider)
		}
		if err := validateContextLength("models."+key, r.ContextLength); err != nil {
			return err
		}
		if r.Multiplier != nil {
			v := *r.Multiplier
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("配置错误: models.%s.multiplier 不能为负数: %v", key, v)
			}
		}
		lower := strings.ToLower(key)
		if prev, ok := seenModels[lower]; ok {
			return fmt.Errorf("配置错误: models 中的 %q 与 %q 重名（模型名不区分大小写）", prev, key)
		}
		seenModels[lower] = key
	}

	// default_model 必须指向 models 里已配置的模型，且不能占用自动路由的保留名。
	c.DefaultModel = strings.TrimSpace(c.DefaultModel)
	if c.DefaultModel != "" {
		if strings.EqualFold(c.DefaultModel, DefaultAutoModel) || strings.EqualFold(c.DefaultModel, c.AutoModel) {
			return fmt.Errorf("配置错误: default_model %q 与自动路由保留名冲突（auto / auto_model）", c.DefaultModel)
		}
		key, ok := c.lookupModelKey(c.DefaultModel)
		if !ok {
			return fmt.Errorf("配置错误: default_model %q 不在 models 中", c.DefaultModel)
		}
		// 统一成 models 里的原始写法，后面查找不用再比大小写。
		c.DefaultModel = key
	}

	if c.LogRetentionDays < KeepForever {
		return fmt.Errorf("配置错误: log_retention_days 不能小于 %d（-1 表示永久保留）", KeepForever)
	}
	if c.StatsRetentionDays < KeepForever {
		return fmt.Errorf("配置错误: stats_retention_days 不能小于 %d（0 或 -1 表示永久保留）", KeepForever)
	}
	if c.PayloadRetentionDays < KeepForever {
		return fmt.Errorf("配置错误: payload_retention_days 不能小于 %d（-1 表示永久保留）", KeepForever)
	}
	if err := c.validatePricing(); err != nil {
		return err
	}

	for i := range c.Windows {
		w := &c.Windows[i]
		label := w.Name
		if label == "" {
			label = fmt.Sprintf("#%d", i+1)
		}
		if w.Provider == "" {
			return fmt.Errorf("配置错误: 时段 %q 未指定 provider", label)
		}
		if _, ok := c.Providers[w.Provider]; !ok {
			return fmt.Errorf("配置错误: 时段 %q 引用了不存在的 provider %q", label, w.Provider)
		}
		start, err := parseClock(w.Start)
		if err != nil {
			return fmt.Errorf("配置错误: 时段 %q 的 start 无效: %w", label, err)
		}
		end, err := parseClock(w.End)
		if err != nil {
			return fmt.Errorf("配置错误: 时段 %q 的 end 无效: %w", label, err)
		}
		if start == end {
			return fmt.Errorf("配置错误: 时段 %q 的 start 与 end 相同（%s），请检查", label, w.Start)
		}
		w.startMin, w.endMin = start, end
	}
	return nil
}

func (p *Provider) normalize(name string) error {
	if len(p.Protocols) == 0 {
		// 旧版扁平配置：只支持 Chat Completions
		if strings.TrimSpace(p.BaseURL) == "" {
			return fmt.Errorf("配置错误: provider %q 至少需要配置一个协议端点（protocols）", name)
		}
		p.Protocols = map[string]*Endpoint{
			ProtocolChat: {
				BaseURL:       p.BaseURL,
				APIKey:        p.APIKey,
				Model:         p.Model,
				OverrideModel: p.OverrideModel,
				AuthHeader:    p.AuthHeader,
			},
		}
	}

	p.endpoints = make(map[string]*Endpoint, len(p.Protocols))
	for proto, ep := range p.Protocols {
		switch proto {
		case ProtocolChat, ProtocolAnthropic, ProtocolResponses:
		default:
			return fmt.Errorf("配置错误: provider %q 含未知协议 %q（只支持 chat/anthropic/responses）", name, proto)
		}
		if ep == nil {
			return fmt.Errorf("配置错误: provider %q 的 %s 端点为空", name, proto)
		}

		// 端点字段缺省时回退到 provider 级配置
		if strings.TrimSpace(ep.BaseURL) == "" {
			ep.BaseURL = p.BaseURL
		}
		if ep.APIKey == "" {
			ep.APIKey = p.APIKey
		}
		if ep.Model == "" {
			ep.Model = p.Model
		}
		if ep.AuthHeader == "" {
			ep.AuthHeader = p.AuthHeader
		}

		if strings.TrimSpace(ep.BaseURL) == "" {
			return fmt.Errorf("配置错误: provider %q 的 %s 端点缺少 base_url", name, proto)
		}
		u, err := url.Parse(strings.TrimSpace(ep.BaseURL))
		if err != nil || u.Host == "" {
			return fmt.Errorf("配置错误: provider %q 的 %s.base_url 无效: %q", name, proto, ep.BaseURL)
		}
		u.Scheme = strings.ToLower(u.Scheme)
		if u.Scheme != "http" && u.Scheme != "https" {
			return fmt.Errorf("配置错误: provider %q 的 %s.base_url 仅支持 http/https: %q", name, proto, ep.BaseURL)
		}
		ep.base = u

		// override_model: 端点级 > provider 级 > 配置了 model 则默认 true
		switch {
		case ep.OverrideModel != nil:
			ep.override = *ep.OverrideModel
		case p.OverrideModel != nil:
			ep.override = *p.OverrideModel
		default:
			ep.override = strings.TrimSpace(ep.Model) != ""
		}
		if ep.override && strings.TrimSpace(ep.Model) == "" {
			return fmt.Errorf("配置错误: provider %q 的 %s 端点开启了 override_model，但 model 为空", name, proto)
		}

		auth := strings.ToLower(strings.TrimSpace(ep.AuthHeader))
		if auth == "" {
			auth = AuthBearer
		}
		switch auth {
		case AuthBearer, AuthXAPIKey, AuthBoth:
		default:
			return fmt.Errorf("配置错误: provider %q 的 %s.auth_header 无效: %q（只支持 bearer/x-api-key/both）", name, proto, ep.AuthHeader)
		}
		ep.auth = auth

		p.endpoints[proto] = ep
	}
	return nil
}

func (p *Provider) Endpoint(protocol string) (*Endpoint, bool) {
	ep, ok := p.endpoints[protocol]
	return ep, ok
}

func (p *Provider) EndpointNames() []string {
	names := make([]string, 0, len(p.endpoints))
	for n := range p.endpoints {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Base 返回解析后的上游基地址。配置没通过校验时为 nil。
func (e *Endpoint) Base() *url.URL {
	return e.base
}

// Overrides 返回该端点是否用配置里的 model 覆盖客户端传来的 model。
func (e *Endpoint) Overrides() bool {
	return e.override
}

// Auth 返回该端点的鉴权头写法：bearer / x-api-key / both。
func (e *Endpoint) Auth() string {
	return e.auth
}

func (c *Config) ProviderNames() []string {
	names := make([]string, 0, len(c.Providers))
	for n := range c.Providers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// LookupModel 按客户端模型名查找直连路由。名称不区分大小写。
func (c *Config) LookupModel(name string) (*ModelRoute, string, bool) {
	key, ok := c.lookupModelKey(name)
	if !ok {
		return nil, "", false
	}
	return c.Models[key], key, true
}

// lookupModelKey 在 models 里按名称查键，名称不区分大小写。
// 返回的是配置里的原始写法，调用方可以拿它当显示名。
func (c *Config) lookupModelKey(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	if _, ok := c.Models[name]; ok {
		return name, true
	}
	for k := range c.Models {
		if strings.EqualFold(k, name) {
			return k, true
		}
	}
	return "", false
}

// EffectiveContextLength 返回一个模型映射实际使用的上下文窗口（tokens）。
// 映射级优先，其次厂商级；都未配置时返回 0。
func (c *Config) EffectiveContextLength(route *ModelRoute) int {
	if route == nil {
		return 0
	}
	if route.ContextLength > 0 {
		return route.ContextLength
	}
	if p := c.Providers[route.Provider]; p != nil {
		return p.ContextLength
	}
	return 0
}

// ClaudeContextLength 返回一键接入 Claude Code 时应声明给客户端的上下文窗口。
//
// Claude Code 的 CLAUDE_CODE_MAX_CONTEXT_TOKENS 是进程级全局值，不能按模型区分，
// 所以按接入后实际会命中的模型取值：
//   - 配置了 default_model：用该模型（映射级优先，其次厂商级）；
//   - 否则按时段路由：在默认厂商与所有时段厂商中取最小非零值，
//     避免某一时段的上游窗口被高估；
//   - 上述位置都没配时，退到所有厂商与模型映射中的最小非零值。
func (c *Config) ClaudeContextLength() int {
	if c.DefaultModel != "" {
		if r, ok := c.Models[c.DefaultModel]; ok {
			if n := c.EffectiveContextLength(r); n > 0 {
				return n
			}
		}
		// 默认模型本身没配窗口时，仍给客户端一个已配置的保守值。
		return c.minConfiguredContextLength()
	}
	seen := make(map[string]bool, len(c.Windows)+1)
	best := 0
	consider := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		p := c.Providers[name]
		if p == nil || p.ContextLength <= 0 {
			return
		}
		if best == 0 || p.ContextLength < best {
			best = p.ContextLength
		}
	}
	consider(c.DefaultProvider)
	for i := range c.Windows {
		consider(c.Windows[i].Provider)
	}
	if best > 0 {
		return best
	}
	return c.minConfiguredContextLength()
}

// minConfiguredContextLength 返回所有厂商与模型映射中已配置的最小上下文窗口。
func (c *Config) minConfiguredContextLength() int {
	best := 0
	consider := func(n int) {
		if n > 0 && (best == 0 || n < best) {
			best = n
		}
	}
	for _, p := range c.Providers {
		if p != nil {
			consider(p.ContextLength)
		}
	}
	for _, r := range c.Models {
		consider(c.EffectiveContextLength(r))
	}
	return best
}

// validateContextLength 校验上下文长度：0 表示未配置，其余按 tokens 计。
func validateContextLength(where string, n int) error {
	if n < 0 {
		return fmt.Errorf("配置错误: %s.context_length 不能为负数: %d", where, n)
	}
	if n == 0 {
		return nil
	}
	if n < MinContextLength || n > MaxContextLength {
		return fmt.Errorf("配置错误: %s.context_length 应在 %d-%d 之间（单位 tokens）: %d",
			where, MinContextLength, MaxContextLength, n)
	}
	return nil
}

// IsAutoModel 判断客户端模型名是否使用按时段自动路由。
// 空模型名与内置的 "auto" 始终视为自动路由，auto_model 可以再加一个别名。
func (c *Config) IsAutoModel(name string) bool {
	name = strings.TrimSpace(name)
	return name == "" ||
		strings.EqualFold(name, DefaultAutoModel) ||
		strings.EqualFold(name, c.AutoModel)
}

// ModelNames 返回 models 中配置的模型名（排序后）。
func (c *Config) ModelNames() []string {
	names := make([]string, 0, len(c.Models))
	for n := range c.Models {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// parseClock 把 HH:MM 解析为当日分钟数，允许 24:00 表示一天结束。
func parseClock(s string) (int, error) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("应为 HH:MM 格式，得到 %q", s)
	}
	h, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, fmt.Errorf("应为 HH:MM 格式，得到 %q", s)
	}
	m, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, fmt.Errorf("应为 HH:MM 格式，得到 %q", s)
	}
	if h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m != 0) {
		return 0, fmt.Errorf("时间超出范围 %q（HH 为 00-24，MM 为 00-59）", s)
	}
	return h*60 + m, nil
}
