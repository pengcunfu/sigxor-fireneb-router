package stats

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// statsMaxBytes 是调用记录文件的轮转阈值，超过后把当前文件改名为 .1。
const statsMaxBytes = 16 << 20 // 16 MB

// CallRecord 是一次上游转发的结构化记录。
//
// 它由代理自己产生，是统计模块唯一的数据来源。
// 不解析历史日志：日志是人读格式，字段会随文案改动而变化。
type CallRecord struct {
	Timestamp time.Time `json:"ts"`
	Provider  string    `json:"provider"`
	Window    string    `json:"window"`
	Protocol  string    `json:"protocol"`
	Model     string    `json:"model,omitempty"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	Upstream  string    `json:"upstream,omitempty"`
	Status    int       `json:"status"`
	LatencyMS int64     `json:"latency_ms"`
	Bytes     int64     `json:"bytes"`

	// token 用量来自上游返回的 usage 字段，取不到时为 0。
	InputTokens      int64 `json:"input_tokens,omitempty"`
	OutputTokens     int64 `json:"output_tokens,omitempty"`
	CacheReadTokens  int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
}

// StatsRecorder 把调用记录追加写入 JSONL 文件。
//
// 每次转发一条，字段固定，便于事后用任意工具分析。
type StatsRecorder struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
	max  int64
}

// NewStatsRecorder 打开（或创建）调用记录文件。
// path 为空时返回 nil，表示不记录调用。
func NewStatsRecorder(path string) (*StatsRecorder, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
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
	return &StatsRecorder{path: path, f: f, size: size, max: statsMaxBytes}, nil
}

// Record 追加一条调用记录。nil 接收者表示关闭了记录，直接忽略。
func (r *StatsRecorder) Record(rec CallRecord) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')
	if r.max > 0 && r.size+int64(len(line)) > r.max {
		r.rotateLocked()
		if r.f == nil {
			return
		}
	}
	n, err := r.f.Write(line)
	if err != nil {
		return
	}
	r.size += int64(n)
}

// rotateLocked 轮转记录文件：当前文件改名为 .1，只保留一份备份。
// 调用方必须持有 r.mu。
func (r *StatsRecorder) rotateLocked() {
	_ = r.f.Close()
	r.f = nil
	_ = os.Remove(r.path + ".1")
	if err := os.Rename(r.path, r.path+".1"); err != nil {
		// 轮转失败就继续写原文件，不丢数据
		if f, err2 := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err2 == nil {
			r.f = f
			if st, err3 := f.Stat(); err3 == nil {
				r.size = st.Size()
			}
		}
		return
	}
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	r.f = f
	r.size = 0
}

// Close 关闭调用记录文件。
func (r *StatsRecorder) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

// ReadCallRecords 读取调用记录，包含轮转出来的 .1 备份（按时间从旧到新）。
func ReadCallRecords(path string) ([]CallRecord, error) {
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

// readCallRecordsFile 把一个 JSONL 文件的记录追加到 out。
// 单行损坏只跳过该行，不让一条坏数据毁掉整个统计。
func readCallRecordsFile(path string, out *[]CallRecord) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec CallRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		*out = append(*out, rec)
	}
	return nil
}

// StatsBucket 是某个维度下的计数汇总。
type StatsBucket struct {
	Name         string `json:"name"`
	Count        int    `json:"count"`
	OK           int    `json:"ok"`
	Failed       int    `json:"failed"`
	AvgLatencyMS int64  `json:"avg_latency_ms"`
	TotalBytes   int64  `json:"total_bytes"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
}

// TotalTokens 返回该维度下的输入加输出 token。
func (b StatsBucket) TotalTokens() int64 {
	return b.InputTokens + b.OutputTokens
}

