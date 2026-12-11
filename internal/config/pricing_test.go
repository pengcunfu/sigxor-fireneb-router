package config

import (
	"math"
	"strings"
	"testing"
	"time"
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
			{Provider: "p", Model: "m", Input: 2, Output: 8, CacheRead: 0.2, CacheWrite: f64(2.5)},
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

func TestPricingTimeWindow(t *testing.T) {
	// 空闲时段（00:30-08:30）规则在前，高峰规则全天兜底在后。
	p := &Pricing{
		Rules: []PriceRule{
			{Provider: "p", Model: "m", Start: "00:30", End: "08:30", Input: 1},
			{Provider: "p", Model: "m", Input: 2},
		},
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, time.Local) }
	cases := []struct {
		h, m int
		want float64
	}{
		{0, 0, 2},  // 空闲时段之前，落到高峰规则
		{0, 30, 1}, // 空闲时段起点（含）
		{3, 0, 1},  // 空闲时段内
		{8, 29, 1}, // 空闲时段终点前一分钟
		{8, 30, 2}, // 空闲时段终点（不含）
		{12, 0, 2}, // 高峰
	}
	for _, c := range cases {
		cost, ok := p.CostAt(at(c.h, c.m), "p", "m", 1_000_000, 0, 0, 0)
		if !ok || math.Abs(cost-c.want) > 1e-9 {
			t.Errorf("%02d:%02d 费用 = %v (ok=%v), want %v", c.h, c.m, cost, ok, c.want)
		}
	}
}

func TestPricingCrossMidnightWindow(t *testing.T) {
	p := &Pricing{
		Rules: []PriceRule{
			{Provider: "p", Model: "m", Start: "22:00", End: "06:00", Input: 1},
			{Provider: "p", Model: "m", Input: 2},
		},
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		h, m int
		want float64
	}{
		{23, 0, 1},  // 跨天时段内（当天晚上）
		{5, 59, 1},  // 跨天时段内（次日凌晨）
		{6, 0, 2},   // 终点不含
		{12, 0, 2},  // 白天
		{21, 59, 2}, // 起点之前
	} {
		cost, _ := p.CostAt(at(c.h, c.m), "p", "m", 1_000_000, 0, 0, 0)
		if math.Abs(cost-c.want) > 1e-9 {
			t.Errorf("%02d:%02d 费用 = %v, want %v", c.h, c.m, cost, c.want)
		}
	}
}

func TestPricingMultiWindows(t *testing.T) {
	// 一条规则支持多个时段：早间与午间两个空闲窗口。
	p := &Pricing{
		Rules: []PriceRule{
			{
				Provider: "p",
				Model:    "m",
				Windows: []PricePeriod{
					{Start: "00:30", End: "08:30"},
					{Start: "12:00", End: "14:00"},
				},
				Input: 1,
			},
			{Provider: "p", Model: "m", Input: 2},
		},
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		h, m int
		want float64
	}{
		{3, 0, 1},  // 第一个窗口
		{8, 30, 2}, // 第一个窗口结束
		{13, 0, 1}, // 第二个窗口
		{14, 0, 2}, // 第二个窗口结束
		{20, 0, 2}, // 都不在
	} {
		cost, _ := p.CostAt(at(c.h, c.m), "p", "m", 1_000_000, 0, 0, 0)
		if math.Abs(cost-c.want) > 1e-9 {
			t.Errorf("%02d:%02d 费用 = %v, want %v", c.h, c.m, cost, c.want)
		}
	}
}

func TestCacheWriteFallsBackToOutput(t *testing.T) {
	// 未填缓存写单价时按输出价计费。
	p := &Pricing{
		Rules: []PriceRule{{Provider: "p", Model: "m", Input: 1, Output: 8}},
	}
	cost, _ := p.CostAt(time.Now(), "p", "m", 0, 0, 0, 1_000_000)
	if math.Abs(cost-8) > 1e-9 {
		t.Fatalf("未配置缓存写时费用 = %v, want 8（输出价）", cost)
	}

	// 显式填写 0 表示缓存写免费。
	p.Rules[0].CacheWrite = f64(0)
	cost, _ = p.CostAt(time.Now(), "p", "m", 0, 0, 0, 1_000_000)
	if math.Abs(cost) > 1e-9 {
		t.Fatalf("缓存写显式为 0 时费用 = %v, want 0", cost)
	}
}

func TestPricingWeekdayAndHoliday(t *testing.T) {
	workdays := []int{1, 2, 3, 4, 5}
	p := &Pricing{
		Holidays: []string{"2026-12-14"},
		Rules: []PriceRule{
			{
				Provider: "p", Model: "m",
				Windows: []PricePeriod{
					{Start: "09:00", End: "12:00", Days: workdays},
					{Start: "14:00", End: "18:00", Days: workdays},
				},
				Input: 2,
			},
			{Provider: "p", Model: "m", Input: 1},
		},
	}
	at := func(y int, mo time.Month, d, h, mi int) time.Time {
		return time.Date(y, mo, d, h, mi, 0, 0, time.Local)
	}
	cases := []struct {
		name string
		at   time.Time
		want float64
	}{
		{"工作日高峰", at(2026, 12, 11, 10, 0), 2},  // 周五 10:00
		{"工作日午休", at(2026, 12, 11, 12, 30), 1}, // 周五 12:30
		{"工作日高峰下午", at(2026, 12, 11, 15, 0), 2},
		{"周六高峰时段仍空闲", at(2026, 12, 12, 10, 0), 1},
		{"周日在高峰时段仍空闲", at(2026, 12, 13, 15, 0), 1},
		{"节假日回落空闲", at(2026, 12, 14, 10, 0), 1}, // 周一，但在节假日列表
		{"节假日后工作日高峰", at(2026, 12, 15, 10, 0), 2},
	}
	for _, c := range cases {
		cost, ok := p.CostAt(c.at, "p", "m", 1_000_000, 0, 0, 0)
		if !ok || math.Abs(cost-c.want) > 1e-9 {
			t.Errorf("%s: 费用 = %v (ok=%v), want %v", c.name, cost, ok, c.want)
		}
	}
}

