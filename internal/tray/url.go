package tray

import (
	"fmt"
	"strings"
)

// DashboardURL 把 listen 地址转成浏览器可打开的面板 URL。
// 0.0.0.0 / :: / 仅端口 都会换成 127.0.0.1，避免浏览器打不开。
func DashboardURL(listen, prefix string) string {
	host := strings.TrimSpace(listen)
	switch {
	case host == "":
		host = "127.0.0.1:4169"
	case strings.HasPrefix(host, ":"):
		host = "127.0.0.1" + host
	case strings.HasPrefix(host, "0.0.0.0:"):
		host = "127.0.0.1:" + strings.TrimPrefix(host, "0.0.0.0:")
	case strings.HasPrefix(host, "[::]:"):
		host = "127.0.0.1:" + strings.TrimPrefix(host, "[::]:")
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	return fmt.Sprintf("http://%s%s", host, prefix)
}
