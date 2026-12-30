package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/stats"
)

func TestStatsAndCallsIncludeCost(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.db")

	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	rec.Record(stats.CallRecord{
		Timestamp:   time.Now(),
		Provider:    "p",
		Model:       "m",
		Status:      200,
		InputTokens: 1_000_000,
	})
	rec.Record(stats.CallRecord{
		Timestamp: time.Now(),
		Provider:  "other",
		Model:     "x",
		Status:    200,
	})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(dir, "config.json")
	cfgBody, err := json.Marshal(map[string]any{
		"stats_file":       statsPath,
		"default_provider": "p",
		"providers": map[string]any{
			"p": map[string]any{
				"protocols": map[string]any{
					"chat": map[string]any{"base_url": "https://example.com"},
				},
			},
		},
		"pricing": map[string]any{
			"currency": "CNY",
			"rules": []any{
				map[string]any{"provider": "p", "model": "*", "input": 2, "output": 8},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, cfgBody, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := config.NewConfigHolder(cfgPath, cfg)

	handler, err := NewHandler(statsPath, WithConfig(holder))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	getJSON := func(path string, v any) {
		t.Helper()
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s 状态码 = %d, body=%s", path, res.StatusCode, body)
		}
		if err := json.Unmarshal(body, v); err != nil {
			t.Fatalf("GET %s 解析失败: %v, body=%s", path, err, body)
		}
	}

	t.Run("stats", func(t *testing.T) {
		var st stats.Stats
		getJSON("/dashboard/api/stats", &st)
		if st.Cost != 2 || st.PricedCalls != 1 || st.UnpricedCalls != 1 {
			t.Fatalf("费用汇总 = cost %v / priced %d / unpriced %d, want 2/1/1",
				st.Cost, st.PricedCalls, st.UnpricedCalls)
		}
		if st.Currency != "CNY" {
			t.Errorf("Currency = %q, want CNY", st.Currency)
		}
		var priced *stats.CallRecord
		for i := range st.Recent {
			if st.Recent[i].Provider == "p" {
				priced = &st.Recent[i]
			}
		}
		if priced == nil || !priced.Priced || priced.Cost != 2 {
			t.Errorf("recent 未附带费用: %+v", st.Recent)
		}
	})

	t.Run("calls", func(t *testing.T) {
		var calls []stats.CallRecord
		getJSON("/dashboard/api/calls", &calls)
		if len(calls) != 2 {
			t.Fatalf("调用记录数 = %d, want 2", len(calls))
		}
		var priced *stats.CallRecord
		for i := range calls {
			if calls[i].Provider == "p" {
				priced = &calls[i]
			}
		}
		if priced == nil || !priced.Priced || priced.Cost != 2 || priced.Currency != "CNY" {
			t.Fatalf("命中的调用未附带费用: %+v", calls)
		}
	})
}
