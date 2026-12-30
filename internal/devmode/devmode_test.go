package devmode

import (
	"os"
	"strings"
	"testing"

	"github.com/pengcunfu/sigxor-router/internal/brand"
)

// TestReleaseDefaults 校验正式构建（不带 dev 标签）不改变任何默认行为。
func TestReleaseDefaults(t *testing.T) {
	if Enabled {
		t.Skip("开发构建")
	}
	if got := ListenOverride(); got != "" {
		t.Errorf("ListenOverride() = %q, want 空", got)
	}
	if got := DefaultConfigPath(); got != "" {
		t.Errorf("DefaultConfigPath() = %q, want 空", got)
	}
	if got := WindowTitle("v0.8.22"); got != brand.DisplayName+" v0.8.22" {
		t.Errorf("WindowTitle() = %q, want %q", got, brand.DisplayName+" v0.8.22")
	}
	if got := WindowTitle("dev"); got != brand.DisplayName {
		t.Errorf("WindowTitle(dev) = %q, want %q", got, brand.DisplayName)
	}
	if got := WindowTitle(""); got != brand.DisplayName {
		t.Errorf("WindowTitle(空) = %q, want %q", got, brand.DisplayName)
	}
}

// TestDevDefaults 校验开发构建使用独立端口、独立标题与项目根目录配置。
// 只在 go test -tags dev ./internal/devmode 下执行。
func TestDevDefaults(t *testing.T) {
	if !Enabled {
		t.Skip("正式构建")
	}
	t.Setenv(EnvListen, "")
	if got := ListenOverride(); got != DefaultListen {
		t.Errorf("ListenOverride() = %q, want %q", got, DefaultListen)
	}
	t.Setenv(EnvListen, " 127.0.0.1:4199 ")
	if got := ListenOverride(); got != "127.0.0.1:4199" {
		t.Errorf("ListenOverride() = %q, want 环境变量覆盖值", got)
	}
	if got := WindowTitle("v0.8.22"); got != brand.DisplayName+" v0.8.22 - 开发模式" {
		t.Errorf("WindowTitle() = %q, want %q", got, brand.DisplayName+" v0.8.22 - 开发模式")
	}

	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	if got := DefaultConfigPath(); got != dir+string(os.PathSeparator)+"config.json" {
		t.Errorf("无配置文件时 DefaultConfigPath() = %q, want 当前目录 config.json", got)
	}
	if err := os.WriteFile(dir+string(os.PathSeparator)+"config.json", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DefaultConfigPath(); !strings.HasSuffix(got, "config.json") {
		t.Errorf("有配置文件时 DefaultConfigPath() = %q", got)
	}
}
