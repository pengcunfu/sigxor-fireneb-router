package stats

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// fixedTSLayout 是固定 9 位小数的 UTC 时间格式。
//
// 记录里的时间用 RFC3339Nano 存储，小数位会去掉末尾 0；
// 与固定宽度字符串比较时，同一秒内带小数的记录可能被误判到边界之前。
// 统一用固定宽度格式化查询边界，字符串比较就与时间先后一致。
const fixedTSLayout = "2006-01-02T15:04:05.000000000Z"

func formatTS(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(fixedTSLayout)
}

// statsAccumulator 流式累积聚合结果，不把整张记录表留在内存里。
//
// 原始记录与历史汇总（stats_rollups）走同一套累积逻辑，保证清理明细前后
// 面板上的统计口径一致。
type statsAccumulator struct {
	ao aggregateOptions

	total         int
	ok            int
	failed        int
	totalBytes    int64
	inputTokens   int64
	outputTokens  int64
	cacheRead     int64
	cacheWrite    int64
	cost          float64
	pricedCalls   int
	unpricedCalls int
	currencies    map[string]struct{}

	from time.Time
	to   time.Time

	latencySum int64
	latencies  []int64

	providers map[string]*StatsBucket
	protocols map[string]*StatsBucket
	models    map[string]*StatsBucket
	statuses  map[string]*StatsBucket
	windows   map[string]*StatsBucket
	hours     map[string]*StatsBucket
}

func newStatsAccumulator(opts ...AggregateOption) *statsAccumulator {
	ao := aggregateOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&ao)
		}
	}
	return &statsAccumulator{
		ao:         ao,
		currencies: make(map[string]struct{}),
		providers:  make(map[string]*StatsBucket),
		protocols:  make(map[string]*StatsBucket),
		models:     make(map[string]*StatsBucket),
		statuses:   make(map[string]*StatsBucket),
		windows:    make(map[string]*StatsBucket),
		hours:      make(map[string]*StatsBucket),
	}
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// addBucketWeighted 往某个维度的计数表里累加若干次调用。
// latencySum 是这些调用的耗时总和，输出前再按次数取平均。
func addBucketWeighted(m map[string]*StatsBucket, name string, calls, ok, failed int,
	latencySum, totalBytes, in, out, cacheRead, cacheWrite int64, cost float64, pricedCalls int) {
	if name == "" {
		name = "(未知)"
	}
	b := m[name]
	if b == nil {
		b = &StatsBucket{Name: name}
		m[name] = b
	}
	b.Count += calls
	b.OK += ok
	b.Failed += failed
	b.AvgLatencyMS += latencySum
	b.TotalBytes += totalBytes
	b.InputTokens += in
	b.OutputTokens += out
	b.CacheReadTokens += cacheRead
	b.CacheWriteTokens += cacheWrite
	if pricedCalls > 0 {
		b.Cost += cost
		b.PricedCalls += pricedCalls
	}
}

func (a *statsAccumulator) addCost(cost float64, currency string, priced bool, pricedCount int) {
	if !priced {
		a.unpricedCalls += pricedCount
		return
	}
	a.cost += cost
	a.pricedCalls += pricedCount
	if currency != "" {
		a.currencies[currency] = struct{}{}
	}
}

