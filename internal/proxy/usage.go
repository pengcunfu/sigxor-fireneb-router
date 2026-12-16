package proxy

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// usageBodyLimit 是单条响应体参与 token 解析的最大字节数（解压后）。
// 超过这个大小的响应直接放弃解析，避免把大响应整个留在内存里。
const usageBodyLimit = 8 << 20 // 8 MB

// usageStreamLineLimit 是 SSE 单行数据的上限。正常的 usage 事件不到 1 KB，
// 超过这个长度说明这不是 usage 帧，跳过以免异常上游把内存撑爆。
const usageStreamLineLimit = 1 << 20 // 1 MB

// TokenUsage 是一次调用的 token 用量。
//
// 口径统一为：Input 只记「未命中缓存的输入」，CacheRead / CacheWrite 单独记。
// Anthropic 原生就是这个口径：message_delta 的 input_tokens 是扣掉缓存后的量，
// cache_read_input_tokens 单独给出。OpenAI 的 prompt_tokens / input_tokens 则
// 包含缓存命中，解析时会从 Input 扣掉，避免汇总时重复计数。
type TokenUsage struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_tokens"`
	CacheWrite int64 `json:"cache_write_tokens"`
}

// Total 返回一次调用的 token 总量。
//
// Input 已经扣掉了缓存命中，四个字段直接相加即可，不会重复计数；
// 这也最接近上游的计费口径。
func (u TokenUsage) Total() int64 {
	return u.Input + u.Output + u.CacheRead + u.CacheWrite
}

// isZero 表示这次调用没有拿到任何用量。
func (u TokenUsage) isZero() bool {
	return u == TokenUsage{}
}

// usagePresence 记录一份 usage 里到底出现了哪些字段。
//
// 合并时必须知道「这一帧报没报这个字段」，不能只看数值是不是 0：
// Anthropic 的 message_delta 常常只带 output_tokens，如果拿它整体的 0 值
// 覆盖输入，就会把 message_start 已经报过的输入抹掉。
type usagePresence struct {
	input      bool
	output     bool
	cacheRead  bool
	cacheWrite bool
}

// merge 把一帧用量合并进累计结果。
//
// 流式响应的用量分散在多帧里，且不同帧口径不一样：
//
//   - Anthropic 的 message_start.message.usage 是估算值，input_tokens 口径也不稳定；
//   - message_delta.usage 才是终值：input_tokens 已扣掉缓存，缓存字段单独给出。
//
// 所以合并规则是「按字段、后出现的为准」：
//   - 输入/缓存：哪个字段在这帧出现就覆盖哪个字段（终值覆盖估算值）；
//   - 输出：取最大值，兼容上游逐帧给累计值与只给终值两种写法。
//
// 这样既不会把 message_start 的「含缓存输入」和 message_delta 的缓存重复相加，
// 也不会因为某一帧只报 output 而把输入清零。
func (u *TokenUsage) merge(v TokenUsage, p usagePresence) {
	if p.input {
		u.Input = v.Input
	}
	if p.cacheRead {
		u.CacheRead = v.CacheRead
	}
	if p.cacheWrite {
		u.CacheWrite = v.CacheWrite
	}
	if p.output && v.Output > u.Output {
		u.Output = v.Output
	}
}

// extractTokenUsage 从一段 JSON 里找 token 用量。
//
// 三种协议的返回结构不同，但 usage 只可能出现在三个位置：
// 顶层（Chat Completions、Anthropic 非流式、Responses 非流式）、
// message.usage（Anthropic 流式的 message_start）、
// response.usage（Responses 流式的 response.completed）。
func extractTokenUsage(data []byte) (TokenUsage, bool) {
	u, _, ok := extractTokenUsagePresence(data)
	return u, ok
}

