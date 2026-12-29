package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSelectRoute(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-chat" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": [
	    { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" },
	    { "name": "晚高峰", "start": "14:00", "end": "18:00", "provider": "minimax" },
	    { "name": "夜间",   "start": "22:00", "end": "06:00", "provider": "minimax" }
	  ]
	}`)

	at := func(h, m int) time.Time {
		return time.Date(2026, 10, 27, h, m, 0, 0, time.Local)
	}
	cases := []struct {
		h, m int
		want string
	}{
		{6, 0, "deepseek"},
		{8, 59, "deepseek"},
		{9, 0, "minimax"},
		{11, 59, "minimax"},
		{12, 0, "deepseek"},
		{13, 59, "deepseek"},
		{14, 0, "minimax"},
		{17, 59, "minimax"},
		{18, 0, "deepseek"},
		{21, 59, "deepseek"},
		{22, 0, "minimax"},
		{23, 59, "minimax"},
		{0, 0, "minimax"},
		{5, 59, "minimax"},
	}
	for _, c := range cases {
		got, p, _ := SelectRoute(cfg, at(c.h, c.m))
		if got != c.want {
			t.Errorf("%02d:%02d 选择 %q，期望 %q", c.h, c.m, got, c.want)
		}
		if p == nil {
			t.Errorf("%02d:%02d 返回了 nil provider", c.h, c.m)
		}
	}
}

func TestConfigModels(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "models": {
	    "MiniMax-M3": "minimax",
	    "deepseek-pro": { "provider": "deepseek", "model": "deepseek-pro-0901" }
	  },
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": []
	}`)

	if cfg.AutoModel != DefaultAutoModel {
		t.Errorf("auto_model 默认值 = %q, want %q", cfg.AutoModel, DefaultAutoModel)
	}
	if r, _, ok := cfg.LookupModel("minimax-m3"); !ok || r.Provider != "minimax" {
		t.Errorf("大小写不敏感查找失败: %+v, ok=%v", r, ok)
	}
	if r, _, ok := cfg.LookupModel("DEEPSEEK-PRO"); !ok || r.Provider != "deepseek" || r.Model != "deepseek-pro-0901" {
		t.Errorf("对象写法解析失败: %+v, ok=%v", r, ok)
	}
	if _, _, ok := cfg.LookupModel("nope"); ok {
		t.Errorf("未配置的模型不应命中")
	}
	if got := cfg.ModelNames(); len(got) != 2 || got[0] != "MiniMax-M3" || got[1] != "deepseek-pro" {
		t.Errorf("ModelNames = %v", got)
	}
}

