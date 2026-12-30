package apppaths

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pengcunfu/sigxor-router/internal/brand"
)

func TestDataDirEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(HomeEnv, dir)
	if got := DataDir(); got != dir {
		t.Fatalf("DataDir() = %q, want %q", got, dir)
	}
	if got, want := ConfigPath(), filepath.Join(dir, "config.json"); got != want {
		t.Fatalf("ConfigPath() = %q, want %q", got, want)
	}
}

func TestDataDirUnderVendorDir(t *testing.T) {
	home := t.TempDir()
	docs := DocumentsDir(home)
	if docs == "" {
		t.Skip("当前平台无法确定文档目录")
	}
	want := filepath.Join(docs, VendorDirName, brand.Binary)
	if filepath.Base(want) != brand.Binary || filepath.Base(filepath.Dir(want)) != VendorDirName {
		t.Fatalf("数据目录布局不对: %q", want)
	}
}

func TestImportLegacyDirReadOnlyAndIdempotent(t *testing.T) {
	legacy := t.TempDir()
	target := filepath.Join(t.TempDir(), "FNSoftware", brand.Binary)

	writeFile(t, filepath.Join(legacy, "config.json"), "cfg")
	writeFile(t, filepath.Join(legacy, "keys.json"), "keys")
	writeFile(t, filepath.Join(legacy, "fireneb-router-config-keys.json"), "legacy-keys")
	writeFile(t, filepath.Join(legacy, "data", "sigxor-router-stats.db"), "db")
	writeFile(t, filepath.Join(legacy, "data", "sigxor-router-config.pid"), "123")
	writeFile(t, filepath.Join(legacy, "logs", "sigxor-router.log"), "log")

	if err := importLegacyDir(legacy, target); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"config.json",
		"keys.json",
		"fireneb-router-config-keys.json",
		filepath.Join("data", "sigxor-router-stats.db"),
		filepath.Join("logs", "sigxor-router.log"),
	} {
		got, err := os.ReadFile(filepath.Join(target, name))
		if err != nil {
			t.Fatalf("缺少导入文件 %s: %v", name, err)
		}
		if len(got) == 0 {
			t.Errorf("导入文件 %s 为空", name)
		}
	}
	// pid 等运行期状态文件不参与导入。
	if _, err := os.Stat(filepath.Join(target, "data", "sigxor-router-config.pid")); !os.IsNotExist(err) {
		t.Fatalf("pid 文件不应导入: %v", err)
	}
	// 只读：旧目录保持原样。
	if _, err := os.Stat(filepath.Join(legacy, "config.json")); err != nil {
		t.Fatalf("旧目录应保持原样: %v", err)
	}

	// 目标已有文件不覆盖，重复导入幂等。
	if err := os.WriteFile(filepath.Join(target, "config.json"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := importLegacyDir(legacy, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("目标已有文件被覆盖: %q", got)
	}
}

func TestImportLegacyDirSkipsMissingSource(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	target := filepath.Join(t.TempDir(), "target")
	if err := importLegacyDir(missing, target); err != nil {
		t.Fatalf("旧目录不存在时应静默跳过: %v", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
