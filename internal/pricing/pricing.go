// Package pricing 把配置里的价格表接到统计聚合上。
//
// 价格规则的解析与校验在 config 包，聚合所需的函数签名在 stats 包；
// 这里只做桥接，避免 stats 反向依赖 config。
package pricing

import (
	"ccproxy/internal/config"
	"ccproxy/internal/stats"
)

// Func 返回基于当前配置的价格函数。未配置价格表或规则为空时返回 nil，
// 聚合层据此跳过费用计算，面板显示「未配置价格」。
func Func(cfg *config.Config) stats.CostFunc {
	if cfg == nil || cfg.Pricing == nil || len(cfg.Pricing.Rules) == 0 {
		return nil
	}
	p := cfg.Pricing
	return func(rec *stats.CallRecord) (float64, bool) {
		return p.Cost(rec.Provider, rec.Model,
			rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens, rec.CacheWriteTokens)
	}
}

// Currency 返回配置的展示币种；未配置价格表时返回空字符串。
func Currency(cfg *config.Config) string {
	if cfg == nil || cfg.Pricing == nil || len(cfg.Pricing.Rules) == 0 {
		return ""
	}
	return cfg.Pricing.CurrencyLabel()
}
