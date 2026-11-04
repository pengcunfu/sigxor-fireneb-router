package confedit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ==================== 保序 JSON 编辑器 ====================

// JSONObj 是保持插入顺序的 JSON 对象。
//
// 用 map[string]json.RawMessage 会让 json.Marshal 按 key 排序输出，
// 把用户配置里原有的字段顺序打乱。这里保留原始顺序，
// 改一个键时其余键原样写回。
type JSONObj struct {
	keys   []string
	values map[string]json.RawMessage
}

// ParseJSONObj 解析一个 JSON 对象，保留键的原始顺序。
func ParseJSONObj(data []byte) (*JSONObj, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("内容不是 JSON 对象")
	}

	obj := &JSONObj{values: map[string]json.RawMessage{}}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("JSON 对象的键必须是字符串")
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		obj.set(key, raw)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return obj, nil
}

// set 写入一个键。键已存在时保留原来的位置。
func (o *JSONObj) set(key string, raw json.RawMessage) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = raw
}

// remove 删除一个键，返回是否删掉了。
func (o *JSONObj) remove(key string) bool {
	if _, ok := o.values[key]; !ok {
		return false
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
	return true
}

// Get 按路径取值。中间层不是对象时返回 false。
func (o *JSONObj) Get(path []string) (json.RawMessage, bool) {
	if len(path) == 0 {
		return nil, false
	}
	raw, ok := o.values[path[0]]
	if !ok {
		return nil, false
	}
	if len(path) == 1 {
		return raw, true
	}
	sub, err := ParseJSONObj(raw)
	if err != nil {
		return nil, false
	}
	return sub.Get(path[1:])
}

// SetPath 按路径写值。路径上的中间对象不存在时自动创建。
func (o *JSONObj) SetPath(path []string, raw json.RawMessage) error {
	if len(path) == 0 {
		return fmt.Errorf("键路径为空")
	}
	if len(path) == 1 {
		o.set(path[0], raw)
		return nil
	}
	child, ok := o.values[path[0]]
	if !ok {
		child = json.RawMessage("{}")
	}
	sub, err := ParseJSONObj(child)
	if err != nil {
		return fmt.Errorf("%s 不是对象，无法在其下设置 %s", path[0], strings.Join(path[1:], "."))
	}
	if err := sub.SetPath(path[1:], raw); err != nil {
		return err
	}
	out, err := sub.Marshal()
	if err != nil {
		return err
	}
	o.set(path[0], out)
	return nil
}

// RemovePath 按路径删值。返回是否删掉了。
func (o *JSONObj) RemovePath(path []string) bool {
	if len(path) == 0 {
		return false
	}
	if len(path) == 1 {
		return o.remove(path[0])
	}
	child, ok := o.values[path[0]]
	if !ok {
		return false
	}
	sub, err := ParseJSONObj(child)
	if err != nil {
		return false
	}
	if !sub.RemovePath(path[1:]) {
		return false
	}
	out, err := sub.Marshal()
	if err != nil {
		return false
	}
	o.set(path[0], out)
	return true
}

// Marshal 按键的原始顺序输出 JSON，缩进 2 空格。
func (o *JSONObj) Marshal() ([]byte, error) {
	return o.marshalIndent("", "  ")
}

// marshalIndent 按键的原始顺序输出 JSON。prefix 用于嵌套时的行首缩进。
//
// 嵌套对象的键序来自原始字节（json.Indent 不改变值的顺序），
// 所以只有被显式改过的顶层键会重新排列。
func (o *JSONObj) marshalIndent(prefix, indent string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	inner := prefix + indent
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
		buf.WriteString(inner)
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteString(": ")

		raw := o.values[k]
		var v bytes.Buffer
		if err := json.Indent(&v, raw, inner, indent); err != nil {
			v.Reset()
			v.Write(raw)
		}
		buf.Write(v.Bytes())
	}
	if len(o.keys) > 0 {
		buf.WriteByte('\n')
		buf.WriteString(prefix)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// FormatJSONValue 按写入模式生成 JSON 值。
//
// mode 为 string（默认，写成 JSON 字符串）、json（值本身是 JSON 原文）、raw（原样写入）。
func FormatJSONValue(value, mode string) (json.RawMessage, error) {
	switch mode {
	case "raw":
		return json.RawMessage(value), nil
	case "json":
		if !json.Valid([]byte(value)) {
			return nil, fmt.Errorf("不是合法 JSON: %q", value)
		}
		return json.RawMessage(value), nil
	default:
		b, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(b), nil
	}
}

// ==================== TOML 行级编辑器 ====================

// TOMLDoc 是按行保留原文的 TOML 文档。
//
// 只改目标行，注释、空行、格式全部原样写回。
type TOMLDoc struct {
	// Lines 是文档的每一行原文，改完直接 join 回文件。
	Lines []string
}

// NewTOMLDoc 把文件内容按行拆成可编辑的文档，兼容 CRLF。
func NewTOMLDoc(text string) *TOMLDoc {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return &TOMLDoc{Lines: strings.Split(text, "\n")}
}

// tomlSection 描述一个段。顶层段的 name 为空串。
type tomlSection struct {
	name     string
	header   int               // 段头行号，顶层为 -1
	keys     map[string]int    // 键 → 行号
	values   map[string]string // 键 → 原始值
	literals map[string]string // 键 → 原始键字面量（保留引号风格）
	order    []string          // 键的原始顺序
}

// parseTOML 解析文档，列出所有段。
//
// 只支持本项目实际用到的语法：顶层裸键、[section]（含点号段名与引号段名）、
// 段内 key = value、# 注释。遇到不支持的语法会报错，避免静默改坏文件。
func parseTOML(lines []string) ([]*tomlSection, error) {
	top := &tomlSection{
		name:     "",
		header:   -1,
		keys:     map[string]int{},
		values:   map[string]string{},
		literals: map[string]string{},
	}
	sections := []*tomlSection{top}
	cur := top

	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if strings.HasPrefix(line, "[[") {
				return nil, fmt.Errorf("第 %d 行使用了数组表 [[...]]，暂不支持", i+1)
			}
			end := strings.Index(line, "]")
			if end < 0 {
				return nil, fmt.Errorf("第 %d 行的段名不完整: %s", i+1, line)
			}
			name, err := parseTOMLSectionName(line[1:end])
			if err != nil {
				return nil, fmt.Errorf("第 %d 行: %w", i+1, err)
			}
			cur = &tomlSection{
				name:     name,
				header:   i,
				keys:     map[string]int{},
				values:   map[string]string{},
				literals: map[string]string{},
			}
			sections = append(sections, cur)
			continue
		}
		key, value, ok := splitTOMLLine(line)
		if !ok {
			return nil, fmt.Errorf("第 %d 行无法解析: %s", i+1, line)
		}
		name := tomlKeyName(key)
		if _, dup := cur.keys[name]; !dup {
			cur.order = append(cur.order, name)
		}
		cur.keys[name] = i
		cur.values[name] = value
		cur.literals[name] = strings.TrimSpace(key)
	}
	return sections, nil
}