// extractTokenUsagePresence 与 extractTokenUsage 相同，同时返回哪些字段出现过。
func extractTokenUsagePresence(data []byte) (TokenUsage, usagePresence, bool) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return TokenUsage{}, usagePresence{}, false
	}
	if raw, ok := root["usage"]; ok {
		if u, p, ok := parseUsageFields(raw); ok {
			return u, p, true
		}
	}
	for _, key := range []string{"message", "response"} {
		raw, ok := root[key]
		if !ok {
			continue
		}
		obj := map[string]json.RawMessage{}
		if err := json.Unmarshal(raw, &obj); err != nil {
			continue
		}
		usage, ok := obj["usage"]
		if !ok {
			continue
		}
		if u, p, ok := parseUsageFields(usage); ok {
			return u, p, true
		}
	}
	return TokenUsage{}, usagePresence{}, false
}

// parseUsageFields 解析 usage 对象里的 token 字段，兼容不同协议的叫法。
//
// 统一口径：Input 只记「未命中缓存的输入」，缓存单独记。
//   - Anthropic：input_tokens 本身不含缓存，缓存字段单独上报，不用扣；
//   - OpenAI Chat：prompt_tokens 含缓存，缓存命中在 prompt_tokens_details.cached_tokens；
//   - OpenAI Responses：input_tokens 含缓存，缓存命中在 input_tokens_details.cached_tokens。
//
// 返回的 TokenUsage 已统一成「互不重叠」的口径，presence 标记字段是否出现过。
func parseUsageFields(raw json.RawMessage) (TokenUsage, usagePresence, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return TokenUsage{}, usagePresence{}, false
	}

	var u TokenUsage
	var p usagePresence
	read := func(keys ...string) (int64, bool) {
		for _, k := range keys {
			v, ok := obj[k]
			if !ok {
				continue
			}
			if n, ok := parseInt64(v); ok {
				return n, true
			}
		}
		return 0, false
	}

	if n, ok := read("input_tokens", "prompt_tokens"); ok {
		u.Input = n
		p.input = true
	}
	if n, ok := read("output_tokens", "completion_tokens"); ok {
		u.Output = n
		p.output = true
	}
	if n, ok := read("cache_read_input_tokens", "cache_read_tokens", "cached_tokens"); ok {
		u.CacheRead = n
		p.cacheRead = true
	}
	if n, ok := read("cache_creation_input_tokens", "cache_write_tokens"); ok {
		u.CacheWrite = n
		p.cacheWrite = true
	} else if n, ok := cacheCreationTotal(obj); ok {
		// 新版 Anthropic 与部分中转把缓存写入拆成多个字段。
		u.CacheWrite = n
		p.cacheWrite = true
	}

	// OpenAI 口径的输入是否已经包含缓存命中：prompt_tokens（Chat）与
	// input_tokens_details（Responses）都表示「缓存是输入的一部分」。
	cacheInInput := false
	if _, ok := obj["prompt_tokens"]; ok {
		cacheInInput = true
	}
	if _, ok := obj["input_tokens_details"]; ok {
		cacheInInput = true
	}

	// OpenAI 把缓存命中放在明细对象里，两种协议的位置不同。
	for _, key := range []string{"prompt_tokens_details", "input_tokens_details"} {
		details, ok := obj[key]
		if !ok {
			continue
		}
		var d struct {
			CachedTokens int64 `json:"cached_tokens"`
		}
		if err := json.Unmarshal(details, &d); err == nil && d.CachedTokens > 0 {
			u.CacheRead = d.CachedTokens
			cacheInInput = true
			p.cacheRead = true
		}
	}

	// 只在上游明确按「含缓存」上报时扣减；扣不动（数据异常）就保持原样。
	if cacheInInput && u.CacheRead > 0 && u.CacheRead <= u.Input {
		u.Input -= u.CacheRead
	}
	return u, p, p.input || p.output || p.cacheRead || p.cacheWrite
}

