package proxy

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strings"
	"sync"
)

// usageBodyLimit 是非流式响应体参与 token 解析的最大字节数。
// 超过这个大小的响应体直接放弃解析，避免把大响应整个留在内存里。
const usageBodyLimit = 4 << 20 // 4 MB

// TokenUsage 是一次调用的 token 用量。
//
// 输入与输出按各上游返回的口径统计：Anthropic 的 input_tokens 不含缓存部分，
// 缓存命中与写入单独记在 CacheRead / CacheWrite 里。
type TokenUsage struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_tokens"`
	CacheWrite int64 `json:"cache_write_tokens"`
}

// Total 返回输入与输出 token 之和，不含缓存部分。
func (u TokenUsage) Total() int64 {
	return u.Input + u.Output
}

// mergeMax 按字段取较大值合并两份用量。
//
// 流式响应的用量分散在多个事件里：Anthropic 的 message_start 给输入 token，
// message_delta 给输出 token，所以要合并而不是覆盖。
func (u *TokenUsage) mergeMax(v TokenUsage) {
	if v.Input > u.Input {
		u.Input = v.Input
	}
	if v.Output > u.Output {
		u.Output = v.Output
	}
	if v.CacheRead > u.CacheRead {
		u.CacheRead = v.CacheRead
	}
	if v.CacheWrite > u.CacheWrite {
		u.CacheWrite = v.CacheWrite
	}
}

// extractTokenUsage 从一段 JSON 里找 token 用量。
//
// 三种协议的返回结构不同，但 usage 只可能出现在三个位置：
// 顶层（Chat Completions、Anthropic 非流式、Responses 非流式）、
// message.usage（Anthropic 流式的 message_start）、
// response.usage（Responses 流式的 response.completed）。
func extractTokenUsage(data []byte) (TokenUsage, bool) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return TokenUsage{}, false
	}
	if raw, ok := root["usage"]; ok {
		if u, ok := parseUsageFields(raw); ok {
			return u, true
		}
	}
	for _, key := range []string{"message", "response"} {
		raw, ok := root[key]
		if !ok {
			continue
		}
		if u, ok := findUsage(raw); ok {
			return u, true
		}
	}
	return TokenUsage{}, false
}

// findUsage 从一个 JSON 对象里找 usage 子对象并解析。
func findUsage(raw json.RawMessage) (TokenUsage, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return TokenUsage{}, false
	}
	usage, ok := obj["usage"]
	if !ok {
		return TokenUsage{}, false
	}
	return parseUsageFields(usage)
}

// parseUsageFields 解析 usage 对象里的 token 字段，兼容不同协议的叫法。
func parseUsageFields(raw json.RawMessage) (TokenUsage, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return TokenUsage{}, false
	}

	var u TokenUsage
	found := false
	read := func(keys ...string) (int64, bool) {
		for _, k := range keys {
			v, ok := obj[k]
			if !ok {
				continue
			}
			var n int64
			if err := json.Unmarshal(v, &n); err == nil {
				return n, true
			}
			var f float64
			if err := json.Unmarshal(v, &f); err == nil {
				return int64(f), true
			}
		}
		return 0, false
	}

	if n, ok := read("input_tokens", "prompt_tokens"); ok {
		u.Input = n
		found = true
	}
	if n, ok := read("output_tokens", "completion_tokens"); ok {
		u.Output = n
		found = true
	}
	if n, ok := read("cache_read_input_tokens", "cache_read_tokens", "cached_tokens"); ok {
		u.CacheRead = n
		found = true
	}
	if n, ok := read("cache_creation_input_tokens", "cache_write_tokens"); ok {
		u.CacheWrite = n
		found = true
	}

	// OpenAI 把缓存命中放在 prompt_tokens_details.cached_tokens 里。
	if details, ok := obj["prompt_tokens_details"]; ok {
		var d struct {
			CachedTokens int64 `json:"cached_tokens"`
		}
		if err := json.Unmarshal(details, &d); err == nil && d.CachedTokens > 0 {
			u.CacheRead = d.CachedTokens
			found = true
		}
	}
	return u, found
}

// usageScanner 边转发边从响应体里提取 token 用量。
//
// 流式响应按 SSE 的 data 行逐条解析；非流式响应先攒下响应体，结束时整体解析。
type usageScanner struct {
	mu   sync.Mutex
	kind usageKind
	gzip bool
	body bytes.Buffer
	line bytes.Buffer
	use  TokenUsage
	done bool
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
	if s.kind != usageStream {
		if s.body.Len() < usageBodyLimit {
			s.body.Write(chunk)
		}
		return
	}
	s.line.Write(chunk)
	for {
		text := s.line.String()
		head, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return
		}
		s.line.Reset()
		s.line.WriteString(rest)
		s.parseStreamLine(strings.TrimRight(head, "\r"))
	}
}

// parseStreamLine 解析一行 SSE 数据。调用方持有锁。
func (s *usageScanner) parseStreamLine(line string) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "data:") {
		return
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload == "[DONE]" {
		return
	}
	if u, ok := extractTokenUsage([]byte(payload)); ok {
		s.use.mergeMax(u)
	}
}

// finish 收尾并返回统计到的用量。重复调用返回同一结果。
func (s *usageScanner) finish() TokenUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return s.use
	}
	s.done = true
	if s.kind != usageBody || s.body.Len() == 0 {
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
	if u, ok := extractTokenUsage(data); ok {
		s.use.mergeMax(u)
	}
	return s.use
}
