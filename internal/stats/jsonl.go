package stats

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const statsMaxBytes = 16 << 20 // 16 MB

type jsonlStore struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
	max  int64
}

func openJSONLStore(path string) (*jsonlStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("调用记录路径为空")
	}
	dir := filepath.Dir(path)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建调用记录目录失败: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("打开调用记录文件失败: %w", err)
	}
	var size int64
	if st, err := f.Stat(); err == nil {
		size = st.Size()
	}
	return &jsonlStore{path: path, f: f, size: size, max: statsMaxBytes}, nil
}

func (s *jsonlStore) Record(rec CallRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if s.max > 0 && s.size+int64(len(line)) > s.max {
		s.rotateLocked()
		if s.f == nil {
			return nil
		}
	}
	n, err := s.f.Write(line)
	if err != nil {
		return err
	}
	s.size += int64(n)
	return nil
}

func (s *jsonlStore) rotateLocked() {
	_ = s.f.Close()
	s.f = nil
	_ = os.Remove(s.path + ".1")
	if err := os.Rename(s.path, s.path+".1"); err != nil {
		if f, err2 := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err2 == nil {
			s.f = f
			if st, err3 := f.Stat(); err3 == nil {
				s.size = st.Size()
			}
		}
		return
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	s.f = f
	s.size = 0
}

// ReadPayload 返回 false：旧 JSONL 存储不保存请求 / 响应详情。
func (s *jsonlStore) ReadPayload(int64) (CallPayload, bool, error) {
	return CallPayload{}, false, nil
}

// PrunePayloads 对旧 JSONL 存储是空操作。
func (s *jsonlStore) PrunePayloads(time.Time) (int64, error) {
	return 0, nil
}

func (s *jsonlStore) Read(since time.Time) ([]CallRecord, error) {
	records, err := readJSONLFiles(s.path)
	if err != nil {
		return nil, err
	}
	return FilterSince(records, since), nil
}

func (s *jsonlStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		_ = s.f.Close()
		s.f = nil
	}
	return clearJSONLFiles(s.path)
}

// Prune 删除早于 cutoff 的记录并重写文件。
// JSONL 只作为旧配置的兼容路径，正常情况会迁移到 SQLite。
func (s *jsonlStore) Prune(cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	records, err := readJSONLFiles(s.path)
	if err != nil {
		return 0, err
	}
	kept := make([]CallRecord, 0, len(records))
	var removed int64
	for _, rec := range records {
		if rec.Timestamp.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, rec)
	}
	if removed == 0 {
		return 0, nil
	}
	if s.f != nil {
		_ = s.f.Close()
		s.f = nil
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	var size int64
	for _, rec := range kept {
		line, err := json.Marshal(rec)
		if err != nil {
			continue
		}
		line = append(line, '\n')
		n, err := f.Write(line)
		if err != nil {
			_ = f.Close()
			return 0, err
		}
		size += int64(n)
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	_ = os.Remove(s.path + ".1")
	if err := os.Rename(tmp, s.path); err != nil {
		return 0, err
	}
	f, err = os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return removed, err
	}
	s.f = f
	s.size = size
	return removed, nil
}

func (s *jsonlStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	err := s.f.Close()
	s.f = nil
	return err
}

func readJSONLFiles(path string) ([]CallRecord, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	var out []CallRecord
	for _, p := range []string{path + ".1", path} {
		if err := readCallRecordsFile(p, &out); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
	}
	return out, nil
}

func clearJSONLFiles(path string) error {
	var firstErr error
	for _, p := range []string{path + ".1", path} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = fmt.Errorf("删除 %s 失败: %w", p, err)
		}
	}
	return firstErr
}
