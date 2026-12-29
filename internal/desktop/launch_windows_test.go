//go:build windows

package desktop

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestNewPanelCommandDoesNotHideFirstWindow 验证面板子进程不带
// STARTF_USESHOWWINDOW/SW_HIDE：否则 Wails 首次 ShowWindow 会被系统忽略，
// 窗口不会在托盘首次点击时显示出来。
func TestNewPanelCommandDoesNotHideFirstWindow(t *testing.T) {
	exe := filepath.Join("D:", "App", "Tools", "FirenebRouter", "FirenebRouter.exe")
	cfg := filepath.Join("D:", "App", "Tools", "FirenebRouter", "config.json")
	cmd := newPanelCommand(exe, cfg, "http://127.0.0.1:4169")

	if cmd.SysProcAttr == nil {
		t.Fatal("缺少 SysProcAttr")
	}
	if cmd.SysProcAttr.HideWindow {
		t.Error("HideWindow 会让面板首次显示被系统隐藏，不能开启")
	}
	if cmd.SysProcAttr.CreationFlags&0x08000000 == 0 {
		t.Error("应保留 CREATE_NO_WINDOW，避免控制台闪窗")
	}
	if want := []string{"run", "-c", cfg}; !slices.Equal(cmd.Args[1:], want) {
		t.Errorf("参数 = %v, want %v", cmd.Args[1:], want)
	}
	if !slices.ContainsFunc(cmd.Env, func(e string) bool { return e == panelEnvKey+"=1" }) {
		t.Error("环境变量缺少面板标记")
	}
	if !slices.ContainsFunc(cmd.Env, func(e string) bool {
		return strings.HasPrefix(e, PanelURLEnv+"=") && strings.HasSuffix(e, "http://127.0.0.1:4169")
	}) {
		t.Error("环境变量缺少面板后端地址")
	}
}
