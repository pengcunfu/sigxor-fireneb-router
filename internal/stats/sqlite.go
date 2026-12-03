package stats

import (
	"database/sql"
	"fmt"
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
  bytes INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0,
  cache_write_tokens INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_call_records_ts ON call_records(ts);
`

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
	if _, err := db.Exec(sqliteSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化统计库失败: %w", err)
	}
	return &sqliteStore{path: path, db: db}, nil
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
	_, err := s.db.Exec(`
INSERT INTO call_records (
  ts, provider, window_name, protocol, model, method, path, upstream,
  status, latency_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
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
		rec.Bytes,
		rec.InputTokens,
		rec.OutputTokens,
		rec.CacheReadTokens,
		rec.CacheWriteTokens,
	)
	return err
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
SELECT ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
FROM call_records ORDER BY ts ASC, id ASC`)
	} else {
		rows, err = s.db.Query(`
SELECT ts, provider, window_name, protocol, model, method, path, upstream,
       status, latency_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
FROM call_records WHERE ts >= ? ORDER BY ts ASC, id ASC`,
			since.UTC().Format(time.RFC3339Nano))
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
       status, latency_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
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
		&rec.Bytes,
		&rec.InputTokens,
		&rec.OutputTokens,
		&rec.CacheReadTokens,
		&rec.CacheWriteTokens,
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
       status, latency_ms, bytes, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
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
		&rec.Bytes,
		&rec.InputTokens,
		&rec.OutputTokens,
		&rec.CacheReadTokens,
		&rec.CacheWriteTokens,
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
	_, err := s.db.Exec(`DELETE FROM call_records`)
	return err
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