// findSection 按名字找段，找不到返回 nil。
func findSection(sections []*tomlSection, name string) *tomlSection {
	for _, s := range sections {
		if s.name == name {
			return s
		}
	}
	return nil
}

// resolveTOMLTarget 在点号分隔的路径里找出段名与键名。
//
// 键本身可能带点（例如 "gpt-5.6-sol"），只按点拆分会把它拆错。
// 这里从最长的段名前缀开始试，返回第一个"段存在且键存在"的组合。
func resolveTOMLTarget(sections []*tomlSection, path []string) (sectionName, key string, ok bool) {
	for i := len(path) - 1; i >= 1; i-- {
		sectionName = strings.Join(path[:i], ".")
		key = strings.Join(path[i:], ".")
		sec := findSection(sections, sectionName)
		if sec == nil {
			continue
		}
		if _, found := sec.keys[key]; found {
			return sectionName, key, true
		}
	}
	return "", "", false
}

// insert 在指定行号前插入一行。
func (d *TOMLDoc) insert(at int, line string) {
	if at < 0 {
		at = 0
	}
	if at > len(d.Lines) {
		at = len(d.Lines)
	}
	d.Lines = append(d.Lines, "")
	copy(d.Lines[at+1:], d.Lines[at:])
	d.Lines[at] = line
}

// removeAt 删除指定行。
func (d *TOMLDoc) removeAt(at int) {
	if at < 0 || at >= len(d.Lines) {
		return
	}
	d.Lines = append(d.Lines[:at], d.Lines[at+1:]...)
}

