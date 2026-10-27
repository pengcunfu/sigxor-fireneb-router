package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	st := aggregateStats(nil, 10)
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
	st := aggregateStats(records, 2)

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

func TestStatusWriterRecordsStatusAndBytes(t *testing.T) {
	rr := httptest.NewRecorder()
	sw := newStatusWriter(rr)

	sw.WriteHeader(http.StatusCreated)
	_, _ = sw.Write([]byte("hello"))

	if sw.Status() != http.StatusCreated {
		t.Errorf("状态码 = %d, want %d", sw.Status(), http.StatusCreated)
	}
	if sw.Bytes() != 5 {
		t.Errorf("字节数 = %d, want 5", sw.Bytes())
	}
}

func TestStatusWriterDefaultsToOK(t *testing.T) {
	rr := httptest.NewRecorder()
	sw := newStatusWriter(rr)
	_, _ = sw.Write([]byte("x"))
	if sw.Status() != http.StatusOK {
		t.Errorf("状态码 = %d, want 200", sw.Status())
	}
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	flushed int
}

func (f *flushRecorder) Flush() {
	f.flushed++
	f.ResponseRecorder.Flush()
}

func TestStatusWriterForwardsFlush(t *testing.T) {
	rr := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	sw := newStatusWriter(rr)

	sw.Flush()
	sw.Flush()

	if rr.flushed != 2 {
		t.Errorf("Flush 没有透传到底层, 调用 %d 次, want 2", rr.flushed)
	}
}

