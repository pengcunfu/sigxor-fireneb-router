package stats

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func linearCost(rec *CallRecord) (float64, string, bool) {
	return float64(rec.InputTokens)*0.5 + float64(rec.OutputTokens)*1.5, "CNY", true
}

func closeFloat(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func assertBucketsEqual(t *testing.T, dim string, want, got []StatsBucket) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("%s 分组数 = %d, want %d\n want=%+v\n got=%+v", dim, len(got), len(want), want, got)
	}
	for i := range want {
		w, g := want[i], got[i]
		if w.Name != g.Name || w.Count != g.Count || w.OK != g.OK || w.Failed != g.Failed ||
			w.AvgLatencyMS != g.AvgLatencyMS || w.TotalBytes != g.TotalBytes ||
			w.InputTokens != g.InputTokens || w.OutputTokens != g.OutputTokens ||
			w.CacheReadTokens != g.CacheReadTokens || w.CacheWriteTokens != g.CacheWriteTokens ||
			w.PricedCalls != g.PricedCalls || !closeFloat(w.Cost, g.Cost) {
			t.Errorf("%s[%d] 不一致:\n want=%+v\n got =%+v", dim, i, w, g)
		}
	}
}

func assertStatsEqualIgnoringRecent(t *testing.T, want, got Stats) {
	t.Helper()
	if want.Total != got.Total || want.OK != got.OK || want.Failed != got.Failed ||
		!closeFloat(want.ErrorRate, got.ErrorRate) ||
		want.AvgLatencyMS != got.AvgLatencyMS || want.MedianLatencyMS != got.MedianLatencyMS ||
		want.P95LatencyMS != got.P95LatencyMS || want.MaxLatencyMS != got.MaxLatencyMS ||
		want.MinLatencyMS != got.MinLatencyMS ||
		want.TotalBytes != got.TotalBytes || want.InputTokens != got.InputTokens ||
		want.OutputTokens != got.OutputTokens || want.CacheReadTokens != got.CacheReadTokens ||
		want.CacheWriteTokens != got.CacheWriteTokens || want.TotalTokens != got.TotalTokens ||
		!closeFloat(want.Cost, got.Cost) || want.PricedCalls != got.PricedCalls ||
		want.UnpricedCalls != got.UnpricedCalls || want.Currency != got.Currency ||
		!want.From.Equal(got.From) || !want.To.Equal(got.To) ||
		!reflect.DeepEqual(want.Currencies, got.Currencies) {
		t.Errorf("顶层统计不一致:\n want=%+v\n got =%+v", want, got)
	}
	assertBucketsEqual(t, "ByProvider", want.ByProvider, got.ByProvider)
	assertBucketsEqual(t, "ByProtocol", want.ByProtocol, got.ByProtocol)
	assertBucketsEqual(t, "ByModel", want.ByModel, got.ByModel)
	assertBucketsEqual(t, "ByStatus", want.ByStatus, got.ByStatus)
	assertBucketsEqual(t, "ByWindow", want.ByWindow, got.ByWindow)
	assertBucketsEqual(t, "ByHour", want.ByHour, got.ByHour)
}

