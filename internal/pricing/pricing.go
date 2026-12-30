// Package pricing 把配置里的价格表接到统计聚合上。
//
// 价格规则的解析与校验在 config 包，聚合所需的函数签名在 stats 包；
// 这里只做桥接，避免 stats 反向依赖 config。
package pricing

import (
	"math"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/stats"
)

// Func 返回基于当前配置的价格函数。未配置价格表或规则为空时返回 nil，
// 聚合层据此跳过费用计算，面板显示「未配置价格」。
//
// 计价时间取调用记录本身的时间戳，保证按空闲 / 高峰时段对历史记录
// 算出正确的价格，而不是用当前时刻的价格套所有记录。
func Func(cfg *config.Config) stats.CostFunc {
	if cfg == nil || cfg.Pricing == nil || len(cfg.Pricing.Rules) == 0 {
		return nil
	}
	p := cfg.Pricing
	return func(rec *stats.CallRecord) (float64, string, bool) {
		at := rec.Timestamp
		if at.IsZero() {
			at = time.Now()
		}
		ruleName := cfg.ModelPricingRule(rec.Provider, rec.Model)
		cost, currency, ok := p.CostDetailForRuleAt(at, rec.Provider, rec.Model, ruleName,
			rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens, rec.CacheWriteTokens)
		if !ok {
			return cost, currency, ok
		}
		// 倍率按模型映射配置，在规则单价计算出的费用上整体相乘。
		if mul := cfg.ModelMultiplier(rec.Provider, rec.Model); mul != 1 {
			cost = math.Round(cost*mul*1e6) / 1e6
		}
		return cost, currency, ok
	}
}

// Currency 返回配置的展示币种；未配置价格表时返回空字符串。
// Deprecated: 币种已支持规则级配置，聚合结果会通过 Stats.Currency 返回。
func Currency(cfg *config.Config) string {
	if cfg == nil || cfg.Pricing == nil || len(cfg.Pricing.Rules) == 0 {
		return ""
	}
	return cfg.Pricing.CurrencyLabel()
}
