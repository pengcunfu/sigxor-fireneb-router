package stats

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// CallRecord 是一次上游转发的结构化记录。
//
// 它由代理自己产生，是统计模块唯一的数据来源。
// 不解析历史日志：日志是人读格式，字段会随文案改动而变化。
type CallRecord struct {
	// ID 是数据库自增主键，面板用它按需拉取请求 / 响应详情。
	ID        int64     `json:"id"`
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
	// FirstTokenMS 是从请求开始到首个模型输出 token 到达的毫秒数（首字耗时）。
	// 流式响应按首个内容帧计时，非流式等于完整响应耗时；0 表示未记录（旧数据）。
	FirstTokenMS int64 `json:"first_token_ms,omitempty"`
	Bytes        int64 `json:"bytes"`

	// 审计字段：谁在什么时候、用什么凭证发起了这次调用。
	// 均不包含请求体与密钥明文，客户端 IP 优先取 X-Forwarded-For。
	ClientIP  string `json:"client_ip,omitempty"`
	KeyID     string `json:"key_id,omitempty"`
	KeyName   string `json:"key_name,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	RequestID string `json:"request_id,omitempty"`

	// 请求 / 响应详情只在写入时使用，不随列表接口返回，避免把大字段带进面板。
	// 存储层会把它们压缩后放进 call_payloads 表。
	RequestBody       string `json:"-"`
	ResponseBody      string `json:"-"`
	RequestTruncated  bool   `json:"-"`
	ResponseTruncated bool   `json:"-"`

	// token 用量来自上游返回的 usage 字段，取不到时为 0。
	InputTokens      int64 `json:"input_tokens,omitempty"`
	OutputTokens     int64 `json:"output_tokens,omitempty"`
	CacheReadTokens  int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`

	// 费用字段由面板按当前价格表计算，仅用于展示，不写入数据库。
	// Priced 为 false 表示这次调用没有命中任何价格规则。
	Cost     float64 `json:"cost,omitempty"`
	Priced   bool    `json:"priced,omitempty"`
	Currency string  `json:"currency,omitempty"`
}

// CallPayload 是一次调用的请求 / 响应详情。
type CallPayload struct {
	ID                int64  `json:"id"`
	RequestBody       string `json:"request_body"`
	ResponseBody      string `json:"response_body"`
	RequestTruncated  bool   `json:"request_truncated"`
	ResponseTruncated bool   `json:"response_truncated"`
}

// StatsRecorder 实时写入统计库（默认 SQLite），与 log_file 完全分离。
//
// 并发约定：
//   - Record 会被代理的多个请求 goroutine 同时调用，写库由 store 自身串行化；
//     storeMu 只保护 store 指针，读锁期间执行写入，Close 拿写锁等待在途写完成。
//   - subs 只被 Subscribe / notify / Close 访问，统一由 mu 保护。
type StatsRecorder struct {
	path string

	storeMu sync.RWMutex
	store   store

	mu     sync.Mutex
	subs   map[chan struct{}]struct{}
	closed bool

	// retentionDays 是调用记录保留天数；<=0 表示不自动清理。
	retentionDays int
	// payloadRetentionDays 是请求 / 响应详情保留天数；<=0 表示不自动清理。
	payloadRetentionDays int
	// lastPruneDay / lastPayloadPruneDay 记录上次清理日期，跨天后在下次写入时再清理一次。
	lastPruneDay        string
	lastPayloadPruneDay string

	// version 每写入一条记录加一，供上层做「按版本失效」的聚合缓存。
	version atomic.Uint64
}

// StatsOption 用于给 NewStatsRecorder 注入可选策略。
type StatsOption func(*StatsRecorder)

// WithRetentionDays 设置调用记录保留天数；<=0 表示永久保留。
// 启动时会立即清理一次过期数据，之后每天首次写入时再清理。
func WithRetentionDays(days int) StatsOption {
	return func(r *StatsRecorder) { r.retentionDays = days }
}

