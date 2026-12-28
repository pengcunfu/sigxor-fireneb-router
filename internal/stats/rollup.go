package stats

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"time"
)

// rollupBucketLayout 是历史汇总表的小时分桶键格式（UTC，固定宽度）。
// 所有分桶键都用 UTC 小时起始时刻，查询时再换算成本地时间展示。
const rollupBucketLayout = "2006-01-02T15:00:00Z"

// rollupKey 是一条历史汇总的分组键。
//
// 原始记录先按小时与统计维度聚合，再删除；这样明细可以清理，
// 面板上的历史统计（调用数、token、费用、耗时分布等）仍能完整复现。
type rollupKey struct {
	Bucket   string
	Provider string
	Window   string
	Protocol string
	Model    string
	Status   int
}

// rollupAgg 是单个分组键下的聚合数据。
type rollupAgg struct {
	calls      int64
	ok         int64
	failed     int64
	latencySum int64
	latencies  []int64
	totalBytes int64

	inputTokens      int64
	outputTokens     int64
	cacheReadTokens  int64
	cacheWriteTokens int64

	firstTS time.Time
	lastTS  time.Time
}

func (g *rollupAgg) mergeFrom(other *rollupAgg) {
	g.calls += other.calls
	g.ok += other.ok
	g.failed += other.failed
	g.latencySum += other.latencySum
	g.latencies = append(g.latencies, other.latencies...)
	g.totalBytes += other.totalBytes
	g.inputTokens += other.inputTokens
	g.outputTokens += other.outputTokens
	g.cacheReadTokens += other.cacheReadTokens
	g.cacheWriteTokens += other.cacheWriteTokens
	if !other.firstTS.IsZero() && (g.firstTS.IsZero() || other.firstTS.Before(g.firstTS)) {
		g.firstTS = other.firstTS
	}
	if other.lastTS.After(g.lastTS) {
		g.lastTS = other.lastTS
	}
}

func (g *rollupAgg) addCall(ts time.Time, status int, latencyMS, totalBytes, in, out, cacheRead, cacheWrite int64) {
	g.calls++
	if status >= 200 && status < 400 {
		g.ok++
	} else {
		g.failed++
	}
	g.latencySum += latencyMS
	g.latencies = append(g.latencies, latencyMS)
	g.totalBytes += totalBytes
	g.inputTokens += in
	g.outputTokens += out
	g.cacheReadTokens += cacheRead
	g.cacheWriteTokens += cacheWrite
	if g.firstTS.IsZero() || ts.Before(g.firstTS) {
		g.firstTS = ts
	}
	if ts.After(g.lastTS) || g.lastTS.IsZero() {
		g.lastTS = ts
	}
}

