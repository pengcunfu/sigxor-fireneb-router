//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// processAlive 用 tasklist 判断进程是否存活。
// 不用 os.FindProcess/Signal(0)：Windows 上 Signal(0) 不受支持，
// 且普通用户查询 SYSTEM 进程会因权限被拒绝。
func processAlive(info pidInfo) bool {
	if info.PID <= 0 {
		return false
	}
	out, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", info.PID), "/NH", "/FO", "CSV").Output()
	if err != nil {
		return false
	}
	needle := `"` + strconv.Itoa(info.PID) + `"`
	name := strings.ToLower(filepath.Base(info.Exe))
	for line := range strings.SplitSeq(string(out), "\n") {
		if !strings.Contains(line, needle) {
			continue
		}
		if info.Exe == "" || strings.Contains(strings.ToLower(line), name) {
			return true
		}
	}
	return false
}

func cmdStart(cfgPath string) error {
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return err
	}

	pidFile := pidFilePath(cfgPath)
	if info, err := readPIDFile(pidFile); err == nil && processAlive(info) {
		return fmt.Errorf("ccproxy 已在后台运行 (PID %d)", info.PID)
	}
	_ = os.Remove(pidFile)

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取可执行文件路径失败: %w", err)
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return err
	}

	logDir := filepath.Dir(cfg.LogFile)
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return fmt.Errorf("创建日志目录 %s 失败: %w", logDir, err)
	}
	stderrPath := filepath.Join(logDir, "ccproxy.stderr.log")
	f, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("打开错误日志 %s 失败: %w", stderrPath, err)
	}
	defer f.Close()

	cmd := exec.Command(exe, "run", "-c", cfgPath)
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdout = f
	cmd.Stderr = f
	cmd.Env = append(os.Environ(), daemonEnvKey+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNewProcessGroup | createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动后台进程失败: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()

	if err := writePIDFile(pidFile, pid); err != nil {
		fmt.Printf("警告: 写入 pid 文件 %s 失败: %v\n", pidFile, err)
	}

	// 稍等片刻，确认子进程没有立即退出（例如端口被占用、配置错误）。
	time.Sleep(800 * time.Millisecond)
	if !processAlive(pidInfo{PID: pid, Exe: exe}) {
		_ = os.Remove(pidFile)
		return fmt.Errorf("后台进程启动后立即退出，请查看日志:\n  %s\n  %s", cfg.LogFile, stderrPath)
	}

	fmt.Printf("已在后台启动 (PID %d)\n  日志: %s\n", pid, cfg.LogFile)
	return nil
}

func cmdStop(cfgPath string) error {
	pidFile := pidFilePath(cfgPath)
	info, err := readPIDFile(pidFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("未找到后台进程（没有 pid 文件）")
		}
		return err
	}
	if !processAlive(info) {
		_ = os.Remove(pidFile)
		return fmt.Errorf("进程 PID %d 未运行，已清理 pid 文件", info.PID)
	}

	killed := false
	if p, err := os.FindProcess(info.PID); err == nil {
		if err := p.Kill(); err == nil {
			killed = true
		}
	}
	if !killed {
		out, kerr := exec.Command("taskkill", "/PID", strconv.Itoa(info.PID), "/F").CombinedOutput()
		if kerr != nil {
			return fmt.Errorf("结束进程 PID %d 失败（可能需要管理员权限；若由开机任务以 SYSTEM 启动，请用管理员终端执行）: %s", info.PID, windowsToolOutput(out))
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && processAlive(info) {
		time.Sleep(100 * time.Millisecond)
	}
	_ = os.Remove(pidFile)
	if processAlive(info) {
		return fmt.Errorf("已发送结束信号，但进程 PID %d 仍在运行", info.PID)
	}
	fmt.Printf("已停止 (PID %d)\n", info.PID)
	return nil
}

func cmdStatus(cfgPath string) error {
	fmt.Printf("配置文件: %s\n", cfgPath)
	if cfg, err := LoadConfig(cfgPath); err != nil {
		fmt.Printf("配置: 读取失败: %v\n", err)
	} else {
		name, p, w := SelectRoute(cfg, time.Now())
		if w != nil {
			label := w.Name
			if label == "" {
				label = "未命名时段"
			}
			fmt.Printf("当前时段: %s (%s-%s) → %s\n", label, w.Start, w.End, name)
		} else {
			fmt.Printf("当前时段: 空闲（默认）→ %s\n", name)
		}
		fmt.Printf("监听地址: %s\n", cfg.Listen)
		fmt.Printf("自动路由模型名: %s\n", cfg.AutoModel)
		if cfg.DefaultModel != "" {
			fmt.Printf("默认模型: %s（覆盖时段路由，可在面板切换）\n", cfg.DefaultModel)
		} else {
			fmt.Printf("默认模型: 无（按时段自动路由）\n")
		}
		for _, model := range cfg.ModelNames() {
			route := cfg.Models[model]
			target := route.Provider
			if route.Model != "" {
				target += "/" + route.Model
			}
			fmt.Printf("  直连 %-16s → %s\n", model, target)
		}
		if p != nil {
			for _, proto := range p.EndpointNames() {
				ep, _ := p.Endpoint(proto)
				model := ep.Model
				if ep.override {
					model = "强制=" + model
				} else if model == "" {
					model = "(透传客户端 model)"
				} else {
					model += " (不强制)"
				}
				fmt.Printf("  端点 %-9s %s%s (model: %s)\n", proto,
					ep.base.Scheme+"://"+ep.base.Host, ep.base.Path, model)
			}
		}
	}

	if info, err := readPIDFile(pidFilePath(cfgPath)); err == nil {
		if processAlive(info) {
			fmt.Printf("后台进程: 运行中 (PID %d)\n", info.PID)
		} else {
			fmt.Printf("后台进程: 未运行（pid 文件残留: %s）\n", pidFilePath(cfgPath))
		}
	} else {
		fmt.Printf("后台进程: 未运行\n")
	}

	if autostartInstalled() {
		fmt.Printf("开机自启: 已安装（任务计划: %s）\n", autostartTaskName)
	} else {
		fmt.Printf("开机自启: 未安装\n")
	}
	return nil
}