// addRecord 累积一条原始调用记录。
func (a *statsAccumulator) addRecord(r *CallRecord) {
	ok := r.Status >= 200 && r.Status < 400
	a.total++
	if ok {
		a.ok++
	} else {
		a.failed++
	}
	a.latencySum += r.LatencyMS
	a.latencies = append(a.latencies, r.LatencyMS)
	a.totalBytes += r.Bytes
	a.inputTokens += r.InputTokens
	a.outputTokens += r.OutputTokens
	a.cacheRead += r.CacheReadTokens
	a.cacheWrite += r.CacheWriteTokens
	if a.from.IsZero() || r.Timestamp.Before(a.from) {
		a.from = r.Timestamp
	}
	if a.to.IsZero() || r.Timestamp.After(a.to) {
		a.to = r.Timestamp
	}

	var (
		cost     float64
		currency string
		priced   bool
	)
	if a.ao.cost != nil {
		cost, currency, priced = a.ao.cost(r)
		a.addCost(cost, currency, priced, 1)
	}
	pricedBucket := 0
	if priced {
		pricedBucket = 1
	}
	statusName := strconv.Itoa(r.Status)
	hourName := r.Timestamp.Local().Format("2006-01-02 15:00")
	addBucketWeighted(a.providers, r.Provider, 1, boolToInt(ok), boolToInt(!ok),
		r.LatencyMS, r.Bytes, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, cost, pricedBucket)
	addBucketWeighted(a.protocols, r.Protocol, 1, boolToInt(ok), boolToInt(!ok),
		r.LatencyMS, r.Bytes, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, cost, pricedBucket)
	addBucketWeighted(a.models, modelLabel(r.Model), 1, boolToInt(ok), boolToInt(!ok),
		r.LatencyMS, r.Bytes, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, cost, pricedBucket)
	addBucketWeighted(a.statuses, statusName, 1, boolToInt(ok), boolToInt(!ok),
		r.LatencyMS, r.Bytes, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, cost, pricedBucket)
	addBucketWeighted(a.windows, r.Window, 1, boolToInt(ok), boolToInt(!ok),
		r.LatencyMS, r.Bytes, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, cost, pricedBucket)
	addBucketWeighted(a.hours, hourName, 1, boolToInt(ok), boolToInt(!ok),
		r.LatencyMS, r.Bytes, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, cost, pricedBucket)
}

// addRollup 累积一条历史汇总。耗时明细从 blob 里解出，保持分位数与原始一致。
func (a *statsAccumulator) addRollup(row *rollupRow) {
	calls := int(row.calls)
	if calls <= 0 {
		return
	}
	okCount := int(row.ok)
	failedCount := int(row.failed)
	a.total += calls
	a.ok += okCount
	a.failed += failedCount
	a.latencySum += row.latencySum
	a.latencies = append(a.latencies, row.latencies...)
	a.totalBytes += row.totalBytes
	a.inputTokens += row.inputTokens
	a.outputTokens += row.outputTokens
	a.cacheRead += row.cacheReadTokens
	a.cacheWrite += row.cacheWriteTokens
	if !row.firstTS.IsZero() && (a.from.IsZero() || row.firstTS.Before(a.from)) {
		a.from = row.firstTS
	}
	if !row.lastTS.IsZero() && (a.to.IsZero() || row.lastTS.After(a.to)) {
		a.to = row.lastTS
	}

	var (
		cost     float64
		currency string
		priced   bool
	)
	if a.ao.cost != nil {
		synth := CallRecord{
			Timestamp:        row.bucketTime,
			Provider:         row.provider,
			Window:           row.window,
			Protocol:         row.protocol,
			Model:            row.model,
			Status:           row.status,
			InputTokens:      row.inputTokens,
			OutputTokens:     row.outputTokens,
			CacheReadTokens:  row.cacheReadTokens,
			CacheWriteTokens: row.cacheWriteTokens,
		}
		cost, currency, priced = a.ao.cost(&synth)
		a.addCost(cost, currency, priced, calls)
	}
	pricedCalls := 0
	if priced {
		pricedCalls = calls
	}
	statusName := strconv.Itoa(row.status)
	hourName := row.bucketTime.In(time.Local).Format("2006-01-02 15:00")
	addBucketWeighted(a.providers, row.provider, calls, okCount, failedCount,
		row.latencySum, row.totalBytes, row.inputTokens, row.outputTokens, row.cacheReadTokens, row.cacheWriteTokens, cost, pricedCalls)
	addBucketWeighted(a.protocols, row.protocol, calls, okCount, failedCount,
		row.latencySum, row.totalBytes, row.inputTokens, row.outputTokens, row.cacheReadTokens, row.cacheWriteTokens, cost, pricedCalls)
	addBucketWeighted(a.models, modelLabel(row.model), calls, okCount, failedCount,
		row.latencySum, row.totalBytes, row.inputTokens, row.outputTokens, row.cacheReadTokens, row.cacheWriteTokens, cost, pricedCalls)
	addBucketWeighted(a.statuses, statusName, calls, okCount, failedCount,
		row.latencySum, row.totalBytes, row.inputTokens, row.outputTokens, row.cacheReadTokens, row.cacheWriteTokens, cost, pricedCalls)
	addBucketWeighted(a.windows, row.window, calls, okCount, failedCount,
		row.latencySum, row.totalBytes, row.inputTokens, row.outputTokens, row.cacheReadTokens, row.cacheWriteTokens, cost, pricedCalls)
	addBucketWeighted(a.hours, hourName, calls, okCount, failedCount,
		row.latencySum, row.totalBytes, row.inputTokens, row.outputTokens, row.cacheReadTokens, row.cacheWriteTokens, cost, pricedCalls)
}

