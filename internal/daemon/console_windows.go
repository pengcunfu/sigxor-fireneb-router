//go:build windows

package daemon

import (
	"os"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcessList = modKernel32.NewProc("GetConsoleProcessList")
	procGetConsoleWindow      = modKernel32.NewProc("GetConsoleWindow")
	procFreeConsole           = modKernel32.NewProc("FreeConsole")
	procAttachConsole         = modKernel32.NewProc("AttachConsole")
	procWriteConsoleW         = modKernel32.NewProc("WriteConsoleW")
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
	if !HasConsole() {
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
	redirectConsoleUTF8()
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
	if t == windows.FILE_TYPE_DISK || t == windows.FILE_TYPE_PIPE {
		return true
	}
	// NUL 等字符设备不是控制台句柄，同样视为已重定向，避免覆盖 /dev/null。
	if t == windows.FILE_TYPE_CHAR {
		var mode uint32
		return windows.GetConsoleMode(h, &mode) != nil
	}
	return false
}

// consoleFlushes 保存控制台输出泵的收尾函数，FlushConsole 按序关闭写端并等待排空。
var consoleFlushes []func()

// FlushConsole 等待 UTF-8 控制台输出泵写完剩余数据，进程退出前调用。
func FlushConsole() {
	for _, flush := range consoleFlushes {
		flush()
	}
	consoleFlushes = nil
}

// redirectConsoleUTF8 把指向控制台的 os.Stdout / os.Stderr 换成管道，
// 由后台泵把 Go 写出的 UTF-8 转成 UTF-16 调 WriteConsoleW。
// 直接 WriteFile 时控制台按当前代码页（如 CP936）解码 UTF-8 字节，会显示乱码。
func redirectConsoleUTF8() {
	outH := consoleHandleOf(os.Stdout)
	errH := consoleHandleOf(os.Stderr)
	if outH == 0 && errH == 0 {
		return
	}
	var outPipe *os.File
	if outH != 0 {
		if pw, done := startConsolePump(outH); pw != nil {
			outPipe = pw
			os.Stdout = pw
			consoleFlushes = append(consoleFlushes, func() {
				_ = pw.Close()
				<-done
			})
		}
	}
	if errH != 0 {
		if outH != 0 && errH == outH && outPipe != nil {
			os.Stderr = outPipe
			return
		}
		if pw, done := startConsolePump(errH); pw != nil {
			os.Stderr = pw
			consoleFlushes = append(consoleFlushes, func() {
				_ = pw.Close()
				<-done
			})
		}
	}
}

func consoleHandleOf(f *os.File) windows.Handle {
	if f == nil {
		return 0
	}
	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return 0
	}
	return h
}

func startConsolePump(h windows.Handle) (*os.File, chan struct{}) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pr.Close()
		buf := make([]byte, 4096)
		var pending []byte
		for {
			n, err := pr.Read(buf)
			if n > 0 {
				pending = append(pending, buf[:n]...)
				if cut := completeUTF8Prefix(pending); cut > 0 {
					writeConsoleUTF8(h, pending[:cut])
					pending = append(pending[:0], pending[cut:]...)
				}
			}
			if err != nil {
				if len(pending) > 0 {
					writeConsoleUTF8(h, pending)
				}
				return
			}
		}
	}()
	return pw, done
}

// completeUTF8Prefix 返回 b 中完整 UTF-8 字符的字节数，末尾不完整字符留待下次拼接。
func completeUTF8Prefix(b []byte) int {
	i := 0
	for i < len(b) {
		if !utf8.FullRune(b[i:]) {
			break
		}
		_, size := utf8.DecodeRune(b[i:])
		i += size
	}
	return i
}

func writeConsoleUTF8(h windows.Handle, data []byte) {
	if len(data) == 0 {
		return
	}
	u16 := utf16.Encode([]rune(string(data)))
	for len(u16) > 0 {
		var written uint32
		r, _, _ := procWriteConsoleW.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&u16[0])),
			uintptr(len(u16)),
			uintptr(unsafe.Pointer(&written)),
			0,
		)
		if r == 0 || written == 0 {
			return
		}
		u16 = u16[written:]
	}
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
