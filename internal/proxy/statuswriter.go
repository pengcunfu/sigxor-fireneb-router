package proxy

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// payloadCaptureLimit 是单次调用请求 / 响应内容的安全上限。
// 正常请求与响应完整保存；只有超过 64 MB 的异常报文才会截断并标记，
// 防止超大响应把进程内存或面板接口撑爆。
const payloadCaptureLimit = 64 << 20 // 64 MB

// statusWriter 包装 http.ResponseWriter，记录状态码与写给客户端的字节数。
//
// 必须实现 Flush()：httputil.ReverseProxy 在 FlushInterval 不为 0 时会把目标
// writer 断言成 writeFlusher（io.Writer + http.Flusher），断言失败就不 flush；
// 负延迟下 maxLatencyWriter 每次写完都会立刻 flush。
// 代理把 FlushInterval 设成 -1 来保证 SSE 逐块下发，所以包装器一旦漏掉
// Flush()，流式响应就会被缓冲到结束才吐出。
type statusWriter struct {
	http.ResponseWriter
	status  int
	bytes   int64
	written bool

	// startedAt 是请求开始时间；firstWriteAt 是响应体第一块数据写给客户端的时刻。
	startedAt    time.Time
	firstWriteAt time.Time

	// usage 从转发出去的响应体里收集 token 用量。
	usage usageScanner
	// contentType / contentEncoding 在写响应头时记下来，用于解析用量。
	contentType     string
	contentEncoding string

	// capture 保存响应内容，供面板「调用详情」查看；超出上限后截断。
	capture          bytes.Buffer
	captureTruncated bool
}

// newStatusWriter 包装一个 http.ResponseWriter。
func newStatusWriter(w http.ResponseWriter) *statusWriter {
	return &statusWriter{ResponseWriter: w}
}

// WriteHeader 记录状态码。只透传第一次调用，避免 net/http 报 superfluous。
func (w *statusWriter) WriteHeader(code int) {
	if w.written {
		return
	}
	w.status = code
	w.written = true
	w.contentType = w.Header().Get("Content-Type")
	w.contentEncoding = w.Header().Get("Content-Encoding")
	w.usage.begin(w.contentType, w.contentEncoding)
	w.ResponseWriter.WriteHeader(code)
}

// Write 记录响应体字节数。未显式 WriteHeader 时状态码按 200 计。
func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.status = http.StatusOK
		w.written = true
		w.contentType = w.Header().Get("Content-Type")
		w.contentEncoding = w.Header().Get("Content-Encoding")
		w.usage.begin(w.contentType, w.contentEncoding)
	}
	if len(b) > 0 && w.firstWriteAt.IsZero() {
		w.firstWriteAt = time.Now()
	}
	w.usage.feed(b)
	w.captureChunk(b)
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// captureChunk 把响应体追加到详情缓冲区，超过上限后只保留前面部分。
func (w *statusWriter) captureChunk(b []byte) {
	if len(b) == 0 {
		return
	}
	remaining := payloadCaptureLimit - w.capture.Len()
	if remaining <= 0 {
		w.captureTruncated = true
		return
	}
	if len(b) > remaining {
		_, _ = w.capture.Write(b[:remaining])
		w.captureTruncated = true
		return
	}
	_, _ = w.capture.Write(b)
}

// CapturedBody 返回响应内容与是否截断。
// 上游用 gzip 压缩时先解压再返回，保证面板里能看到明文。
func (w *statusWriter) CapturedBody() (string, bool) {
	data := w.capture.Bytes()
	truncated := w.captureTruncated
	if len(data) == 0 {
		return "", truncated
	}
	if strings.Contains(strings.ToLower(w.contentEncoding), "gzip") {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return "", true
		}
		out, readErr := io.ReadAll(io.LimitReader(zr, payloadCaptureLimit+1))
		_ = zr.Close()
		if readErr != nil && len(out) == 0 {
			return "", true
		}
		if len(out) > payloadCaptureLimit {
			out = out[:payloadCaptureLimit]
			truncated = true
		}
		data = out
	}
	return string(data), truncated
}

// Flush 透传给底层 writer，保证 SSE 流式响应不被缓冲。
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 让 http.ResponseController 能拿到底层 writer。
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Hijack 透传给底层 writer，支持协议升级场景。
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("底层 ResponseWriter 不支持 Hijack")
}

// Status 返回记录到的状态码。没有任何输出时按 200 计。
func (w *statusWriter) Status() int {
	if !w.written {
		return http.StatusOK
	}
	return w.status
}

// Bytes 返回写给客户端的响应体字节数。
func (w *statusWriter) Bytes() int64 {
	return w.bytes
}

// Usage 返回本次响应统计到的 token 用量。
// 响应体写完后调用，重复调用返回同一结果。
func (w *statusWriter) Usage() TokenUsage {
	return w.usage.finish()
}

// Streaming 表示本次响应是否为 SSE 流式输出。
func (w *statusWriter) Streaming() bool {
	return strings.Contains(strings.ToLower(w.contentType), "text/event-stream")
}

// FirstTokenMS 返回从请求开始到首个 token 的毫秒数（首字耗时）。
//
// 流式响应取解析到的首个内容帧时刻；没检测到内容帧（如压缩流、错误响应）时
// 退回首个响应体字节到达时刻。没有响应体时返回 0。
func (w *statusWriter) FirstTokenMS() int64 {
	if w.bytes == 0 || w.startedAt.IsZero() {
		return 0
	}
	t := w.usage.firstTokenTime()
	if t.IsZero() {
		t = w.firstWriteAt
	}
	if t.IsZero() {
		return 0
	}
	ms := t.Sub(w.startedAt).Milliseconds()
	if ms < 0 {
		return 0
	}
	return ms
}
