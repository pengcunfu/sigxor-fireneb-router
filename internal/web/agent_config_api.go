package web

import (
	"encoding/json"
	"io"
	"net/http"

	"ccproxy/internal/agentcfg"
)

// maxAgentConfigBytes 是单次保存的请求体上限。models.json 可能很大，留足余量。
const maxAgentConfigBytes = 16 << 20

// registerAgentConfigRoutes 注册 Claude Code / Codex 配置文件读写接口。
//
// 这些文件里通常带 API Key / token，读写都只允许本机请求，
// 避免把面板开到局域网后顺手把密钥读走。
func registerAgentConfigRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /dashboard/api/agent-configs", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机查看配置文件"})
			return
		}
		targets, err := agentcfg.Targets()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"targets": agentcfg.StatAll(targets)})
	})

	mux.HandleFunc("GET /dashboard/api/agent-configs/{target}/{file}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机查看配置文件"})
			return
		}
		f, err := lookupAgentFile(r)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		snap, err := agentcfg.Read(f)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, snap)
	})

	mux.HandleFunc("PUT /dashboard/api/agent-configs/{target}/{file}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改配置文件"})
			return
		}
		f, err := lookupAgentFile(r)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		var body struct {
			Content string `json:"content"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, maxAgentConfigBytes))
		if err := dec.Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体不是合法 JSON: " + err.Error()})
			return
		}
		res, err := agentcfg.Write(f, body.Content)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"path":      res.Path,
			"size":      res.Size,
			"backup":    res.Backup,
			"unchanged": res.Unchanged,
		})
	})
}

// lookupAgentFile 从路径参数解析目标与文件，并确认文件确实在预设清单里，
// 防止通过构造 target/file 读到任意路径。
func lookupAgentFile(r *http.Request) (agentcfg.File, error) {
	targets, err := agentcfg.Targets()
	if err != nil {
		return agentcfg.File{}, err
	}
	return agentcfg.Lookup(targets, r.PathValue("target"), r.PathValue("file"))
}
