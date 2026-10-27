package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// dashboardPrefix 是统计面板在代理上的挂载前缀。
const dashboardPrefix = "/_ccproxy/"

//go:embed web/index.html
var webFS embed.FS

// isDashboardPath 判断请求是否属于统计面板。
func isDashboardPath(path string) bool {
	return path == strings.TrimSuffix(dashboardPrefix, "/") || strings.HasPrefix(path, dashboardPrefix)
}

// newDashboardHandler 返回统计面板的 HTTP handler。
//
// statsPath 是调用记录文件路径，面板每次请求都重新读盘，
// 所以代理运行中产生的记录能立刻看到。
func newDashboardHandler(statsPath string) (http.Handler, error) {
	page, err := webFS.ReadFile("web/index.html")
	if err != nil {
		return nil, fmt.Errorf("读取面板页面失败: %w", err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /_ccproxy/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /_ccproxy/api/stats", func(w http.ResponseWriter, r *http.Request) {
		records, err := ReadCallRecords(statsPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		since, err := parseSince(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		records = filterSince(records, since)
		top := queryInt(r, "top", 20)
		st := aggregateStats(records, queryInt(r, "recent", 50))
		if top > 0 {
			st.ByProvider = limitBuckets(st.ByProvider, top)
			st.ByModel = limitBuckets(st.ByModel, top)
			st.ByProtocol = limitBuckets(st.ByProtocol, top)
			st.ByStatus = limitBuckets(st.ByStatus, top)
			st.ByWindow = limitBuckets(st.ByWindow, top)
		}
		writeJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("GET /_ccproxy/api/calls", func(w http.ResponseWriter, r *http.Request) {
		records, err := ReadCallRecords(statsPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		since, err := parseSince(r.URL.Query().Get("since"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		records = filterSince(records, since)
		writeJSON(w, http.StatusOK, recentCalls(records, queryInt(r, "limit", 100)))
	})

	mux.HandleFunc("GET /_ccproxy/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	})

	return mux, nil
}

// limitBuckets 把分组结果截断到前 n 个。
func limitBuckets(b []StatsBucket, n int) []StatsBucket {
	if n > 0 && len(b) > n {
		return b[:n]
	}
	return b
}

// writeJSON 输出 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// queryInt 读取整数查询参数，缺省或非法时返回 def。
func queryInt(r *http.Request, name string, def int) int {
	s := strings.TrimSpace(r.URL.Query().Get(name))
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
