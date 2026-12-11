package proxy

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// maxAuditUserAgent 是审计日志里 User-Agent 的最大保留长度（字符）。
const maxAuditUserAgent = 160

// auditEvent 汇总一次请求在审计日志里需要的全部字段。
//
// 日志只记代理自己看到的信息，不记录请求体、响应体和任何密钥明文；
// 凭证只记 ID 与名称，客户端身份以 IP + User-Agent 为准。
type auditEvent struct {
	ID       string
	ClientIP string
	PeerIP   string
	KeyID    string
	KeyName  string
	Provider string
	Window   string
	Protocol string
	Model    string
	Reason   string
}

// line 把审计字段拼成一行稳定的 key=value 文本。
// 时间为 Logger.Printf 统一加的本地时间，便于和启动日志对齐。
func (e *auditEvent) line(r *http.Request, sw *statusWriter, start time.Time, rt *chosenRoute) string {
	upstream := "-"
	if rt != nil {
		if u := rt.upstreamURL(); u != "" {
			upstream = u
		}
	}
	usage := sw.Usage()

	var b strings.Builder
	fmt.Fprintf(&b, "审计 id=%s client=%s", dash(e.ID), dash(e.ClientIP))
	if e.PeerIP != "" && e.PeerIP != e.ClientIP {
		fmt.Fprintf(&b, " peer=%s", e.PeerIP)
	}
	fmt.Fprintf(&b, " key_id=%s key_name=%q", dash(e.KeyID), e.KeyName)
	fmt.Fprintf(&b, " method=%s path=%s proto=%s", dash(r.Method), dash(r.URL.Path), dash(e.Protocol))
	fmt.Fprintf(&b, " provider=%s window=%s model=%s upstream=%s",
		dash(e.Provider), dash(e.Window), dash(e.Model), upstream)
	fmt.Fprintf(&b, " status=%d latency=%dms bytes=%d",
		sw.Status(), time.Since(start).Milliseconds(), sw.Bytes())
	fmt.Fprintf(&b, " tokens=%d/%d cache=%d/%d",
		usage.Input, usage.Output, usage.CacheRead, usage.CacheWrite)
	fmt.Fprintf(&b, " ua=%q", truncateUserAgent(r.UserAgent()))
	if e.Reason != "" {
		fmt.Fprintf(&b, " reason=%s", e.Reason)
	}
	return b.String()
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// truncateUserAgent 截断过长的 User-Agent，避免单行日志被异常客户端撑大。
func truncateUserAgent(ua string) string {
	ua = strings.TrimSpace(ua)
	if utf8.RuneCountInString(ua) <= maxAuditUserAgent {
		return ua
	}
	runes := []rune(ua)
	return string(runes[:maxAuditUserAgent]) + "…"
}

// truncatePayload 在极端情况下（超过 64 MB）保留请求体开头和结尾。
// Claude Code 的会话越长，最新一轮消息越靠后，只留开头会看不到本次提问，
// 所以超限时保留前一半和后一半，中间用标记代替。
func truncatePayload(body []byte) (string, bool) {
	return truncatePayloadTo(body, payloadCaptureLimit)
}

func truncatePayloadTo(body []byte, limit int) (string, bool) {
	if len(body) == 0 {
		return "", false
	}
	if len(body) <= limit {
		return string(body), false
	}
	half := limit / 2
	head := strings.ToValidUTF8(string(body[:half]), "")
	tail := strings.ToValidUTF8(string(body[len(body)-half:]), "")
	return head + "\n\n...（中间内容已截断）...\n\n" + tail, true
}

// requestClient 返回客户端 IP 与直连对端 IP。
//
// 部署在 Nginx / Cloudflare Pages Function 后面时，真实客户端在
// X-Forwarded-For 或 X-Real-IP 里；两者都没有时退回 RemoteAddr。
// peer 单独保留，便于审计时区分「真实来源」和「最后一跳代理」。
func requestClient(r *http.Request) (client, peer string) {
	peer = strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	client = peer

	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if first = strings.TrimSpace(first); first != "" {
			return first, peer
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri, peer
	}
	return client, peer
}

var reqIDFallback atomic.Uint64

// newRequestID 生成 8 位十六进制请求 ID，用于关联开始与完成两条日志。
// 随机源不可用时退回进程内自增序号。
func newRequestID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return strconv.FormatUint(reqIDFallback.Add(1), 36)
}

// isHelloProbe 判断是否为 Anthropic 客户端的连接预热探测。
//
// Claude Code 在配置 ANTHROPIC_BASE_URL 后会发 HEAD /api/hello，
// 用于确认网关可达。它不属于模型调用，不应转发上游或写入统计。
func isHelloProbe(r *http.Request) bool {
	if r.Method != http.MethodHead && r.Method != http.MethodGet {
		return false
	}
	return strings.TrimSuffix(r.URL.Path, "/") == "/api/hello"
}

// serveHelloProbe 在本地回应连接探测，避免把探活请求打到上游。
func serveHelloProbe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.WriteString(w, `{"ok":true}`)
}
