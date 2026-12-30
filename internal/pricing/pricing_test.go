package pricing

import (
	"math"
	"testing"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/stats"
)

func TestFuncAppliesModelMultiplier(t *testing.T) {
	half := 0.5
	cfg := &config.Config{
		Providers: map[string]*config.Provider{
			"p": {Protocols: map[string]*config.Endpoint{config.ProtocolChat: {BaseURL: "https://example.com"}}},
		},
		Models: map[string]*config.ModelRoute{
			"cheap": {Provider: "p", Model: "m", Pricing: "base", Multiplier: &half},
			"plain": {Provider: "p", Model: "m2", Pricing: "base"},
		},
		DefaultProvider: "p",
		Pricing:         &config.Pricing{Rules: []config.PriceRule{{Name: "base", Input: 2, Output: 8}}},
	}
	fn := Func(cfg)
	if fn == nil {
		t.Fatal("Func = nil")
	}
	cost, _, ok := fn(&stats.CallRecord{
		Timestamp:   time.Now(),
		Provider:    "p",
		Model:       "m",
		InputTokens: 1_000_000,
	})
	if !ok || math.Abs(cost-1) > 1e-9 {
		t.Fatalf("倍率后费用 = %v (ok=%v), want 1", cost, ok)
	}
	cost, _, ok = fn(&stats.CallRecord{
		Timestamp:   time.Now(),
		Provider:    "p",
		Model:       "m2",
		InputTokens: 1_000_000,
	})
	if !ok || math.Abs(cost-2) > 1e-9 {
		t.Fatalf("原价费用 = %v (ok=%v), want 2", cost, ok)
	}
}
