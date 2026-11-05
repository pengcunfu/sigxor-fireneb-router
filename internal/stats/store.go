package stats

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// store 是调用记录的持久化后端（SQLite 或旧版 JSONL）。
type store interface {
	Record(rec CallRecord) error
	Read(since time.Time) ([]CallRecord, error)
	Clear() error
	Close() error
}

// resolveStorePaths 把配置里的 stats_file 解析为实际存储路径。
// 旧配置若仍为 .jsonl，会改用同名 .db，并一次性从 jsonl 迁移。
func resolveStorePaths(path string) (dbPath string, legacyJSONL string) {
	path = strings.TrimSpace(path)
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		return strings.TrimSuffix(path, filepath.Ext(path)) + ".db", path
	}
	return path, ""
}

func openStore(path string) (store, error) {
	dbPath, legacyJSONL := resolveStorePaths(path)
	if strings.EqualFold(filepath.Ext(dbPath), ".jsonl") {
		return openJSONLStore(dbPath)
	}
	st, err := openSQLiteStore(dbPath)
	if err != nil {
		return nil, err
	}
	if legacyJSONL != "" {
		if err := migrateJSONLIntoStore(legacyJSONL, st); err != nil {
			_ = st.Close()
			return nil, err
		}
	}
	return st, nil
}

func readFromStore(path string, since time.Time) ([]CallRecord, error) {
	st, err := openStore(path)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.Read(since)
}

func clearStore(path string) error {
	dbPath, legacyJSONL := resolveStorePaths(path)
	var firstErr error
	if st, err := openSQLiteStore(dbPath); err == nil {
		if err := st.Clear(); err != nil && firstErr == nil {
			firstErr = err
		}
		_ = st.Close()
	} else if firstErr == nil {
		firstErr = err
	}
	if legacyJSONL != "" {
		if err := clearJSONLFiles(legacyJSONL); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		if err := clearJSONLFiles(path); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func migrateJSONLIntoStore(jsonlPath string, st store) error {
	records, err := readJSONLFiles(jsonlPath)
	if err != nil {
		return fmt.Errorf("迁移旧调用记录失败: %w", err)
	}
	if len(records) == 0 {
		return nil
	}
	existing, err := st.Read(time.Time{})
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil
	}
	for _, rec := range records {
		if err := st.Record(rec); err != nil {
			return fmt.Errorf("写入统计库失败: %w", err)
		}
	}
	return nil
}
