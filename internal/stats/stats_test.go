package stats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCallRecordJSONRoundTrip(t *testing.T) {
	rec := CallRecord{
		Timestamp: time.Date(2026, 10, 27, 10, 24, 4, 123000000, time.Local),
		Provider:  "minimax",
		Window:    "早高峰",
		Protocol:  "anthropic",
		Model:     "MiniMax-M3",
		Method:    "POST",
		Path:      "/v1/messages",
		Upstream:  "https://api.minimaxi.com/anthropic/v1/messages",
		Status:    200,
		LatencyMS: 812,
		Bytes:     12345,
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	var got CallRecord
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != rec.Provider || got.Model != rec.Model || got.Window != rec.Window {
		t.Errorf("往返后字段不一致: %+v", got)
	}
	if got.Status != 200 || got.LatencyMS != 812 || got.Bytes != 12345 {
		t.Errorf("往返后计数不一致: %+v", got)
	}
	if !got.Timestamp.Equal(rec.Timestamp) {
		t.Errorf("时间戳 = %v, want %v", got.Timestamp, rec.Timestamp)
	}
}

func TestAggregateStatsEmpty(t *testing.T) {
	st := AggregateStats(nil, 10)
	if st.Total != 0 || st.OK != 0 || st.Failed != 0 {
		t.Errorf("空输入的计数不对: %+v", st)
	}
	if len(st.ByProvider) != 0 || len(st.Recent) != 0 {
		t.Errorf("空输入不该有分组或明细: %+v", st)
	}
}

func TestAggregateStats(t *testing.T) {
	base := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local)
	records := []CallRecord{
		{Timestamp: base, Provider: "minimax", Window: "早高峰", Protocol: "anthropic", Model: "MiniMax-M3", Status: 200, LatencyMS: 100, Bytes: 10},
		{Timestamp: base.Add(time.Minute), Provider: "minimax", Window: "早高峰", Protocol: "anthropic", Model: "MiniMax-M3", Status: 200, LatencyMS: 300, Bytes: 20},
		{Timestamp: base.Add(2 * time.Minute), Provider: "deepseek", Window: "空闲", Protocol: "responses", Model: "", Status: 502, LatencyMS: 50, Bytes: 5},
		{Timestamp: base.Add(3 * time.Minute), Provider: "deepseek", Window: "空闲", Protocol: "responses", Model: "", Status: 200, LatencyMS: 150, Bytes: 7},
	}
	st := AggregateStats(records, 2)

	if st.Total != 4 || st.OK != 3 || st.Failed != 1 {
		t.Errorf("计数不对: total=%d ok=%d failed=%d", st.Total, st.OK, st.Failed)
	}
	if want := 0.25; st.ErrorRate != want {
		t.Errorf("错误率 = %v, want %v", st.ErrorRate, want)
	}
	if st.AvgLatencyMS != 150 {
		t.Errorf("平均耗时 = %d, want 150", st.AvgLatencyMS)
	}
	if st.MedianLatencyMS != 125 {
		t.Errorf("中位耗时 = %d, want 125", st.MedianLatencyMS)
	}
	if st.P95LatencyMS != 300 {
		t.Errorf("P95 耗时 = %d, want 300", st.P95LatencyMS)
	}
	if st.MaxLatencyMS != 300 || st.MinLatencyMS != 50 {
		t.Errorf("最大/最小耗时不对: %d / %d", st.MaxLatencyMS, st.MinLatencyMS)
	}
	if st.TotalBytes != 42 {
		t.Errorf("响应总量 = %d, want 42", st.TotalBytes)
	}
	if !st.From.Equal(base) || !st.To.Equal(base.Add(3*time.Minute)) {
		t.Errorf("时间范围不对: %v ~ %v", st.From, st.To)
	}

	if len(st.ByProvider) != 2 {
		t.Fatalf("provider 分组数 = %d, want 2", len(st.ByProvider))
	}
	// 两个 provider 次数相同，按名字升序兜底，保证顺序稳定
	if st.ByProvider[0].Name != "deepseek" || st.ByProvider[0].Count != 2 {
		t.Errorf("provider 分组排序不对: %+v", st.ByProvider)
	}
	if st.ByProvider[0].AvgLatencyMS != 100 {
		t.Errorf("provider 平均耗时 = %d, want 100", st.ByProvider[0].AvgLatencyMS)
	}
	if st.ByProvider[1].Name != "minimax" || st.ByProvider[1].AvgLatencyMS != 200 {
		t.Errorf("provider 分组排序不对: %+v", st.ByProvider)
	}

	// 空模型名显示成"透传"
	if len(st.ByModel) != 2 {
		t.Fatalf("模型分组数 = %d, want 2", len(st.ByModel))
	}
	found := false
	for _, b := range st.ByModel {
		if b.Name == "透传" {
			found = true
		}
	}
	if !found {
		t.Errorf("空模型名没有显示成透传: %+v", st.ByModel)
	}

	if len(st.ByStatus) != 2 {
		t.Errorf("状态码分组数 = %d, want 2", len(st.ByStatus))
	}
	if len(st.ByHour) != 1 || st.ByHour[0].Count != 4 {
		t.Errorf("小时分组不对: %+v", st.ByHour)
	}
	if len(st.Recent) != 2 {
		t.Errorf("最近调用数 = %d, want 2", len(st.Recent))
	}
	if !st.Recent[0].Timestamp.After(st.Recent[1].Timestamp) {
		t.Errorf("最近调用没有按时间倒序: %+v", st.Recent)
	}
}

func TestStatsRecorderAppendAndRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "calls.jsonl")

	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		rec.Record(CallRecord{
			Timestamp: time.Now(),
			Provider:  "p",
			Protocol:  "chat",
			Method:    "POST",
			Path:      "/v1/chat/completions",
			Status:    200,
			LatencyMS: int64(i * 10),
		})
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	records, err := ReadCallRecords(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("读到 %d 条记录, want 3", len(records))
	}
	if records[2].LatencyMS != 20 {
		t.Errorf("第 3 条记录的耗时 = %d, want 20", records[2].LatencyMS)
	}
}

func TestStatsRecorderRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "calls.jsonl")

	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	// 把轮转阈值调小，方便测试
	rec.max = 200

	for range 20 {
		rec.Record(CallRecord{
			Timestamp: time.Now(),
			Provider:  "p",
			Protocol:  "chat",
			Method:    "POST",
			Path:      "/v1/chat/completions",
			Status:    200,
			LatencyMS: 1,
		})
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("没有生成轮转备份: %v", err)
	}
	records, err := ReadCallRecords(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) == 0 {
		t.Fatal("轮转后读不到任何记录")
	}
	if len(records) >= 20 {
		t.Errorf("轮转没有生效，仍有 %d 条记录", len(records))
	}
}

func TestPercentile(t *testing.T) {
	sorted := []int64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	cases := []struct {
		p    float64
		want int64
	}{
		{0, 10},
		{0.5, 50},
		{0.9, 90},
		{0.95, 100},
		{1, 100},
	}
	for _, c := range cases {
		if got := percentile(sorted, c.p); got != c.want {
			t.Errorf("percentile(%v) = %d, want %d", c.p, got, c.want)
		}
	}
	if got := percentile(nil, 0.95); got != 0 {
		t.Errorf("空切片的分位值 = %d, want 0", got)
	}
}

// TestDashboardDoesNotInterceptAPIPaths 验证面板路径不会挡住正常的代理请求。
func TestParseSince(t *testing.T) {
	if _, err := ParseSince(""); err != nil {
		t.Errorf("空字符串应该不过滤: %v", err)
	}
	if _, err := ParseSince("2026-10-27"); err != nil {
		t.Errorf("日期格式无效: %v", err)
	}
	since, err := ParseSince("24h")
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(since); d < 23*time.Hour || d > 25*time.Hour {
		t.Errorf("24h 换算不对: %v", d)
	}
	if _, err := ParseSince("abc"); err == nil {
		t.Errorf("非法输入应该报错")
	}
	if _, err := ParseSince("0h"); err == nil {
		t.Errorf("0h 应该报错")
	}
}

func TestFilterSince(t *testing.T) {
	base := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local)
	records := []CallRecord{
		{Timestamp: base},
		{Timestamp: base.Add(time.Hour)},
	}
	got := FilterSince(records, base.Add(30*time.Minute))
	if len(got) != 1 {
		t.Errorf("过滤后 %d 条, want 1", len(got))
	}
	if len(FilterSince(records, time.Time{})) != 2 {
		t.Errorf("零值 since 应该不过滤")
	}
}
