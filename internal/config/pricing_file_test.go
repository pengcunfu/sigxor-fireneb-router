package config

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writePricingFixture(t *testing.T, dir string) (cfgPath string) {
	t.Helper()
	cfgPath = filepath.Join(dir, "config.json")
	cfg := `{
  "default_provider": "p",
  "models": {
    "m1": { "provider": "p", "pricing": "peak" }
  },
  "providers": {
    "p": { "base_url": "https://example.com", "model": "up" }
  },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	pricing := `{
  "rules": [
    { "name": "peak", "windows": [{ "start": "09:00", "end": "18:00" }], "input": 3, "output": 6 },
    { "name": "peak", "input": 1, "output": 2 },
    { "name": "other", "input": 9, "output": 9 }
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, DefaultPricingFileName), []byte(pricing), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfgPath
}

func TestLoadPricingFileAndModelBinding(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writePricingFixture(t, dir)

	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Pricing == nil || len(cfg.Pricing.Rules) != 3 {
		t.Fatalf("pricing rules = %+v, want 3 rules", cfg.Pricing)
	}
	names := cfg.Pricing.RuleNames()
	if strings.Join(names, ",") != "other,peak" {
		t.Errorf("RuleNames = %v, want [other peak]", names)
	}
	if got := cfg.ModelPricingRule("p", "up"); got != "peak" {
		t.Errorf("ModelPricingRule = %q, want peak", got)
	}
	if got := cfg.ModelPricingRule("other", "up"); got != "" {
		t.Errorf("未绑定厂商的规则 = %q, want 空", got)
	}

	at := func(h int) time.Time { return time.Date(2026, 12, 23, h, 0, 0, 0, time.Local) }
	// 高峰时段命中第一条规则：每百万输入 3。
	cost, _, ok := cfg.Pricing.CostDetailForRuleAt(at(10), "p", "up", "peak", 1_000_000, 0, 0, 0)
	if !ok || math.Abs(cost-3) > 1e-9 {
		t.Fatalf("高峰费用 = %v (ok=%v), want 3", cost, ok)
	}
	// 非高峰命中同名兜底规则：每百万输入 1。
	cost, _, ok = cfg.Pricing.CostDetailForRuleAt(at(20), "p", "up", "peak", 1_000_000, 0, 0, 0)
	if !ok || math.Abs(cost-1) > 1e-9 {
		t.Fatalf("空闲费用 = %v (ok=%v), want 1", cost, ok)
	}
	// 指定了不存在的规则名时不回退到其它规则。
	if _, _, ok := cfg.Pricing.CostDetailForRuleAt(at(10), "p", "up", "missing", 1_000_000, 0, 0, 0); ok {
		t.Error("不存在的规则名不应命中价格")
	}
	// 具名规则不参与旧版按 provider + model 的兜底匹配。
	if _, _, ok := cfg.Pricing.CostDetailForRuleAt(at(10), "p", "up", "", 1_000_000, 0, 0, 0); ok {
		t.Error("具名规则不应被旧版匹配命中")
	}
}

func TestModelMultiplier(t *testing.T) {
	half := 0.5
	cfg := &Config{
		Providers: map[string]*Provider{
			"p": {Protocols: map[string]*Endpoint{ProtocolChat: {BaseURL: "https://example.com"}}},
		},
		Models: map[string]*ModelRoute{
			"discount": {Provider: "p", Model: "m", Multiplier: &half},
			"plain":    {Provider: "p", Model: "m2"},
		},
		DefaultProvider: "p",
		Pricing:         &Pricing{Rules: []PriceRule{{Name: "base", Input: 2, Output: 8}}},
	}
	if got := cfg.ModelMultiplier("p", "m"); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("模型倍率 = %v, want 0.5", got)
	}
	// 未配置倍率时按 1 计算。
	if got := cfg.ModelMultiplier("p", "m2"); got != 1 {
		t.Fatalf("默认倍率 = %v, want 1", got)
	}
	// 未匹配到模型映射时按 1 计算。
	if got := cfg.ModelMultiplier("p", "other"); got != 1 {
		t.Fatalf("未匹配模型倍率 = %v, want 1", got)
	}
	// 单价本身不再包含倍率。
	cost, _, ok := cfg.Pricing.CostDetailForRuleAt(time.Now(), "p", "m", "base", 1_000_000, 0, 0, 0)
	if !ok || math.Abs(cost-2) > 1e-9 {
		t.Fatalf("基础费用 = %v (ok=%v), want 2", cost, ok)
	}
	// 负数倍率校验失败。
	neg := -1.0
	bad := &Config{
		Providers: map[string]*Provider{
			"p": {Protocols: map[string]*Endpoint{ProtocolChat: {BaseURL: "https://example.com"}}},
		},
		Models:          map[string]*ModelRoute{"m": {Provider: "p", Multiplier: &neg}},
		DefaultProvider: "p",
	}
	if err := bad.validate(); err == nil || !strings.Contains(err.Error(), "multiplier") {
		t.Fatalf("err = %v, want multiplier 负数错误", err)
	}
}

func TestConfigHolderPricingReplaceAndModelPricing(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writePricingFixture(t, dir)
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := NewConfigHolder(cfgPath, cfg)

	next := map[string]any{
		"rules": []any{
			map[string]any{"name": "cheap", "input": 0.5, "output": 1},
		},
	}
	body, _ := json.Marshal(next)
	if err := holder.ReplacePricing(body); err != nil {
		t.Fatal(err)
	}
	if holder.Get().Pricing.RuleNames()[0] != "cheap" {
		t.Fatalf("替换后规则 = %v, want cheap", holder.Get().Pricing.RuleNames())
	}
	raw, err := os.ReadFile(holder.PricingPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"cheap"`) {
		t.Errorf("pricing.json 未写入: %s", raw)
	}

	// 非法规则（负数单价）应还原旧文件。
	bad := `{"rules":[{"name":"bad","input":-1}]}`
	if err := holder.ReplacePricing([]byte(bad)); err == nil {
		t.Fatal("负数单价应校验失败")
	}
	after, _ := os.ReadFile(holder.PricingPath())
	if !strings.Contains(string(after), `"cheap"`) {
		t.Errorf("校验失败后未还原: %s", after)
	}

	// 模型改绑计费规则，写回 config.json。
	if err := holder.SetModelPricing("m1", "cheap"); err != nil {
		t.Fatal(err)
	}
	if got := holder.Get().Models["m1"].Pricing; got != "cheap" {
		t.Errorf("模型计费规则 = %q, want cheap", got)
	}
	saved, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Models["m1"].Pricing != "cheap" || saved.Models["m1"].Provider != "p" {
		t.Errorf("config.json 写入不对: %+v", saved.Models["m1"])
	}

	// 解除绑定。
	if err := holder.SetModelPricing("m1", ""); err != nil {
		t.Fatal(err)
	}
	if got := holder.Get().Models["m1"].Pricing; got != "" {
		t.Errorf("解除绑定后 = %q, want 空", got)
	}

	// 不存在的规则名拒绝。
	if err := holder.SetModelPricing("m1", "nope"); err == nil {
		t.Error("不存在的规则应报错")
	}
}
