//go:build windows

package reveal

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
)

// InFolder 打开资源管理器并选中该文件。
//
// explorer.exe 是 GUI 程序，不能设 HideWindow / CREATE_NO_WINDOW，
// 否则新建的资源管理器窗口会被隐藏，看起来像点了没反应。
// 成功时 explorer 也常返回非零退出码，所以只 Start 不关心退出码，
// 但起一个协程 Wait 回收进程句柄，避免泄漏。
//
// 文件存在时用 /select 选中它，命令行按文档拼成 `/select,"C:\path\file"`：
// 路径含空格时只给路径加引号，/select, 与路径之间不留空格。
// 文件不存在时 /select 会打开「文档」，改为直接打开所在目录。
func InFolder(path string) error {
	abs := absPath(path)
	if abs == "" {
		return fmt.Errorf("文件路径为空")
	}
	var cmd *exec.Cmd
	if exists(abs) {
		cmd = exec.Command("explorer.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CmdLine: `explorer.exe /select,"` + abs + `"`,
		}
	} else {
		cmd = exec.Command("explorer.exe", filepath.Dir(abs))
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
