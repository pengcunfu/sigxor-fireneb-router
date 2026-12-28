package tray

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// localListenHost 把 listen 规范成本机可拨号地址（供浏览器 / Dial 使用）。
func localListenHost(listen string) string {
	host := strings.TrimSpace(listen)
	switch {
	case host == "":
		return "127.0.0.1:4169"
	case strings.HasPrefix(host, ":"):
		return "127.0.0.1" + host
	case strings.HasPrefix(host, "0.0.0.0:"):
		return "127.0.0.1:" + strings.TrimPrefix(host, "0.0.0.0:")
	case strings.HasPrefix(host, "[::]:"):
		return "127.0.0.1:" + strings.TrimPrefix(host, "[::]:")
	default:
		return host
	}
}

// DashboardURL 把 listen 地址转成浏览器可打开的面板 URL。
// 0.0.0.0 / :: / 仅端口 都会换成 127.0.0.1，避免浏览器打不开。
func DashboardURL(listen, prefix string) string {
	host := localListenHost(listen)
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	return fmt.Sprintf("http://%s%s", host, prefix)
}

// OpenDashboardWhenReady 等到 listen 可连后再打开面板（用于双击启动，避免抢在 Listen 之前）。
func OpenDashboardWhenReady(listen, prefix string) {
	url := DashboardURL(listen, prefix)
	addr := localListenHost(listen)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			_ = OpenBrowser(url)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// BaseURL 把 listen 地址转成本机可访问的基础地址（无路径），如 http://127.0.0.1:4169。
func BaseURL(listen string) string {
	return "http://" + localListenHost(listen)
}