func TestSelectRouteForModel(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "auto_model": "router",
	  "models": {
	    "deepseek-flash": "deepseek",
	    "minimax-m3": { "provider": "minimax" }
	  },
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-chat" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": [
	    { "name": "高峰", "start": "09:00", "end": "12:00", "provider": "minimax" }
	  ]
	}`)
	at := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local) // 落在高峰时段

	cases := []struct {
		model      string
		wantName   string
		wantDirect bool
	}{
		{"", "minimax", false},
		{"auto", "minimax", false},
		{"AUTO", "minimax", false},
		{"router", "minimax", false},
		{"ROUTER", "minimax", false},
		{"deepseek-flash", "deepseek", true},
		{"DeepSeek-Flash", "deepseek", true},
		{"minimax-m3", "minimax", true},
		{"gpt-unknown", "minimax", false},
	}
	for _, c := range cases {
		sel := SelectRouteForModel(cfg, at, c.model)
		name, p, w, route := sel.ProviderName, sel.Provider, sel.Window, sel.ModelRoute
		if name != c.wantName || p == nil {
			t.Errorf("model=%q 路由到 %q, want %q", c.model, name, c.wantName)
		}
		if (route != nil) != c.wantDirect {
			t.Errorf("model=%q direct=%v, want %v", c.model, route != nil, c.wantDirect)
		}
		if c.wantDirect && w != nil {
			t.Errorf("model=%q 直连时不应带时段", c.model)
		}
		if !c.wantDirect && w == nil {
			t.Errorf("model=%q 自动路由应带时段", c.model)
		}
	}
}

// 配置了 default_model 时，auto 请求应该走默认模型，
// 客户端自己写的模型名仍然优先。
func TestSelectRouteForDefaultModel(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "default_model": "minimax-m3",
	  "models": {
	    "deepseek-flash": "deepseek",
	    "minimax-m3": "minimax"
	  },
	  "providers": {
	    "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-chat" },
	    "minimax":  { "base_url": "https://api.minimaxi.com/v1", "model": "MiniMax-M3" }
	  },
	  "windows": [
	    { "name": "高峰", "start": "09:00", "end": "12:00", "provider": "minimax" }
	  ]
	}`)
	at := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local) // 落在高峰时段

	// auto 请求忽略时段，改走默认模型。
	sel := SelectRouteForModel(cfg, at, "auto")
	if sel.ProviderName != "minimax" || sel.ModelRoute == nil || !sel.ViaDefault {
		t.Errorf("auto 路由 = %+v, want minimax + ViaDefault", sel)
	}
	if sel.ModelName != "minimax-m3" {
		t.Errorf("默认模型名 = %q, want minimax-m3", sel.ModelName)
	}
	if sel.Window != nil {
		t.Errorf("默认模型路由不应带时段")
	}

	// 客户端显式指定的模型优先于默认模型。
	sel = SelectRouteForModel(cfg, at, "deepseek-flash")
	if sel.ProviderName != "deepseek" || sel.ViaDefault {
		t.Errorf("显式模型路由 = %+v, want deepseek", sel)
	}

	// 未配置的模型名等同于 auto，也走默认模型。
	sel = SelectRouteForModel(cfg, at, "gpt-unknown")
	if sel.ProviderName != "minimax" || !sel.ViaDefault {
		t.Errorf("未配置模型名路由 = %+v, want minimax + ViaDefault", sel)
	}
}

// default_model 必须指向 models 里已有的模型，也不能占用自动路由的保留名。
func TestConfigDefaultModelErrors(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
		want string
	}{
		{
			name: "模型不存在",
			cfg: `{
			  "default_provider": "deepseek",
			  "default_model": "nope",
			  "models": { "deepseek-flash": "deepseek" },
			  "providers": { "deepseek": { "base_url": "https://api.deepseek.com" } },
			  "windows": []
			}`,
			want: "不在 models 中",
		},
		{
			name: "占用保留名",
			cfg: `{
			  "default_provider": "deepseek",
			  "default_model": "auto",
			  "models": { "deepseek-flash": "deepseek" },
			  "providers": { "deepseek": { "base_url": "https://api.deepseek.com" } },
			  "windows": []
			}`,
			want: "保留名",
		},
	}
	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(c.cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 错误 = %v, want 包含 %q", c.name, err, c.want)
		}
	}
}