// collectRollupsTx 把 cutoff 之前的原始记录聚合成 rollup 组，不修改数据库。
func collectRollupsTx(tx *sql.Tx, cutoff string) (map[rollupKey]*rollupAgg, error) {
	rows, err := tx.Query(`
SELECT ts, provider, window_name, protocol, model, status, latency_ms, bytes,
       input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
FROM call_records WHERE ts < ? ORDER BY ts ASC, id ASC`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groups := make(map[rollupKey]*rollupAgg)
	for rows.Next() {
		var (
			ts, provider, window, protocol, model   string
			status                                  int
			latencyMS, totalBytes                   int64
			in, out, cacheRead, cacheWrite          int64
		)
		if err := rows.Scan(&ts, &provider, &window, &protocol, &model, &status,
			&latencyMS, &totalBytes, &in, &out, &cacheRead, &cacheWrite); err != nil {
			return nil, err
		}
		at, err := parseStoredTime(ts)
		if err != nil {
			continue
		}
		key := rollupKey{
			Bucket:   at.UTC().Truncate(time.Hour).Format(rollupBucketLayout),
			Provider: provider,
			Window:   window,
			Protocol: protocol,
			Model:    model,
			Status:   status,
		}
		g := groups[key]
		if g == nil {
			g = &rollupAgg{}
			groups[key] = g
		}
		g.addCall(at, status, latencyMS, totalBytes, in, out, cacheRead, cacheWrite)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return groups, nil
}

// upsertRollupTx 把一组聚合数据写入历史汇总表；同键已有数据时合并。
func upsertRollupTx(tx *sql.Tx, key rollupKey, incoming *rollupAgg) error {
	existing, err := loadRollupTx(tx, key)
	if err != nil {
		return err
	}
	g := incoming
	if existing != nil {
		existing.mergeFrom(incoming)
		g = existing
	}
	blob := encodeLatencies(g.latencies)
	_, err = tx.Exec(`
INSERT INTO stats_rollups (
  bucket_ts, provider, window_name, protocol, model, status,
  calls, ok, failed, latency_sum, latency_blob, bytes,
  input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
  first_ts, last_ts
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(bucket_ts, provider, window_name, protocol, model, status) DO UPDATE SET
  calls = excluded.calls,
  ok = excluded.ok,
  failed = excluded.failed,
  latency_sum = excluded.latency_sum,
  latency_blob = excluded.latency_blob,
  bytes = excluded.bytes,
  input_tokens = excluded.input_tokens,
  output_tokens = excluded.output_tokens,
  cache_read_tokens = excluded.cache_read_tokens,
  cache_write_tokens = excluded.cache_write_tokens,
  first_ts = excluded.first_ts,
  last_ts = excluded.last_ts`,
		key.Bucket, key.Provider, key.Window, key.Protocol, key.Model, key.Status,
		g.calls, g.ok, g.failed, g.latencySum, blob, g.totalBytes,
		g.inputTokens, g.outputTokens, g.cacheReadTokens, g.cacheWriteTokens,
		formatTS(g.firstTS), formatTS(g.lastTS),
	)
	return err
}

func loadRollupTx(tx *sql.Tx, key rollupKey) (*rollupAgg, error) {
	var (
		g                                  rollupAgg
		blob                               []byte
		firstTS, lastTS                    string
	)
	err := tx.QueryRow(`
SELECT calls, ok, failed, latency_sum, latency_blob, bytes,
       input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       first_ts, last_ts
FROM stats_rollups
WHERE bucket_ts = ? AND provider = ? AND window_name = ? AND protocol = ? AND model = ? AND status = ?`,
		key.Bucket, key.Provider, key.Window, key.Protocol, key.Model, key.Status).
		Scan(&g.calls, &g.ok, &g.failed, &g.latencySum, &blob, &g.totalBytes,
			&g.inputTokens, &g.outputTokens, &g.cacheReadTokens, &g.cacheWriteTokens,
			&firstTS, &lastTS)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g.latencies = decodeLatencies(blob, nil)
	if firstTS != "" {
		g.firstTS, _ = parseStoredTime(firstTS)
	}
	if lastTS != "" {
		g.lastTS, _ = parseStoredTime(lastTS)
	}
	return &g, nil
}

// encodeLatencies 把耗时列表按升序差分 + varint + gzip 压缩存储。
// 保留每条原始耗时，历史统计里的中位数 / P95 才能与未清理前一致。
func encodeLatencies(latencies []int64) []byte {
	if len(latencies) == 0 {
		return []byte{}
	}
	sorted := slices.Clone(latencies)
	slices.Sort(sorted)

	raw := make([]byte, 0, len(sorted)*2)
	var scratch [binary.MaxVarintLen64]byte
	var prev int64
	for i, v := range sorted {
		if v < 0 {
			v = 0
		}
		if i == 0 {
			n := binary.PutUvarint(scratch[:], uint64(v))
			raw = append(raw, scratch[:n]...)
			prev = v
			continue
		}
		delta := v - prev
		if delta < 0 {
			delta = 0
		}
		n := binary.PutUvarint(scratch[:], uint64(delta))
		raw = append(raw, scratch[:n]...)
		prev = v
	}

	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return []byte{}
	}
	if err := zw.Close(); err != nil {
		return []byte{}
	}
	return buf.Bytes()
}

// decodeLatencies 把 encodeLatencies 的结果追加到 dst。
// 数据损坏时返回已解出的部分，不影响其他统计。
func decodeLatencies(data []byte, dst []int64) []int64 {
	if len(data) == 0 {
		return dst
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return dst
	}
	raw, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		return dst
	}
	var (
		prev  int64
		first = true
	)
	for i := 0; i < len(raw); {
		v, n := binary.Uvarint(raw[i:])
		if n <= 0 {
			break
		}
		i += n
		if first {
			prev = int64(v)
			first = false
		} else {
			prev += int64(v)
		}
		dst = append(dst, prev)
	}
	return dst
}

// parseStoredTime 解析数据库里存储的时间戳（RFC3339Nano）。
func parseStoredTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err == nil {
		return t, nil
	}
	t, err = time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("解析时间 %q 失败: %w", s, err)
	}
	return t, nil
}
