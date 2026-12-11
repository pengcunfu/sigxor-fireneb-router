package web

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// WithStaticFS 注入面板前端构建产物（Vite dist 的根目录）。
//
// 注入后 /dashboard/ 直接提供真实面板，Web 版可直接在浏览器打开；
// 未注入时沿用内置提示页（桌面版通过 Wails AssetServer 加载前端）。
func WithStaticFS(fsys fs.FS) dashOption {
	return func(o *dashOptions) { o.static = fsys }
}

// serveDashboard 提供面板页面与静态资源。
//
// 未实现的 /dashboard/api/* 必须返回 JSON 404，不能回落到 index.html，
// 否则前端 JSON 解析会拿到 HTML。
func (o *dashOptions) serveDashboard(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/dashboard/api/") {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "接口不存在"})
		return
	}
	if o.static == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(o.page)
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, Prefix) // "assets/app.js" 或 ""
	if rel == "" || strings.HasSuffix(rel, "/") {
		rel += "index.html"
	}
	// 规范化路径，挡掉 ../ 之类越界读取。
	rel = path.Clean("/" + rel)[1:]
	if rel == "" || rel == "." {
		rel = "index.html"
	}

	data, name, err := readStatic(o.static, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", contentTypeFor(name))
	if strings.HasPrefix(name, "assets/") {
		// Vite 产物文件名带内容哈希，可以长期缓存。
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// readStatic 读取静态文件；只有无扩展名的路径才回退到 index.html。
func readStatic(fsys fs.FS, rel string) ([]byte, string, error) {
	if !fs.ValidPath(rel) {
		return nil, "", fs.ErrNotExist
	}
	data, err := fs.ReadFile(fsys, rel)
	if err == nil {
		return data, rel, nil
	}
	// 面板没有前端 history 路由，刷新始终落在 /dashboard/；
	// 其余未知路径仅在无扩展名时视为前端路由，回退首页。
	if path.Ext(rel) == "" {
		if data, err := fs.ReadFile(fsys, "index.html"); err == nil {
			return data, "index.html", nil
		}
	}
	return nil, "", err
}

// contentTypeFor 按扩展名返回 Content-Type。
//
// 显式列出前端产物会用到的类型，避免 Windows 注册表把 .js 映射成 text/plain
// （那样浏览器会拒绝执行模块脚本）。
func contentTypeFor(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