// cacheCreationTotal 汇总各种缓存写入字段。
//
// Anthropic 新版可能把 cache_creation_input_tokens 拆成 ephemeral_5m / 1h 明细；
// 部分中转则直接给 claude_cache_creation_5_m_tokens 这类平铺字段。
func cacheCreationTotal(obj map[string]json.RawMessage) (int64, bool) {
	var total int64
	found := false
	if raw, ok := obj["cache_creation"]; ok {
		var d struct {
			Ephemeral5m int64 `json:"ephemeral_5m_input_tokens"`
			Ephemeral1h int64 `json:"ephemeral_1h_input_tokens"`
		}
		if err := json.Unmarshal(raw, &d); err == nil {
			total += d.Ephemeral5m + d.Ephemeral1h
			found = found || d.Ephemeral5m > 0 || d.Ephemeral1h > 0
		}
	}
	for _, key := range []string{"claude_cache_creation_5_m_tokens", "claude_cache_creation_1_h_tokens"} {
		if raw, ok := obj[key]; ok {
			if n, ok := parseInt64(raw); ok && n > 0 {
				total += n
				found = true
			}
		}
	}
	return total, found
}

// parseInt64 解析数字字段兼容整数与浮点，也容忍字符串形式的数字。
func parseInt64(raw json.RawMessage) (int64, bool) {
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, true
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return int64(f), true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return v, true
		}
	}
	return 0, false
}

// usageScanner 边转发边从响应体里提取 token 用量。
//
// 流式响应按 SSE 的 data 行逐条解析；非流式响应先攒下响应体，结束时整体解析。
// 上游若以 gzip 压缩返回，会先攒下压缩字节，结束时统一解压再解析。
type usageScanner struct {
	mu   sync.Mutex
	kind usageKind
	gzip bool
	// body 保存非流式响应体，或压缩响应的原始字节。
	body bytes.Buffer
	line bytes.Buffer
	use  TokenUsage
	done bool
	// firstTokenAt 是解析到第一段模型输出内容（首个 token）的时刻。
	// 零值表示尚未检测到，statusWriter 会退回首个响应字节到达时间。
	firstTokenAt time.Time
}

// usageKind 表示响应体的形态，决定怎么解析。
type usageKind int

const (
	// usageUnknown 表示还没看过响应头。
	usageUnknown usageKind = iota
	// usageStream 表示 SSE 流式响应。
	usageStream
	// usageBody 表示普通响应体。
	usageBody
)

// begin 记录响应头信息，决定后续怎么解析。重复调用只生效一次。
//
// 代理透传时客户端一般会发 Accept-Encoding: gzip，上游可能压缩 SSE。
// 压缩的流式响应无法逐行解析，但也不能当成普通响应体整体解析，
// 因此 gzip 时一律先攒字节，结束时解压再处理。
func (s *usageScanner) begin(contentType, contentEncoding string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kind != usageUnknown {
		return
	}
	if strings.Contains(strings.ToLower(contentEncoding), "gzip") {
		s.gzip = true
	}
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "text/event-stream") {
		s.kind = usageStream
		return
	}
	s.kind = usageBody
}

// feed 把一段响应体交给扫描器。
func (s *usageScanner) feed(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gzip {
		// 压缩响应一律攒到结束再解压；能完整解压才能拿到 usage。
		if s.body.Len() < usageBodyLimit {
			s.body.Write(chunk)
		}
		return
	}
	if s.kind == usageStream {
		now := time.Now()
		s.line.Write(chunk)
		for {
			text := s.line.String()
			head, rest, ok := strings.Cut(text, "\n")
			if !ok {
				// 单行过长且没有换行：多半不是 usage 帧，丢掉避免内存无限增长。
				if s.line.Len() > usageStreamLineLimit {
					s.line.Reset()
				}
				return
			}
			s.line.Reset()
			s.line.WriteString(rest)
			if s.parseStreamLine(strings.TrimRight(head, "\r")) && s.firstTokenAt.IsZero() {
				s.firstTokenAt = now
			}
		}
	}
	if s.body.Len() < usageBodyLimit {
		s.body.Write(chunk)
	}
}

