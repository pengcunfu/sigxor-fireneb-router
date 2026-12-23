package web

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// AdminTokenHeader 是面板管理令牌的请求头。
//
// 也接受 Authorization: Bearer <token>，方便用 curl 等工具调试。
const AdminTokenHeader = "X-Admin-Token"

// WithAdminToken 启用面板管理令牌。
//
// 设置后所有 /dashboard/api 数据接口都要求请求携带管理令牌，
// 校验通过后按本机请求处理，因此远程也能修改配置、切换模型、管理凭证。
// 为空时保持原有行为：管理类接口只允许本机请求。
func WithAdminToken(token string) dashOption {
	token = strings.TrimSpace(token)
	return func(o *dashOptions) { o.adminToken = token }
}

// sessionState 返回前端判断是否需要显示登录页所需的会话状态。
func (o *dashOptions) sessionState(r *http.Request) map[string]any {
	required := o.adminToken != ""
	return map[string]any{
		"admin_required": required,
		"admin_ok":       !required || o.adminAuthorized(r),
	}
}

// adminAuthorized 判断请求是否携带了正确的管理令牌。
func (o *dashOptions) adminAuthorized(r *http.Request) bool {
	if o.adminToken == "" {
		return true
	}
	got := requestAdminToken(r)
	if len(got) != len(o.adminToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(o.adminToken)) == 1
}

// requestAdminToken 从请求头读取管理令牌。
func requestAdminToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	if v := strings.TrimSpace(r.Header.Get(AdminTokenHeader)); v != "" {
		return v
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// guardAPI 在配置管理令牌后拦截面板数据接口。
//
// 静态资源必须放行，否则登录页本身都加载不出来；
// session 用于探测登录状态，health 用于探活，stream 只推送空的更新信号，
// 三者都不含业务数据，维持匿名可访问。
func (o *dashOptions) guardAPI(next http.Handler) http.Handler {
	if o.adminToken == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/dashboard/api/") || anonymousAPI(p) {
			next.ServeHTTP(w, r)
			return
		}
		if !o.adminAuthorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "需要管理令牌",
				"code":  "admin_token_required",
			})
			return
		}
		// 已通过管理令牌：标记为本机请求，复用现有的写操作放行规则。
		next.ServeHTTP(w, r.WithContext(WithLocalRequest(r.Context())))
	})
}

// anonymousAPI 返回无需管理令牌即可访问的接口。
func anonymousAPI(path string) bool {
	switch path {
	case "/dashboard/api/session", "/dashboard/api/health", "/dashboard/api/stream", "/dashboard/api/notice":
		return true
	}
	return false
}
