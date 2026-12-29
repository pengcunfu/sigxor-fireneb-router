package proxy

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fireneb/fireneb-router/internal/config"
)

// modelListCreated 是模型列表里 created 字段使用的固定时间戳（2025-01-01T00:00:00Z）。
//
// 代理并不知道每个上游模型真实的创建时间，给一个稳定值即可；
// 若每次请求都取当前时间，客户端会误以为列表在不断变化。
const modelListCreated = int64(1735689600)

// modelEntry 是模型列表里的一项，字段都来自本地配置。
type modelEntry struct {
	// ID 是客户端填写到请求 model 字段里的名字。
	ID string
	// Provider 是这个名字会被路由到的上游厂商；auto 没有固定厂商。
	Provider string
	// ContextLength 是配置的上下文窗口（tokens），0 表示未配置。
	ContextLength int
}

// supportedModels 汇总客户端通过本代理可以直接请求的全部模型名。
//
// 包含内置的 auto、配置的 auto_model 别名，以及 models 里的每一个键；
// 这些名字才是本代理"支持"的模型。上游自己的模型表不在此列，
// 因为客户端填了也只会被当成未知模型回退到 auto。
//
// 顺序固定为 auto 在前，其余按名称排序，方便客户端和测试稳定比对。
func supportedModels(cfg *config.Config) []modelEntry {
	if cfg == nil {
		return nil
	}
	entries := make([]modelEntry, 0, len(cfg.Models)+2)
	seen := make(map[string]bool, len(cfg.Models)+2)
	addAuto := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		entries = append(entries, modelEntry{ID: name, Provider: "fireneb-router"})
	}
	addAuto(config.DefaultAutoModel)
	addAuto(cfg.AutoModel)

	for _, name := range cfg.ModelNames() {
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		entry := modelEntry{ID: name}
		if route := cfg.Models[name]; route != nil {
			entry.Provider = route.Provider
			entry.ContextLength = cfg.EffectiveContextLength(route)
		}
		entries = append(entries, entry)
	}
	return entries
}

// modelPath 判断请求路径是否指向模型列表，返回模型名（列表请求为空）。
//
// 支持 OpenAI 的 /v1/models 与 /models，以及各自的 /{id} 详情。
func modelPath(p string) (id string, ok bool) {
	p = strings.TrimSuffix(p, "/")
	if p == "/v1/models" || p == "/models" {
		return "", true
	}
	for _, prefix := range []string{"/v1/models/", "/models/"} {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		id = strings.TrimPrefix(p, prefix)
		if id == "" || strings.Contains(id, "/") {
			return "", false
		}
		if unescaped, err := url.PathUnescape(id); err == nil {
			id = unescaped
		}
		return id, true
	}
	return "", false
}

// findModel 按名称查找模型，名称不区分大小写。
func findModel(entries []modelEntry, name string) (modelEntry, bool) {
	for _, entry := range entries {
		if strings.EqualFold(entry.ID, name) {
			return entry, true
		}
	}
	return modelEntry{}, false
}

