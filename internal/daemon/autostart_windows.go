//go:build windows

package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const autostartTaskName = "CCProxy"

func autostartInstalled() bool {
	return exec.Command("schtasks", "/Query", "/TN", autostartTaskName).Run() == nil
}

// Install 注册开机自启任务（需要管理员权限）。
func Install(cfgPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取可执行文件路径失败: %w", err)
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return err
	}
	tr := fmt.Sprintf("\"%s\" run -c \"%s\"", exe, cfgPath)

	out, err := exec.Command(
		"schtasks", "/Create",
		"/TN", autostartTaskName,
		"/TR", tr,
		"/SC", "ONSTART",
		"/RU", "SYSTEM",
		"/F",
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("创建开机启动任务失败（请以管理员身份运行本命令）: %v\nschtasks 输出: %s", err, windowsToolOutput(out))
	}

	fmt.Printf("已创建开机启动任务 %s（SYSTEM 权限，开机自动运行）\n", autostartTaskName)
	fmt.Printf("启动命令: %s\n", tr)
	fmt.Printf("可立即测试: schtasks /Run /TN %s\n", autostartTaskName)
	return nil
}

// Uninstall 移除开机自启任务（需要管理员权限）。
func Uninstall(_ string) error {
	out, err := exec.Command("schtasks", "/Delete", "/TN", autostartTaskName, "/F").CombinedOutput()
	if err != nil {
		return fmt.Errorf("删除开机启动任务失败（可能未安装，或需要管理员权限）: %v\nschtasks 输出: %s", err, windowsToolOutput(out))
	}
	fmt.Printf("已删除开机启动任务 %s\n", autostartTaskName)
	return nil
}

// windowsToolOutput 处理 schtasks/taskkill 等系统工具的输出。
// 中文 Windows 下这些工具输出 GBK，直接打印会乱码，因此非 UTF-8 时省略原文。
func windowsToolOutput(out []byte) string {
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "(无输出)"
	}
	if !utf8.ValidString(s) {
		return "(系统工具输出不是 UTF-8，已省略)"
	}
	return s
}
