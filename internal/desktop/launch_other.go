//go:build !windows

package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
)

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
	cmd := exec.Command(exe, "run", "-c", cfgPath)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(),
		panelEnvKey+"=1",
		PanelURLEnv+"="+baseURL,
	)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
