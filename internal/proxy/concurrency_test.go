package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/stats"
)

// TestConcurrentProxyRecordsAllCalls 验证并发转发时每次调用都写入一条统计记录，
// 且 token 用量不会互相覆盖（-race 下同时检查数据竞争）。
func TestConcurrentProxyRecordsAllCalls(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"usage":{"input_tokens":12,"output_tokens":3}}`))
	}))
	defer upstream.Close()

	cfg := loadTestConfig(t, `{
	  "default_provider": "p",
	  "providers": {"p": {"override_model": true, "protocols": {"chat": {"base_url": "`+upstream.URL+`", "api_key": "k", "model": "m"}}}}
	}`)

	statsPath := filepath.Join(t.TempDir(), "calls.db")
	rec, err := stats.NewStatsRecorder(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()

	h := NewProxy(cfg, logx.NewWriterLogger(io.Discard), WithStats(rec))

	const workers = 16
	const perWorker = 40
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"x"}`))
				req.Header.Set("Content-Type", "application/json")
				rr := httptest.NewRecorder()
				h.ServeHTTP(rr, req)
				if rr.Code != http.StatusOK {
					t.Errorf("状态码 = %d, want 200", rr.Code)
					return
				}
			}
		}()
	}
	wg.Wait()

	records, err := stats.ReadCallRecords(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != workers*perWorker {
		t.Fatalf("记录数 = %d, want %d", len(records), workers*perWorker)
	}
	for _, r := range records {
		if r.InputTokens != 12 || r.OutputTokens != 3 {
			t.Fatalf("token 用量 = %d/%d, want 12/3", r.InputTokens, r.OutputTokens)
		}
	}
}
