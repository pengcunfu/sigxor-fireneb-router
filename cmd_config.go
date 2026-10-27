package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cmdConfig 处理 config 子命令。
func cmdConfig(cfgPath string, args []string) error {
	if len(args) == 0 {
		printConfigUsage()
		return fmt.Errorf("缺少目标（claude 或 codex）")
	}
	switch args[0] {
	case "claude":
		return cmdConfigClaude(args[1:])
	case "codex":
		return cmdConfigCodex(args[1:])
	case "help", "-h", "--help":
		printConfigUsage()
		return nil
	default:
		printConfigUsage()
		return fmt.Errorf("未知目标: %q（只支持 claude 与 codex）", args[0])
	}
}

// printConfigUsage 打印 config 子命令的用法。
func printConfigUsage() {
	fmt.Print(`ccproxy config —— 查看与修改 Claude Code / Codex 的全局配置

用法:
  ccproxy config claude <动作> [参数]
  ccproxy config codex  <动作> [参数]

动作:
  show              打印配置文件全文
  get   <键>        打印某个键的值
  set   <键> <值>   设置某个键
  unset <键>        删除某个键
  path              打印配置文件路径

键路径用点号分隔:
  claude  env.ANTHROPIC_BASE_URL、permissions.defaultMode、model
  codex   model、model_provider、model_providers.ccproxy.base_url

通用选项:
  --file <路径>     操作指定的配置文件，而不是默认的全局配置

值的写法:
  claude  --json 表示值本身是 JSON 原文，--raw 表示原样写入
  codex   --int / --bool 指定数值类型，--raw 表示原样写入
          不指定时沿用该键原来的类型（整数键不会被写成字符串）
`)
}

// claudeSettingsPath 返回 Claude Code 的全局设置文件路径。
func claudeSettingsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("获取用户目录失败: %w", err)
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

// codexConfigPath 返回 Codex 的主配置路径。
func codexConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("获取用户目录失败: %w", err)
	}
	return filepath.Join(home, ".codex", "config.toml"), nil
}

// cmdConfigClaude 处理 Claude Code 全局配置。
func cmdConfigClaude(args []string) error {
	flags, pos, err := parseFlags(args,
		flagSpec{name: "file", hasArg: true},
		flagSpec{name: "json"},
		flagSpec{name: "raw"},
	)
	if err != nil {
		return err
	}
	path := flags["file"]
	if path == "" {
		if path, err = claudeSettingsPath(); err != nil {
			return err
		}
	}
	if len(pos) == 0 {
		printConfigUsage()
		return fmt.Errorf("缺少动作")
	}

	switch pos[0] {
	case "show":
		return showJSONConfig(path)
	case "path":
		fmt.Println(path)
		return nil
	case "get":
		if len(pos) < 2 {
			return fmt.Errorf("get 需要一个键路径")
		}
		return getJSONConfig(path, pos[1])
	case "set":
		if len(pos) < 3 {
			return fmt.Errorf("set 需要一个键路径和一个值")
		}
		return setJSONConfig(path, pos[1], pos[2], flags)
	case "unset":
		if len(pos) < 2 {
			return fmt.Errorf("unset 需要一个键路径")
		}
		return unsetJSONConfig(path, pos[1])
	default:
		printConfigUsage()
		return fmt.Errorf("未知动作: %q", pos[0])
	}
}

// cmdConfigCodex 处理 Codex 全局配置。
func cmdConfigCodex(args []string) error {
	flags, pos, err := parseFlags(args,
		flagSpec{name: "file", hasArg: true},
		flagSpec{name: "int"},
		flagSpec{name: "bool"},
		flagSpec{name: "raw"},
	)
	if err != nil {
		return err
	}
	path := flags["file"]
	if path == "" {
		if path, err = codexConfigPath(); err != nil {
			return err
		}
	}
	if len(pos) == 0 {
		printConfigUsage()
		return fmt.Errorf("缺少动作")
	}

	mode := "string"
	switch {
	case flags["raw"] == "true":
		mode = "raw"
	case flags["int"] == "true":
		mode = "int"
	case flags["bool"] == "true":
		mode = "bool"
	}

	switch pos[0] {
	case "show":
		return showTOMLConfig(path)
	case "path":
		fmt.Println(path)
		return nil
	case "get":
		if len(pos) < 2 {
			return fmt.Errorf("get 需要一个键路径")
		}
		return getTOMLConfig(path, pos[1])
	case "set":
		if len(pos) < 3 {
			return fmt.Errorf("set 需要一个键路径和一个值")
		}
		return setTOMLConfig(path, pos[1], pos[2], mode)
	case "unset":
		if len(pos) < 2 {
			return fmt.Errorf("unset 需要一个键路径")
		}
		return unsetTOMLConfig(path, pos[1])
	default:
		printConfigUsage()
		return fmt.Errorf("未知动作: %q", pos[0])
	}
}

// showJSONConfig 打印 Claude Code 的配置文件，并列出与上游相关的关键项。
func showJSONConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("配置文件不存在: %s", path)
		}
		return err
	}
	fmt.Printf("# %s\n", path)
	fmt.Println(string(data))

	obj, err := parseJSONObj(data)
	if err != nil {
		return nil // 原文已经打印出来了
	}
	keys := []string{"model", "env.ANTHROPIC_BASE_URL", "env.ANTHROPIC_MODEL", "env.ANTHROPIC_AUTH_TOKEN"}
	var lines []string
	for _, k := range keys {
		parts, err := splitKeyPath(k)
		if err != nil {
			continue
		}
		raw, ok := obj.get(parts)
		if !ok {
			continue
		}
		lines = append(lines, fmt.Sprintf("  %-28s = %s", k, string(raw)))
	}
	if len(lines) > 0 {
		fmt.Println("\n# 关键项")
		fmt.Println(strings.Join(lines, "\n"))
	}
	return nil
}