// SetTOMLValue 设置一个键值。path 是点号分隔的键路径。
//
// 段不存在时在文件末尾新建；顶层键插在第一个段头之前。
func SetTOMLValue(doc *TOMLDoc, path []string, value, mode string) error {
	if len(path) == 0 {
		return fmt.Errorf("键路径为空")
	}
	sections, err := parseTOML(doc.Lines)
	if err != nil {
		return err
	}

	if len(path) == 1 {
		top := sections[0]
		if idx, ok := top.keys[path[0]]; ok {
			typ := pickTOMLType(mode, top.values[path[0]])
			literal := top.literals[path[0]]
			doc.Lines[idx] = literal + " = " + formatTOMLValue(value, typ)
			return nil
		}
		insertAt := len(doc.Lines)
		for _, s := range sections[1:] {
			insertAt = s.header
			break
		}
		doc.insert(insertAt, formatTOMLKey(path[0])+" = "+formatTOMLValue(value, mode))
		return nil
	}

	sectionName := strings.Join(path[:len(path)-1], ".")
	key := path[len(path)-1]

	// 键里可能带点，先按已存在的键定位，定位不到再按自然拆分处理
	if s, k, found := resolveTOMLTarget(sections, path); found {
		sec := findSection(sections, s)
		idx := sec.keys[k]
		typ := pickTOMLType(mode, sec.values[k])
		doc.Lines[idx] = sec.literals[k] + " = " + formatTOMLValue(value, typ)
		return nil
	}

	sec := findSection(sections, sectionName)
	if sec == nil {
		doc.insert(len(doc.Lines), "")
		doc.insert(len(doc.Lines), "["+sectionName+"]")
		doc.insert(len(doc.Lines), formatTOMLKey(key)+" = "+formatTOMLValue(value, mode))
		return nil
	}
	if idx, ok := sec.keys[key]; ok {
		typ := pickTOMLType(mode, sec.values[key])
		doc.Lines[idx] = sec.literals[key] + " = " + formatTOMLValue(value, typ)
		return nil
	}
	insertAt := sec.header + 1
	for _, idx := range sec.keys {
		if idx >= insertAt {
			insertAt = idx + 1
		}
	}
	doc.insert(insertAt, formatTOMLKey(key)+" = "+formatTOMLValue(value, mode))
	return nil
}

// UnsetTOMLValue 删除一个键或一整个段。
//
// path 整体是一个已存在的段名时删掉整段（段内的注释会保留），
// 否则删该段内的某个键。
func UnsetTOMLValue(doc *TOMLDoc, path []string) (bool, error) {
	if len(path) == 0 {
		return false, fmt.Errorf("键路径为空")
	}
	sections, err := parseTOML(doc.Lines)
	if err != nil {
		return false, err
	}

	full := strings.Join(path, ".")
	if sec := findSection(sections, full); sec != nil {
		nextHeader := len(doc.Lines)
		for _, s := range sections {
			if s.header > sec.header && s.header < nextHeader {
				nextHeader = s.header
			}
		}
		kept := make([]string, 0, len(doc.Lines))
		for i, line := range doc.Lines {
			if i >= sec.header && i < nextHeader {
				// 注释保留，避免误删用户写在段头上方的说明
				if strings.HasPrefix(strings.TrimSpace(line), "#") {
					kept = append(kept, line)
				}
				continue
			}
			kept = append(kept, line)
		}
		doc.Lines = kept
		return true, nil
	}

	if len(path) == 1 {
		top := sections[0]
		idx, ok := top.keys[path[0]]
		if !ok {
			return false, nil
		}
		doc.removeAt(idx)
		return true, nil
	}

	sectionName := strings.Join(path[:len(path)-1], ".")
	key := path[len(path)-1]
	if s, k, found := resolveTOMLTarget(sections, path); found {
		sec := findSection(sections, s)
		doc.removeAt(sec.keys[k])
		return true, nil
	}
	sec := findSection(sections, sectionName)
	if sec == nil {
		return false, nil
	}
	idx, ok := sec.keys[key]
	if !ok {
		return false, nil
	}
	doc.removeAt(idx)
	return true, nil
}

// GetTOMLValue 按路径取值。找不到返回 false。
func GetTOMLValue(doc *TOMLDoc, path []string) (string, bool, error) {
	if len(path) == 0 {
		return "", false, fmt.Errorf("键路径为空")
	}
	sections, err := parseTOML(doc.Lines)
	if err != nil {
		return "", false, err
	}

	full := strings.Join(path, ".")
	if sec := findSection(sections, full); sec != nil {
		return "", false, nil
	}
	if len(path) == 1 {
		top := sections[0]
		v, ok := top.values[path[0]]
		return v, ok, nil
	}
	sectionName := strings.Join(path[:len(path)-1], ".")
	key := path[len(path)-1]
	if s, k, found := resolveTOMLTarget(sections, path); found {
		sec := findSection(sections, s)
		v, ok := sec.values[k]
		return v, ok, nil
	}
	sec := findSection(sections, sectionName)
	if sec == nil {
		return "", false, nil
	}
	v, ok := sec.values[key]
	return v, ok, nil
}

