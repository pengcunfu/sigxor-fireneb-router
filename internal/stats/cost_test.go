package stats

import (
	"math"
	"testing"
	"time"
)

func TestAggregateStatsCost(t *testing.T) {
	now := time.Now()
	records := []CallRecord{
		{Timestamp: now, Provider: "p", Model: "m", Status: 200, InputTokens: 1_000_000},
		{Timestamp: now, Provider: "p", Model: "m", Status: 200, OutputTokens: 1_000_000},
		{Timestamp: now, Provider: "q", Model: "x", Status: 200, InputTokens: 500},
	}
	// p 厂商：输入 1 元 / M，输出 2 元 / M；q 未配置价格。
	costFn := func(r *CallRecord) (float64, string, bool) {
		if r.Provider != "p" {
			return 0, "", false
		}
		return (float64(r.InputTokens)*1 + float64(r.OutputTokens)*2) / 1_000_000, "CNY", true
	}

	st := AggregateStats(records, 10, WithCostFunc(costFn))
	if math.Abs(st.Cost-3) > 1e-9 {
		t.Fatalf("Cost = %v, want 3", st.Cost)
	}
	if st.Currency != "CNY" || len(st.Currencies) != 1 || st.Currencies[0] != "CNY" {
		t.Fatalf("Currency/Currencies = %q/%v, want CNY/[CNY]", st.Currency, st.Currencies)
	}
	if st.PricedCalls != 2 || st.UnpricedCalls != 1 {
		t.Fatalf("PricedCalls/UnpricedCalls = %d/%d, want 2/1", st.PricedCalls, st.UnpricedCalls)
	}

	byProvider := map[string]StatsBucket{}
	for _, b := range st.ByProvider {
		byProvider[b.Name] = b
	}
	if b := byProvider["p"]; math.Abs(b.Cost-3) > 1e-9 || b.PricedCalls != 2 {
		t.Errorf("provider p bucket = %+v, want cost 3 / priced 2", b)
	}
	if b := byProvider["q"]; b.Cost != 0 || b.PricedCalls != 0 {
		t.Errorf("provider q bucket = %+v, want 未计价", b)
	}

	priced := 0
	for _, r := range st.Recent {
		if r.Priced {
			priced++
			if r.Cost <= 0 {
				t.Errorf("recent 记录 Priced=true 但 Cost=%v", r.Cost)
			}
		}
	}
	if priced != 2 {
		t.Errorf("recent 中计价记录 = %d, want 2", priced)
	}
}

func TestAggregateMixedCurrencies(t *testing.T) {
	now := time.Now()
	records := []CallRecord{
		{Timestamp: now, Provider: "p", Status: 200, InputTokens: 1_000_000},
		{Timestamp: now, Provider: "q", Status: 200, InputTokens: 1_000_000},
	}
	costFn := func(r *CallRecord) (float64, string, bool) {
		if r.Provider == "p" {
			return 1, "CNY", true
		}
		return 2, "USD", true
	}
	st := AggregateStats(records, 10, WithCostFunc(costFn))
	if st.Currency != "" {
		t.Errorf("混合币种时 Currency 应为空, got %q", st.Currency)
	}
	if len(st.Currencies) != 2 || st.Currencies[0] != "CNY" || st.Currencies[1] != "USD" {
		t.Errorf("Currencies = %v, want [CNY USD]", st.Currencies)
	}
}

func TestAggregateStatsWithoutCostFunc(t *testing.T) {
	records := []CallRecord{{Timestamp: time.Now(), Provider: "p", Status: 200}}
	st := AggregateStats(records, 10)
	if st.PricedCalls != 0 || st.UnpricedCalls != 0 || st.Cost != 0 {
		t.Fatalf("未注入价格函数时不应产生费用统计: %+v", st)
	}
}
