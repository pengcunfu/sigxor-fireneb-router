package web

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/pengcunfu/sigxor-router/internal/agentcfg"
)

// maxAgentConfigBytes 是单次保存的请求体上限。models.json 可能很大，留足余量。
const maxAgentConfigBytes = 16 << 20

// registerAgentConfigRoutes 注册 Claude Code / Codex 配置文件读写与一键接入接口。
//
// 这些文件里通常带 API Key / token，读写都只允许本机请求，
// 避免把面板开到局域网后顺手把密钥读走。
func registerAgentConfigRoutes(mux *http.ServeMux, o *dashOptions) {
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

	// GET /dashboard/api/agent-setup/claude 查询是否已接入本代理、能否还原。
	mux.HandleFunc("GET /dashboard/api/agent-setup/{target}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机查看接入状态"})
			return
		}
		st, err := agentcfg.GetSetupStatus(r.PathValue("target"), o.setupOptions())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	// POST /dashboard/api/agent-setup/claude/apply 一键接入，首次接入前保存原配置快照。
	mux.HandleFunc("POST /dashboard/api/agent-setup/{target}/apply", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改配置"})
			return
		}
		target := r.PathValue("target")
		opts := o.setupOptions()
		// 鉴权开启后，一键接入要写入真实凭证，不能再沿用占位 token。
		if o.keys != nil {
			token, err := o.keys.EnsureLocalToken()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "准备访问凭证失败: " + err.Error()})
				return
			}
			opts.Token = token
		}
		res, err := agentcfg.ApplySetup(target, opts)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"changed":  res.Changed,
			"snapshot": res.Snapshot,
			"status":   mustSetupStatus(target, o),
		})
	})

	// POST /dashboard/api/agent-setup/claude/restore 还原接入前的配置。
	mux.HandleFunc("POST /dashboard/api/agent-setup/{target}/restore", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "只允许本机修改配置"})
			return
		}
		target := r.PathValue("target")
		res, err := agentcfg.RestoreSetup(target, o.setupOptions())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"changed": res.Changed,
			"status":  mustSetupStatus(target, o),
		})
	})
}

// setupOptions 把当前配置里的监听地址、自动模型名与上下文窗口转成接入参数。
func (o *dashOptions) setupOptions() agentcfg.SetupOptions {
	opts := agentcfg.SetupOptions{}
	if cfg := o.currentConfig(); cfg != nil {
		opts.Listen = cfg.Listen
		opts.AutoModel = cfg.AutoModel
		opts.ContextLength = cfg.ClaudeContextLength()
	}
	return opts
}

// mustSetupStatus 在动作成功后读取最新状态，失败时返回零值给前端兜底。
func mustSetupStatus(target string, o *dashOptions) agentcfg.SetupStatus {
	st, err := agentcfg.GetSetupStatus(target, o.setupOptions())
	if err != nil {
		return agentcfg.SetupStatus{Target: target}
	}
	return st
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