// tryServeModelList 用本地配置直接响应模型列表请求，返回 true 表示已处理。
//
// 客户端接入本代理后，可用的模型名就是 config.json 里配置的那些，
// 不应该把当前选中上游的模型表透传给客户端：那只会返回上游自己的名字，
// 客户端看不到本代理支持的别名，选中后也不一定能在本代理里正确路由。
func tryServeModelList(w http.ResponseWriter, r *http.Request, cfg *config.Config, protocol string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	id, ok := modelPath(r.URL.Path)
	if !ok {
		return false
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	entries := supportedModels(cfg)

	if id == "" {
		if protocol == config.ProtocolAnthropic {
			writeAnthropicModelList(w, r, entries)
		} else {
			writeOpenAIModelList(w, entries)
		}
		return true
	}

	entry, found := findModel(entries, id)
	if !found {
		msg := "model not found: " + id
		if protocol == config.ProtocolAnthropic {
			writeJSONResponse(w, http.StatusNotFound, map[string]any{
				"type": "error",
				"error": map[string]any{
					"type":    "not_found_error",
					"message": msg,
				},
			})
		} else {
			writeJSONResponse(w, http.StatusNotFound, map[string]any{
				"error": map[string]any{
					"message": msg,
					"type":    "invalid_request_error",
					"code":    "model_not_found",
				},
			})
		}
		return true
	}

	if protocol == config.ProtocolAnthropic {
		writeJSONResponse(w, http.StatusOK, anthropicModelView(entry))
	} else {
		writeJSONResponse(w, http.StatusOK, openAIModelView(entry))
	}
	return true
}

// openAIModelItem 是 OpenAI /v1/models 返回的单条模型。
type openAIModelItem struct {
	ID            string `json:"id"`
	Object        string `json:"object"`
	Created       int64  `json:"created"`
	OwnedBy       string `json:"owned_by"`
	ContextLength int    `json:"context_length,omitempty"`
}

// openAIModelList 是 OpenAI /v1/models 的响应结构。
type openAIModelList struct {
	Object string            `json:"object"`
	Data   []openAIModelItem `json:"data"`
}

func openAIModelView(entry modelEntry) openAIModelItem {
	owner := entry.Provider
	if owner == "" {
		owner = "fireneb-router"
	}
	return openAIModelItem{
		ID:            entry.ID,
		Object:        "model",
		Created:       modelListCreated,
		OwnedBy:       owner,
		ContextLength: entry.ContextLength,
	}
}

func writeOpenAIModelList(w http.ResponseWriter, entries []modelEntry) {
	list := openAIModelList{Object: "list", Data: make([]openAIModelItem, 0, len(entries))}
	for _, entry := range entries {
		list.Data = append(list.Data, openAIModelView(entry))
	}
	writeJSONResponse(w, http.StatusOK, list)
}

// anthropicModelItem 是 Anthropic /v1/models 返回的单条模型。
type anthropicModelItem struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	CreatedAt   string `json:"created_at"`
}

// anthropicModelList 是 Anthropic /v1/models 的响应结构。
type anthropicModelList struct {
	Data    []anthropicModelItem `json:"data"`
	HasMore bool                 `json:"has_more"`
	FirstID *string              `json:"first_id"`
	LastID  *string              `json:"last_id"`
}

func anthropicModelView(entry modelEntry) anthropicModelItem {
	return anthropicModelItem{
		Type:        "model",
		ID:          entry.ID,
		DisplayName: entry.ID,
		CreatedAt:   time.Unix(modelListCreated, 0).UTC().Format(time.RFC3339),
	}
}

func writeAnthropicModelList(w http.ResponseWriter, r *http.Request, entries []modelEntry) {
	page, hasMore := anthropicPage(entries, r.URL.Query())
	list := anthropicModelList{
		Data:    make([]anthropicModelItem, 0, len(page)),
		HasMore: hasMore,
	}
	for _, entry := range page {
		list.Data = append(list.Data, anthropicModelView(entry))
	}
	if len(list.Data) > 0 {
		first := list.Data[0].ID
		last := list.Data[len(list.Data)-1].ID
		list.FirstID = &first
		list.LastID = &last
	}
	writeJSONResponse(w, http.StatusOK, list)
}

// anthropicPage 按 Anthropic 的游标分页参数截取一页。
//
// 未传 limit 时返回全部模型，保证客户端默认能拿到完整列表；
// 传了 limit / after_id / before_id 时按半开区间 [after, before) 截取。
func anthropicPage(entries []modelEntry, q url.Values) ([]modelEntry, bool) {
	start, end := 0, len(entries)
	if after := strings.TrimSpace(q.Get("after_id")); after != "" {
		for i, entry := range entries {
			if strings.EqualFold(entry.ID, after) {
				start = i + 1
				break
			}
		}
	}
	if before := strings.TrimSpace(q.Get("before_id")); before != "" {
		for i, entry := range entries {
			if strings.EqualFold(entry.ID, before) {
				end = i
				break
			}
		}
	}
	if start > end {
		start = end
	}
	page := entries[start:end]

	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		if limit, err := strconv.Atoi(v); err == nil && limit > 0 && len(page) > limit {
			return page[:limit], true
		}
	}
	return page, false
}

// writeJSONResponse 以 JSON 写出响应，保留非 ASCII 字符原样输出。
func writeJSONResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
