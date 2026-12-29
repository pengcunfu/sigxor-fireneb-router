//go:build windows

package daemon

import "testing"

// TestBackgroundCreationFlagsDetachFromConsole 验证后台代理子进程脱离控制台与父作业，
// 避免关闭 make upgrade 所在命令行窗口时被级联结束。
func TestBackgroundCreationFlagsDetachFromConsole(t *testing.T) {
	flags := backgroundCreationFlags(true)
	for _, flag := range []uint32{createNewProcessGroup, detachedProcess, createBreakawayFromJob} {
		if flags&flag == 0 {
			t.Errorf("backgroundCreationFlags(true) = %#x，缺少标志 %#x", flags, flag)
		}
	}
	if fallback := backgroundCreationFlags(false); fallback&createBreakawayFromJob != 0 {
		t.Errorf("backgroundCreationFlags(false) = %#x，不应包含 breakaway", fallback)
	}
}
