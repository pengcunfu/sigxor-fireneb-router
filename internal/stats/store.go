package stats

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// store 是调用记录的持久化后端（SQLite 或旧版 JSONL）。
type store interface {
	Record(rec CallRecord) error
	Read(since time.Time) ([]CallRecord, error)
	ReadPayload(callID int64) (CallPayload, bool, error)
	Clear() error
	// Prune 删除早于 cutoff 的记录，返回删除条数。
	Prune(cutoff time.Time) (int64, error)
	// PrunePayloads 删除早于 cutoff 的请求 / 响应详情，返回删除条数。
	PrunePayloads(cutoff time.Time) (int64, error)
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
	dbPath, _ := resolveStorePaths(path)
	if strings.EqualFold(filepath.Ext(dbPath), ".jsonl") {
		records, err := readJSONLFiles(dbPath)
		if err != nil {
			return nil, err
		}
		return FilterSince(records, since), nil
	}
	// 读路径用只读连接并且不建表：面板每次刷新都会读库，
	// 避免把 CREATE TABLE IF NOT EXISTS 这类写事务带进高频读请求。
	st, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.Read(since)
}

// ReadCallRecordsAfterID 读取 id 大于 afterID 的记录及该批次最大 id（仅 SQLite）。
func ReadCallRecordsAfterID(path string, afterID int64) ([]CallRecord, int64, error) {
	dbPath, _ := resolveStorePaths(path)
	st, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, afterID, err
	}
	defer st.Close()
	return st.ReadAfterID(afterID)
}

// ReadCallPayload 读取一条调用记录的请求 / 响应详情。
// found 为 false 表示该记录没有详情（旧数据或已过详情保留期）。
func ReadCallPayload(path string, callID int64) (CallPayload, bool, error) {
	dbPath, _ := resolveStorePaths(path)
	st, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return CallPayload{}, false, err
	}
	defer st.Close()
	return st.ReadPayload(callID)
}

// StoreSignature 返回统计库文件的轻量签名（大小 + 修改时间）。
//
// 面板用它判断快照是否可能过期：即使进程内的写入版本没变，
// 外部进程（CLI 的 stats --clear、另一个实例）改动已提交的库也会让签名变化。
// 只做 os.Stat，不打开数据库。
func StoreSignature(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	var sb strings.Builder
	if strings.EqualFold(filepath.Ext(path), ".jsonl") {
		for _, p := range []string{path, path + ".1"} {
			writeFileSig(&sb, p)
		}
		return sb.String()
	}
	dbPath, _ := resolveStorePaths(path)
	writeFileSig(&sb, dbPath)
	// WAL 模式下新写入先落在 -wal 里，主库文件可能长时间不变。
	writeFileSig(&sb, dbPath+"-wal")
	return sb.String()
}

func writeFileSig(sb *strings.Builder, path string) {
	st, err := os.Stat(path)
	if err != nil {
		sb.WriteString("|0")
		return
	}
	fmt.Fprintf(sb, "|%d:%d", st.Size(), st.ModTime().UnixNano())
}

// ReadCallRecordsWithIDs 读取全部记录，并返回同一查询里取到的最小 / 最大 id。
func ReadCallRecordsWithIDs(path string) ([]CallRecord, int64, int64, error) {
	dbPath, _ := resolveStorePaths(path)
	st, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, 0, 0, err
	}
	defer st.Close()
	return st.ReadAllWithID()
}

// CallRecordCounts 返回记录总数与最小 / 最大 id（仅 SQLite 支持），用于增量快照。
func CallRecordCounts(path string) (count, minID, maxID int64, err error) {
	dbPath, _ := resolveStorePaths(path)
	st, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return 0, 0, 0, err
	}
	defer st.Close()
	return st.Counts()
}

func clearStore(path string) error {
	dbPath, legacyJSONL := resolveStorePaths(path)
	var firstErr error
	if st, err := openSQLiteStore(dbPath); err == nil {
		firstErr = st.Clear()
		_ = st.Close()
	} else {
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
