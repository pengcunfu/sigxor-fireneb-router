//go:build windows

package daemon

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcessList = modKernel32.NewProc("GetConsoleProcessList")
	procGetConsoleWindow      = modKernel32.NewProc("GetConsoleWindow")
	procFreeConsole           = modKernel32.NewProc("FreeConsole")
	procAttachConsole         = modKernel32.NewProc("AttachConsole")
	modUser32                 = syscall.NewLazyDLL("user32.dll")
	procShowWindow            = modUser32.NewProc("ShowWindow")
)

const (
	swHide              = 0
	attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS (-1)
)

// AttachParentConsole 让 windowsgui 子系统进程挂到父终端，
// 这样在 cmd/PowerShell 里执行 status/stop 等仍能看到输出。
// 双击启动或 stdout 已被重定向到管道/文件时不做处理。
func AttachParentConsole() {
	if HasConsole() {
		return
	}
	// 宿主已把 stdout 接到管道/文件（重定向、CI 捕获）时保持原样。
	if stdoutIsPipeOrFile() {
		return
	}
	r, _, _ := procAttachConsole.Call(attachParentProcess)
	if r == 0 {
		return
	}
	// GUI 子系统启动时标准句柄无效，挂接后必须重开 CONOUT$/CONIN$ 并 SetStdHandle。
	if out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		_ = windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, windows.Handle(out.Fd()))
		_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(out.Fd()))
		os.Stdout = out
		os.Stderr = out
	}
	if in, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
		_ = windows.SetStdHandle(windows.STD_INPUT_HANDLE, windows.Handle(in.Fd()))
		os.Stdin = in
	}
}

func stdoutIsPipeOrFile() bool {
	h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return false
	}
	t, err := windows.GetFileType(h)
	if err != nil {
		return false
	}
	return t == windows.FILE_TYPE_DISK || t == windows.FILE_TYPE_PIPE
}

// HasConsole 判断当前进程是否已关联控制台窗口。
func HasConsole() bool {
	hwnd, _, _ := procGetConsoleWindow.Call()
	return hwnd != 0
}

// HideOrphanConsole 在双击启动（本进程独占控制台）时隐藏并脱离控制台。
// 桌面子系统（windowsgui）双击通常根本没有控制台；此函数主要兼容旧控制台子系统构建。
// 返回 true 表示已脱离，调用方应按后台模式运行。
func HideOrphanConsole() bool {
	var pids [8]uint32
	n, _, _ := procGetConsoleProcessList.Call(
		uintptr(unsafe.Pointer(&pids[0])),
		uintptr(len(pids)),
	)
	if n != 1 {
		return false
	}
	if hwnd, _, _ := procGetConsoleWindow.Call(); hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}
	_, _, _ = procFreeConsole.Call()
	return true
}

// IsGUILaunch 表示应按托盘/后台方式启动（典型：资源管理器双击）。
// Windows Terminal 等把 stdout 接到 ConPTY 管道，仍视为前台 CLI。
func IsGUILaunch() bool {
	if HasConsole() {
		return HideOrphanConsole()
	}
	if stdoutIsPipeOrFile() {
		return false
	}
	return true
}