func TestRuleLevelCurrencyUnitHolidays(t *testing.T) {
	p := &Pricing{
		Currency: "USD",
		Unit:     1_000_000,
		Holidays: []string{"2026-12-14"},
		Rules: []PriceRule{
			{
				Provider: "p", Model: "m",
				Currency: "CNY", Unit: 1000,
				Windows: []PricePeriod{{Start: "09:00", End: "12:00"}},
				Input:   2,
			},
			{Provider: "p", Model: "m", Input: 1},
		},
	}
	at := func(d, h, mi int) time.Time {
		return time.Date(2026, 12, d, h, mi, 0, 0, time.Local)
	}

	// 规则级 unit=1000、currency=CNY：1M 输入 × 2 元 / 1K = 2000 元。
	cost, currency, ok := p.CostDetailAt(at(11, 10, 0), "p", "m", 1_000_000, 0, 0, 0)
	if !ok || math.Abs(cost-2000) > 1e-9 || currency != "CNY" {
		t.Fatalf("规则级币种单位 = %v %q (ok=%v), want 2000 CNY", cost, currency, ok)
	}

	// 规则没有单独写 holidays，继承顶层：周一节假日回落后面按天规则。
	cost, currency, ok = p.CostDetailAt(at(14, 10, 0), "p", "m", 1_000_000, 0, 0, 0)
	if !ok || math.Abs(cost-1) > 1e-9 || currency != "USD" {
		t.Fatalf("节假日回落 = %v %q (ok=%v), want 1 USD", cost, currency, ok)
	}

	// 显式写空数组表示该规则没有节假日，高峰规则在节假日仍然生效。
	p.Rules[0].Holidays = []string{}
	cost, currency, ok = p.CostDetailAt(at(14, 10, 0), "p", "m", 1_000_000, 0, 0, 0)
	if !ok || math.Abs(cost-2000) > 1e-9 || currency != "CNY" {
		t.Fatalf("规则显式无节假日 = %v %q (ok=%v), want 2000 CNY", cost, currency, ok)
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

	t.Run("时段必须成对配置", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{Provider: "p", Model: "*", Start: "00:30", Input: 1}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "同时配置") {
			t.Fatalf("err = %v, want 时段成对配置错误", err)
		}
	})

	t.Run("时段格式无效", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{Provider: "p", Model: "*", Start: "25:00", End: "12:00", Input: 1}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "start 无效") {
			t.Fatalf("err = %v, want start 无效", err)
		}
	})

	t.Run("时段起止相同", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{Provider: "p", Model: "*", Start: "09:00", End: "09:00", Input: 1}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "相同") {
			t.Fatalf("err = %v, want 起止相同错误", err)
		}
	})

	t.Run("同厂商模型可按不同时段配置多条规则", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{
			{Provider: "p", Model: "m", Start: "00:30", End: "08:30", Input: 1},
			{Provider: "p", Model: "m", Input: 2},
		}})
		if err := cfg.validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if !cfg.Pricing.Rules[0].windowReady || len(cfg.Pricing.Rules[0].periods) == 0 {
			t.Error("时段规则未预解析")
		}
		if len(cfg.Pricing.Rules[1].periods) != 0 {
			t.Error("全天规则不应被解析出时段")
		}
	})

	t.Run("windows 与旧版 start/end 不能混用", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{
			Provider: "p", Model: "m",
			Start:   "00:30",
			End:     "08:30",
			Windows: []PricePeriod{{Start: "12:00", End: "14:00"}},
			Input:   1,
		}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "不能同时配置") {
			t.Fatalf("err = %v, want 混用错误", err)
		}
	})

	t.Run("windows 内时段必须成对", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{
			Provider: "p", Model: "m",
			Windows: []PricePeriod{{Start: "00:30", End: ""}},
			Input:   1,
		}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "同时配置") {
			t.Fatalf("err = %v, want 时段成对错误", err)
		}
	})

	t.Run("多时段规则校验通过", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{
			Provider: "p", Model: "m",
			Windows: []PricePeriod{
				{Start: "00:30", End: "08:30"},
				{Start: "12:00", End: "14:00"},
			},
			Input: 1,
		}}})
		if err := cfg.validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if got := len(cfg.Pricing.Rules[0].periods); got != 2 {
			t.Errorf("解析出的时段数 = %d, want 2", got)
		}
	})

	t.Run("星期取值无效", func(t *testing.T) {
		cfg := base(&Pricing{Rules: []PriceRule{{
			Provider: "p", Model: "m",
			Windows: []PricePeriod{{Start: "09:00", End: "12:00", Days: []int{0}}},
			Input:   1,
		}}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "星期取值") {
			t.Fatalf("err = %v, want 星期取值错误", err)
		}
	})

	t.Run("节假日日期格式无效", func(t *testing.T) {
		cfg := base(&Pricing{Holidays: []string{"2026/12/14"}})
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "2006-01-02") {
			t.Fatalf("err = %v, want 日期格式错误", err)
		}
	})
}

// f64 用于构造可选单价指针。
func f64(v float64) *float64 { return &v }
