//go:build windows

package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// newPanelCommand 组装拉起面板子进程的命令。
//
// 注意不要给面板子进程设置 SysProcAttr.HideWindow：它会设置
// STARTF_USESHOWWINDOW + SW_HIDE，Windows 规定进程首次调用 ShowWindow 时
// 忽略传入的 nCmdShow 而采用 STARTUPINFO 里的值。Wails 窗口创建后第一次
// 显示正好走这次 ShowWindow，于是首个窗口被隐藏，必须再点一次托盘触发
// 单实例 ShowPanel 才能看到窗口。CREATE_NO_WINDOW 已足够避免控制台闪窗。
func newPanelCommand(exe, cfgPath, baseURL string) *exec.Cmd {
	cmd := exec.Command(exe, "run", "-c", cfgPath)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(),
		panelEnvKey+"=1",
		PanelURLEnv+"="+baseURL,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW，避免偶发控制台闪窗
	}
	return cmd
}

// launchPanel 以独立子进程启动 Wails 面板窗口，关闭窗口后进程退出、WebView 停止。
func launchPanel(cfgPath, baseURL string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	cmd := newPanelCommand(exe, cfgPath, baseURL)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
