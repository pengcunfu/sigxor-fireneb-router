package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPIDFilePathInDataDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	want := filepath.Join(dir, "data", "sigxor-router-config.pid")
	if got := PIDFilePath(cfgPath); got != want {
		t.Errorf("PIDFilePath = %q, want %q", got, want)
	}
}

func TestResolvePIDFileFallsBackToLegacyConfigDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	legacy := filepath.Join(dir, "fireneb-router-config.pid")
	if err := os.WriteFile(legacy, []byte("123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePIDFile(cfgPath); got != legacy {
		t.Errorf("ResolvePIDFile = %q, want %q", got, legacy)
	}

	cur := PIDFilePath(cfgPath)
	if err := WritePIDFile(cur, 456); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePIDFile(cfgPath); got != cur {
		t.Errorf("有新版 pid 时 ResolvePIDFile = %q, want %q", got, cur)
	}
}

func TestLegacyPIDPathsIncludeOldDataDirPrefix(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	paths := LegacyPIDFilePaths(cfgPath)
	wantData := filepath.Join(dir, "data", "fireneb-router-config.pid")
	wantCfg := filepath.Join(dir, "fireneb-router-config.pid")
	foundData, foundCfg := false, false
	for _, p := range paths {
		if p == wantData {
			foundData = true
		}
		if p == wantCfg {
			foundCfg = true
		}
	}
	if !foundData || !foundCfg {
		t.Errorf("LegacyPIDFilePaths = %v, want %q and %q", paths, wantData, wantCfg)
	}
}

func TestWritePIDFileCreatesDataDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data", "sigxor-router-config.pid")
	if err := WritePIDFile(path, 789); err != nil {
		t.Fatal(err)
	}
	info, err := ReadPIDFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.PID != 789 {
		t.Errorf("PID = %d, want 789", info.PID)
	}
}
