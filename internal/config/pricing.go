package config

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// DefaultCurrency 是价格表未填写币种时使用的货币。
const DefaultCurrency = "CNY"

// DefaultPriceUnit 是价格表未填写计价单位时使用的 token 数量：每百万 token。
const DefaultPriceUnit int64 = 1_000_000

// PriceRule 是一条定价规则，单价单位为「每 100 万 token 的货币金额」。
//
// Provider / Model 支持 "*" 通配，留空同样视为通配。
// 规则按配置顺序匹配，第一条命中为准，因此把精确规则写在前面、
// 通配规则写在后面即可。
//
// Start / End 是该规则生效的本地时间段（HH:MM），留空表示全天生效。
// End 早于 Start 表示跨天，例如 22:00 到 06:00。高峰与空闲时段
// 通过两条规则表达：空闲时段规则写 Start/End 放在前面，高峰规则
// 不写时间放在后面兜底。
type PriceRule struct {
	Provider   string  `json:"provider"`
	Model      string  `json:"model,omitempty"`
	Start      string  `json:"start,omitempty"`
	End        string  `json:"end,omitempty"`
	Input      float64 `json:"input,omitempty"`
	Output     float64 `json:"output,omitempty"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`

	// 下面三项在校验时预先解析，避免聚合时对每条记录重复解析时间。
	startMin    int
	endMin      int
	windowed    bool
	windowReady bool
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

// Match 按规则顺序查找第一条命中的价格，使用当前本地时间判断生效时段。
func (p *Pricing) Match(provider, model string) (PriceRule, bool) {
	return p.MatchAt(provider, model, time.Now())
}

// MatchAt 按规则顺序查找第一条命中的价格。
//
// 只有厂商、模型匹配且调用时间落在规则生效时段内才算命中；
// 没写时段的规则视为全天生效。
func (p *Pricing) MatchAt(provider, model string, at time.Time) (PriceRule, bool) {
	if p == nil {
		return PriceRule{}, false
	}
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	local := at.In(time.Local)
	minutes := local.Hour()*60 + local.Minute()
	for i := range p.Rules {
		r := &p.Rules[i]
		if !matchPriceName(r.Provider, provider) {
			continue
		}
		if !matchPriceName(r.Model, model) {
			continue
		}
		if !r.matchesTime(minutes) {
			continue
		}
		return *r, true
	}
	return PriceRule{}, false
}

// matchesTime 判断分钟数是否落在规则生效时段内。
//
// 校验过的规则使用预解析结果；尚未校验的价格表（测试或手工构造）
// 退化为现场解析，解析失败时按全天处理，避免整条规则失效。
func (r *PriceRule) matchesTime(minutes int) bool {
	if r.windowReady {
		if !r.windowed {
			return true
		}
		return inDailyWindow(r.startMin, r.endMin, minutes)
	}
	start, end := strings.TrimSpace(r.Start), strings.TrimSpace(r.End)
	if start == "" || end == "" {
		return true
	}
	s, err1 := parseClock(start)
	e, err2 := parseClock(end)
	if err1 != nil || err2 != nil || s == e {
		return true
	}
	return inDailyWindow(s, e, minutes)
}

// inDailyWindow 判断分钟数是否在 [start, end) 内；start > end 表示跨天。
func inDailyWindow(start, end, minutes int) bool {
	if start < end {
		return minutes >= start && minutes < end
	}
	return minutes >= start || minutes < end
}

// Cost 计算一次调用的预估费用。未命中任何规则时返回 false。
//
// 输入 token 已扣除缓存命中，四项互不重叠，直接分别乘对应单价即可。
func (p *Pricing) Cost(provider, model string, input, output, cacheRead, cacheWrite int64) (float64, bool) {
	return p.CostAt(time.Now(), provider, model, input, output, cacheRead, cacheWrite)
}

// CostAt 按调用发生时间计算预估费用。高峰 / 空闲时段的规则据此匹配。
func (p *Pricing) CostAt(at time.Time, provider, model string, input, output, cacheRead, cacheWrite int64) (float64, bool) {
	rule, ok := p.MatchAt(provider, model, at)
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
		r.Start = strings.TrimSpace(r.Start)
		r.End = strings.TrimSpace(r.End)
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

		// 时段要么都不写（全天），要么同时写；结束早于开始表示跨天。
		r.windowReady = true
		r.windowed = false
		switch {
		case r.Start == "" && r.End == "":
		case r.Start == "" || r.End == "":
			return fmt.Errorf("配置错误: %s 的 start 与 end 需要同时配置（留空表示全天）", label)
		default:
			start, err := parseClock(r.Start)
			if err != nil {
				return fmt.Errorf("配置错误: %s 的 start 无效: %w", label, err)
			}
			end, err := parseClock(r.End)
			if err != nil {
				return fmt.Errorf("配置错误: %s 的 end 无效: %w", label, err)
			}
			if start == end {
				return fmt.Errorf("配置错误: %s 的 start 与 end 相同（%s），请检查", label, r.Start)
			}
			r.startMin, r.endMin, r.windowed = start, end, true
		}

		// 同一厂商与模型可以按不同时段配置多条规则，因此键里带上时段。
		key := strings.ToLower(r.Provider) + "|" + strings.ToLower(r.Model) + "|" + r.Start + "|" + r.End
		if prev, ok := seen[key]; ok {
			return fmt.Errorf("配置错误: pricing.rules[%d] 与 pricing.rules[%d] 的厂商、模型与时段完全相同（%s / %s / %s）",
				prev, i, r.Provider, priceModelLabel(r.Model), priceWindowLabel(r.Start, r.End))
		}
		seen[key] = i
	}
	return nil
}

// priceWindowLabel 把规则时段显示成更易读的文案。
func priceWindowLabel(start, end string) string {
	if start == "" && end == "" {
		return "全天"
	}
	return start + "-" + end
}

// priceModelLabel 把通配模型名显示成更易读的文案。
func priceModelLabel(model string) string {
	if strings.TrimSpace(model) == "" || model == "*" {
		return "全部模型"
	}
	return model
}
