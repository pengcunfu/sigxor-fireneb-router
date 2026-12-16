package stats

import (
	"slices"
	"strconv"
	"strings"
)

// CallFilter 是调用明细的筛选条件，零值字段表示该维度不限制。
type CallFilter struct {
	// Status 取值：空（全部）、ok（2xx/3xx）、fail（其余）或具体状态码（如 429）。
	Status string
	// Provider / Model / Protocol / Window / KeyName 为精确匹配；
	// Model 以展示名匹配（空模型记为「透传」）。
	Provider string
	Model    string
	Protocol string
	Window   string
	KeyName  string
	// Query 是关键词，不区分大小写，匹配模型、上游、路径、请求 ID、凭证、IP 等文本字段。
	Query string
	// MinLatencyMS 只保留耗时不少于该值的调用；<=0 表示不限制。
	MinLatencyMS int64
}

// Match 判断一条记录是否满足全部筛选条件。
func (f CallFilter) Match(rec *CallRecord) bool {
	if f.Status != "" && !matchStatus(rec.Status, f.Status) {
		return false
	}
	if f.Provider != "" && rec.Provider != f.Provider {
		return false
	}
	if f.Model != "" && modelLabel(rec.Model) != f.Model {
		return false
	}
	if f.Protocol != "" && rec.Protocol != f.Protocol {
		return false
	}
	if f.Window != "" && rec.Window != f.Window {
		return false
	}
	if f.KeyName != "" && rec.KeyName != f.KeyName {
		return false
	}
	if f.MinLatencyMS > 0 && rec.LatencyMS < f.MinLatencyMS {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		if !matchQuery(rec, q) {
			return false
		}
	}
	return true
}

// matchStatus 按 ok / fail / 数字状态码匹配。
func matchStatus(status int, want string) bool {
	w := strings.ToLower(strings.TrimSpace(want))
	switch w {
	case "":
		return true
	case "ok":
		return status >= 200 && status < 400
	case "fail":
		return status < 200 || status >= 400
	}
	code, err := strconv.Atoi(w)
	if err != nil {
		return false
	}
	return status == code
}

// matchQuery 在记录的可读文本字段里做关键词包含匹配。
func matchQuery(rec *CallRecord, lowerQuery string) bool {
	fields := []string{
		rec.Model, rec.Provider, rec.Window, rec.Protocol,
		rec.Method, rec.Path, rec.Upstream,
		rec.ClientIP, rec.KeyName, rec.KeyID, rec.UserAgent, rec.RequestID,
	}
	for _, f := range fields {
		if f != "" && strings.Contains(strings.ToLower(f), lowerQuery) {
			return true
		}
	}
	return false
}

// FilterCalls 返回满足筛选条件的记录。零值筛选条件返回原切片。
func FilterCalls(records []CallRecord, f CallFilter) []CallRecord {
	if f == (CallFilter{}) {
		return records
	}
	out := make([]CallRecord, 0, len(records))
	for i := range records {
		if f.Match(&records[i]) {
			out = append(out, records[i])
		}
	}
	return out
}

// CallFacets 是筛选下拉框可选的取值集合，来自当前时间范围内的全部记录。
type CallFacets struct {
	Providers []string `json:"providers"`
	Models    []string `json:"models"`
	Protocols []string `json:"protocols"`
	Windows   []string `json:"windows"`
	Keys      []string `json:"keys"`
	Statuses  []int    `json:"statuses"`
}

// BuildCallFacets 汇总记录里出现过的厂商、模型、协议、时段、凭证与状态码。
func BuildCallFacets(records []CallRecord) CallFacets {
	providers := map[string]struct{}{}
	models := map[string]struct{}{}
	protocols := map[string]struct{}{}
	windows := map[string]struct{}{}
	keys := map[string]struct{}{}
	statuses := map[int]struct{}{}
	for i := range records {
		r := &records[i]
		if r.Provider != "" {
			providers[r.Provider] = struct{}{}
		}
		if m := modelLabel(r.Model); m != "" {
			models[m] = struct{}{}
		}
		if r.Protocol != "" {
			protocols[r.Protocol] = struct{}{}
		}
		if r.Window != "" {
			windows[r.Window] = struct{}{}
		}
		if r.KeyName != "" {
			keys[r.KeyName] = struct{}{}
		}
		if r.Status != 0 {
			statuses[r.Status] = struct{}{}
		}
	}
	return CallFacets{
		Providers: sortedKeys(providers),
		Models:    sortedKeys(models),
		Protocols: sortedKeys(protocols),
		Windows:   sortedKeys(windows),
		Keys:      sortedKeys(keys),
		Statuses:  sortedIntKeys(statuses),
	}
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func sortedIntKeys(m map[int]struct{}) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
