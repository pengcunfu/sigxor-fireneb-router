package web

import (
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ccproxy/internal/stats"
)

// TestRecordCacheIncremental 验证增量快照能拿到并发写入期间的全部记录。
func TestRecordCacheIncremental(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	rec, err := stats.NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	var c recordCache
	got := c.Records(path, rec.Version(), true)
	if len(got) != 0 {
		t.Fatalf("空库快照 = %d 条, want 0", len(got))
	}

	for i := 0; i < 10; i++ {
		rec.Record(stats.CallRecord{Timestamp: time.Now(), Provider: "p", Status: 200})
	}
	got = c.Records(path, rec.Version(), true)
	if len(got) != 10 {
		t.Fatalf("增量后快照 = %d 条, want 10", len(got))
	}

	// 版本未变时不应重复读库（这里只验证结果一致）。
	got = c.Records(path, rec.Version(), true)
	if len(got) != 10 {
		t.Fatalf("重复读取 = %d 条, want 10", len(got))
	}
}

// TestConcurrentBuildStatsAndRecord 验证并发写入与聚合读取下不会漏记录。
func TestConcurrentBuildStatsAndRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	rec, err := stats.NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	const total = 800
	o := &dashOptions{statsPathFallback: path, recorder: rec}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			rec.Record(stats.CallRecord{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 2, OutputTokens: 1})
		}
	}()
	var last int
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			st := o.buildStats(httptest.NewRequest("GET", "/dashboard/api/stats", nil))
			if st.Total < last {
				t.Errorf("总数倒退: %d -> %d", last, st.Total)
				return
			}
			last = st.Total
		}
	}()
	wg.Wait()

	st := o.buildStats(httptest.NewRequest("GET", "/dashboard/api/stats", nil))
	if st.Total != total {
		t.Errorf("最终总数 = %d, want %d", st.Total, total)
	}
	if st.TotalTokens != int64(total*3) {
		t.Errorf("token = %d, want %d", st.TotalTokens, total*3)
	}
}