// WithPayloadRetentionDays 设置请求 / 响应详情的保留天数；<=0 表示永久保留。
// 详情与调用统计分开清理，避免大字段长期占用数据库。
func WithPayloadRetentionDays(days int) StatsOption {
	return func(r *StatsRecorder) { r.payloadRetentionDays = days }
}

// NewStatsRecorder 打开统计存储。path 为空时返回 nil，表示不记录调用。
// 配置仍为 *.jsonl 时会自动改用同名 .db，并一次性迁移旧 jsonl。
func NewStatsRecorder(path string, opts ...StatsOption) (*StatsRecorder, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	st, err := openStore(path)
	if err != nil {
		return nil, err
	}
	r := &StatsRecorder{path: path, store: st, subs: make(map[chan struct{}]struct{})}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	r.prune(time.Now())
	return r, nil
}

// prune 清理超过保留期的调用记录与请求 / 响应详情。
// 两类数据分开判断，失败不影响正常写入，下次跨天时会再次尝试。
func (r *StatsRecorder) prune(now time.Time) {
	if r == nil {
		return
	}
	day := now.In(time.Local).Format("2006-01-02")
	r.mu.Lock()
	pruneStats := r.retentionDays > 0 && r.lastPruneDay != day
	prunePayloads := r.payloadRetentionDays > 0 && r.lastPayloadPruneDay != day
	if pruneStats {
		r.lastPruneDay = day
	}
	if prunePayloads {
		r.lastPayloadPruneDay = day
	}
	r.mu.Unlock()
	if !pruneStats && !prunePayloads {
		return
	}

	r.storeMu.RLock()
	st := r.store
	if st != nil {
		if pruneStats {
			_, _ = st.Prune(retentionCutoff(now, r.retentionDays))
		}
		if prunePayloads {
			_, _ = st.PrunePayloads(retentionCutoff(now, r.payloadRetentionDays))
		}
	}
	r.storeMu.RUnlock()
}

// retentionCutoff 返回保留 N 天（含今天）的起始时刻。
func retentionCutoff(now time.Time, days int) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).
		AddDate(0, 0, -(days - 1))
}

// Record 追加一条调用记录。nil 接收者表示关闭了记录，直接忽略。
func (r *StatsRecorder) Record(rec CallRecord) {
	if r == nil {
		return
	}
	r.storeMu.RLock()
	st := r.store
	if st != nil {
		_ = st.Record(rec)
		r.version.Add(1)
	}
	r.storeMu.RUnlock()
	r.prune(time.Now())
	if st != nil {
		r.notify()
	}
}

// Version 返回当前写入序号。上层可用它判断聚合缓存是否过期。
func (r *StatsRecorder) Version() uint64 {
	if r == nil {
		return 0
	}
	return r.version.Load()
}

// Subscribe 订阅「有新调用记录」的通知，返回的 chan 带 1 个缓冲。
//
// 通知只表示数据变了，不带记录本身；订阅方收到后自行重新查库聚合，
// 这样面板与推送逻辑不用关心查询参数。取消函数可重复调用。
// 记录器关闭后返回的 channel 会被立即关闭，订阅方按「已结束」处理即可。
func (r *StatsRecorder) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	if r == nil {
		close(ch)
		return ch, func() {}
	}
	r.mu.Lock()
	if r.closed {
		close(ch)
		r.mu.Unlock()
		return ch, func() {}
	}
	if r.subs == nil {
		r.subs = make(map[chan struct{}]struct{})
	}
	r.subs[ch] = struct{}{}
	r.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			r.mu.Lock()
			if _, ok := r.subs[ch]; ok {
				delete(r.subs, ch)
				close(ch)
			}
			r.mu.Unlock()
		})
	}
	return ch, cancel
}

