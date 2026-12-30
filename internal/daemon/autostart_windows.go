//go:build windows

package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/devmode"

	"golang.org/x/sys/windows/registry"
)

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

// AutostartEnabled 判断当前用户是否已开启开机自启。
func AutostartEnabled() bool {
	return autostartRegistryHas(brand.AutostartKey)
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
	// 清理改名前的旧自启值，避免同一程序出现两条启动项（BRAND-08）。
	_ = k.DeleteValue(brand.LegacyAutostartKey)

	fmt.Printf("已开启 %s 开机自启（当前用户登录后自动后台启动，无需管理员）\n", brand.Name)
	fmt.Printf("启动命令: %s\n", cmd)
	return nil
}

// Uninstall 移除开机自启。
func Uninstall(_ string) error {
	if !AutostartSupported() {
		return fmt.Errorf("开发模式不支持修改开机自启（避免覆盖正式版设置）")
	}
	removed := false

	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err == nil {
		if delErr := k.DeleteValue(brand.AutostartKey); delErr == nil {
			removed = true
		} else if delErr != registry.ErrNotExist {
			k.Close()
			return fmt.Errorf("删除开机启动注册表项 %s 失败: %w", brand.AutostartKey, delErr)
		}
		if legacyErr := k.DeleteValue(brand.LegacyAutostartKey); legacyErr == nil {
			removed = true
		}
		k.Close()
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
