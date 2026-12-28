package stats

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const sqliteSchema = `
CREATE TABLE IF NOT EXISTS call_records (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  window_name TEXT NOT NULL DEFAULT '',
  protocol TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  method TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  upstream TEXT NOT NULL DEFAULT '',
  status INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  first_token_ms INTEGER NOT NULL DEFAULT 0,
  bytes INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0,
  cache_write_tokens INTEGER NOT NULL DEFAULT 0,
  client_ip TEXT NOT NULL DEFAULT '',
  key_id TEXT NOT NULL DEFAULT '',
  key_name TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  request_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_call_records_ts ON call_records(ts);
CREATE TABLE IF NOT EXISTS call_payloads (
  call_id INTEGER PRIMARY KEY,
  request_body BLOB NOT NULL DEFAULT x'',
  response_body BLOB NOT NULL DEFAULT x'',
  request_truncated INTEGER NOT NULL DEFAULT 0,
  response_truncated INTEGER NOT NULL DEFAULT 0,
  compressed INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS stats_rollups (
  bucket_ts TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  window_name TEXT NOT NULL DEFAULT '',
  protocol TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  status INTEGER NOT NULL DEFAULT 0,
  calls INTEGER NOT NULL DEFAULT 0,
  ok INTEGER NOT NULL DEFAULT 0,
  failed INTEGER NOT NULL DEFAULT 0,
  latency_sum INTEGER NOT NULL DEFAULT 0,
  latency_blob BLOB NOT NULL DEFAULT x'',
  bytes INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0,
  cache_write_tokens INTEGER NOT NULL DEFAULT 0,
  first_ts TEXT NOT NULL DEFAULT '',
  last_ts TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (bucket_ts, provider, window_name, protocol, model, status)
);
CREATE INDEX IF NOT EXISTS idx_stats_rollups_bucket ON stats_rollups(bucket_ts);
`

// extraColumns 是后加的字段。老库通过 ALTER TABLE 补齐，
// 保证升级后无需手动迁移。
var extraColumns = []struct{ name, ddl string }{
	{"client_ip", "ALTER TABLE call_records ADD COLUMN client_ip TEXT NOT NULL DEFAULT ''"},
	{"key_id", "ALTER TABLE call_records ADD COLUMN key_id TEXT NOT NULL DEFAULT ''"},
	{"key_name", "ALTER TABLE call_records ADD COLUMN key_name TEXT NOT NULL DEFAULT ''"},
	{"user_agent", "ALTER TABLE call_records ADD COLUMN user_agent TEXT NOT NULL DEFAULT ''"},
	{"request_id", "ALTER TABLE call_records ADD COLUMN request_id TEXT NOT NULL DEFAULT ''"},
	{"first_token_ms", "ALTER TABLE call_records ADD COLUMN first_token_ms INTEGER NOT NULL DEFAULT 0"},
}

type sqliteStore struct {
	mu   sync.Mutex
	path string
	db   *sql.DB
}

func openSQLiteStore(path string) (*sqliteStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("统计数据库路径为空")
	}
	dir := filepath.Dir(path)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建统计库目录失败: %w", err)
		}
	}
	// WAL 允许读不阻塞写；busy_timeout 让并发的写事务（每次请求一条记录）
	// 排队等待而不是直接报 database is locked。
	dsn := sqliteDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开统计库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	// 新库开启增量回收：清理过期记录 / 详情后可以用增量 VACUUM 把空闲页还给系统。
	// 老库需要执行一次 VACUUM 才会切换，这里失败也不影响正常使用。
	var pages int
	if err := db.QueryRow(`PRAGMA page_count`).Scan(&pages); err == nil && pages == 0 {
		_, _ = db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`)
	}
	if _, err := db.Exec(sqliteSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化统计库失败: %w", err)
	}
	if err := ensureAuditColumns(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &sqliteStore{path: path, db: db}, nil
}

// ensureAuditColumns 为旧版统计库补齐审计字段。
func ensureAuditColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(call_records)`)
	if err != nil {
		return fmt.Errorf("读取统计库结构失败: %w", err)
	}
	have := make(map[string]bool)
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notnull   int
			dfltValue any
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		have[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, col := range extraColumns {
		if have[col.name] {
			continue
		}
		if _, err := db.Exec(col.ddl); err != nil {
			return fmt.Errorf("升级统计库字段 %s 失败: %w", col.name, err)
		}
	}
	return nil
}

// sqliteDSN 拼出带 pragma 的连接串。
func sqliteDSN(path string) string {
	return "file:" + filepath.ToSlash(path) +
		"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)"
}

// openSQLiteReadOnly 以只读方式打开统计库，不建表、不写文件。
//
// 面板刷新频率高（实时推送下每条记录一次），读请求走这里可以避免
// 每次打开都执行 CREATE TABLE 而拿到写锁。库文件还不存在时返回空结果，
// 调用方按「暂无数据」处理。
func openSQLiteReadOnly(path string) (*sqliteStore, error) {
	if !fileExists(path) {
		return &sqliteStore{path: path}, nil
	}
	dsn := "file:" + filepath.ToSlash(path) +
		"?mode=ro&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开统计库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	return &sqliteStore{path: path, db: db}, nil
}

