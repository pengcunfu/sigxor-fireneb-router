package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfigHolderReloadsOnExternalChange(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	base := `{
  "default_provider": "deepseek",
  "models": { "deepseek-flash": "deepseek" },
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := NewConfigHolder(cfgPath, cfg)
	if holder.Get().DefaultModel != "" {
		t.Fatalf("初始默认模型 = %q, want 空", holder.Get().DefaultModel)
	}

	// 手工改配置文件（另一个面板实例或直接编辑）。
	time.Sleep(10 * time.Millisecond)
	edited := strings.Replace(base, `"default_provider": "deepseek",`,
		`"default_provider": "deepseek", "default_model": "deepseek-flash",`, 1)
	if err := os.WriteFile(cfgPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := holder.Get().DefaultModel; got != "deepseek-flash" {
		t.Errorf("外部改配置后默认模型 = %q, want deepseek-flash", got)
	}
}

func TestConfigHolderReplace(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	base := `{
  "listen": "127.0.0.1:4169",
  "log_file": "fireneb-router.log",
  "stats_file": "calls.jsonl",
  "default_provider": "deepseek",
  "models": { "deepseek-flash": "deepseek" },
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := NewConfigHolder(cfgPath, cfg)

	next := `{
  "listen": "127.0.0.1:4170",
  "log_file": "fireneb-router.log",
  "stats_file": "calls.jsonl",
  "default_provider": "deepseek",
  "default_model": "deepseek-flash",
  "models": { "deepseek-flash": { "provider": "deepseek" } },
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash", "api_key": "sk-x" } },
  "windows": [{ "name": "晚", "start": "18:00", "end": "22:00", "provider": "deepseek" }]
}`
	restart, err := holder.Replace([]byte(next))
	if err != nil {
		t.Fatal(err)
	}
	foundListen := false
	for _, k := range restart {
		if k == "listen" {
			foundListen = true
		}
	}
	if !foundListen {
		t.Errorf("restart = %v, want 含 listen", restart)
	}
	if holder.Get().DefaultModel != "deepseek-flash" {
		t.Errorf("default_model = %q", holder.Get().DefaultModel)
	}
	if len(holder.Get().Windows) != 1 {
		t.Errorf("windows = %d", len(holder.Get().Windows))
	}

	_, err = holder.Replace([]byte(`{"default_provider":"x","providers":{},"windows":[]}`))
	if err == nil {
		t.Fatal("非法配置应该失败")
	}
	if holder.Get().DefaultModel != "deepseek-flash" {
		t.Errorf("失败后内存被污染")
	}
}

func TestConfigHolderSetRequireKey(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	base := `{
  "default_provider": "deepseek",
  "models": { "deepseek-flash": "deepseek" },
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	holder := NewConfigHolder(cfgPath, cfg)
	if !holder.Get().RequireKeyEnabled() {
		t.Fatal("初始应默认开启强制校验")
	}

	if err := holder.SetRequireKey(false); err != nil {
		t.Fatal(err)
	}
	if holder.Get().RequireKeyEnabled() {
		t.Error("关闭后 RequireKeyEnabled 仍为 true")
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"require_key": false`) {
		t.Errorf("配置文件未写入 require_key: %s", raw)
	}
	// 其他字段应原样保留。
	if !strings.Contains(string(raw), `"default_provider": "deepseek"`) {
		t.Errorf("写入后丢了原有字段: %s", raw)
	}

	if err := holder.SetRequireKey(true); err != nil {
		t.Fatal(err)
	}
	if !holder.Get().RequireKeyEnabled() {
		t.Error("重新开启后 RequireKeyEnabled 仍为 false")
	}
}