// TestProxyStreamsResponseIncrementally 验证统计用的 ResponseWriter 包装器
// 没有破坏 SSE 流式响应。
//
// httputil.ReverseProxy 在 FlushInterval 不为 0 时会把目标 writer 断言成
// http.Flusher，断言失败就不 flush，流式响应会被缓冲到结束才一次性吐出。
// 代理把 FlushInterval 设成 -1，所以包装器必须实现 Flush()。
func TestProxyStreamsResponseIncrementally(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: first\n\n"))
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write([]byte("data: second\n\n"))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "override_model": true,
	      "protocols": {
	        "chat": { "base_url": "%[1]s/v1", "api_key": "k", "model": "m" }
	      }
	    }
	  },
	  "windows": [
	    { "name": "全天", "start": "00:00", "end": "24:00", "provider": "p" }
	  ]
	}`, upstream.URL))

	proxy := httptest.NewServer(NewProxy(cfg, &Logger{out: io.Discard}))
	defer proxy.Close()

	res, err := http.Get(proxy.URL + "/v1/chat/completions")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	first := make([]byte, len("data: first\n\n"))
	type readResult struct {
		n   int
		err error
	}
	ch := make(chan readResult, 1)
	go func() {
		n, err := io.ReadFull(res.Body, first)
		ch <- readResult{n, err}
	}()

	select {
	case got := <-ch:
		if got.err != nil {
			close(release)
			t.Fatalf("读取首个数据块失败: %v", got.err)
		}
		if string(first) != "data: first\n\n" {
			close(release)
			t.Errorf("首个数据块 = %q, want %q", first, "data: first\n\n")
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("首个数据块没有及时到达，流式响应被缓冲了")
	}

	close(release)
	rest, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(rest), "data: second") {
		t.Errorf("后续数据块缺失: %q", rest)
	}
}

// TestProxyRecordsCallStats 验证代理会把每次转发写成调用记录。
func TestProxyRecordsCallStats(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.jsonl")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, fmt.Sprintf(`{
	  "default_provider": "p",
	  "providers": {
	    "p": {
	      "override_model": true,
	      "protocols": {
	        "chat": { "base_url": "%[1]s/v1", "api_key": "k", "model": "m" }
	      }
	    }
	  },
	  "windows": [
	    { "name": "全天", "start": "00:00", "end": "24:00", "provider": "p" }
	  ]
	}`, upstream.URL))

	rec, err := NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	h := NewProxy(cfg, &Logger{out: io.Discard}, WithStats(rec))
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, want 200", rr.Code)
	}

	records, err := ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("写了 %d 条记录, want 1", len(records))
	}
	got := records[0]
	if got.Provider != "p" {
		t.Errorf("provider = %q, want p", got.Provider)
	}
	if got.Protocol != "chat" {
		t.Errorf("protocol = %q, want chat", got.Protocol)
	}
	if got.Model != "m" {
		t.Errorf("model = %q, want m", got.Model)
	}
	if got.Status != 200 {
		t.Errorf("status = %d, want 200", got.Status)
	}
	if got.Window != "全天" {
		t.Errorf("window = %q, want 全天", got.Window)
	}
	if got.Path != "/v1/chat/completions" {
		t.Errorf("path = %q, want /v1/chat/completions", got.Path)
	}
	if got.Bytes != int64(len(`{"ok":true}`)) {
		t.Errorf("bytes = %d, want %d", got.Bytes, len(`{"ok":true}`))
	}
	if got.Upstream == "" {
		t.Errorf("上游地址没有记录")
	}
}

// TestDashboardServesPageAndAPI 验证统计面板的页面与接口都能正常响应。
func TestDashboardServesPageAndAPI(t *testing.T) {
	dir := t.TempDir()
	statsPath := filepath.Join(dir, "calls.jsonl")

	rec, err := NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	rec.Record(CallRecord{
		Timestamp: time.Now(),
		Provider:  "minimax",
		Window:    "早高峰",
		Protocol:  "anthropic",
		Model:     "MiniMax-M3",
		Method:    "POST",
		Path:      "/v1/messages",
		Status:    200,
		LatencyMS: 812,
		Bytes:     100,
	})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	handler, err := newDashboardHandler(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	t.Run("页面", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/_ccproxy/")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("状态码 = %d, want 200", res.StatusCode)
		}
		body, _ := io.ReadAll(res.Body)
		if !strings.Contains(string(body), "ccproxy 调用统计") {
			t.Errorf("返回的不是面板页面: %s", body[:min(200, len(body))])
		}
	})

	t.Run("统计接口", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/_ccproxy/api/stats")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var st Stats
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		if st.Total != 1 {
			t.Errorf("总调用 = %d, want 1", st.Total)
		}
		if len(st.ByProvider) != 1 || st.ByProvider[0].Name != "minimax" {
			t.Errorf("provider 分组不对: %+v", st.ByProvider)
		}
		if len(st.ByModel) != 1 || st.ByModel[0].Name != "MiniMax-M3" {
			t.Errorf("模型分组不对: %+v", st.ByModel)
		}
	})

	t.Run("健康检查", func(t *testing.T) {
		res, err := http.Get(srv.URL + "/_ccproxy/api/health")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var got map[string]any
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got["ok"] != true {
			t.Errorf("健康检查返回 %v", got)
		}
	})
}

// TestDashboardDoesNotInterceptAPIPaths 验证面板路径不会挡住正常的代理请求。
func TestDashboardDoesNotInterceptAPIPaths(t *testing.T) {
	if isDashboardPath("/v1/messages") {
		t.Errorf("/v1/messages 不该被当成面板路径")
	}
	if isDashboardPath("/v1/chat/completions") {
		t.Errorf("/v1/chat/completions 不该被当成面板路径")
	}
	if !isDashboardPath("/_ccproxy/") {
		t.Errorf("/_ccproxy/ 应该是面板路径")
	}
	if !isDashboardPath("/_ccproxy/api/stats") {
		t.Errorf("/_ccproxy/api/stats 应该是面板路径")
	}
}

func TestParseSince(t *testing.T) {
	if _, err := parseSince(""); err != nil {
		t.Errorf("空字符串应该不过滤: %v", err)
	}
	if _, err := parseSince("2026-10-27"); err != nil {
		t.Errorf("日期格式无效: %v", err)
	}
	since, err := parseSince("24h")
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(since); d < 23*time.Hour || d > 25*time.Hour {
		t.Errorf("24h 换算不对: %v", d)
	}
	if _, err := parseSince("abc"); err == nil {
		t.Errorf("非法输入应该报错")
	}
	if _, err := parseSince("0h"); err == nil {
		t.Errorf("0h 应该报错")
	}
}

func TestFilterSince(t *testing.T) {
	base := time.Date(2026, 10, 27, 10, 0, 0, 0, time.Local)
	records := []CallRecord{
		{Timestamp: base},
		{Timestamp: base.Add(time.Hour)},
	}
	got := filterSince(records, base.Add(30*time.Minute))
	if len(got) != 1 {
		t.Errorf("过滤后 %d 条, want 1", len(got))
	}
	if len(filterSince(records, time.Time{})) != 2 {
		t.Errorf("零值 since 应该不过滤")
	}
}
