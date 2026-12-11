package pricing

import (
	"math"
	"testing"
	"time"

	"ccproxy/internal/config"
	"ccproxy/internal/stats"
)

func TestFuncUsesRecordTimestamp(t *testing.T) {
	cfg := &config.Config{Pricing: &config.Pricing{
		Currency: "CNY",
		Rules: []config.PriceRule{
			{Provider: "p", Model: "m", Start: "00:30", End: "08:30", Input: 1},
			{Provider: "p", Model: "m", Input: 2},
		},
	}}
	fn := Func(cfg)
	if fn == nil {
		t.Fatal("Func 返回 nil")
	}

	rec := &stats.CallRecord{
		Timestamp:   time.Date(2026, 12, 11, 3, 0, 0, 0, time.Local),
		Provider:    "p",
		Model:       "m",
		InputTokens: 1_000_000,
	}
	cost, currency, ok := fn(rec)
	if !ok || math.Abs(cost-1) > 1e-9 || currency != "CNY" {
		t.Fatalf("空闲时段按记录时间计价 = %v %q (ok=%v), want 1 CNY", cost, currency, ok)
	}

	// 同一条规则表，换成高峰时间的记录应按高峰单价计算，
	// 不能因为当前时间是空闲时段就算成 1。
	rec.Timestamp = time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local)
	cost, currency, ok = fn(rec)
	if !ok || math.Abs(cost-2) > 1e-9 || currency != "CNY" {
		t.Fatalf("高峰时段按记录时间计价 = %v %q (ok=%v), want 2 CNY", cost, currency, ok)
	}
}

func TestFuncWithoutPricing(t *testing.T) {
	if Func(nil) != nil {
		t.Error("nil 配置不应返回价格函数")
	}
	if Func(&config.Config{}) != nil {
		t.Error("未配置 pricing 不应返回价格函数")
	}
}