// fileExists 判断文件是否存在。
func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (s *sqliteStore) Record(rec CallRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	res, err := tx.Exec(`
INSERT INTO call_records (
  ts, provider, window_name, protocol, model, method, path, upstream,
  status, latency_ms, first_token_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
  client_ip, key_id, key_name, user_agent, request_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.Timestamp.UTC().Format(time.RFC3339Nano),
		rec.Provider,
		rec.Window,
		rec.Protocol,
		rec.Model,
		rec.Method,
		rec.Path,
		rec.Upstream,
		rec.Status,
		rec.LatencyMS,
		rec.FirstTokenMS,
		rec.Bytes,
		rec.InputTokens,
		rec.OutputTokens,
		rec.CacheReadTokens,
		rec.CacheWriteTokens,
		rec.ClientIP,
		rec.KeyID,
		rec.KeyName,
		rec.UserAgent,
		rec.RequestID,
	)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if rec.RequestBody != "" || rec.ResponseBody != "" || rec.RequestTruncated || rec.ResponseTruncated {
		req, err := compressBody(rec.RequestBody)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		resp, err := compressBody(rec.ResponseBody)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if _, err := tx.Exec(`
INSERT INTO call_payloads (
  call_id, request_body, response_body, request_truncated, response_truncated, compressed
) VALUES (?, ?, ?, ?, ?, 1)`,
			id, req, resp, boolInt(rec.RequestTruncated), boolInt(rec.ResponseTruncated),
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// compressBody 压缩请求 / 响应文本。空字符串写空 BLOB（不能写 NULL）。
func compressBody(body string) ([]byte, error) {
	if body == "" {
		return []byte{}, nil
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := io.WriteString(zw, body); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decompressBody 解压 BLOB；compressed 为 0 时按明文处理。
func decompressBody(data []byte, compressed int) string {
	if len(data) == 0 {
		return ""
	}
	if compressed == 0 {
		return string(data)
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		return ""
	}
	return string(out)
}

// ReadPayload 读取一次调用的请求 / 响应详情。
func (s *sqliteStore) ReadPayload(callID int64) (CallPayload, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return CallPayload{}, false, nil
	}
	var (
		req, resp  []byte
		reqTrunc   int
		respTrunc  int
		compressed int
	)
	err := s.db.QueryRow(`
SELECT request_body, response_body, request_truncated, response_truncated, compressed
FROM call_payloads WHERE call_id = ?`, callID).
		Scan(&req, &resp, &reqTrunc, &respTrunc, &compressed)
	if err == sql.ErrNoRows {
		return CallPayload{}, false, nil
	}
	if err != nil {
		return CallPayload{}, false, err
	}
	return CallPayload{
		ID:                callID,
		RequestBody:       decompressBody(req, compressed),
		ResponseBody:      decompressBody(resp, compressed),
		RequestTruncated:  reqTrunc != 0,
		ResponseTruncated: respTrunc != 0,
	}, true, nil
}

func (s *sqliteStore) Read(since time.Time) ([]CallRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, nil
	}
	var rows *sql.Rows
	var err error
	if since.IsZero() {
		rows, err = s.db.Query(`
SELECT id, ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, first_token_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       client_ip, key_id, key_name, user_agent, request_id
FROM call_records ORDER BY ts ASC, id ASC`)
	} else {
		rows, err = s.db.Query(`
SELECT id, ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, first_token_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       client_ip, key_id, key_name, user_agent, request_id
FROM call_records WHERE ts >= ? ORDER BY ts ASC, id ASC`,
			formatTS(since))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CallRecord
	for rows.Next() {
		rec, err := scanCallRecord(rows)
		if err != nil {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReadAfterID 返回 id 大于 afterID 的记录，以及这批记录里的最大 id。
// 面板做增量快照时用；两条 SQL 分开查会有并发空窗，所以 id 一并返回。
func (s *sqliteStore) ReadAfterID(afterID int64) ([]CallRecord, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, afterID, nil
	}
	rows, err := s.db.Query(`
SELECT id, ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, first_token_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       client_ip, key_id, key_name, user_agent, request_id
FROM call_records WHERE id > ? ORDER BY id ASC`, afterID)
	if err != nil {
		return nil, afterID, err
	}
	defer rows.Close()
	var out []CallRecord
	maxID := afterID
	for rows.Next() {
		var id int64
		rec, err := scanCallRecordWithID(rows, &id)
		if err != nil {
			continue
		}
		if id > maxID {
			maxID = id
		}
		out = append(out, rec)
	}
	return out, maxID, rows.Err()
}

// scanCallRecordWithID 扫描带前置 id 列的记录行。
func scanCallRecordWithID(rows *sql.Rows, id *int64) (CallRecord, error) {
	var rec CallRecord
	var ts string
	err := rows.Scan(
		id,
		&ts,
		&rec.Provider,
		&rec.Window,
		&rec.Protocol,
		&rec.Model,
		&rec.Method,
		&rec.Path,
		&rec.Upstream,
		&rec.Status,
		&rec.LatencyMS,
		&rec.FirstTokenMS,
		&rec.Bytes,
		&rec.InputTokens,
		&rec.OutputTokens,
		&rec.CacheReadTokens,
		&rec.CacheWriteTokens,
		&rec.ClientIP,
		&rec.KeyID,
		&rec.KeyName,
		&rec.UserAgent,
		&rec.RequestID,
	)
	if err != nil {
		return CallRecord{}, err
	}
	rec.ID = *id
	rec.Timestamp, err = time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		rec.Timestamp, _ = time.Parse(time.RFC3339, ts)
	}
	return rec, nil
}

// ReadAllWithID 读取全部记录，并返回这批记录里的最小 / 最大 id。
//
// id 与记录在同一次查询里取出，调用方据此建立增量快照；
// 如果分两次查（先全量读、再 COUNT/MAX），两次之间新写入的记录会被漏掉。
func (s *sqliteStore) ReadAllWithID() ([]CallRecord, int64, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, 0, 0, nil
	}
	rows, err := s.db.Query(`
SELECT id, ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, first_token_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       client_ip, key_id, key_name, user_agent, request_id
FROM call_records ORDER BY ts ASC, id ASC`)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	var out []CallRecord
	var minID, maxID int64
	for rows.Next() {
		var id int64
		rec, err := scanCallRecordWithID(rows, &id)
		if err != nil {
			continue
		}
		if minID == 0 || id < minID {
			minID = id
		}
		if id > maxID {
			maxID = id
		}
		out = append(out, rec)
	}
	return out, minID, maxID, rows.Err()
}

// Counts 返回记录总数与最小 / 最大 id，用于判断增量快照是否需要整体重建。
func (s *sqliteStore) Counts() (count, minID, maxID int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return 0, 0, 0, nil
	}
	err = s.db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(id), 0), COALESCE(MAX(id), 0) FROM call_records`).
		Scan(&count, &minID, &maxID)
	return count, minID, maxID, err
}