// notify 通知所有订阅者。发送不阻塞：通道满了说明已有未处理的通知，丢掉即可。
func (r *StatsRecorder) notify() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	for ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Close 关闭统计存储，并通知所有订阅者「数据源已结束」。
func (r *StatsRecorder) Close() error {
	if r == nil {
		return nil
	}
	r.storeMu.Lock()
	st := r.store
	r.store = nil
	r.storeMu.Unlock()

	var err error
	if st != nil {
		err = st.Close()
	}

	r.mu.Lock()
	r.closed = true
	for ch := range r.subs {
		close(ch)
		delete(r.subs, ch)
	}
	r.mu.Unlock()
	return err
}

// StatsStorePath 返回实际读写统计数据的文件路径（用于展示）。
func StatsStorePath(path string) string {
	dbPath, _ := resolveStorePaths(path)
	return dbPath
}

// ReadCallRecords 读取全部调用记录（按时间从旧到新）。
func ReadCallRecords(path string) ([]CallRecord, error) {
	return ReadCallRecordsSince(path, time.Time{})
}

// ReadCallRecordsSince 读取 since 之后的调用记录。
func ReadCallRecordsSince(path string, since time.Time) ([]CallRecord, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	return readFromStore(path, since)
}

// ClearCallRecords 清空统计数据（不含 log_file）。
func ClearCallRecords(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	return clearStore(path)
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
	Name             string `json:"name"`
	Count            int    `json:"count"`
	OK               int    `json:"ok"`
	Failed           int    `json:"failed"`
	AvgLatencyMS     int64  `json:"avg_latency_ms"`
	TotalBytes       int64  `json:"total_bytes"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	// Cost 是该维度下命中价格规则的调用费用合计；PricedCalls 是参与计费的调用数。
	Cost        float64 `json:"cost,omitempty"`
	PricedCalls int     `json:"priced_calls,omitempty"`
}

// TotalTokens 返回该维度下的 token 总量：输入 + 输出 + 缓存读 + 缓存写。
//
// 记录里的 Input 已扣除缓存命中，四项相加不会重复计数，与顶层 Stats.TotalTokens 口径一致。
func (b StatsBucket) TotalTokens() int64 {
	return b.InputTokens + b.OutputTokens + b.CacheReadTokens + b.CacheWriteTokens
}

// Stats 是一次聚合的结果，终端命令与 Web 接口共用同一份结构。
type Stats struct {
	Total            int     `json:"total"`
	OK               int     `json:"ok"`
	Failed           int     `json:"failed"`
	ErrorRate        float64 `json:"error_rate"`
	AvgLatencyMS     int64   `json:"avg_latency_ms"`
	MedianLatencyMS  int64   `json:"median_latency_ms"`
	P95LatencyMS     int64   `json:"p95_latency_ms"`
	MaxLatencyMS     int64   `json:"max_latency_ms"`
	MinLatencyMS     int64   `json:"min_latency_ms"`
	TotalBytes       int64   `json:"total_bytes"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	// Cost 是命中价格规则的调用费用合计；Currency 在全部计价调用币种一致时填写，
	// 混合币种时为空，Currencies 列出实际出现的币种。
	// PricedCalls / UnpricedCalls 用于提示覆盖情况，两者都为 0 表示未启用价格计算。
	Cost          float64       `json:"cost"`
	Currency      string        `json:"currency,omitempty"`
	Currencies    []string      `json:"currencies,omitempty"`
	PricedCalls   int           `json:"priced_calls"`
	UnpricedCalls int           `json:"unpriced_calls"`
	From          time.Time     `json:"from,omitzero"`
	To            time.Time     `json:"to,omitzero"`
	ByProvider    []StatsBucket `json:"by_provider"`
	ByProtocol    []StatsBucket `json:"by_protocol"`
	ByModel       []StatsBucket `json:"by_model"`
	ByStatus      []StatsBucket `json:"by_status"`
	ByWindow      []StatsBucket `json:"by_window"`
	ByHour        []StatsBucket `json:"by_hour"`
	Recent        []CallRecord  `json:"recent"`
}

