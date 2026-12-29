//go:build windows

package pluginhost

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	user32DLL              = syscall.NewLazyDLL("user32.dll")
	procEnumWindows        = user32DLL.NewProc("EnumWindows")
	procGetWindowThreadPID = user32DLL.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible    = user32DLL.NewProc("IsWindowVisible")
	procGetWindow          = user32DLL.NewProc("GetWindow")
)

const gwOwner = 4

func findCurrentProcessMainHWND() uintptr {
	myPID := uint32(os.Getpid())
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var pid uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != myPID {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		owner, _, _ := procGetWindow.Call(hwnd, gwOwner)
		if owner != 0 {
			return 1
		}
		found = hwnd
		return 0
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

func hideProcessWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
