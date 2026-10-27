package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONObjPreservesKeyOrder(t *testing.T) {
	src := `{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:4169",
    "ANTHROPIC_AUTH_TOKEN": "ccproxy-local"
  },
  "permissions": {
    "defaultMode": "bypassPermissions"
  },
  "theme": "dark",
  "model": "deepseek-flash"
}`
	obj, err := parseJSONObj([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"env", "permissions", "theme", "model"}
	if len(obj.keys) != len(wantOrder) {
		t.Fatalf("键数 = %d, want %d", len(obj.keys), len(wantOrder))
	}
	for i, k := range wantOrder {
		if obj.keys[i] != k {
			t.Errorf("第 %d 个键 = %q, want %q", i, obj.keys[i], k)
		}
	}

	// 改一个值之后，其余键的顺序不能变
	if err := obj.setPath([]string{"theme"}, json.RawMessage(`"light"`)); err != nil {
		t.Fatal(err)
	}
	out, err := obj.marshal()
	if err != nil {
		t.Fatal(err)
	}
	gotOrder := []string{"env", "permissions", "theme", "model"}
	idx := 0
	for line := range strings.SplitSeq(string(out), "\n") {
		for _, k := range gotOrder {
			if strings.HasPrefix(strings.TrimSpace(line), `"`+k+`"`) {
				if k != gotOrder[idx] {
					t.Errorf("顺序变了: 期望 %q 实际 %q", gotOrder[idx], k)
				}
				idx++
			}
		}
	}
	if idx != len(gotOrder) {
		t.Errorf("写回后只找到 %d 个顶层键, want %d", idx, len(gotOrder))
	}
	if !strings.Contains(string(out), `"theme": "light"`) {
		t.Errorf("修改没有生效: %s", out)
	}
}

func TestJSONGetSetUnset(t *testing.T) {
	src := `{"env":{"A":"1","B":"2"},"top":"x"}`
	obj, err := parseJSONObj([]byte(src))
	if err != nil {
		t.Fatal(err)
	}

	raw, ok := obj.get([]string{"env", "A"})
	if !ok {
		t.Fatalf("取不到 env.A")
	}
	if string(raw) != `"1"` {
		t.Errorf("env.A = %s, want \"1\"", raw)
	}
	if _, ok := obj.get([]string{"env", "缺失"}); ok {
		t.Errorf("不存在的键应该取不到")
	}
	if _, ok := obj.get([]string{"top", "x"}); ok {
		t.Errorf("中间层不是对象时应该取不到")
	}

	if err := obj.setPath([]string{"env", "C"}, json.RawMessage(`"3"`)); err != nil {
		t.Fatal(err)
	}
	raw, ok = obj.get([]string{"env", "C"})
	if !ok || string(raw) != `"3"` {
		t.Errorf("env.C = %s (ok=%v), want \"3\"", raw, ok)
	}

	if !obj.removePath([]string{"env", "A"}) {
		t.Errorf("删除已存在的键应该返回 true")
	}
	if _, ok := obj.get([]string{"env", "A"}); ok {
		t.Errorf("键没有被删除")
	}
	if obj.removePath([]string{"env", "不存在"}) {
		t.Errorf("删除不存在的键应该返回 false")
	}
}

func TestJSONSetPathCreatesIntermediate(t *testing.T) {
	obj, err := parseJSONObj([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := obj.setPath([]string{"a", "b", "c"}, json.RawMessage(`"v"`)); err != nil {
		t.Fatal(err)
	}
	raw, ok := obj.get([]string{"a", "b", "c"})
	if !ok || string(raw) != `"v"` {
		t.Errorf("a.b.c = %s (ok=%v), want \"v\"", raw, ok)
	}
	out, _ := obj.marshal()
	if !strings.Contains(string(out), `"a"`) || !strings.Contains(string(out), `"b"`) {
		t.Errorf("中间层没有创建: %s", out)
	}
}

func TestJSONSetPathRejectsNonObject(t *testing.T) {
	obj, err := parseJSONObj([]byte(`{"top":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := obj.setPath([]string{"top", "sub"}, json.RawMessage(`"v"`)); err == nil {
		t.Errorf("中间层不是对象时应该报错")
	}
}

func TestFormatJSONValue(t *testing.T) {
	raw, err := formatJSONValue("he\"llo\n", "string")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"he\"llo\n"` {
		t.Errorf("字符串转义不对: %s", raw)
	}
	if !json.Valid(raw) {
		t.Errorf("生成的 JSON 不合法: %s", raw)
	}

	raw, err = formatJSONValue("123", "json")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "123" {
		t.Errorf("json 模式 = %s, want 123", raw)
	}

	raw, err = formatJSONValue("123", "string")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"123"` {
		t.Errorf("string 模式 = %s, want \"123\"", raw)
	}

	if _, err := formatJSONValue("不是JSON", "json"); err == nil {
		t.Errorf("非法 JSON 应该报错")
	}

	raw, err = formatJSONValue(`{"a":1}`, "raw")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"a":1}` {
		t.Errorf("raw 模式 = %s", raw)
	}
}

const sampleTOML = `# 顶层注释
model = "auto"
model_provider = "ccproxy"
sandbox_mode = "danger-full-access"

[model_providers.minimax]
name = "MiniMax Coding Plan"
base_url = "https://api.minimax.cn/v1"
experimental_bearer_token = "sk-cp-xxx"
wire_api = "responses"

# 原火山 Ark 配置保留，方便切回
[model_providers.ark]
name = "deepseek-v4-flash-ga-260731"
base_url = "https://ark.cn-beijing.volces.com/api/coding/v3"
wire_api = "responses"

[windows]
sandbox = "unelevated"

[projects.'c:\users\pcf']
trust_level = "trusted"

[tui.model_availability_nux]
"gpt-5.6-sol" = 3
`

func TestParseTOMLSections(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	sections, err := parseTOML(doc.lines)
	if err != nil {
		t.Fatal(err)
	}

	top := sections[0]
	if v, ok := top.values["model"]; !ok || v != `"auto"` {
		t.Errorf("顶层 model = %q (ok=%v), want \"auto\"", v, ok)
	}
	if v, ok := top.values["model_provider"]; !ok || v != `"ccproxy"` {
		t.Errorf("顶层 model_provider = %q", v)
	}

	names := []string{}
	for _, s := range sections[1:] {
		names = append(names, s.name)
	}
	want := []string{"model_providers.minimax", "model_providers.ark", "windows", `projects.c:\users\pcf`, "tui.model_availability_nux"}
	if len(names) != len(want) {
		t.Fatalf("段数 = %d, want %d (%v)", len(names), len(want), names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("第 %d 个段 = %q, want %q", i, names[i], want[i])
		}
	}

	// 注释行不能被当成键
	if _, ok := top.values["# 顶层注释"]; ok {
		t.Errorf("注释被误当成键")
	}
}

func TestGetTOMLValue(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}

	v, ok, err := getTOMLValue(doc, []string{"model_provider"})
	if err != nil || !ok || v != `"ccproxy"` {
		t.Errorf("model_provider = %q (ok=%v, err=%v)", v, ok, err)
	}

	v, ok, err = getTOMLValue(doc, []string{"model_providers", "minimax", "base_url"})
	if err != nil || !ok || v != `"https://api.minimax.cn/v1"` {
		t.Errorf("base_url = %q (ok=%v, err=%v)", v, ok, err)
	}

	v, ok, err = getTOMLValue(doc, []string{"tui", "model_availability_nux", "gpt-5.6-sol"})
	if err != nil || !ok || v != "3" {
		t.Errorf("gpt-5.6-sol = %q (ok=%v, err=%v)", v, ok, err)
	}

	if _, ok, _ := getTOMLValue(doc, []string{"不存在的键"}); ok {
		t.Errorf("不存在的键应该取不到")
	}
}

func TestSetTOMLValueExistingKey(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	if err := setTOMLValue(doc, []string{"model_provider"}, "minimax", "string"); err != nil {
		t.Fatal(err)
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.Contains(out, `model_provider = "minimax"`) {
		t.Errorf("顶层键没有改掉: %s", out)
	}
	// 其它内容原样保留
	if !strings.Contains(out, "# 顶层注释") || !strings.Contains(out, "# 原火山 Ark 配置保留，方便切回") {
		t.Errorf("注释被弄丢了: %s", out)
	}
	if !strings.Contains(out, `experimental_bearer_token = "sk-cp-xxx"`) {
		t.Errorf("其它键被弄丢了: %s", out)
	}
}

func TestSetTOMLValueKeepsIntType(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	if err := setTOMLValue(doc, []string{"tui", "model_availability_nux", "gpt-5.6-sol"}, "5", "string"); err != nil {
		t.Fatal(err)
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.Contains(out, `"gpt-5.6-sol" = 5`) {
		t.Errorf("整数键被写成了字符串: %s", out)
	}
}

func TestSetTOMLValueNewKeyInSection(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	if err := setTOMLValue(doc, []string{"model_providers", "minimax", "new_key"}, "v", "string"); err != nil {
		t.Fatal(err)
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.Contains(out, `new_key = "v"`) {
		t.Errorf("新键没有写进去: %s", out)
	}
	// 新键应该落在 minimax 段里，而不是别的段
	idxMinimax := strings.Index(out, "[model_providers.minimax]")
	idxNew := strings.Index(out, "new_key")
	idxArk := strings.Index(out, "[model_providers.ark]")
	if !(idxMinimax < idxNew && idxNew < idxArk) {
		t.Errorf("新键没有落在 minimax 段内: %s", out)
	}
}

func TestSetTOMLValueCreatesSection(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	if err := setTOMLValue(doc, []string{"model_providers", "ccproxy", "base_url"}, "http://127.0.0.1:4169/v1", "string"); err != nil {
		t.Fatal(err)
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.Contains(out, "[model_providers.ccproxy]") {
		t.Errorf("新段没有创建: %s", out)
	}
	if !strings.Contains(out, `base_url = "http://127.0.0.1:4169/v1"`) {
		t.Errorf("新段里的键没有写进去: %s", out)
	}
}

func TestUnsetTOMLValueKey(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	removed, err := unsetTOMLValue(doc, []string{"model_providers", "minimax", "experimental_bearer_token"})
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatalf("删除应该成功")
	}
	out := strings.Join(doc.lines, "\n")
	if strings.Contains(out, "experimental_bearer_token") {
		t.Errorf("键没有被删除: %s", out)
	}
	if !strings.Contains(out, `wire_api = "responses"`) {
		t.Errorf("同段的其它键被误删: %s", out)
	}
}

func TestUnsetTOMLValueSection(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	removed, err := unsetTOMLValue(doc, []string{"model_providers", "ark"})
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatalf("删除段应该成功")
	}
	out := strings.Join(doc.lines, "\n")
	if strings.Contains(out, "[model_providers.ark]") {
		t.Errorf("段没有被删除: %s", out)
	}
	if strings.Contains(out, "ark.cn-beijing.volces.com") {
		t.Errorf("段内的键没有被删除: %s", out)
	}
	// 段头上方的注释要保留
	if !strings.Contains(out, "# 原火山 Ark 配置保留，方便切回") {
		t.Errorf("注释被误删: %s", out)
	}
	// 别的段不能受影响
	if !strings.Contains(out, "[model_providers.minimax]") {
		t.Errorf("其它段被误删: %s", out)
	}
}

func TestUnsetTOMLValueMissing(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	removed, err := unsetTOMLValue(doc, []string{"不存在的键"})
	if err != nil {
		t.Fatal(err)
	}
	if removed {
		t.Errorf("删除不存在的键应该返回 false")
	}
}

func TestSplitTOMLLine(t *testing.T) {
	cases := []struct {
		line      string
		wantKey   string
		wantValue string
		wantOK    bool
	}{
		{`model = "auto"`, "model", `"auto"`, true},
		{`base_url = "https://example.com/v1"`, "base_url", `"https://example.com/v1"`, true},
		{`name = "值里有 # 号"`, "name", `"值里有 # 号"`, true},
		{`key = "v" # 行尾注释`, "key", `"v"`, true},
		{`"gpt-5.6-sol" = 3`, `"gpt-5.6-sol"`, "3", true},
		{`# 整行注释`, "", "", false},
		{``, "", "", false},
		{`没有等号的行`, "", "", false},
	}
	for _, c := range cases {
		key, value, ok := splitTOMLLine(c.line)
		if ok != c.wantOK {
			t.Errorf("%q 解析结果 = %v, want %v", c.line, ok, c.wantOK)
			continue
		}
		if !c.wantOK {
			continue
		}
		if key != c.wantKey {
			t.Errorf("%q 的键 = %q, want %q", c.line, key, c.wantKey)
		}
		if value != c.wantValue {
			t.Errorf("%q 的值 = %q, want %q", c.line, value, c.wantValue)
		}
	}
}

func TestQuoteTOMLString(t *testing.T) {
	got := quoteTOMLString(`a"b\c` + "\n")
	want := `"a\"b\\c\n"`
	if got != want {
		t.Errorf("转义结果 = %s, want %s", got, want)
	}
}

func TestFormatTOMLKey(t *testing.T) {
	if got := formatTOMLKey("model"); got != "model" {
		t.Errorf("普通键 = %q, want model", got)
	}
	if got := formatTOMLKey("gpt-5.6-sol"); got != `"gpt-5.6-sol"` {
		t.Errorf("带点号的键 = %q, want 带引号", got)
	}
}

func TestResolveTOMLTargetWithDottedKey(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	sections, err := parseTOML(doc.lines)
	if err != nil {
		t.Fatal(err)
	}

	// 键名本身带点，不能按点简单拆开
	section, key, ok := resolveTOMLTarget(sections, []string{"tui", "model_availability_nux", "gpt-5", "6-sol"})
	if !ok {
		t.Fatalf("没有定位到带点的键")
	}
	if section != "tui.model_availability_nux" || key != "gpt-5.6-sol" {
		t.Errorf("定位结果 = %q / %q", section, key)
	}

	// 普通键仍然按自然拆分定位
	section, key, ok = resolveTOMLTarget(sections, []string{"model_providers", "minimax", "base_url"})
	if !ok || section != "model_providers.minimax" || key != "base_url" {
		t.Errorf("定位结果 = %q / %q (ok=%v)", section, key, ok)
	}
}

func TestSetTOMLValueDottedKey(t *testing.T) {
	doc := &tomlDoc{lines: splitLines(sampleTOML)}
	if err := setTOMLValue(doc, []string{"tui", "model_availability_nux", "gpt-5", "6-sol"}, "7", "string"); err != nil {
		t.Fatal(err)
	}
	out := strings.Join(doc.lines, "\n")
	if !strings.Contains(out, `"gpt-5.6-sol" = 7`) {
		t.Errorf("带点的键没有改掉: %s", out)
	}
	if strings.Contains(out, `"gpt-5.6-sol" = 3`) {
		t.Errorf("旧值还在: %s", out)
	}
}

func TestSplitKeyPath(t *testing.T) {
	parts, err := splitKeyPath("env.ANTHROPIC_BASE_URL")
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0] != "env" || parts[1] != "ANTHROPIC_BASE_URL" {
		t.Errorf("拆分结果 = %v", parts)
	}
	if _, err := splitKeyPath("a..b"); err == nil {
		t.Errorf("空段应该报错")
	}
}
