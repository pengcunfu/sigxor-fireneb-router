//go:build windows

package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"ccproxy/internal/brand"
	"ccproxy/internal/devmode"

	"golang.org/x/sys/windows/registry"
)

func schtasks(args ...string) *exec.Cmd {
	cmd := exec.Command("schtasks", args...)
	cmd.SysProcAttr = hideConsoleAttr()
	return cmd
}

// autostartCommand 生成开机自启要执行的命令行。
// 用 start 而不是 run：start 会再拉起无窗口子进程，登录时不会闪控制台。
func autostartCommand(cfgPath string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("获取可执行文件路径失败: %w", err)
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return "", err
	}
	if cfgPath, err = filepath.Abs(cfgPath); err != nil {
		return "", err
	}
	return fmt.Sprintf("\"%s\" start -c \"%s\"", exe, cfgPath), nil
}

// AutostartSupported 表示当前平台支持开机自启。
// 开发构建（wails dev）不支持：避免把 build/bin 下的临时产物写进启动项、覆盖正式版的设置。
func AutostartSupported() bool { return !devmode.Enabled }

// legacyAutostartRunNames 返回历史版本用过的注册表 Run 值名。
func legacyAutostartRunNames() []string {
	return []string{brand.LegacyAutostartRun, brand.OlderAutostartRun}
}

// AutostartEnabled 判断当前用户是否已开启开机自启（新/旧注册表项或旧版计划任务）。
func AutostartEnabled() bool {
	return autostartRegistryHas(brand.AutostartKey) ||
		autostartTaskInstalled() ||
		slices.ContainsFunc(legacyAutostartRunNames(), autostartRegistryHas)
}

func autostartRegistryHas(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(name)
	return err == nil
}

func autostartRegistryEnabled() bool {
	return autostartRegistryHas(brand.AutostartKey) ||
		slices.ContainsFunc(legacyAutostartRunNames(), autostartRegistryHas)
}

func autostartTaskInstalled() bool {
	return schtasks("/Query", "/TN", brand.LegacyAutostartTask).Run() == nil
}

// Install 注册当前用户开机自启（登录后启动，无需管理员）。
func Install(cfgPath string) error {
	// 开发模式的 exe 是 build/bin 下的临时产物，写进启动项只会破坏正式版配置。
	if !AutostartSupported() {
		return fmt.Errorf("开发模式不支持开机自启（避免覆盖正式版启动项）")
	}
	cmd, err := autostartCommand(cfgPath)
	if err != nil {
		return err
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开开机启动注册表失败: %w", err)
	}
	defer k.Close()
	if err := k.SetStringValue(brand.AutostartKey, cmd); err != nil {
		return fmt.Errorf("写入开机启动项失败: %w", err)
	}
	// 清掉旧名，避免登录时起两份。
	for _, name := range legacyAutostartRunNames() {
		_ = k.DeleteValue(name)
	}

	if autostartTaskInstalled() {
		if out, err := schtasks("/Delete", "/TN", brand.LegacyAutostartTask, "/F").CombinedOutput(); err != nil {
			fmt.Printf("警告: 旧版计划任务 %s 仍在，删除失败（可忽略或手动删）: %v\n  %s\n",
				brand.LegacyAutostartTask, err, windowsToolOutput(out))
		} else {
			fmt.Printf("已移除旧版计划任务 %s\n", brand.LegacyAutostartTask)
		}
	}

	fmt.Printf("已开启 %s 开机自启（当前用户登录后自动后台启动，无需管理员）\n", brand.Name)
	fmt.Printf("启动命令: %s\n", cmd)
	return nil
}

// Uninstall 移除开机自启（新/旧注册表项与旧版计划任务）。
func Uninstall(_ string) error {
	if !AutostartSupported() {
		return fmt.Errorf("开发模式不支持修改开机自启（避免覆盖正式版设置）")
	}
	removed := false

	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err == nil {
		names := append([]string{brand.AutostartKey}, legacyAutostartRunNames()...)
		for _, name := range names {
			if delErr := k.DeleteValue(name); delErr == nil {
				removed = true
			} else if delErr != registry.ErrNotExist {
				k.Close()
				return fmt.Errorf("删除开机启动注册表项 %s 失败: %w", name, delErr)
			}
		}
		k.Close()
	}

	if autostartTaskInstalled() {
		out, err := schtasks("/Delete", "/TN", brand.LegacyAutostartTask, "/F").CombinedOutput()
		if err != nil {
			return fmt.Errorf("删除旧版计划任务失败（可能需要管理员权限）: %v\nschtasks 输出: %s", err, windowsToolOutput(out))
		}
		removed = true
	}

	if !removed && !AutostartEnabled() {
		fmt.Println("开机自启本来就未开启")
		return nil
	}
	fmt.Println("已关闭开机自启")
	return nil
}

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