func TestConfigFlatCompat(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "deepseek",
	  "providers": {
	    "deepseek": {
	      "base_url": "https://api.deepseek.com",
	      "api_key": "sk-test",
	      "model": "deepseek-chat",
	      "override_model": true
	    }
	  },
	  "windows": []
	}`)
	p := cfg.Providers["deepseek"]
	ep, ok := p.Endpoint(ProtocolChat)
	if !ok {
		t.Fatalf("旧版扁平配置没有归一化为 chat 端点")
	}
	if ep.base.Host != "api.deepseek.com" || ep.APIKey != "sk-test" || ep.Model != "deepseek-chat" {
		t.Errorf("归一化结果不对: %+v", ep)
	}
	if !ep.override {
		t.Errorf("override_model 应为 true")
	}
	if ep.auth != AuthBearer {
		t.Errorf("默认 auth = %q, want bearer", ep.auth)
	}
	if _, ok := p.Endpoint(ProtocolAnthropic); ok {
		t.Errorf("旧版配置不应凭空产生 anthropic 端点")
	}
}

func TestConfigEndpointFallback(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "api_key": "provider-key",
	      "model": "provider-model",
	      "override_model": true,
	      "auth_header": "both",
	      "protocols": {
	        "anthropic": { "base_url": "https://a.example/anthropic" },
	        "responses": {
	          "base_url": "https://r.example/v1",
	          "model": "responses-model",
	          "override_model": false,
	          "auth_header": "x-api-key"
	        }
	      }
	    }
	  },
	  "windows": []
	}`)
	p := cfg.Providers["p"]

	a, ok := p.Endpoint(ProtocolAnthropic)
	if !ok {
		t.Fatal("缺少 anthropic 端点")
	}
	if a.APIKey != "provider-key" || a.Model != "provider-model" || !a.override || a.auth != AuthBoth {
		t.Errorf("anthropic 端点回退结果不对: %+v", a)
	}

	r, ok := p.Endpoint(ProtocolResponses)
	if !ok {
		t.Fatal("缺少 responses 端点")
	}
	if r.APIKey != "provider-key" || r.Model != "responses-model" || r.override || r.auth != AuthXAPIKey {
		t.Errorf("responses 端点覆盖结果不对: %+v", r)
	}
}

func TestConfigOverrideDefault(t *testing.T) {
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "protocols": {
	        "chat": { "base_url": "https://x.example/v1", "model": "real-model" },
	        "responses": { "base_url": "https://y.example/v1" }
	      }
	    }
	  },
	  "windows": []
	}`)
	p := cfg.Providers["p"]
	if ep, _ := p.Endpoint(ProtocolChat); !ep.override {
		t.Errorf("配置了 model 时应默认 override=true")
	}
	if ep, _ := p.Endpoint(ProtocolResponses); ep.override {
		t.Errorf("没有 model 时应默认 override=false")
	}
}

func TestConfigErrors(t *testing.T) {
	cases := []struct {
		name string
		json string
		want string
	}{
		{
			name: "缺失 base_url",
			json: `{"default_provider":"p","providers":{"p":{"protocols":{"chat":{}}}},"windows":[]}`,
			want: "缺少 base_url",
		},
		{
			name: "未知协议",
			json: `{"default_provider":"p","providers":{"p":{"protocols":{"unknown":{"base_url":"https://x.example"}}}},"windows":[]}`,
			want: "未知协议",
		},
		{
			name: "override 但没有 model",
			json: `{"default_provider":"p","providers":{"p":{"override_model":true,"protocols":{"chat":{"base_url":"https://x.example"}}}},"windows":[]}`,
			want: "model 为空",
		},
		{
			name: "非法 auth",
			json: `{"default_provider":"p","providers":{"p":{"protocols":{"chat":{"base_url":"https://x.example","auth_header":"token"}}}},"windows":[]}`,
			want: "auth_header 无效",
		},
		{
			name: "没有 protocols 也没有 base_url",
			json: `{"default_provider":"p","providers":{"p":{}},"windows":[]}`,
			want: "至少需要配置一个协议端点",
		},
		{
			name: "default_provider 不存在",
			json: `{"default_provider":"nope","providers":{"p":{"base_url":"https://x.example"}},"windows":[]}`,
			want: "不在 providers 中",
		},
		{
			name: "models 引用不存在的 provider",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":{"provider":"nope"}},"windows":[]}`,
			want: "不存在的 provider",
		},
		{
			name: "models 为空对象",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":null},"windows":[]}`,
			want: "为空",
		},
		{
			name: "models 未指定 provider",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":{}},"windows":[]}`,
			want: "未指定 provider",
		},
		{
			name: "models 使用保留名 auto",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"AUTO":{"provider":"p"}},"windows":[]}`,
			want: "保留名冲突",
		},
		{
			name: "models 大小写重名",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"M":{"provider":"p"},"m":{"provider":"p"}},"windows":[]}`,
			want: "重名",
		},
		{
			name: "provider 上下文长度太小",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example","context_length":100}},"windows":[]}`,
			want: "context_length 应在",
		},
		{
			name: "model 上下文长度为负",
			json: `{"default_provider":"p","providers":{"p":{"base_url":"https://x.example"}},"models":{"m":{"provider":"p","context_length":-1}},"windows":[]}`,
			want: "不能为负数",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, []byte(c.json), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("错误 = %v, 期望包含 %q", err, c.want)
			}
		})
	}
}

