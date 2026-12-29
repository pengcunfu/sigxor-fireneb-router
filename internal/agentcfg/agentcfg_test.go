package agentcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetsFor(t *testing.T) {
	home := filepath.Join("C:", "Users", "tester")
	targets := TargetsFor(home)
	if len(targets) != 5 {
		t.Fatalf("目标数量 = %d，期望 5", len(targets))
	}

	claude := targets[0]
	if claude.ID != "claude" {
		t.Fatalf("第一个目标 = %q", claude.ID)
	}
	if got, want := claude.Files[0].Path, filepath.Join(home, ".claude", "settings.json"); got != want {
		t.Fatalf("Claude 路径 = %q，期望 %q", got, want)
	}

	codex := targets[1]
	if codex.ID != "codex" {
		t.Fatalf("第二个目标 = %q", codex.ID)
	}
	wantPaths := []string{
		filepath.Join(home, ".codex", "config.toml"),
		filepath.Join(home, ".codex", "models.json"),
	}
	for i, want := range wantPaths {
		if got := codex.Files[i].Path; got != want {
			t.Fatalf("Codex 文件 %d 路径 = %q，期望 %q", i, got, want)
		}
	}

	extra := map[string][]string{
		"opencode": {filepath.Join(home, ".config", "opencode", "opencode.json")},
		"pi": {
			filepath.Join(home, ".pi", "agent", "models.json"),
			filepath.Join(home, ".pi", "agent", "settings.json"),
		},
		"dsh": {
			filepath.Join(home, ".dsh", "cordis.patch.yml"),
			filepath.Join(home, ".dsh", ".credentials.yaml"),
		},
	}
	for _, tgt := range targets[2:] {
		want, ok := extra[tgt.ID]
		if !ok {
			t.Fatalf("未预期的目标 %q", tgt.ID)
		}
		if len(tgt.Files) != len(want) {
			t.Fatalf("%s 文件数量 = %d，期望 %d", tgt.ID, len(tgt.Files), len(want))
		}
		for i, p := range want {
			if got := tgt.Files[i].Path; got != p {
				t.Fatalf("%s 文件 %d 路径 = %q，期望 %q", tgt.ID, i, got, p)
			}
		}
	}
}

func TestLookupRejectsUnknown(t *testing.T) {
	targets := TargetsFor(t.TempDir())
	if _, err := Lookup(targets, "claude", "config"); err == nil {
		t.Fatal("跨目标查找应失败")
	}
	if _, err := Lookup(targets, "nope", "settings"); err == nil {
		t.Fatal("未知目标应失败")
	}
	if _, err := Lookup(targets, "codex", "models"); err != nil {
		t.Fatalf("已知文件查找失败: %v", err)
	}
}

func TestReadMissingReturnsEmpty(t *testing.T) {
	home := t.TempDir()
	f, err := Lookup(TargetsFor(home), "claude", "settings")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Exists || snap.Content != "" {
		t.Fatalf("缺失文件快照 = %+v", snap)
	}
}

func TestWriteJSONValidationAndBackup(t *testing.T) {
	home := t.TempDir()
	f, err := Lookup(TargetsFor(home), "claude", "settings")
	if err != nil {
		t.Fatal(err)
	}

	// 文件不存在时可以直接创建。
	if _, err := Write(f, "{\n  \"theme\": \"dark\"\n}\n"); err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	got, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"theme": "dark"`) {
		t.Fatalf("写入内容 = %q", got)
	}

	// 非法 JSON 必须拒绝，且不破坏原文件。
	if _, err := Write(f, "{\"theme\": }"); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	after, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(got) {
		t.Fatalf("非法写入改动了原文件: %q", after)
	}

	// 正常修改会备份原文件。
	res, err := Write(f, "{\n  \"theme\": \"light\"\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.Backup == "" {
		t.Fatal("覆盖已有文件前应备份")
	}
	if _, err := os.Stat(res.Backup); err != nil {
		t.Fatalf("备份文件不存在: %v", err)
	}

	// 内容一致时不写盘。
	cur, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	res, err = Write(f, string(cur))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Unchanged {
		t.Fatal("相同内容应标记 unchanged")
	}
}

func TestWriteTOMLDoesNotRequireJSON(t *testing.T) {
	home := t.TempDir()
	f, err := Lookup(TargetsFor(home), "codex", "config")
	if err != nil {
		t.Fatal(err)
	}
	content := "model = \"auto\"\n\n[model_providers.fireneb-router]\nbase_url = \"http://127.0.0.1:4169/v1\"\n"
	if _, err := Write(f, content); err != nil {
		t.Fatalf("写入 TOML 失败: %v", err)
	}
	snap, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Content != content {
		t.Fatalf("读回内容 = %q", snap.Content)
	}
}

func TestWritePreservesCRLF(t *testing.T) {
	home := t.TempDir()
	f, err := Lookup(TargetsFor(home), "codex", "config")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.Path, []byte("model = \"auto\"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(f, "model = \"auto\"\nmodel_provider = \"fireneb-router\"\n"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "\r\n") {
		t.Fatalf("CRLF 风格未保留: %q", got)
	}
	if strings.Contains(strings.ReplaceAll(string(got), "\r\n", ""), "\n") {
		t.Fatalf("混入了裸 LF: %q", got)
	}
}