func (a *statsAccumulator) result() Stats {
	st := Stats{
		Total:            a.total,
		OK:               a.ok,
		Failed:           a.failed,
		TotalBytes:       a.totalBytes,
		InputTokens:      a.inputTokens,
		OutputTokens:     a.outputTokens,
		CacheReadTokens:  a.cacheRead,
		CacheWriteTokens: a.cacheWrite,
		Cost:             a.cost,
		PricedCalls:      a.pricedCalls,
		UnpricedCalls:    a.unpricedCalls,
		From:             a.from,
		To:               a.to,
	}
	if st.Total > 0 {
		st.ErrorRate = float64(st.Failed) / float64(st.Total)
		st.AvgLatencyMS = a.latencySum / int64(st.Total)
	}
	st.TotalTokens = st.InputTokens + st.OutputTokens + st.CacheReadTokens + st.CacheWriteTokens
	if len(a.latencies) > 0 {
		sorted := slices.Clone(a.latencies)
		slices.Sort(sorted)
		st.MinLatencyMS = sorted[0]
		st.MaxLatencyMS = sorted[len(sorted)-1]
		mid := len(sorted) / 2
		if len(sorted)%2 == 1 {
			st.MedianLatencyMS = sorted[mid]
		} else {
			st.MedianLatencyMS = (sorted[mid-1] + sorted[mid]) / 2
		}
		st.P95LatencyMS = percentile(sorted, 0.95)
	}
	st.ByProvider = sortedBuckets(a.providers, true)
	st.ByProtocol = sortedBuckets(a.protocols, true)
	st.ByModel = sortedBuckets(a.models, true)
	st.ByStatus = sortedBuckets(a.statuses, true)
	st.ByWindow = sortedBuckets(a.windows, true)
	st.ByHour = sortedBuckets(a.hours, false)
	if len(a.currencies) > 0 {
		st.Currencies = make([]string, 0, len(a.currencies))
		for c := range a.currencies {
			st.Currencies = append(st.Currencies, c)
		}
		slices.Sort(st.Currencies)
		if len(st.Currencies) == 1 {
			st.Currency = st.Currencies[0]
		}
	}
	st.Recent = []CallRecord{}
	return st
}

// rollupRow 是读出的一条历史汇总。
type rollupRow struct {
	bucketTime time.Time
	provider   string
	window     string
	protocol   string
	model      string
	status     int

	calls      int64
	ok         int64
	failed     int64
	latencySum int64
	totalBytes int64

	inputTokens      int64
	outputTokens     int64
	cacheReadTokens  int64
	cacheWriteTokens int64

	latencies []int64
	firstTS   time.Time
	lastTS    time.Time
}

// QueryStats 从统计库读取时间范围内的原始记录与历史汇总，生成聚合统计。
//
// SQLite 下按行流式累积，不把整表记录读进内存；超过保留期被清理的明细
// 由 stats_rollups 提供同等口径的统计。旧 JSONL 存储退回读全量再聚合。
func QueryStats(path string, rng TimeRange, recentLimit int, opts ...AggregateOption) (Stats, error) {
	if strings.TrimSpace(path) == "" {
		return Stats{}, nil
	}
	dbPath, _ := resolveStorePaths(path)
	if strings.EqualFold(filepath.Ext(dbPath), ".jsonl") {
		records, err := ReadCallRecords(path)
		if err != nil {
			return Stats{}, err
		}
		records = FilterRange(records, rng)
		return AggregateStats(records, recentLimit, opts...), nil
	}

	store, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return Stats{}, err
	}
	defer store.Close()
	return store.queryStats(rng, recentLimit, opts...)
}

