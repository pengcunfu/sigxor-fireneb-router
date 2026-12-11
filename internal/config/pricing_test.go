package config

import (
	"math"
	"strings"
	"testing"
)

func TestPricingMatchOrder(t *testing.T) {
	p := &Pricing{
		Currency: "CNY",
		Rules: []PriceRule{
			{Provider: "deepseek", Model: "deepseek-chat", Input: 2, Output: 8},
			{Provider: "deepseek", Model: "*", Input: 1, Output: 4},
			{Provider: "*", Model: "*", Input: 3, Output: 6},
		},
	}
	cases := []struct {
		provider, model string
		input           float64
	}{
		{"deepseek", "deepseek-chat", 2}, // 精确规则优先
		{"deepseek", "deepseek-reasoner", 1},
		{"minimax", "MiniMax-M3", 3},
		{"DEEPSEEK", "DEEPSEEK-CHAT", 2}, // 厂商与模型名不区分大小写
	}
	for _, c := range cases {
		rule, ok := p.Match(c.provider, c.model)
		if !ok {
			t.Fatalf("Match(%q, %q) 未命中", c.provider, c.model)
		}
		if rule.Input != c.input {
			t.Errorf("Match(%q, %q).Input = %v, want %v", c.provider, c.model, rule.Input, c.input)
		}
	}
}

func TestPricingCost(t *testing.T) {
	p := &Pricing{
		Currency: "CNY",
		Rules: []PriceRule{
			{Provider: "p", Model: "m", Input: 2, Output: 8, CacheRead: 0.2, CacheWrite: 2.5},
		},
	}
	// (1M*2 + 1M*8 + 1M*0.2 + 1M*2.5) / 1M = 12.7
	cost, ok := p.Cost("p", "m", 1_000_000, 1_000_000, 1_000_000, 1_000_000)
	if !ok {
		t.Fatal("Cost 未命中规则")
	}
	if math.Abs(cost-12.7) > 1e-9 {
		t.Fatalf("Cost = %v, want 12.7", cost)
	}

	// 小额费用保留 6 位小数，避免浮点尾巴。
	cost, _ = p.Cost("p", "m", 1, 0, 0, 0)
	if math.Abs(cost-0.000002) > 1e-12 {
		t.Fatalf("Cost = %v, want 0.000002", cost)
	}

	if _, ok := p.Cost("other", "m", 1, 0, 0, 0); ok {
		t.Error("未配置的厂商不应命中价格")
	}
}

func TestPricingTokenUnit(t *testing.T) {
	p := &Pricing{
		Unit:  1000,
		Rules: []PriceRule{{Provider: "p", Model: "*", Input: 0.002}},
	}
	if got := p.TokenUnit(); got != 1000 {
		t.Fatalf("TokenUnit = %d, want 1000", got)
	}
	// 每千 token 0.002 元，5000 token 应为 0.01 元。
	cost, ok := p.Cost("p", "m", 5000, 0, 0, 0)
	if !ok || math.Abs(cost-0.01) > 1e-9 {
		t.Fatalf("Cost = %v, want 0.01", cost)
	}
	// 未配置单位时按每百万 token 计算。
	empty := &Pricing{Rules: []PriceRule{{Provider: "p", Input: 2}}}
	if got := empty.TokenUnit(); got != DefaultPriceUnit {
		t.Fatalf("默认 TokenUnit = %d, want %d", got, DefaultPriceUnit)
	}
	if cost, _ := empty.Cost("p", "m", 5000, 0, 0, 0); math.Abs(cost-0.01) > 1e-9 {
		t.Fatalf("默认单位 Cost = %v, want 0.01", cost)
	}
}

func TestPricingValidation(t *testing.T) {
	base := func(p *Pricing) *Config {
		return &Config{
			Providers: map[string]*Provider{
				"p": {Protocols: map[string]*Endpoint{
					ProtocolChat: {BaseURL: "https://example.com"},
				}},
			},
			DefaultProvider: "p",
			Pricing:         p,
		}
	}

	t.Run("空币种回落到 CNY", func(t *testing.T) {
		cfg := base(&Pricing{})
		if err := cfg.validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if cfg.Pricing.Currency != DefaultCurrency {
			t.Errorf("Currency = %q, want %q", cfg.Pricing.Currency, DefaultCurrency)
		}
	})

	t.Run("未知厂商", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{Provider: "nope", Input: 1}}})
		err := cfg.validate()
		if err == nil || !strings.Contains(err.Error(), "不存在的厂商") {
			t.Fatalf("err = %v, want 未知厂商", err)
		}
	})

	t.Run("负数单价", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{Provider: "p", Model: "*", Output: -1}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "不能为负数") {
			t.Fatalf("err = %v, want 负数错误", err)
		}
	})

	t.Run("重复规则", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{
			{Provider: "p", Model: "m", Input: 1},
			{Provider: "p", Model: "m", Input: 2},
		}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "相同") {
			t.Fatalf("err = %v, want 重复规则错误", err)
		}
	})

	t.Run("通配厂商", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{Provider: "*", Model: "*", Input: 1}}})
		if err := cfg.validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
	})
}
