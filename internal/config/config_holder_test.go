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

// TestDashboardModelAPI 验证面板能列出模型并切换默认模型。