// queryer 抽象 *sql.DB 与 *sql.Tx，便于把多条查询放进同一只读事务。
type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func (s *sqliteStore) queryStats(rng TimeRange, recentLimit int, opts ...AggregateOption) (Stats, error) {
	if s.db == nil {
		return Stats{}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	// 原始记录与历史汇总必须来自同一快照：清理任务可能刚好在两次查询之间提交，
	// 把一批记录从 call_records 搬进 stats_rollups。
	tx, err := s.db.Begin()
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = tx.Rollback() }()

	acc := newStatsAccumulator(opts...)

	// 1) 历史汇总：按小时分桶过滤，边界落在整点外的滚动窗口最多多算一个桶。
	rollupWhere, rollupArgs := rollupRangeWhere(rng)
	rows, err := tx.Query(`
SELECT bucket_ts, provider, window_name, protocol, model, status,
       calls, ok, failed, latency_sum, latency_blob, bytes,
       input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       first_ts, last_ts
FROM stats_rollups`+rollupWhere+` ORDER BY bucket_ts ASC`, rollupArgs...)
	if err != nil {
		return Stats{}, err
	}
	for rows.Next() {
		var (
			row             rollupRow
			bucket, firstTS string
			lastTS          string
			blob            []byte
		)
		if err := rows.Scan(&bucket, &row.provider, &row.window, &row.protocol, &row.model, &row.status,
			&row.calls, &row.ok, &row.failed, &row.latencySum, &blob, &row.totalBytes,
			&row.inputTokens, &row.outputTokens, &row.cacheReadTokens, &row.cacheWriteTokens,
			&firstTS, &lastTS); err != nil {
			_ = rows.Close()
			return Stats{}, err
		}
		row.bucketTime, _ = time.Parse(rollupBucketLayout, bucket)
		row.latencies = decodeLatencies(blob, nil)
		if firstTS != "" {
			row.firstTS, _ = parseStoredTime(firstTS)
		}
		if lastTS != "" {
			row.lastTS, _ = parseStoredTime(lastTS)
		}
		acc.addRollup(&row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return Stats{}, err
	}
	_ = rows.Close()

	// 2) 原始记录：只取聚合需要的列并逐行累积，不构造全量切片。
	recWhere, recArgs := recordRangeWhere(rng)
	recRows, err := tx.Query(`
SELECT ts, provider, window_name, protocol, model, status, latency_ms, bytes,
       input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
FROM call_records`+recWhere+` ORDER BY ts ASC, id ASC`, recArgs...)
	if err != nil {
		return Stats{}, err
	}
	for recRows.Next() {
		var (
			ts, provider, window, protocol, model string
			status                                int
			rec                                   CallRecord
		)
		if err := recRows.Scan(&ts, &provider, &window, &protocol, &model, &status,
			&rec.LatencyMS, &rec.Bytes, &rec.InputTokens, &rec.OutputTokens,
			&rec.CacheReadTokens, &rec.CacheWriteTokens); err != nil {
			_ = recRows.Close()
			return Stats{}, err
		}
		at, err := parseStoredTime(ts)
		if err != nil {
			continue
		}
		rec.Timestamp = at
		rec.Provider = provider
		rec.Window = window
		rec.Protocol = protocol
		rec.Model = model
		rec.Status = status
		acc.addRecord(&rec)
	}
	if err := recRows.Err(); err != nil {
		_ = recRows.Close()
		return Stats{}, err
	}
	_ = recRows.Close()

	st := acc.result()

	// 3) 最近调用：直接按时间倒序从库里取前 N 条，只带摘要。
	if recentLimit > 0 {
		recent, err := recentRecords(tx, recWhere, recArgs, recentLimit)
		if err != nil {
			return Stats{}, err
		}
		if acc.ao.cost != nil {
			for i := range recent {
				if c, currency, ok := acc.ao.cost(&recent[i]); ok {
					recent[i].Cost = c
					recent[i].Priced = true
					recent[i].Currency = currency
				}
			}
		}
		st.Recent = recent
	}
	return st, nil
}

const callRecordColumns = `id, ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, first_token_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       client_ip, key_id, key_name, user_agent, request_id`

func recentRecords(q queryer, where string, args []any, limit int) ([]CallRecord, error) {
	query := `SELECT ` + callRecordColumns + ` FROM call_records` + where + ` ORDER BY ts DESC, id DESC LIMIT ?`
	rows, err := q.Query(query, append(append([]any{}, args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CallRecord, 0, limit)
	for rows.Next() {
		var id int64
		rec, err := scanCallRecordWithID(rows, &id)
		if err != nil {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// rollupRangeWhere 生成历史汇总的分桶时间过滤条件。
func rollupRangeWhere(rng TimeRange) (string, []any) {
	var (
		conds []string
		args  []any
	)
	if !rng.Since.IsZero() {
		start := rng.Since.UTC().Truncate(time.Hour)
		conds = append(conds, "bucket_ts >= ?")
		args = append(args, start.Format(rollupBucketLayout))
	}
	if !rng.Until.IsZero() {
		end := rng.Until.UTC().Truncate(time.Hour)
		if rng.Until.After(end) {
			end = end.Add(time.Hour)
		}
		conds = append(conds, "bucket_ts < ?")
		args = append(args, end.Format(rollupBucketLayout))
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// recordRangeWhere 生成原始记录的时间过滤条件。
func recordRangeWhere(rng TimeRange) (string, []any) {
	var (
		conds []string
		args  []any
	)
	if !rng.Since.IsZero() {
		conds = append(conds, "ts >= ?")
		args = append(args, formatTS(rng.Since))
	}
	if !rng.Until.IsZero() {
		conds = append(conds, "ts < ?")
		args = append(args, formatTS(rng.Until))
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// PageCallRecords 按时间范围、筛选条件与分页读取调用明细（SQLite 下走 SQL 分页）。
func PageCallRecords(path string, rng TimeRange, filter CallFilter, offset, limit int) ([]CallRecord, int, error) {
	if strings.TrimSpace(path) == "" {
		return []CallRecord{}, 0, nil
	}
	dbPath, _ := resolveStorePaths(path)
	if strings.EqualFold(filepath.Ext(dbPath), ".jsonl") {
		records, err := ReadCallRecords(path)
		if err != nil {
			return nil, 0, err
		}
		records = FilterRange(records, rng)
		records = FilterCalls(records, filter)
		calls, total := PageCalls(records, offset, limit)
		return calls, total, nil
	}

	store, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, 0, err
	}
	defer store.Close()
	return store.pageCalls(rng, filter, offset, limit)
}

func (s *sqliteStore) pageCalls(rng TimeRange, filter CallFilter, offset, limit int) ([]CallRecord, int, error) {
	if s.db == nil {
		return []CallRecord{}, 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	where, args := buildCallWhere(rng, filter)
	var total int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM call_records`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || offset >= total {
		return []CallRecord{}, total, nil
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT ` + callRecordColumns + ` FROM call_records` + where + ` ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?`
	qargs := append(append([]any{}, args...), limit, offset)
	rows, err := tx.Query(query, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]CallRecord, 0, limit)
	for rows.Next() {
		var id int64
		rec, err := scanCallRecordWithID(rows, &id)
		if err != nil {
			continue
		}
		out = append(out, rec)
	}
	return out, total, rows.Err()
}

// QueryCallFacets 汇总时间范围内出现过的筛选取值。
func QueryCallFacets(path string, rng TimeRange) (CallFacets, error) {
	empty := CallFacets{
		Providers: []string{},
		Models:    []string{},
		Protocols: []string{},
		Windows:   []string{},
		Keys:      []string{},
		Statuses:  []int{},
	}
	if strings.TrimSpace(path) == "" {
		return empty, nil
	}
	dbPath, _ := resolveStorePaths(path)
	if strings.EqualFold(filepath.Ext(dbPath), ".jsonl") {
		records, err := ReadCallRecords(path)
		if err != nil {
			return empty, err
		}
		return BuildCallFacets(FilterRange(records, rng)), nil
	}

	store, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return empty, err
	}
	defer store.Close()
	return store.callFacets(rng)
}

func (s *sqliteStore) callFacets(rng TimeRange) (CallFacets, error) {
	out := CallFacets{
		Providers: []string{},
		Models:    []string{},
		Protocols: []string{},
		Windows:   []string{},
		Keys:      []string{},
		Statuses:  []int{},
	}
	if s.db == nil {
		return out, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()

	where, args := recordRangeWhere(rng)
	and := func(extra string) string {
		if where == "" {
			return " WHERE " + extra
		}
		return where + " AND " + extra
	}

	queryStrings := func(sqlText string) ([]string, error) {
		rows, err := tx.Query(sqlText, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		vals := []string{}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				continue
			}
			vals = append(vals, v)
		}
		return vals, rows.Err()
	}

	if out.Providers, err = queryStrings(`SELECT DISTINCT provider FROM call_records` + and(`provider <> ''`) + ` ORDER BY provider`); err != nil {
		return out, err
	}
	if out.Models, err = queryStrings(`SELECT DISTINCT CASE WHEN TRIM(model) = '' THEN '透传' ELSE model END AS m FROM call_records` + where + ` ORDER BY m`); err != nil {
		return out, err
	}
	if out.Protocols, err = queryStrings(`SELECT DISTINCT protocol FROM call_records` + and(`protocol <> ''`) + ` ORDER BY protocol`); err != nil {
		return out, err
	}
	if out.Windows, err = queryStrings(`SELECT DISTINCT window_name FROM call_records` + and(`window_name <> ''`) + ` ORDER BY window_name`); err != nil {
		return out, err
	}
	if out.Keys, err = queryStrings(`SELECT DISTINCT key_name FROM call_records` + and(`key_name <> ''`) + ` ORDER BY key_name`); err != nil {
		return out, err
	}

	rows, err := tx.Query(`SELECT DISTINCT status FROM call_records`+and(`status <> 0`)+` ORDER BY status`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			continue
		}
		out.Statuses = append(out.Statuses, v)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, nil
}

// buildCallWhere 生成调用明细查询的 WHERE 子句（时间范围 + 筛选条件）。
func buildCallWhere(rng TimeRange, f CallFilter) (string, []any) {
	where, args := recordRangeWhere(rng)
	conds := []string{}
	if where != "" {
		conds = append(conds, strings.TrimPrefix(where, " WHERE "))
	}
	switch strings.ToLower(strings.TrimSpace(f.Status)) {
	case "":
	case "ok":
		conds = append(conds, "(status >= 200 AND status < 400)")
	case "fail":
		conds = append(conds, "(status < 200 OR status >= 400)")
	default:
		if code, err := strconv.Atoi(strings.TrimSpace(f.Status)); err == nil {
			conds = append(conds, "status = ?")
			args = append(args, code)
		} else {
			conds = append(conds, "1 = 0")
		}
	}
	if f.Provider != "" {
		conds = append(conds, "provider = ?")
		args = append(args, f.Provider)
	}
	if f.Model != "" {
		if f.Model == "透传" {
			conds = append(conds, "TRIM(model) = ''")
		} else {
			conds = append(conds, "model = ?")
			args = append(args, f.Model)
		}
	}
	if f.Protocol != "" {
		conds = append(conds, "protocol = ?")
		args = append(args, f.Protocol)
	}
	if f.Window != "" {
		conds = append(conds, "window_name = ?")
		args = append(args, f.Window)
	}
	if f.KeyName != "" {
		conds = append(conds, "key_name = ?")
		args = append(args, f.KeyName)
	}
	if f.MinLatencyMS > 0 {
		conds = append(conds, "latency_ms >= ?")
		args = append(args, f.MinLatencyMS)
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		pattern := "%" + escapeLike(q) + "%"
		cols := []string{"model", "provider", "window_name", "protocol", "method", "path",
			"upstream", "client_ip", "key_name", "key_id", "user_agent", "request_id"}
		or := make([]string, 0, len(cols))
		for _, col := range cols {
			or = append(or, "LOWER("+col+") LIKE ? ESCAPE '\\'")
			args = append(args, pattern)
		}
		conds = append(conds, "("+strings.Join(or, " OR ")+")")
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// CompactStore 重建统计库文件，回收已删除记录 / 详情占用的磁盘空间。
// 需要先停止正在使用该库的进程；耗时取决于库大小。
func CompactStore(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	dbPath, _ := resolveStorePaths(path)
	if strings.EqualFold(filepath.Ext(dbPath), ".jsonl") {
		return nil
	}
	store, err := openSQLiteStore(dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.db == nil {
		return nil
	}
	if _, err := store.db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
		return fmt.Errorf("设置自动回收失败: %w", err)
	}
	if _, err := store.db.Exec(`VACUUM`); err != nil {
		return fmt.Errorf("压缩统计库失败: %w", err)
	}
	_, _ = store.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}
