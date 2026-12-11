package config

import (
	"fmt"
	"math"
	"strings"
)

// DefaultCurrency 是价格表未填写币种时使用的货币。
const DefaultCurrency = "CNY"

// DefaultPriceUnit 是价格表未填写计价单位时使用的 token 数量：每百万 token。
const DefaultPriceUnit int64 = 1_000_000

// PriceRule 是一条定价规则，单价单位为「每百万 token 的货币金额」。
//
// Provider / Model 支持 "*" 通配，留空同样视为通配。
// 规则按配置顺序匹配，第一条命中为准，因此把精确规则写在前面、
// 通配规则写在后面即可。
type PriceRule struct {
	Provider   string  `json:"provider"`
	Model      string  `json:"model,omitempty"`
	Input      float64 `json:"input,omitempty"`
	Output     float64 `json:"output,omitempty"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
}

// Pricing 是调用费用估算使用的价格表。
//
// 只做「按 token 用量 × 单价」的预估，不处理阶梯价、最低消费与汇率换算：
// 跨币种的厂商请自行换算成同一种货币后再填写。
type Pricing struct {
	Currency string `json:"currency,omitempty"`
	// Unit 是单价对应的 token 数量，例如 1000 表示每千 token、1000000 表示每百万 token。
	// 省略或为 0 时按每百万 token 计算。
	Unit  int64       `json:"unit,omitempty"`
	Rules []PriceRule `json:"rules,omitempty"`
}

// TokenUnit 返回每份单价对应的 token 数量；未配置时为 100 万。
func (p *Pricing) TokenUnit() int64 {
	if p == nil || p.Unit <= 0 {
		return DefaultPriceUnit
	}
	return p.Unit
}

// CurrencyLabel 返回展示用的币种；未配置时为 CNY。
func (p *Pricing) CurrencyLabel() string {
	if p == nil {
		return DefaultCurrency
	}
	if c := strings.TrimSpace(p.Currency); c != "" {
		return c
	}
	return DefaultCurrency
}

// Match 按规则顺序查找第一条命中的价格。
func (p *Pricing) Match(provider, model string) (PriceRule, bool) {
	if p == nil {
		return PriceRule{}, false
	}
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	for _, r := range p.Rules {
		if !matchPriceName(r.Provider, provider) {
			continue
		}
		if !matchPriceName(r.Model, model) {
			continue
		}
		return r, true
	}
	return PriceRule{}, false
}

// Cost 计算一次调用的预估费用。未命中任何规则时返回 false。
//
// 输入 token 已扣除缓存命中，四项互不重叠，直接分别乘对应单价即可。
func (p *Pricing) Cost(provider, model string, input, output, cacheRead, cacheWrite int64) (float64, bool) {
	rule, ok := p.Match(provider, model)
	if !ok {
		return 0, false
	}
	total := float64(input)*rule.Input +
		float64(output)*rule.Output +
		float64(cacheRead)*rule.CacheRead +
		float64(cacheWrite)*rule.CacheWrite
	cost := total / float64(p.TokenUnit())
	// 保留 6 位小数：避免浮点误差把 0.1 累加成 0.30000000000000004。
	return math.Round(cost*1e6) / 1e6, true
}

// matchPriceName 判断一条规则名是否命中实际值。空值与 "*" 表示通配。
func matchPriceName(pattern, value string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	return strings.EqualFold(pattern, value)
}

// validatePricing 校验价格表：厂商必须存在，单价不能为负，同一键不能重复。
func (c *Config) validatePricing() error {
	p := c.Pricing
	if p == nil {
		return nil
	}
	p.Currency = strings.TrimSpace(p.Currency)
	if p.Currency == "" {
		p.Currency = DefaultCurrency
	}
	if p.Unit < 0 {
		return fmt.Errorf("配置错误: pricing.unit 不能为负数: %d（0 表示默认每百万 token）", p.Unit)
	}

	seen := make(map[string]int, len(p.Rules))
	for i := range p.Rules {
		r := &p.Rules[i]
		r.Provider = strings.TrimSpace(r.Provider)
		r.Model = strings.TrimSpace(r.Model)
		label := fmt.Sprintf("pricing.rules[%d]", i)

		if r.Provider == "" {
			return fmt.Errorf("配置错误: %s.provider 不能为空（匹配任意厂商请写 *）", label)
		}
		if r.Provider != "*" {
			if _, ok := c.Providers[r.Provider]; !ok {
				return fmt.Errorf("配置错误: %s.provider 引用了不存在的厂商 %q", label, r.Provider)
			}
		}
		for name, v := range map[string]float64{
			"input":       r.Input,
			"output":      r.Output,
			"cache_read":  r.CacheRead,
			"cache_write": r.CacheWrite,
		} {
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("配置错误: %s.%s 不能为负数: %v", label, name, v)
			}
		}

		key := strings.ToLower(r.Provider) + "|" + strings.ToLower(r.Model)
		if prev, ok := seen[key]; ok {
			return fmt.Errorf("配置错误: pricing.rules[%d] 与 pricing.rules[%d] 的厂商与模型相同（%s / %s）",
				prev, i, r.Provider, priceModelLabel(r.Model))
		}
		seen[key] = i
	}
	return nil
}

// priceModelLabel 把通配模型名显示成更易读的文案。
func priceModelLabel(model string) string {
	if strings.TrimSpace(model) == "" || model == "*" {
		return "全部模型"
	}
	return model
}
