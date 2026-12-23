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
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("旧位置 %s 应该已移走", name)
		}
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
