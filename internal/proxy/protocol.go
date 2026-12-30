package proxy

import (
	"net/http"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/config"
)

// detectProtocol 根据请求路径与 Anthropic 专有头判断客户端使用的协议。
func detectProtocol(r *http.Request) string {
	p := r.URL.Path
	switch {
	case pathHasPrefix(p, "/v1/messages"), pathHasPrefix(p, "/messages"):
		return config.ProtocolAnthropic
	case pathHasPrefix(p, "/v1/responses"), pathHasPrefix(p, "/responses"):
		return config.ProtocolResponses
	}
	// Claude Code 会给 /v1/models 等非 messages 路径也带上 anthropic-version
	if r.Header.Get("anthropic-version") != "" || r.Header.Get("anthropic-beta") != "" {
		return config.ProtocolAnthropic
	}
	return config.ProtocolChat
}

func pathHasPrefix(p, prefix string) bool {
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

// upstreamPath 计算需要请求的上游路径。
func upstreamPath(protocol, basePath, reqPath string) string {
	if reqPath == "" {
		reqPath = "/"
	}
	if protocol == config.ProtocolAnthropic {
		// 兼容 ANTHROPIC_BASE_URL 不带 /v1 的客户端
		if pathHasPrefix(reqPath, "/messages") {
			reqPath = "/v1" + reqPath
		}
		return joinAnthropicPath(basePath, reqPath)
	}
	return joinOpenAIPath(basePath, reqPath)
}

// joinAnthropicPath 保留客户端完整路径，并与 base path 去重。
// base=/anthropic     + /v1/messages -> /anthropic/v1/messages
// base=/anthropic/v1  + /v1/messages -> /anthropic/v1/messages
func joinAnthropicPath(basePath, reqPath string) string {
	if basePath == "" || basePath == "/" {
		return reqPath
	}
	basePath = strings.TrimSuffix(basePath, "/")

	if strings.HasSuffix(basePath, "/v1") &&
		(reqPath == "/v1" || strings.HasPrefix(reqPath, "/v1/")) {
		reqPath = strings.TrimPrefix(reqPath, "/v1")
	}
	if reqPath == "" {
		reqPath = "/"
	}
	if reqPath == basePath || strings.HasPrefix(reqPath, basePath+"/") {
		reqPath = strings.TrimPrefix(reqPath, basePath)
	}
	if reqPath == "" || reqPath == "/" {
		return basePath
	}
	return basePath + "/" + strings.TrimPrefix(reqPath, "/")
}

// joinOpenAIPath 处理 chat/responses 路径。
// base 为空时保留客户端路径；base 非空时去掉客户端路径的 /v1 前缀再拼接，
// 以适配 Ark 这类 base=/api/coding/v3、实际端点为 /responses 的服务。
func joinOpenAIPath(basePath, reqPath string) string {
	if basePath == "" || basePath == "/" {
		if reqPath == "" {
			return "/"
		}
		return reqPath
	}
	basePath = strings.TrimSuffix(basePath, "/")

	suffix := reqPath
	if suffix == "/v1" {
		suffix = "/"
	} else if strings.HasPrefix(suffix, "/v1/") {
		suffix = strings.TrimPrefix(suffix, "/v1")
	}
	if suffix == "" {
		suffix = "/"
	}
	if suffix == "/" {
		return basePath
	}
	return basePath + "/" + strings.TrimPrefix(suffix, "/")
}