func TestClaudeContextLength(t *testing.T) {
	cfg := loadTestConfig(t, `{
  "default_provider": "a",
  "providers": {
    "a": {"base_url": "https://a.example", "context_length": 200000},
    "b": {"base_url": "https://b.example", "context_length": 128000},
    "c": {"base_url": "https://c.example"}
  },
  "models": {
    "big": {"provider": "a"},
    "small": {"provider": "b", "context_length": 64000}
  },
  "windows": [
    {"name": "白天", "start": "09:00", "end": "18:00", "provider": "b"}
  ]
}`)
	if got := cfg.ClaudeContextLength(); got != 128000 {
		t.Fatalf("时段路由应取厂商最小值 128000，实际 %d", got)
	}

	cfg.DefaultModel = "big"
	if got := cfg.ClaudeContextLength(); got != 200000 {
		t.Fatalf("默认模型应取映射继承的厂商值 200000，实际 %d", got)
	}

	cfg.DefaultModel = "small"
	if got := cfg.ClaudeContextLength(); got != 64000 {
		t.Fatalf("映射级应覆盖厂商值，实际 %d", got)
	}

	cfg.DefaultModel = ""
	cfg.Providers["a"].ContextLength = 0
	cfg.Providers["b"].ContextLength = 0
	if got := cfg.ClaudeContextLength(); got != 64000 {
		t.Fatalf("厂商级留空时应退到映射级 64000，实际 %d", got)
	}

	cfg.Models["small"].ContextLength = 0
	if got := cfg.ClaudeContextLength(); got != 0 {
		t.Fatalf("全部未配置上下文长度应返回 0，实际 %d", got)
	}

	// 默认模型自己没配窗口时，退到其他映射里的已配置值，避免完全丢失声明。
	cfg.DefaultModel = "big"
	cfg.Models["small"].ContextLength = 500000
	if got := cfg.ClaudeContextLength(); got != 500000 {
		t.Fatalf("默认模型未配置时应回退到全局已配置值 500000，实际 %d", got)
	}
}

func TestParseClock(t *testing.T) {
	good := map[string]int{"00:00": 0, "9:05": 545, "23:59": 1439, "24:00": 1440}
	for in, want := range good {
		got, err := parseClock(in)
		if err != nil || got != want {
			t.Errorf("parseClock(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	bad := []string{"", "24:01", "25:00", "12:60", "abc", "12"}
	for _, in := range bad {
		if _, err := parseClock(in); err == nil {
			t.Errorf("parseClock(%q) 应当报错", in)
		}
	}
}

func loadTestConfig(t *testing.T, s string) *Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return cfg
}

func TestRequireKeyDefaultAndOverride(t *testing.T) {
	// 省略 require_key 视为开启，与引入开关之前的行为保持一致。
	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": { "p": { "base_url": "https://example.com", "model": "m" } },
	  "windows": []
	}`)
	if !cfg.RequireKeyEnabled() {
		t.Error("省略 require_key 时应默认开启")
	}

	// 显式 false 时关闭强制校验。
	cfg = loadTestConfig(t, `{
	  "default_provider": "p",
	  "require_key": false,
	  "providers": { "p": { "base_url": "https://example.com", "model": "m" } },
	  "windows": []
	}`)
	if cfg.RequireKeyEnabled() {
		t.Error("require_key=false 时应关闭强制校验")
	}

	// 配置未加载时按默认开启处理，避免意外放行。
	var nilCfg *Config
	if !nilCfg.RequireKeyEnabled() {
		t.Error("nil 配置应按默认开启处理")
	}
}