// pickTOMLType 决定写入类型。mode 显式指定时用它，
// 否则沿用该键原来的类型（整数键不要写成字符串）。
func pickTOMLType(mode, old string) string {
	switch mode {
	case "raw", "int", "bool":
		return mode
	}
	s := strings.TrimSpace(old)
	if s == "true" || s == "false" {
		return "bool"
	}
	if _, err := strconv.Atoi(s); err == nil {
		return "int"
	}
	return "string"
}

// formatTOMLValue 按类型格式化待写入的值。
func formatTOMLValue(value, mode string) string {
	switch mode {
	case "raw":
		return value
	case "int":
		if _, err := strconv.Atoi(strings.TrimSpace(value)); err != nil {
			return quoteTOMLString(value)
		}
		return strings.TrimSpace(value)
	case "bool":
		s := strings.TrimSpace(value)
		if s == "true" || s == "false" {
			return s
		}
		return quoteTOMLString(value)
	default:
		return quoteTOMLString(value)
	}
}

// formatTOMLKey 按需给键加引号。
func formatTOMLKey(k string) string {
	if k == "" {
		return `""`
	}
	for _, r := range k {
		switch {
		case r == '_' || r == '-':
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		default:
			return quoteTOMLString(k)
		}
	}
	return k
}

// quoteTOMLString 把字符串转成 TOML 基本字符串（含引号）。
func quoteTOMLString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// parseTOMLSectionName 解析段名，支持点号分隔与引号包裹的段名。
func parseTOMLSectionName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("段名为空")
	}
	var parts []string
	i := 0
	for i < len(s) {
		c := s[i]
		switch c {
		case '"', '\'':
			quote := c
			i++
			start := i
			for i < len(s) && s[i] != quote {
				if quote == '"' && s[i] == '\\' {
					i++
				}
				i++
			}
			if i >= len(s) {
				return "", fmt.Errorf("段名中的引号未闭合")
			}
			parts = append(parts, s[start:i])
			i++
		case '.':
			i++
		default:
			start := i
			for i < len(s) && s[i] != '.' {
				i++
			}
			parts = append(parts, strings.TrimSpace(s[start:i]))
		}
	}
	return strings.Join(parts, "."), nil
}

// tomlKeyName 去掉键两侧的引号，得到逻辑键名。
func tomlKeyName(k string) string {
	k = strings.TrimSpace(k)
	if len(k) >= 2 {
		if (k[0] == '"' && k[len(k)-1] == '"') || (k[0] == '\'' && k[len(k)-1] == '\'') {
			return k[1 : len(k)-1]
		}
	}
	return k
}

// splitTOMLLine 把一行拆成键和值，并剥掉值后面的注释。
// 引号内的 # 不会被误当成注释。
func splitTOMLLine(line string) (key, value string, ok bool) {
	inQuote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote != 0 {
			switch c {
			case '\\':
				if inQuote == '"' {
					i++
				}
			case '"', '\'':
				if c == inQuote {
					inQuote = 0
				}
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
		case '#':
			return "", "", false
		case '=':
			k := strings.TrimSpace(line[:i])
			if k == "" {
				return "", "", false
			}
			return k, stripTOMLComment(line[i+1:]), true
		}
	}
	return "", "", false
}

// stripTOMLComment 去掉值后面不在引号内的注释。
func stripTOMLComment(s string) string {
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			switch c {
			case '\\':
				if inQuote == '"' {
					i++
				}
			case '"', '\'':
				if c == inQuote {
					inQuote = 0
				}
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
		case '#':
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

// ==================== 文件读写 ====================

// SplitKeyPath 把点号分隔的键路径拆成各段。
func SplitKeyPath(path string) ([]string, error) {
	parts := strings.Split(strings.TrimSpace(path), ".")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, fmt.Errorf("键路径无效: %q", path)
		}
		parts[i] = p
	}
	return parts, nil
}

// BackupFile 在覆盖前把原文件备份成 <path>.bak-<时间戳>。
func BackupFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	backup := fmt.Sprintf("%s.bak-%s", path, time.Now().Format("20060102-150405"))
	if err := os.WriteFile(backup, data, 0o644); err != nil {
		return "", err
	}
	return backup, nil
}

// WriteFileAtomic 先写临时文件再改名，避免写到一半损坏原文件。
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".fireneb-router-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		// 目标被占用时退回先删后改名
		if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
			return err
		}
		return os.Rename(name, path)
	}
	return nil
}
