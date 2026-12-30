// Package agentcfg 负责定位并按原文读写 Claude Code / Codex 的全局配置文件。
//
// 面板只做纯文本编辑：读取时原样返回，写入时校验 JSON、备份原文件再原子替换，
// 不解析、不重排用户的配置内容。
package agentcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/confedit"
)

// File 描述一个可编辑的全局配置文件。
type File struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Path     string `json:"path"`
	Language string `json:"language"` // json / toml，前端据此决定校验与格式化
	Exists   bool   `json:"exists"`
	Size     int64  `json:"size"`
}

// Target 是一组归属同一个客户端的配置文件。
type Target struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Files []File `json:"files"`
}

// Snapshot 是读取到的文件内容。
type Snapshot struct {
	File
	Content  string    `json:"content"`
	Modified time.Time `json:"modified"`
}

// WriteResult 是一次写入的结果。
type WriteResult struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Backup    string `json:"backup,omitempty"`
	Unchanged bool   `json:"unchanged,omitempty"`
}

// Targets 返回当前用户的 Claude Code / Codex 配置目标。
func Targets() ([]Target, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("获取用户目录失败: %w", err)
	}
	return TargetsFor(home), nil
}

// TargetsFor 以 home 为用户目录构造配置目标，便于测试与复用。
func TargetsFor(home string) []Target {
	return []Target{
		{
			ID:   "claude",
			Name: "Claude Code",
			Files: []File{{
				ID:       "settings",
				Label:    "settings.json",
				Path:     filepath.Join(home, ".claude", "settings.json"),
				Language: "json",
			}},
		},
		{
			ID:   "codex",
			Name: "Codex",
			Files: []File{
				{
					ID:       "config",
					Label:    "config.toml",
					Path:     filepath.Join(home, ".codex", "config.toml"),
					Language: "toml",
				},
				{
					ID:       "models",
					Label:    "models.json",
					Path:     filepath.Join(home, ".codex", "models.json"),
					Language: "json",
				},
			},
		},
		{
			ID:   "opencode",
			Name: "OpenCode",
			Files: []File{{
				ID:       "config",
				Label:    "opencode.json",
				Path:     filepath.Join(home, ".config", "opencode", "opencode.json"),
				Language: "json",
			}},
		},
		{
			ID:   "pi",
			Name: "Pi",
			Files: []File{
				{
					ID:       "models",
					Label:    "models.json",
					Path:     filepath.Join(home, ".pi", "agent", "models.json"),
					Language: "json",
				},
				{
					ID:       "settings",
					Label:    "settings.json",
					Path:     filepath.Join(home, ".pi", "agent", "settings.json"),
					Language: "json",
				},
			},
		},
		{
			ID:   "dsh",
			Name: "DeepSeek Harness",
			Files: []File{
				{
					ID:       "patch",
					Label:    "cordis.patch.yml",
					Path:     filepath.Join(home, ".dsh", "cordis.patch.yml"),
					Language: "yaml",
				},
				{
					ID:       "credentials",
					Label:    ".credentials.yaml",
					Path:     filepath.Join(home, ".dsh", ".credentials.yaml"),
					Language: "yaml",
				},
			},
		},
	}
}

// Lookup 在目标列表里查找一个配置文件。
func Lookup(targets []Target, targetID, fileID string) (File, error) {
	for _, t := range targets {
		if t.ID != targetID {
			continue
		}
		for _, f := range t.Files {
			if f.ID == fileID {
				f = withStat(f)
				return f, nil
			}
		}
		return File{}, fmt.Errorf("目标 %s 下没有配置文件 %s", targetID, fileID)
	}
	return File{}, fmt.Errorf("未知配置目标: %s", targetID)
}

// StatAll 补全目标列表里每个文件的存在性与大小。
func StatAll(targets []Target) []Target {
	for i := range targets {
		for j := range targets[i].Files {
			targets[i].Files[j] = withStat(targets[i].Files[j])
		}
	}
	return targets
}