// CostFunc 计算一条调用记录的费用与币种。第三个返回值为 false 表示未命中价格规则。
type CostFunc func(rec *CallRecord) (cost float64, currency string, ok bool)

// AggregateOption 用于给 AggregateStats 注入可选能力。
type AggregateOption func(*aggregateOptions)

// aggregateOptions 汇总聚合时的可选项。
type aggregateOptions struct {
	cost CostFunc
}

// WithCostFunc 让聚合结果附带费用估算。未注入时不计算费用。
func WithCostFunc(f CostFunc) AggregateOption {
	return func(o *aggregateOptions) { o.cost = f }
}

// AggregateStats 把调用记录聚合成统计结果。records 为空时返回零值结果。
func AggregateStats(records []CallRecord, recentLimit int, opts ...AggregateOption) Stats {
	var ao aggregateOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&ao)
		}
	}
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
	currencies := make(map[string]struct{})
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

		// 费用只在注入了价格函数时计算；未命中规则记为未计价，不污染合计。
		var cost float64
		var currency string
		priced := false
		if ao.cost != nil {
			cost, currency, priced = ao.cost(r)
			if priced {
				st.Cost += cost
				st.PricedCalls++
				if currency != "" {
					currencies[currency] = struct{}{}
				}
			} else {
				st.UnpricedCalls++
			}
		}

		if st.From.IsZero() || r.Timestamp.Before(st.From) {
			st.From = r.Timestamp
		}
		if st.To.IsZero() || r.Timestamp.After(st.To) {
			st.To = r.Timestamp
		}

		addBucket(providers, r.Provider, ok, r, cost, priced)
		addBucket(protocols, r.Protocol, ok, r, cost, priced)
		addBucket(models, modelLabel(r.Model), ok, r, cost, priced)
		addBucket(statuses, strconv.Itoa(r.Status), ok, r, cost, priced)
		addBucket(windows, r.Window, ok, r, cost, priced)
		addBucket(hours, r.Timestamp.Local().Format("2006-01-02 15:00"), ok, r, cost, priced)
	}

	st.ErrorRate = float64(st.Failed) / float64(st.Total)
	st.TotalTokens = st.InputTokens + st.OutputTokens + st.CacheReadTokens + st.CacheWriteTokens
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
	if len(currencies) > 0 {
		st.Currencies = make([]string, 0, len(currencies))
		for c := range currencies {
			st.Currencies = append(st.Currencies, c)
		}
		slices.Sort(st.Currencies)
		if len(st.Currencies) == 1 {
			st.Currency = st.Currencies[0]
		}
	}
	st.Recent = RecentCalls(records, recentLimit)
	if ao.cost != nil {
		// RecentCalls 返回的是副本，可以安全地在这里补上费用，不影响缓存里的记录。
		for i := range st.Recent {
			if c, currency, ok := ao.cost(&st.Recent[i]); ok {
				st.Recent[i].Cost = c
				st.Recent[i].Priced = true
				st.Recent[i].Currency = currency
			}
		}
	}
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
func addBucket(m map[string]*StatsBucket, name string, ok bool, r *CallRecord, cost float64, priced bool) {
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
	b.CacheReadTokens += r.CacheReadTokens
	b.CacheWriteTokens += r.CacheWriteTokens
	if priced {
		b.Cost += cost
		b.PricedCalls++
	}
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
	sorted := sortCallsDesc(records)
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

// PageCalls 按时间倒序分页返回调用，同时返回过滤后的总条数。
// offset 越界或 limit <= 0 时返回空切片，总数仍然有效。
func PageCalls(records []CallRecord, offset, limit int) ([]CallRecord, int) {
	total := len(records)
	if total == 0 || limit <= 0 || offset >= total {
		return []CallRecord{}, total
	}
	if offset < 0 {
		offset = 0
	}
	sorted := sortCallsDesc(records)
	end := min(offset+limit, total)
	out := make([]CallRecord, end-offset)
	copy(out, sorted[offset:end])
	return out, total
}

// sortCallsDesc 复制一份记录并按时间倒序排列。
func sortCallsDesc(records []CallRecord) []CallRecord {
	sorted := make([]CallRecord, len(records))
	copy(sorted, records)
	slices.SortFunc(sorted, func(a, b CallRecord) int {
		return b.Timestamp.Compare(a.Timestamp)
	})
	return sorted
}

// FilterSince 过滤掉 since 之前的记录。since 为零值时不过滤。
func FilterSince(records []CallRecord, since time.Time) []CallRecord {
	return FilterRange(records, TimeRange{Since: since})
}

// TimeRange 是一个统计时间区间：Since 为起点（含），Until 为终点（不含）。
// 零值字段表示该端不限制。
type TimeRange struct {
	Since time.Time
	Until time.Time
}

// Contains 判断时间是否落在区间内。
func (r TimeRange) Contains(t time.Time) bool {
	if !r.Since.IsZero() && t.Before(r.Since) {
		return false
	}
	if !r.Until.IsZero() && !t.Before(r.Until) {
		return false
	}
	return true
}

// FilterRange 按时间区间过滤记录。两端都为零值时返回原切片。
func FilterRange(records []CallRecord, r TimeRange) []CallRecord {
	if r.Since.IsZero() && r.Until.IsZero() {
		return records
	}
	out := make([]CallRecord, 0, len(records))
	for _, rec := range records {
		if r.Contains(rec.Timestamp) {
			out = append(out, rec)
		}
	}
	return out
}

// ParseRange 解析时间范围参数，支持自然日与滚动窗口两种写法：
//
//   - 空字符串：全部；
//   - today / 今天：今天 00:00 到明天 00:00；
//   - yesterday / 昨天：昨天 00:00 到今天 00:00；
//   - 24h / 7d / 30d：从当前时刻向前滚动；
//   - 2006-01-02：从该日 00:00 起（不设终点，与旧版 --since 一致）。
func ParseRange(s string) (TimeRange, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return TimeRange{}, nil
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	switch strings.ToLower(s) {
	case "today", "今天":
		return TimeRange{Since: today, Until: today.AddDate(0, 0, 1)}, nil
	case "yesterday", "昨天":
		return TimeRange{Since: today.AddDate(0, 0, -1), Until: today}, nil
	}

	if unit := s[len(s)-1]; unit == 'h' || unit == 'd' {
		n, err := strconv.Atoi(s[:len(s)-1])
		if err != nil || n <= 0 {
			return TimeRange{}, fmt.Errorf("时间范围无效: %q（支持 today / yesterday / 24h / 7d 或 2006-01-02）", s)
		}
		d := time.Duration(n) * time.Hour
		if unit == 'd' {
			d *= 24
		}
		return TimeRange{Since: now.Add(-d)}, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return TimeRange{}, fmt.Errorf("时间范围无效: %q（支持 today / yesterday / 24h / 7d 或 2006-01-02）", s)
	}
	return TimeRange{Since: t}, nil
}

// ParseSince 解析时间过滤参数并只返回起点，保留给只需要下界的调用方。
// 语义与 ParseRange 一致；日期写法仍为「从该日起」。
func ParseSince(s string) (time.Time, error) {
	r, err := ParseRange(s)
	if err != nil {
		return time.Time{}, err
	}
	return r.Since, nil
}

// LimitBuckets 把分组结果截断到前 n 个。n <= 0 表示不截断。
func LimitBuckets(b []StatsBucket, n int) []StatsBucket {
	if n > 0 && len(b) > n {
		return b[:n]
	}
	return b
}