// getJSONConfig 打印 JSON 配置里某个键的值。
func getJSONConfig(path, key string) error {
	parts, err := splitKeyPath(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("配置文件不存在: %s", path)
		}
		return err
	}
	obj, err := parseJSONObj(data)
	if err != nil {
		return fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	raw, ok := obj.get(parts)
	if !ok {
		return fmt.Errorf("键不存在: %s", key)
	}
	fmt.Println(string(raw))
	return nil
}

// setJSONConfig 设置 JSON 配置里某个键的值。
func setJSONConfig(path, key, value string, flags map[string]string) error {
	parts, err := splitKeyPath(key)
	if err != nil {
		return err
	}
	mode := "string"
	switch {
	case flags["raw"] == "true":
		mode = "raw"
	case flags["json"] == "true":
		mode = "json"
	}
	raw, err := formatJSONValue(value, mode)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		data = []byte("{}")
	}
	obj, err := parseJSONObj(data)
	if err != nil {
		return fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	if err := obj.setPath(parts, raw); err != nil {
		return err
	}
	out, err := obj.marshal()
	if err != nil {
		return err
	}
	out = append(out, '\n')

	backup, err := backupFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := writeFileAtomic(path, out); err != nil {
		return err
	}
	fmt.Printf("已设置 %s = %s\n", key, string(raw))
	if backup != "" {
		fmt.Printf("原文件已备份: %s\n", backup)
	}
	return nil
}

// unsetJSONConfig 删除 JSON 配置里某个键。
func unsetJSONConfig(path, key string) error {
	parts, err := splitKeyPath(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("配置文件不存在: %s", path)
		}
		return err
	}
	obj, err := parseJSONObj(data)
	if err != nil {
		return fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	if !obj.removePath(parts) {
		return fmt.Errorf("键不存在: %s", key)
	}
	out, err := obj.marshal()
	if err != nil {
		return err
	}
	out = append(out, '\n')

	backup, err := backupFile(path)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(path, out); err != nil {
		return err
	}
	fmt.Printf("已删除 %s\n", key)
	fmt.Printf("原文件已备份: %s\n", backup)
	return nil
}

// showTOMLConfig 打印 Codex 的配置文件，并列出关键项。
func showTOMLConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("配置文件不存在: %s", path)
		}
		return err
	}
	fmt.Printf("# %s\n", path)
	fmt.Println(string(data))

	doc := &tomlDoc{lines: splitLines(string(data))}
	keys := []string{"model", "model_provider", "model_providers.ccproxy.base_url", "model_providers.ccproxy.wire_api"}
	var lines []string
	for _, k := range keys {
		parts, err := splitKeyPath(k)
		if err != nil {
			continue
		}
		v, ok, err := getTOMLValue(doc, parts)
		if err != nil || !ok {
			continue
		}
		lines = append(lines, fmt.Sprintf("  %-32s = %s", k, v))
	}
	if len(lines) > 0 {
		fmt.Println("\n# 关键项")
		fmt.Println(strings.Join(lines, "\n"))
	}
	return nil
}

// getTOMLConfig 打印 TOML 配置里某个键的值。
func getTOMLConfig(path, key string) error {
	parts, err := splitKeyPath(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("配置文件不存在: %s", path)
		}
		return err
	}
	doc := &tomlDoc{lines: splitLines(string(data))}
	v, ok, err := getTOMLValue(doc, parts)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("键不存在: %s", key)
	}
	fmt.Println(v)
	return nil
}

// setTOMLConfig 设置 TOML 配置里某个键的值。
func setTOMLConfig(path, key, value, mode string) error {
	parts, err := splitKeyPath(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		data = []byte{}
	}
	doc := &tomlDoc{lines: splitLines(string(data))}
	if err := setTOMLValue(doc, parts, value, mode); err != nil {
		return err
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}

	backup, err := backupFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := writeFileAtomic(path, []byte(out)); err != nil {
		return err
	}
	fmt.Printf("已设置 %s = %s\n", key, value)
	if backup != "" {
		fmt.Printf("原文件已备份: %s\n", backup)
	}
	return nil
}

// unsetTOMLConfig 删除 TOML 配置里某个键或整段。
func unsetTOMLConfig(path, key string) error {
	parts, err := splitKeyPath(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("配置文件不存在: %s", path)
		}
		return err
	}
	doc := &tomlDoc{lines: splitLines(string(data))}
	removed, err := unsetTOMLValue(doc, parts)
	if err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("键不存在: %s", key)
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}

	backup, err := backupFile(path)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(path, []byte(out)); err != nil {
		return err
	}
	fmt.Printf("已删除 %s\n", key)
	fmt.Printf("原文件已备份: %s\n", backup)
	return nil
}

// splitLines 把文本拆成行，兼容 CRLF。
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(s, "\n")
}

// jsonValuePreview 把 JSON 值缩成一行文本，用于展示。
func jsonValuePreview(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}
