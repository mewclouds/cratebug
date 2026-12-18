//go:build windows

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop    = user32.NewProc("BringWindowToTop")
	procShowWindow          = user32.NewProc("ShowWindow")
	procIsIconic            = user32.NewProc("IsIconic")
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadID  = kernel32.NewProc("GetCurrentThreadId")
	swRestore               = uintptr(9)
)

// raiseWindowForeground brings this process's window to the front. Windows
// honours SetForegroundWindow from a background process only while it holds
// foreground rights transferred by the launching copy, and attaching to the
// foreground thread is the standard way to take them. Best-effort: failure
// leaves the window where it was.
func raiseWindowForeground() {
	hwnd := windowForPID(uint32(os.Getpid()))
	if hwnd == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	}
	currentThread, _, _ := procGetCurrentThreadID.Call()
	attachedTo := uintptr(0)
	if foreground, _, _ := procGetForegroundWindow.Call(); foreground != 0 && foreground != hwnd {
		if threadID, err := windows.GetWindowThreadProcessId(windows.HWND(foreground), nil); err == nil && threadID != 0 && uintptr(threadID) != currentThread {
			if attached, _, _ := procAttachThreadInput.Call(currentThread, uintptr(threadID), 1); attached != 0 {
				attachedTo = uintptr(threadID)
			}
		}
	}
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if attachedTo != 0 {
		procAttachThreadInput.Call(currentThread, attachedTo, 0)
	}
}

func windowForPID(pid uint32) uintptr {
	var found uintptr
	callback := windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var windowPID uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &windowPID); err == nil && windowPID == pid {
			found = hwnd
			return 0
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(callback, uintptr(unsafe.Pointer(nil)))
	return found
}
