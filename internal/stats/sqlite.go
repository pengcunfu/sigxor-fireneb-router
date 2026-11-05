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
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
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
