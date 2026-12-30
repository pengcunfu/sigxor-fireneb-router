package config

import (
	"os"
	"path/filepath"
	"testing"
)

const dataDirTestConfig = `{
  "default_provider": "deepseek",
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`

func TestStatsFileResolvesIntoDataDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(dataDirTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "data", DefaultStatsFileName)
	if cfg.StatsFile != want {
		t.Errorf("StatsFile = %q, want %q", cfg.StatsFile, want)
	}
}

func TestLegacyStatsFileMigratesIntoDataDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "stats_file": "calls.db",
  "default_provider": "deepseek",
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"calls.db", "calls.db-wal", "calls.db-shm"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(dir, "data")
	if cfg.StatsFile != filepath.Join(dataDir, "calls.db") {
		t.Fatalf("StatsFile = %q", cfg.StatsFile)
	}
	for _, name := range []string{"calls.db", "calls.db-wal", "calls.db-shm"} {
		got, err := os.ReadFile(filepath.Join(dataDir, name))
		if err != nil {
			t.Fatalf("迁移后缺少 %s: %v", name, err)
		}
		if string(got) != name {
			t.Errorf("%s 内容 = %q, want %q", name, got, name)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("旧位置 %s 应保持原样（只读导入）: %v", name, err)
		}
	}
}

func TestLegacyStatsFileNameImportedIntoDataDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "default_provider": "deepseek",
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dataDir, "fireneb-router-stats.db")
	if err := os.WriteFile(legacy, []byte("old-db"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dataDir, "sigxor-router-stats.db")
	if cfg.StatsFile != want {
		t.Fatalf("StatsFile = %q, want %q", cfg.StatsFile, want)
	}
	got, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("旧统计库未导入: %v", err)
	}
	if string(got) != "old-db" {
		t.Errorf("导入内容 = %q", got)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Errorf("旧统计库应保持原样（只读导入）: %v", err)
	}
}

func TestLegacyConfigNamesNormalized(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	raw := `{
  "log_file": "logs/fireneb-router.log",
  "stats_file": "fireneb-router-stats.db",
  "default_provider": "deepseek",
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LogFile != filepath.Join(dir, "logs", "sigxor-router.log") {
		t.Errorf("LogFile = %q", cfg.LogFile)
	}
	if cfg.StatsFile != filepath.Join(dir, "data", "sigxor-router-stats.db") {
		t.Errorf("StatsFile = %q", cfg.StatsFile)
	}
}

func TestAbsoluteStatsFileKeptAsIs(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	abs := filepath.Join(t.TempDir(), "custom.db")
	raw := `{
  "stats_file": "` + filepath.ToSlash(abs) + `",
  "default_provider": "deepseek",
  "providers": { "deepseek": { "base_url": "https://api.deepseek.com", "model": "deepseek-flash" } },
  "windows": []
}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(cfg.StatsFile) != filepath.Clean(abs) {
		t.Errorf("StatsFile = %q, want %q", cfg.StatsFile, abs)
	}
}
