//go:build windows

package daemon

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

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/logx"

	"golang.org/x/sys/windows"
)

const (
	createNewProcessGroup  = 0x00000200
	createNoWindow         = 0x08000000
	detachedProcess        = 0x00000008
	createBreakawayFromJob = 0x01000000
	stillActive            = 259 // STILL_ACTIVE
)

// hideConsoleAttr 避免 GUI 进程拉起 taskkill/schtasks 等控制台子进程时闪黑窗。
func hideConsoleAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

// backgroundCreationFlags 返回后台代理子进程的创建标志：
//   - DETACHED_PROCESS 不继承父进程控制台，关闭命令行窗口时不会收到控制台关闭事件；
//   - CREATE_NEW_PROCESS_GROUP 避免 Ctrl+C 等控制台信号传播到后台代理；
//   - CREATE_BREAKAWAY_FROM_JOB 尝试脱离终端所在的作业对象，否则从
//     Windows Terminal / ConPTY 执行 make upgrade 后关闭窗口，系统会随作业级联结束后台进程。
//
// 某些父作业不允许 breakaway（CreateProcess 返回拒绝访问），调用方会退回 withBreakaway=false 重试。
func backgroundCreationFlags(withBreakaway bool) uint32 {
	flags := uint32(createNewProcessGroup | detachedProcess)
	if withBreakaway {
		flags |= createBreakawayFromJob
	}
	return flags
}

// startBackground 启动后台代理子进程，并彻底脱离当前命令行窗口。
func startBackground(exe, cfgPath string, stderrFile *os.File) (*exec.Cmd, error) {
	// 第一次带 CREATE_BREAKAWAY_FROM_JOB；若父作业不允许 breakaway 则退回仅脱离控制台。
	for _, withBreakaway := range []bool{true, false} {
		cmd := exec.Command(exe, "run", "-c", cfgPath)
		cmd.Dir = filepath.Dir(exe)
		cmd.Stdout = stderrFile
		cmd.Stderr = stderrFile
		cmd.Env = append(os.Environ(), logx.DaemonEnvKey+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: backgroundCreationFlags(withBreakaway),
		}
		if err := cmd.Start(); err == nil {
			return cmd, nil
		} else if !withBreakaway {
			return nil, err
		}
	}
	return nil, errors.New("启动后台进程失败")
}

// ProcessAlive 用 OpenProcess 判断进程是否存活。
// 不用 tasklist：控制台子系统子进程会在桌面程序里闪一下黑窗。
// 不用 os.FindProcess/Signal(0)：Windows 上 Signal(0) 不受支持。
func ProcessAlive(info PIDInfo) bool {
	if info.PID <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(info.PID))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)

	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil || code != stillActive {
		return false
	}
	if info.Exe == "" {
		return true
	}
	path, err := processImagePath(h)
	if err != nil {
		// 进程在、但读不到镜像路径时仍视为存活（权限受限等）。
		return true
	}
	want := filepath.Clean(info.Exe)
	got := filepath.Clean(path)
	return strings.EqualFold(want, got) ||
		strings.EqualFold(filepath.Base(want), filepath.Base(got))
}

func processImagePath(h windows.Handle) (string, error) {
	var buf [windows.MAX_PATH + 1]uint16
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:size]), nil
}

// Start 在后台启动代理并写入 pid 文件。
func Start(cfgPath string) error {
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}

	if info, ok := LivingInstance(cfgPath); ok {
		return fmt.Errorf("%s 已在运行 (PID %d)", brand.Name, info.PID)
	}
	_ = os.Remove(ResolvePIDFile(cfgPath))
	RemoveLegacyPIDFiles(cfgPath)
	pidFile := PIDFilePath(cfgPath)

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
	stderrPath := filepath.Join(logDir, brand.Binary+".stderr.log")
	f, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("打开错误日志 %s 失败: %w", stderrPath, err)
	}
	defer f.Close()

	cmd, err := startBackground(exe, cfgPath, f)
	if err != nil {
		return fmt.Errorf("启动后台进程失败: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()

	if err := WritePIDFile(pidFile, pid); err != nil {
		fmt.Printf("警告: 写入 pid 文件 %s 失败: %v\n", pidFile, err)
	}

	// 稍等片刻，确认子进程没有立即退出（例如端口被占用、配置错误）。
	time.Sleep(800 * time.Millisecond)
	if !ProcessAlive(PIDInfo{PID: pid, Exe: exe}) {
		_ = os.Remove(pidFile)
		todayLog := logx.DailyLogPath(cfg.LogFile, time.Now())
		return fmt.Errorf("后台进程启动后立即退出，请查看日志:\n%s\n%s", todayLog, stderrPath)
	}

	fmt.Printf("已在后台启动 (PID %d)\n日志: %s\n", pid, logx.DailyLogPath(cfg.LogFile, time.Now()))
	return nil
}

// Stop 结束后台代理进程。
func Stop(cfgPath string) error {
	pidFile := ResolvePIDFile(cfgPath)
	info, err := ReadPIDFile(pidFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("未找到后台进程（没有 pid 文件）")
		}
		return err
	}
	if !ProcessAlive(info) {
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
		cmd := exec.Command("taskkill", "/PID", strconv.Itoa(info.PID), "/F")
		cmd.SysProcAttr = hideConsoleAttr()
		out, kerr := cmd.CombinedOutput()
		if kerr != nil {
			return fmt.Errorf("结束进程 PID %d 失败（可能需要管理员权限；若由开机任务以 SYSTEM 启动，请用管理员终端执行）: %s", info.PID, windowsToolOutput(out))
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && ProcessAlive(info) {
		time.Sleep(100 * time.Millisecond)
	}
	_ = os.Remove(pidFile)
	if ProcessAlive(info) {
		return fmt.Errorf("已发送结束信号，但进程 PID %d 仍在运行", info.PID)
	}
	fmt.Printf("已停止 (PID %d)\n", info.PID)
	return nil
}

// Status 打印配置、当前时段与后台进程状态。
func Status(cfgPath string) error {
	fmt.Printf("配置文件: %s\n", cfgPath)
	if cfg, err := config.LoadConfig(cfgPath); err != nil {
		fmt.Printf("配置: 读取失败: %v\n", err)
	} else {
		name, p, w := config.SelectRoute(cfg, time.Now())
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
				if ep.Overrides() {
					model = "强制=" + model
				} else if model == "" {
					model = "(透传客户端 model)"
				} else {
					model += " (不强制)"
				}
				fmt.Printf("  端点 %-9s %s%s (model: %s)\n", proto,
					ep.Base().Scheme+"://"+ep.Base().Host, ep.Base().Path, model)
			}
		}
	}

	pidFile := ResolvePIDFile(cfgPath)
	if info, err := ReadPIDFile(pidFile); err == nil {
		if ProcessAlive(info) {
			fmt.Printf("后台进程: 运行中 (PID %d)\n", info.PID)
		} else {
			fmt.Printf("后台进程: 未运行（pid 文件残留: %s）\n", pidFile)
		}
	} else {
		fmt.Printf("后台进程: 未运行\n")
	}

	if AutostartEnabled() {
		fmt.Printf("开机自启: 已开启（当前用户登录启动）\n")
	} else {
		fmt.Printf("开机自启: 未开启\n")
	}
	return nil
}
