//go:build windows

package winfocus

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procFindWindowW              = user32.NewProc("FindWindowW")
	procShowWindow               = user32.NewProc("ShowWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procGetCurrentThreadId       = kernel32.NewProc("GetCurrentThreadId")
	procSendInput                = user32.NewProc("SendInput")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procMessageBoxW              = user32.NewProc("MessageBoxW")
)

const (
	swRestore = 9
	swShow    = 5

	wmClose     = 0x0010
	mbIconError = 0x00000010

	inputKeyboard  = 1
	keyeventfKeyUp = 0x0002
	vkControl      = 0x11
	vkShift        = 0x10
	vkF12          = 0x7B
)

type keyboardInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// winInput 必须与 Win32 INPUT 同尺寸（amd64 为 40 字节），union 取最大成员 mouseInput。
type winInput struct {
	inputType uint32
	padding   uint32
	mi        mouseInput
}

func mainWindowHwnd(title string) uintptr {
	// 按实际窗口标题查找（含版本号与开发模式后缀），避免误唤其他窗口。
	ptr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(ptr)))
	return hwnd
}

// BringMainWindowToFront 在托盘 / 任务栏二次启动时，把已隐藏或最小化的主窗口强制拉到前台。
// Wails 的 WindowShow 在无前台权限时可能只恢复而不置顶，这里用 AttachThreadInput 补一刀。
func BringMainWindowToFront(title string) {
	hwnd := mainWindowHwnd(title)
	if hwnd == 0 {
		return
	}

	iconic, _, _ := procIsIconic.Call(hwnd)
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	if iconic != 0 || visible == 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}

	fg, _, _ := procGetForegroundWindow.Call()
	fgTid, _, _ := procGetWindowThreadProcessId.Call(fg, 0)
	curTid, _, _ := procGetCurrentThreadId.Call()
	if fgTid != 0 && curTid != 0 && fgTid != curTid {
		procAttachThreadInput.Call(curTid, fgTid, 1)
		procSetForegroundWindow.Call(hwnd)
		procBringWindowToTop.Call(hwnd)
		procAttachThreadInput.Call(curTid, fgTid, 0)
		return
	}
	procSetForegroundWindow.Call(hwnd)
	procBringWindowToTop.Call(hwnd)
}

func keyboardEvent(vk uint16, keyUp bool) winInput {
	flags := uint32(0)
	if keyUp {
		flags = keyeventfKeyUp
	}
	var inp winInput
	inp.inputType = inputKeyboard
	ki := (*keyboardInput)(unsafe.Pointer(&inp.mi))
	ki.wVk = vk
	ki.dwFlags = flags
	return inp
}

func sendKeyboardEvents(events []winInput) error {
	if len(events) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		uintptr(unsafe.Sizeof(events[0])),
	)
	if n != uintptr(len(events)) {
		if err != nil && err.Error() != "The operation completed successfully." {
			return fmt.Errorf("SendInput: %v", err)
		}
		return fmt.Errorf("SendInput: sent %d of %d events", n, len(events))
	}
	return nil
}

// OpenDevTools 发送 Ctrl+Shift+F12，与 Wails WebView2 内置快捷键一致。
func OpenDevTools(title string) error {
	hwnd := mainWindowHwnd(title)
	if hwnd == 0 {
		return fmt.Errorf("找不到主窗口")
	}
	BringMainWindowToFront(title)
	events := []winInput{
		keyboardEvent(vkControl, false),
		keyboardEvent(vkShift, false),
		keyboardEvent(vkF12, false),
		keyboardEvent(vkF12, true),
		keyboardEvent(vkShift, true),
		keyboardEvent(vkControl, true),
	}
	if err := sendKeyboardEvents(events); err != nil {
		return err
	}
	return nil
}

// CloseWindow 向主窗口发送关闭消息，让 Wails 面板进程正常退出。
func CloseWindow(title string) {
	hwnd := mainWindowHwnd(title)
	if hwnd == 0 {
		return
	}
	procPostMessageW.Call(hwnd, wmClose, 0, 0)
}

// ShowError 弹出原生错误提示框（桌面双击启动失败时没有控制台可看）。
func ShowError(title, message string) {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	m, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconError)
}
