package web

import (
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/stats"
)

// TestBuildStatsSeesNewRecords 验证按库内容刷新的聚合结果能跟上新写入，
// 且数据未变化时直接命中缓存。
func TestBuildStatsSeesNewRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	rec, err := stats.NewStatsRecorder(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	o := &dashOptions{statsPathFallback: path, recorder: rec}
	url := "/dashboard/api/stats"

	if st := o.buildStats(httptest.NewRequest("GET", url, nil)); st.Total != 0 {
		t.Fatalf("空库统计 = %d 条, want 0", st.Total)
	}

	for i := 0; i < 10; i++ {
		rec.Record(stats.CallRecord{Timestamp: time.Now(), Provider: "p", Status: 200, InputTokens: 1})
	}
	first := o.buildStats(httptest.NewRequest("GET", url, nil))
	if first.Total != 10 || first.TotalTokens != 10 {
		t.Fatalf("增量后统计 = %d 条 / %d token, want 10/10", first.Total, first.TotalTokens)
	}
	// 版本与库签名都没变时命中缓存，结果一致。
	again := o.buildStats(httptest.NewRequest("GET", url, nil))
	if again.Total != first.Total {
		t.Fatalf("重复读取总数 = %d, want %d", again.Total, first.Total)
	}

	rec.Record(stats.CallRecord{Timestamp: time.Now(), Provider: "p", Status: 500})
	third := o.buildStats(httptest.NewRequest("GET", url, nil))
	if third.Total != 11 || third.Failed != 1 {
		t.Fatalf("再次写入后统计 = %d 条 / 失败 %d, want 11/1", third.Total, third.Failed)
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
