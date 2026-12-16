package stats

import (
	"testing"
	"time"
)

func filterTestRecords() []CallRecord {
	return []CallRecord{
		{ID: 1, Timestamp: time.Unix(100, 0), Provider: "dzapi", Model: "deepseek-flash", Protocol: "anthropic", Window: "默认模型", Status: 200, LatencyMS: 1200, KeyName: "dev", ClientIP: "127.0.0.1", Upstream: "https://a/v1/messages"},
		{ID: 2, Timestamp: time.Unix(200, 0), Provider: "deepseek", Model: "", Protocol: "openai", Window: "夜间", Status: 429, LatencyMS: 800, KeyName: "prod", ClientIP: "10.0.0.2", Path: "/v1/chat/completions"},
		{ID: 3, Timestamp: time.Unix(300, 0), Provider: "dzapi", Model: "deepseek-flash", Protocol: "anthropic", Window: "默认模型", Status: 502, LatencyMS: 15000, KeyName: "dev", ClientIP: "127.0.0.1", RequestID: "req-abc"},
	}
}

func idsOf(records []CallRecord) []int64 {
	out := make([]int64, len(records))
	for i := range records {
		out[i] = records[i].ID
	}
	return out
}

func TestFilterCalls(t *testing.T) {
	records := filterTestRecords()
	cases := []struct {
		name string
		f    CallFilter
		want []int64
	}{
		{"零值不过滤", CallFilter{}, []int64{1, 2, 3}},
		{"成功", CallFilter{Status: "ok"}, []int64{1}},
		{"失败", CallFilter{Status: "fail"}, []int64{2, 3}},
		{"具体状态码", CallFilter{Status: "429"}, []int64{2}},
		{"厂商", CallFilter{Provider: "dzapi"}, []int64{1, 3}},
		{"模型", CallFilter{Model: "deepseek-flash"}, []int64{1, 3}},
		{"透传模型", CallFilter{Model: "透传"}, []int64{2}},
		{"协议", CallFilter{Protocol: "openai"}, []int64{2}},
		{"时段", CallFilter{Window: "默认模型"}, []int64{1, 3}},
		{"凭证", CallFilter{KeyName: "prod"}, []int64{2}},
		{"最小耗时", CallFilter{MinLatencyMS: 5000}, []int64{3}},
		{"关键词匹配上游", CallFilter{Query: "A/V1"}, []int64{1}},
		{"关键词匹配请求ID", CallFilter{Query: "REQ-"}, []int64{3}},
		{"关键词匹配IP", CallFilter{Query: "10.0.0"}, []int64{2}},
		{"多条件组合", CallFilter{Provider: "dzapi", Status: "fail"}, []int64{3}},
		{"无命中", CallFilter{Provider: "missing"}, []int64{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := idsOf(FilterCalls(records, tc.f))
			if len(got) != len(tc.want) {
				t.Fatalf("FilterCalls = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("FilterCalls = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestBuildCallFacets(t *testing.T) {
	f := BuildCallFacets(filterTestRecords())
	if len(f.Providers) != 2 || f.Providers[0] != "deepseek" || f.Providers[1] != "dzapi" {
		t.Errorf("Providers = %v", f.Providers)
	}
	if len(f.Models) != 2 || f.Models[0] != "deepseek-flash" || f.Models[1] != "透传" {
		t.Errorf("Models = %v", f.Models)
	}
	if len(f.Keys) != 2 || f.Keys[0] != "dev" || f.Keys[1] != "prod" {
		t.Errorf("Keys = %v", f.Keys)
	}
	if len(f.Statuses) != 3 || f.Statuses[0] != 200 || f.Statuses[2] != 502 {
		t.Errorf("Statuses = %v", f.Statuses)
	}
}

func TestPageCalls(t *testing.T) {
	records := filterTestRecords()
	// 时间倒序：ID 3, 2, 1。
	cases := []struct {
		name      string
		offset    int
		limit     int
		wantIDs   []int64
		wantTotal int
	}{
		{"首页", 0, 2, []int64{3, 2}, 3},
		{"第二页", 2, 2, []int64{1}, 3},
		{"越界页", 5, 2, []int64{}, 3},
		{"负偏移按零处理", -1, 1, []int64{3}, 3},
		{"limit 为零", 0, 0, []int64{}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, total := PageCalls(records, tc.offset, tc.limit)
			if total != tc.wantTotal {
				t.Fatalf("total = %d, want %d", total, tc.wantTotal)
			}
			ids := idsOf(got)
			if len(ids) != len(tc.wantIDs) {
				t.Fatalf("PageCalls = %v, want %v", ids, tc.wantIDs)
			}
			for i := range ids {
				if ids[i] != tc.wantIDs[i] {
					t.Fatalf("PageCalls = %v, want %v", ids, tc.wantIDs)
				}
			}
		})
	}
}