func scanCallRecord(rows *sql.Rows) (CallRecord, error) {
	var rec CallRecord
	var ts string
	err := rows.Scan(
		&rec.ID,
		&ts,
		&rec.Provider,
		&rec.Window,
		&rec.Protocol,
		&rec.Model,
		&rec.Method,
		&rec.Path,
		&rec.Upstream,
		&rec.Status,
		&rec.LatencyMS,
		&rec.FirstTokenMS,
		&rec.Bytes,
		&rec.InputTokens,
		&rec.OutputTokens,
		&rec.CacheReadTokens,
		&rec.CacheWriteTokens,
		&rec.ClientIP,
		&rec.KeyID,
		&rec.KeyName,
		&rec.UserAgent,
		&rec.RequestID,
	)
	if err != nil {
		return CallRecord{}, err
	}
	rec.Timestamp, err = time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		rec.Timestamp, _ = time.Parse(time.RFC3339, ts)
	}
	return rec, nil
}

func (s *sqliteStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM call_payloads`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM stats_rollups`); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM call_records`)
	return err
}

// Prune 删除早于 cutoff 的调用记录。
//
// 删除前先把这些记录按小时与统计维度汇总进 stats_rollups：
// 明细可以清理，历史统计（调用数、token、费用、耗时分布）仍然保留。
func (s *sqliteStore) Prune(cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return 0, nil
	}
	cut := formatTS(cutoff)

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	rollback := func(e error) (int64, error) {
		_ = tx.Rollback()
		return 0, e
	}

	groups, err := collectRollupsTx(tx, cut)
	if err != nil {
		return rollback(err)
	}
	for key, g := range groups {
		if err := upsertRollupTx(tx, key, g); err != nil {
			return rollback(err)
		}
	}
	if _, err := tx.Exec(`
DELETE FROM call_payloads
WHERE call_id IN (SELECT id FROM call_records WHERE ts < ?)`, cut); err != nil {
		return rollback(err)
	}
	res, err := tx.Exec(`DELETE FROM call_records WHERE ts < ?`, cut)
	if err != nil {
		return rollback(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return rollback(err)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.reclaimLocked()
	return n, nil
}

// reclaimLocked 在删除大量数据后尝试回收文件尾部的空闲页（增量 VACUUM 模式）。
func (s *sqliteStore) reclaimLocked() {
	if s.db == nil {
		return
	}
	_, _ = s.db.Exec(`PRAGMA incremental_vacuum`)
}

// PrunePayloads 删除早于 cutoff 的调用所对应的请求 / 响应详情。
func (s *sqliteStore) PrunePayloads(cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return 0, nil
	}
	cut := cutoff.UTC().Format(fixedTSLayout)
	res, err := s.db.Exec(`
DELETE FROM call_payloads
WHERE call_id NOT IN (SELECT id FROM call_records)
   OR call_id IN (SELECT id FROM call_records WHERE ts < ?)`, cut)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err == nil {
		s.reclaimLocked()
	}
	return n, err
}

func (s *sqliteStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}