// TestPrunePreservesHistoricalStats 验证清理明细前会先做历史汇总：
// 原始记录被删除，但统计结果与清理前完全一致。
func TestPrunePreservesHistoricalStats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 12, 1, 10, 15, 0, 0, time.Local)
	records := []CallRecord{
		{Timestamp: base, Provider: "minimax", Window: "早高峰", Protocol: "anthropic", Model: "MiniMax-M3",
			Status: 200, LatencyMS: 100, Bytes: 10, InputTokens: 10, OutputTokens: 3, CacheReadTokens: 2},
		{Timestamp: base.Add(5 * time.Minute), Provider: "minimax", Window: "早高峰", Protocol: "anthropic", Model: "MiniMax-M3",
			Status: 200, LatencyMS: 300, Bytes: 20, InputTokens: 20, OutputTokens: 4},
		{Timestamp: base.Add(70 * time.Minute), Provider: "deepseek", Window: "空闲", Protocol: "responses", Model: "",
			Status: 502, LatencyMS: 50, Bytes: 5, InputTokens: 1},
		{Timestamp: base.Add(24 * time.Hour), Provider: "deepseek", Window: "空闲", Protocol: "chat", Model: "deepseek-flash",
			Status: 200, LatencyMS: 150, Bytes: 7, InputTokens: 100, OutputTokens: 30, CacheWriteTokens: 7},
		{Timestamp: base.Add(48 * time.Hour), Provider: "deepseek", Window: "空闲", Protocol: "chat", Model: "deepseek-flash",
			Status: 429, LatencyMS: 80, Bytes: 3, InputTokens: 5, OutputTokens: 1},
	}
	for _, r := range records {
		rec.Record(r)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	want := AggregateStats(records, 100, WithCostFunc(linearCost))

	cutoff := base.Add(24 * time.Hour) // 前 3 条被清理
	store, err := openSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := store.Prune(cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 3 {
		t.Fatalf("清理条数 = %d, want 3", deleted)
	}
	_ = store.Close()

	remaining, err := ReadCallRecords(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 2 {
		t.Fatalf("清理后剩余 %d 条原始记录, want 2", len(remaining))
	}

	got, err := QueryStats(path, TimeRange{}, 100, WithCostFunc(linearCost))
	if err != nil {
		t.Fatal(err)
	}
	assertStatsEqualIgnoringRecent(t, want, got)
	if len(got.Recent) != 2 {
		t.Errorf("历史明细已删除，Recent 应只剩保留的 2 条，实际 %d", len(got.Recent))
	}

	// 只查被清理掉的时间范围，汇总仍能给出完整统计。
	oldRange := TimeRange{Since: base.Add(-time.Hour), Until: base.Add(2 * time.Hour)}
	oldWant := AggregateStats(records[:3], 0, WithCostFunc(linearCost))
	oldGot, err := QueryStats(path, oldRange, 0, WithCostFunc(linearCost))
	if err != nil {
		t.Fatal(err)
	}
	assertStatsEqualIgnoringRecent(t, oldWant, oldGot)
}

// TestPruneMergesRepeatedRollups 验证同一分桶多次清理时汇总会累加合并。
func TestPruneMergesRepeatedRollups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	base := time.Date(2026, 12, 2, 9, 10, 0, 0, time.Local)

	write := func(records ...CallRecord) {
		t.Helper()
		rec, err := NewStatsRecorder(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records {
			rec.Record(r)
		}
		if err := rec.Close(); err != nil {
			t.Fatal(err)
		}
	}
	prune := func(cutoff time.Time) {
		t.Helper()
		store, err := openSQLiteStore(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Prune(cutoff); err != nil {
			t.Fatal(err)
		}
		_ = store.Close()
	}

	write(
		CallRecord{Timestamp: base, Provider: "p", Model: "m", Status: 200, LatencyMS: 10, InputTokens: 1},
		CallRecord{Timestamp: base.Add(time.Minute), Provider: "p", Model: "m", Status: 500, LatencyMS: 30, InputTokens: 2},
	)
	prune(base.Add(time.Hour))
	write(
		CallRecord{Timestamp: base.Add(20 * time.Minute), Provider: "p", Model: "m", Status: 200, LatencyMS: 20, InputTokens: 3},
	)
	prune(base.Add(time.Hour))

	got, err := QueryStats(path, TimeRange{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 3 || got.OK != 2 || got.Failed != 1 || got.InputTokens != 6 {
		t.Fatalf("合并后统计 = %+v, want total=3 ok=2 failed=1 input=6", got)
	}
	if got.AvgLatencyMS != 20 || got.MedianLatencyMS != 20 || got.MinLatencyMS != 10 || got.MaxLatencyMS != 30 {
		t.Errorf("耗时分布不对: avg=%d median=%d min=%d max=%d",
			got.AvgLatencyMS, got.MedianLatencyMS, got.MinLatencyMS, got.MaxLatencyMS)
	}
	if left, _ := ReadCallRecords(path); len(left) != 0 {
		t.Errorf("原始记录应全部清理，剩余 %d 条", len(left))
	}
}

func seedQueryRecords(t *testing.T, path string) []CallRecord {
	t.Helper()
	base := time.Date(2026, 12, 3, 8, 0, 0, 0, time.Local)
	records := []CallRecord{
		{Timestamp: base, Provider: "p1", Protocol: "chat", Model: "m1", Window: "空闲", Status: 200,
			LatencyMS: 100, Bytes: 10, InputTokens: 4, OutputTokens: 2, KeyName: "k1", ClientIP: "10.0.0.1", RequestID: "rid-a"},
		{Timestamp: base.Add(time.Minute), Provider: "p2", Protocol: "anthropic", Model: "", Window: "早高峰", Status: 500,
			LatencyMS: 900, Bytes: 20, InputTokens: 1, KeyName: "k2", UserAgent: "ua-Needle"},
		{Timestamp: base.Add(2 * time.Minute), Provider: "p1", Protocol: "chat", Model: "m1", Window: "空闲", Status: 429,
			LatencyMS: 50, Bytes: 30, KeyName: "k1"},
		{Timestamp: base.Add(time.Hour), Provider: "p2", Protocol: "responses", Model: "m2", Window: "早高峰", Status: 200,
			LatencyMS: 300, Bytes: 40, OutputTokens: 9, KeyName: "k2"},
	}
	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		rec.Record(r)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	return records
}

func TestPageCallRecordsMatchesInMemoryFilter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	records := seedQueryRecords(t, path)
	base := records[0].Timestamp
	rng := TimeRange{Since: base.Add(-time.Minute), Until: base.Add(3 * time.Hour)}

	cases := []struct {
		name   string
		filter CallFilter
		offset int
		limit  int
	}{
		{name: "全部", filter: CallFilter{}, offset: 0, limit: 100},
		{name: "第一页", filter: CallFilter{}, offset: 0, limit: 2},
		{name: "第二页", filter: CallFilter{}, offset: 2, limit: 2},
		{name: "按provider", filter: CallFilter{Provider: "p1"}, offset: 0, limit: 10},
		{name: "失败", filter: CallFilter{Status: "fail"}, offset: 0, limit: 10},
		{name: "状态码", filter: CallFilter{Status: "429"}, offset: 0, limit: 10},
		{name: "透传模型", filter: CallFilter{Model: "透传"}, offset: 0, limit: 10},
		{name: "耗时", filter: CallFilter{MinLatencyMS: 200}, offset: 0, limit: 10},
		{name: "关键词", filter: CallFilter{Query: "needle"}, offset: 0, limit: 10},
		{name: "凭证", filter: CallFilter{KeyName: "k2"}, offset: 0, limit: 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, gotTotal, err := PageCallRecords(path, rng, c.filter, c.offset, c.limit)
			if err != nil {
				t.Fatal(err)
			}
			filtered := FilterCalls(FilterRange(records, rng), c.filter)
			want, wantTotal := PageCalls(filtered, c.offset, c.limit)
			if gotTotal != wantTotal {
				t.Fatalf("total = %d, want %d", gotTotal, wantTotal)
			}
			if len(got) != len(want) {
				t.Fatalf("条数 = %d, want %d", len(got), len(want))
			}
			for i := range want {
				if got[i].ID == 0 || got[i].Provider != want[i].Provider || got[i].Status != want[i].Status ||
					!got[i].Timestamp.Equal(want[i].Timestamp) {
					t.Errorf("第 %d 条不一致:\n got =%+v\n want=%+v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestQueryCallFacetsMatchesInMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	records := seedQueryRecords(t, path)
	base := records[0].Timestamp
	rng := TimeRange{Since: base.Add(-time.Minute), Until: base.Add(3 * time.Hour)}

	got, err := QueryCallFacets(path, rng)
	if err != nil {
		t.Fatal(err)
	}
	want := BuildCallFacets(FilterRange(records, rng))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facets 不一致:\n got =%+v\n want=%+v", got, want)
	}
}

func TestQueryStatsRangeAndJSONLFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	records := seedQueryRecords(t, path)
	base := records[0].Timestamp

	rng := TimeRange{Since: base, Until: base.Add(90 * time.Minute)}
	got, err := QueryStats(path, rng, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := AggregateStats(FilterRange(records, rng), 10)
	assertStatsEqualIgnoringRecent(t, want, got)

	// 旧 JSONL 配置路径会迁移到同名 .db，迁移后仍可聚合。
	jsonl := filepath.Join(t.TempDir(), "legacy.jsonl")
	legacy, err := openJSONLStore(jsonl)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records[:2] {
		if err := legacy.Record(r); err != nil {
			t.Fatal(err)
		}
	}
	_ = legacy.Close()
	migrated, err := NewStatsRecorder(jsonl)
	if err != nil {
		t.Fatal(err)
	}
	_ = migrated.Close()
	jst, err := QueryStats(jsonl, TimeRange{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if jst.Total != 2 {
		t.Errorf("JSONL 迁移后统计条数 = %d, want 2", jst.Total)
	}
}

func TestClearAndCompactRemoveRollups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	base := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	rec.Record(CallRecord{Timestamp: base, Provider: "p", Status: 200, InputTokens: 5, RequestBody: "hello"})
	_ = rec.Close()

	store, err := openSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Prune(base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	if err := ClearCallRecords(path); err != nil {
		t.Fatal(err)
	}
	st, err := QueryStats(path, TimeRange{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 0 {
		t.Errorf("清空后仍统计到 %d 条", st.Total)
	}
	if err := CompactStore(path); err != nil {
		t.Fatal(err)
	}
}
