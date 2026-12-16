package stats

import (
	"encoding/json"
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
	path := filepath.Join(dir, "calls.db")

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

// TestStatsRecorderRetention 验证启动时清理超过保留期的记录，
// 保留期内的记录与审计字段原样保留。
func TestStatsRecorderRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	seed, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	seed.Record(CallRecord{
		Timestamp: now.AddDate(0, 0, -8),
		Provider:  "old",
		Status:    200,
		ClientIP:  "198.51.100.1",
		KeyID:     "kid",
		KeyName:   "测试凭证",
		UserAgent: "ua/1.0",
		RequestID: "abcd1234",
	})
	seed.Record(CallRecord{Timestamp: now.AddDate(0, 0, -5), Provider: "keep", Status: 200})
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}

	rec, err := NewStatsRecorder(path, WithRetentionDays(7))
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	records, err := ReadCallRecords(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("保留后剩余 %d 条, want 1: %+v", len(records), records)
	}
	got := records[0]
	if got.Provider != "keep" {
		t.Errorf("保留的是 %q, want keep", got.Provider)
	}
	if got.ClientIP != "" || got.KeyName != "" {
		t.Errorf("7 天前的记录应被清理，当前记录不应带审计字段: %+v", got)
	}
}

// TestAuditFieldsRoundTrip 验证审计字段写入 SQLite 后能完整读出。
func TestAuditFieldsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	rec.Record(CallRecord{
		Timestamp:    time.Now(),
		Provider:     "p",
		Status:       200,
		ClientIP:     "203.0.113.9",
		KeyID:        "kid",
		KeyName:      "cli",
		UserAgent:    "claude-cli/1.0",
		RequestID:    "deadbeef",
		FirstTokenMS: 320,
	})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	records, err := ReadCallRecords(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("读到 %d 条记录, want 1", len(records))
	}
	got := records[0]
	if got.ClientIP != "203.0.113.9" || got.KeyID != "kid" || got.KeyName != "cli" ||
		got.UserAgent != "claude-cli/1.0" || got.RequestID != "deadbeef" {
		t.Errorf("审计字段未完整保留: %+v", got)
	}
	if got.FirstTokenMS != 320 {
		t.Errorf("首字耗时 = %d, want 320", got.FirstTokenMS)
	}
}

// TestCallPayloadRoundTrip 验证请求 / 响应详情压缩写入后可按 id 读回。
func TestCallPayloadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.db")
	rec, err := NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	reqBody := `{"model":"m","messages":[{"role":"user","content":"你好"}]}`
	respBody := `{"choices":[{"message":{"content":"hello"}}]}`
	rec.Record(CallRecord{
		Timestamp:        time.Now(),
		Provider:         "p",
		Status:           200,
		RequestBody:      reqBody,
		ResponseBody:     respBody,
		RequestTruncated: true,
	})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	records, err := ReadCallRecords(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID == 0 {
		t.Fatalf("记录或 id 不对: %+v", records)
	}
	payload, found, err := ReadCallPayload(path, records[0].ID)
	if err != nil || !found {
		t.Fatalf("读取详情失败: found=%v err=%v", found, err)
	}
	if payload.RequestBody != reqBody || payload.ResponseBody != respBody {
		t.Errorf("详情内容不一致: %+v", payload)
	}
	if !payload.RequestTruncated || payload.ResponseTruncated {
		t.Errorf("截断标记不对: %+v", payload)
	}

	if _, found, err := ReadCallPayload(path, 999999); err != nil || found {
		t.Errorf("不存在的 id 应返回 found=false: found=%v err=%v", found, err)
	}
	// 详情保留 7 天：把旧记录的详情清理掉，但调用记录本身保留。
	store, err := openSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PrunePayloads(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	if _, found, _ := ReadCallPayload(path, records[0].ID); found {
		t.Error("超过保留期的详情应该被清理")
	}
	if records, _ := ReadCallRecords(path); len(records) != 1 {
		t.Errorf("清理详情不应删除调用记录，剩余 %d 条", len(records))
	}
}

func TestStatsJSONLMigrateToSQLite(t *testing.T) {
	dir := t.TempDir()
	jsonl := filepath.Join(dir, "calls.jsonl")
	legacy, err := openJSONLStore(jsonl)
	if err != nil {
		t.Fatal(err)
	}
	legacy.Record(CallRecord{
		Timestamp: time.Now(),
		Provider:  "p",
		Protocol:  "chat",
		Method:    "POST",
		Path:      "/v1/chat/completions",
		Status:    200,
		LatencyMS: 9,
	})
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	rec, err := NewStatsRecorder(jsonl)
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	records, err := ReadCallRecords(jsonl)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].LatencyMS != 9 {
		t.Fatalf("迁移后记录不对: %+v", records)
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

// TestRecorderSubscribe 验证写入记录会通知订阅者，取消后不再通知。
func TestRecorderSubscribe(t *testing.T) {
	rec, err := NewStatsRecorder(filepath.Join(t.TempDir(), "calls.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	events, cancel := rec.Subscribe()
	rec.Record(CallRecord{Timestamp: time.Now(), Provider: "p", Status: 200})
	select {
	case <-events:
	case <-time.After(time.Second):
		t.Fatal("写入记录后没有收到通知")
	}

	cancel()
	// 通知是异步丢弃的，这里只验证取消后没有阻塞或 panic。
	rec.Record(CallRecord{Timestamp: time.Now(), Provider: "p", Status: 200})
	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("取消后仍收到通知")
		}
	case <-time.After(100 * time.Millisecond):
	}
}

// TestAggregateBucketCacheTokens 验证分组桶也带上缓存 token，总量口径与顶层一致。
func TestAggregateBucketCacheTokens(t *testing.T) {
	records := []CallRecord{
		{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 10, OutputTokens: 5, CacheReadTokens: 100, CacheWriteTokens: 20},
	}
	st := AggregateStats(records, 1)
	if st.TotalTokens != 135 {
		t.Errorf("总 token = %d, want 135（输入+输出+缓存读+缓存写）", st.TotalTokens)
	}
	if len(st.ByProvider) != 1 {
		t.Fatalf("provider 分组数 = %d, want 1", len(st.ByProvider))
	}
	if got := st.ByProvider[0].TotalTokens(); got != 135 {
		t.Errorf("分组总 token = %d, want 135", got)
	}
	if st.ByProvider[0].CacheReadTokens != 100 || st.ByProvider[0].CacheWriteTokens != 20 {
		t.Errorf("分组缓存 = %d/%d, want 100/20", st.ByProvider[0].CacheReadTokens, st.ByProvider[0].CacheWriteTokens)
	}
}
