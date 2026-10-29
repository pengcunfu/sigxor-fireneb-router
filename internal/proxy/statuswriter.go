package proxy

import (
	"bufio"
	"errors"
	"net"
	"net/http"
)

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

	// usage 从转发出去的响应体里收集 token 用量。
	usage usageScanner
	// contentType / contentEncoding 在写响应头时记下来，用于解析用量。
	contentType     string
	contentEncoding string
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
	w.usage.feed(b)
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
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