// withStat 读取文件状态；文件不存在或无法访问时按不存在处理。
func withStat(f File) File {
	info, err := os.Stat(f.Path)
	if err != nil {
		f.Exists, f.Size = false, 0
		return f
	}
	f.Exists = true
	f.Size = info.Size()
	return f
}

// Read 读取配置文件全文。文件不存在时返回 exists=false 的空快照，方便前端创建。
func Read(f File) (Snapshot, error) {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		if os.IsNotExist(err) {
			f.Exists, f.Size = false, 0
			return Snapshot{File: f, Content: ""}, nil
		}
		return Snapshot{}, fmt.Errorf("读取 %s 失败: %w", f.Path, err)
	}
	f.Exists = true
	f.Size = int64(len(data))
	return Snapshot{File: f, Content: string(data), Modified: fileModTime(f.Path)}, nil
}

// Write 把 content 写回配置文件。
//
// 已存在的文件先备份为 <path>.bak-<时间戳>；JSON 文件写入前校验语法，
// 避免一次手滑让客户端起不来。内容与磁盘一致时不写盘也不备份。
func Write(f File, content string) (WriteResult, error) {
	old, err := os.ReadFile(f.Path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return WriteResult{}, fmt.Errorf("读取 %s 失败: %w", f.Path, err)
	}

	out := applyLineEndings(old, content)
	if exists && bytes.Equal(old, out) {
		return WriteResult{Path: f.Path, Size: int64(len(old)), Unchanged: true}, nil
	}
	if err := validate(f, content); err != nil {
		return WriteResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		return WriteResult{}, fmt.Errorf("创建目录失败: %w", err)
	}

	backup := ""
	if exists {
		backup, err = confedit.BackupFile(f.Path)
		if err != nil {
			return WriteResult{}, fmt.Errorf("备份原文件失败: %w", err)
		}
	}
	if err := confedit.WriteFileAtomic(f.Path, out); err != nil {
		return WriteResult{}, fmt.Errorf("写入 %s 失败: %w", f.Path, err)
	}
	return WriteResult{Path: f.Path, Size: int64(len(out)), Backup: backup}, nil
}

// validate 按文件扩展名校验内容。TOML 没有可靠的内置解析器，只做 JSON 校验。
func validate(f File, content string) error {
	if f.Language == "json" || strings.HasSuffix(strings.ToLower(f.Path), ".json") {
		var v any
		if err := json.Unmarshal([]byte(content), &v); err != nil {
			return jsonSyntaxError(content, err)
		}
	}
	return nil
}

// jsonSyntaxError 把 encoding/json 的字节偏移转成行列号，方便在编辑器里定位。
func jsonSyntaxError(content string, err error) error {
	var se *json.SyntaxError
	if errors.As(err, &se) && se.Offset > 0 {
		line, col := lineCol(content, se.Offset)
		return fmt.Errorf("JSON 格式错误（第 %d 行第 %d 列）: %s", line, col, se.Error())
	}
	return fmt.Errorf("JSON 格式错误: %s", err.Error())
}

// lineCol 把 1-based 字节偏移换算成 1-based 行列号。
func lineCol(content string, offset int64) (line, col int) {
	line, col = 1, 1
	for i, r := range content {
		if int64(i) >= offset-1 {
			break
		}
		if r == '\n' {
			line++
			col = 1
			continue
		}
		col++
	}
	return line, col
}

// applyLineEndings 沿用原文件的换行风格，编辑器统一按 \n 回传也不会整篇变成一种换行。
func applyLineEndings(old []byte, content string) []byte {
	if !bytes.Contains(old, []byte("\r\n")) {
		return []byte(content)
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	return []byte(strings.ReplaceAll(content, "\n", "\r\n"))
}

// fileModTime 返回文件修改时间，读不到时为零值。
func fileModTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}