// Stats 是一次聚合的结果，终端命令与 Web 接口共用同一份结构。
type Stats struct {
	Total            int           `json:"total"`
	OK               int           `json:"ok"`
	Failed           int           `json:"failed"`
	ErrorRate        float64       `json:"error_rate"`
	AvgLatencyMS     int64         `json:"avg_latency_ms"`
	MedianLatencyMS  int64         `json:"median_latency_ms"`
	P95LatencyMS     int64         `json:"p95_latency_ms"`
	MaxLatencyMS     int64         `json:"max_latency_ms"`
	MinLatencyMS     int64         `json:"min_latency_ms"`
	TotalBytes       int64         `json:"total_bytes"`
	InputTokens      int64         `json:"input_tokens"`
	OutputTokens     int64         `json:"output_tokens"`
	CacheReadTokens  int64         `json:"cache_read_tokens"`
	CacheWriteTokens int64         `json:"cache_write_tokens"`
	TotalTokens      int64         `json:"total_tokens"`
	From             time.Time     `json:"from,omitzero"`
	To               time.Time     `json:"to,omitzero"`
	ByProvider       []StatsBucket `json:"by_provider"`
	ByProtocol       []StatsBucket `json:"by_protocol"`
	ByModel          []StatsBucket `json:"by_model"`
	ByStatus         []StatsBucket `json:"by_status"`
	ByWindow         []StatsBucket `json:"by_window"`
	ByHour           []StatsBucket `json:"by_hour"`
	Recent           []CallRecord  `json:"recent"`
}

// AggregateStats 把调用记录聚合成统计结果。records 为空时返回零值结果。
func AggregateStats(records []CallRecord, recentLimit int) Stats {
	st := Stats{Total: len(records)}
	if len(records) == 0 {
		return st
	}

	providers := map[string]*StatsBucket{}
	protocols := map[string]*StatsBucket{}
	models := map[string]*StatsBucket{}
	statuses := map[string]*StatsBucket{}
	windows := map[string]*StatsBucket{}
	hours := map[string]*StatsBucket{}
	latencies := make([]int64, 0, len(records))
	var sumLatency int64

	for i := range records {
		r := &records[i]
		ok := r.Status >= 200 && r.Status < 400
		if ok {
			st.OK++
		} else {
			st.Failed++
		}
		latencies = append(latencies, r.LatencyMS)
		sumLatency += r.LatencyMS
		st.TotalBytes += r.Bytes
		st.InputTokens += r.InputTokens
		st.OutputTokens += r.OutputTokens
		st.CacheReadTokens += r.CacheReadTokens
		st.CacheWriteTokens += r.CacheWriteTokens

		if st.From.IsZero() || r.Timestamp.Before(st.From) {
			st.From = r.Timestamp
		}
		if st.To.IsZero() || r.Timestamp.After(st.To) {
			st.To = r.Timestamp
		}

		addBucket(providers, r.Provider, ok, r)
		addBucket(protocols, r.Protocol, ok, r)
		addBucket(models, modelLabel(r.Model), ok, r)
		addBucket(statuses, strconv.Itoa(r.Status), ok, r)
		addBucket(windows, r.Window, ok, r)
		addBucket(hours, r.Timestamp.Local().Format("2006-01-02 15:00"), ok, r)
	}

	st.ErrorRate = float64(st.Failed) / float64(st.Total)
	st.TotalTokens = st.InputTokens + st.OutputTokens
	st.AvgLatencyMS = sumLatency / int64(st.Total)
	st.MaxLatencyMS = latencies[0]
	st.MinLatencyMS = latencies[0]
	for _, l := range latencies {
		if l > st.MaxLatencyMS {
			st.MaxLatencyMS = l
		}
		if l < st.MinLatencyMS {
			st.MinLatencyMS = l
		}
	}
	sorted := append([]int64(nil), latencies...)
	slices.Sort(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		st.MedianLatencyMS = sorted[mid]
	} else {
		st.MedianLatencyMS = (sorted[mid-1] + sorted[mid]) / 2
	}
	st.P95LatencyMS = percentile(sorted, 0.95)

	st.ByProvider = sortedBuckets(providers, true)
	st.ByProtocol = sortedBuckets(protocols, true)
	st.ByModel = sortedBuckets(models, true)
	st.ByStatus = sortedBuckets(statuses, true)
	st.ByWindow = sortedBuckets(windows, true)
	st.ByHour = sortedBuckets(hours, false)
	st.Recent = RecentCalls(records, recentLimit)
	return st
}