// parseStreamLine 解析一行 SSE 数据，返回这一行是否携带了首个输出内容。
func (s *usageScanner) parseStreamLine(line string) bool {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "data:") {
		return false
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload == "[DONE]" {
		return false
	}
	data := []byte(payload)
	firstToken := isFirstTokenPayload(data)
	if u, p, ok := extractTokenUsagePresence(data); ok {
		s.use.merge(u, p)
	}
	return firstToken
}

// isFirstTokenPayload 判断一帧 SSE 数据是否携带模型输出的第一段内容。
//
// 只认内容增量帧：Anthropic 的 content_block_delta / content_block_start、
// OpenAI Chat 的 choices[].delta、OpenAI Responses 的 *.delta 事件；
// message_start、message_delta、ping 这类控制帧不算首字。
func isFirstTokenPayload(data []byte) bool {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return false
	}
	if raw, ok := root["delta"]; ok && hasContent(raw) {
		return true
	}
	if raw, ok := root["content_block"]; ok && hasContent(raw) {
		return true
	}
	if raw, ok := root["choices"]; ok {
		var choices []struct {
			Delta json.RawMessage `json:"delta"`
			Text  string          `json:"text"`
		}
		if json.Unmarshal(raw, &choices) == nil {
			for _, ch := range choices {
				if ch.Text != "" || hasContent(ch.Delta) {
					return true
				}
			}
		}
	}
	return false
}

// hasContent 判断 delta / content_block 对象或字符串里是否有非空输出内容。
func hasContent(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s != ""
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return false
	}
	for _, key := range []string{"text", "thinking", "partial_json", "content", "reasoning_content", "reasoning", "arguments", "name"} {
		if v, ok := obj[key]; ok && hasNonEmptyString(v) {
			return true
		}
	}
	if raw, ok := obj["function"]; ok && hasContent(raw) {
		return true
	}
	// OpenAI Chat 的 tool_calls 增量：function.arguments 分片即输出内容。
	if raw, ok := obj["tool_calls"]; ok {
		var calls []map[string]json.RawMessage
		if json.Unmarshal(raw, &calls) == nil {
			for _, call := range calls {
				if fn, ok := call["function"]; ok && hasContent(fn) {
					return true
				}
			}
		}
	}
	return false
}

func hasNonEmptyString(raw json.RawMessage) bool {
	var s string
	return json.Unmarshal(raw, &s) == nil && s != ""
}

// firstTokenTime 返回首个输出内容的检测时刻；未检测到返回零值。
func (s *usageScanner) firstTokenTime() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.firstTokenAt
}

// finish 收尾并返回统计到的用量。重复调用返回同一结果。
func (s *usageScanner) finish() TokenUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return s.use
	}
	s.done = true

	if s.body.Len() == 0 && s.line.Len() == 0 {
		return s.use
	}
	data := s.body.Bytes()
	if s.gzip {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return s.use
		}
		out, err := io.ReadAll(io.LimitReader(zr, usageBodyLimit))
		zr.Close()
		if err != nil {
			return s.use
		}
		data = out
	}

	switch s.kind {
	case usageStream:
		// 有些上游的最后一帧没有换行结尾，把残余缓冲也解析掉。
		text := string(data) + "\n" + s.line.String()
		for line := range strings.SplitSeq(text, "\n") {
			s.parseStreamLine(strings.TrimRight(line, "\r"))
		}
	case usageBody:
		if u, p, ok := extractTokenUsagePresence(data); ok {
			s.use.merge(u, p)
			return s.use
		}
		// 有些上游流式返回却不带 text/event-stream，响应体被当成普通 body 攒下来。
		// 整体 JSON 解析失败时按 SSE 行再扫一遍，避免这类上游的用量直接丢失。
		if bytes.Contains(data, []byte("data:")) {
			for line := range strings.SplitSeq(string(data), "\n") {
				s.parseStreamLine(strings.TrimRight(line, "\r"))
			}
		}
	}
	return s.use
}