// percentile 取升序切片里的分位值，用最近秩法。
// p 取 0~1，p 为 0.95 时返回 95% 的样本不超过的那个值。
func percentile(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	idx = min(max(idx, 0), len(sorted)-1)
	return sorted[idx]
}

// modelLabel 把空模型名显示成"透传"，表示沿用客户端传来的 model。
func modelLabel(model string) string {
	if strings.TrimSpace(model) == "" {
		return "透传"
	}
	return model
}

// addBucket 往某个维度的计数表里累加一次调用。
func addBucket(m map[string]*StatsBucket, name string, ok bool, r *CallRecord) {
	if name == "" {
		name = "(未知)"
	}
	b := m[name]
	if b == nil {
		b = &StatsBucket{Name: name}
		m[name] = b
	}
	b.Count++
	if ok {
		b.OK++
	} else {
		b.Failed++
	}
	b.TotalBytes += r.Bytes
	b.AvgLatencyMS += r.LatencyMS
	b.InputTokens += r.InputTokens
	b.OutputTokens += r.OutputTokens
}

// sortedBuckets 把计数表转成切片。byCount 为真时按次数倒序，否则按名字升序。
func sortedBuckets(m map[string]*StatsBucket, byCount bool) []StatsBucket {
	out := make([]StatsBucket, 0, len(m))
	for _, b := range m {
		bucket := *b
		if bucket.Count > 0 {
			bucket.AvgLatencyMS /= int64(bucket.Count)
		}
		out = append(out, bucket)
	}
	slices.SortFunc(out, func(a, b StatsBucket) int {
		if byCount && a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// RecentCalls 返回最近的调用，按时间倒序。
// 无数据时返回空切片（JSON []），避免前端收到 null。
func RecentCalls(records []CallRecord, limit int) []CallRecord {
	if limit <= 0 || len(records) == 0 {
		return []CallRecord{}
	}
	sorted := make([]CallRecord, len(records))
	copy(sorted, records)
	slices.SortFunc(sorted, func(a, b CallRecord) int {
		return b.Timestamp.Compare(a.Timestamp)
	})
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

// FilterSince 过滤掉 since 之前的记录。since 为零值时不过滤。
func FilterSince(records []CallRecord, since time.Time) []CallRecord {
	if since.IsZero() {
		return records
	}
	out := make([]CallRecord, 0, len(records))
	for _, r := range records {
		if !r.Timestamp.Before(since) {
			out = append(out, r)
		}
	}
	return out
}

// ParseSince 解析时间过滤参数，支持 2006-01-02 与 24h / 7d 两种写法。
// 空字符串表示不过滤。
func ParseSince(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if unit := s[len(s)-1]; unit == 'h' || unit == 'd' {
		n, err := strconv.Atoi(s[:len(s)-1])
		if err != nil || n <= 0 {
			return time.Time{}, fmt.Errorf("时间范围无效: %q（支持 2006-01-02 或 24h / 7d）", s)
		}
		d := time.Duration(n) * time.Hour
		if unit == 'd' {
			d *= 24
		}
		return time.Now().Add(-d), nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("时间范围无效: %q（支持 2006-01-02 或 24h / 7d）", s)
	}
	return t, nil
}

// LimitBuckets 把分组结果截断到前 n 个。n <= 0 表示不截断。
func LimitBuckets(b []StatsBucket, n int) []StatsBucket {
	if n > 0 && len(b) > n {
		return b[:n]
	}
	return b
}
