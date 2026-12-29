//go:build windows

// winmgr_windows.go — the Windows half of the window-control buttons:
// enumerate monitors and top-level windows, move windows between
// displays, maximize them fullscreen, minimize and park them — all
// through user32.dll / kernel32.dll lazy calls, no CGo, same pattern
// as hid_windows.go.
package services

import (
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procEnumDisplayMonitors      = user32DLL.NewProc("EnumDisplayMonitors")
	procGetMonitorInfo           = user32DLL.NewProc("GetMonitorInfoW")
	procGetWindowTextW           = user32DLL.NewProc("GetWindowTextW")
	procGetWindowTextLength      = user32DLL.NewProc("GetWindowTextLengthW")
	procGetClassName             = user32DLL.NewProc("GetClassNameW")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetWindowLongPtr         = user32DLL.NewProc("GetWindowLongPtrW")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procShowWindow               = user32DLL.NewProc("ShowWindow")
	procSetWindowPos             = user32DLL.NewProc("SetWindowPos")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procSetForegroundWindow      = user32DLL.NewProc("SetForegroundWindow")
	procOpenProcess              = kernel32DLL.NewProc("OpenProcess")
	procQueryFullProcessImage    = kernel32DLL.NewProc("QueryFullProcessImageNameW")
	procCloseHandle              = kernel32DLL.NewProc("CloseHandle")
)

const (
	swMinimize = 6
	swMaximize = 3
	swRestore  = 9

	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
	monitorPrimary = 0x0001

	wsExTopmost = 0x00000008

	processQueryLimitedInformation = 0x1000
)

// gwlExstyle is GWL_EXSTYLE (-20) for GetWindowLongPtrW. A var, not
// a const: vet rejects the constant-folded negative -> uintptr
// conversion at the call site.
var gwlExstyle = int32(-20)

type rect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfoEx struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
	szDevice  [32]uint16
}

func platWindowErr() error { return nil }

// platOpenFolder opens dir in Windows Explorer (v2.4.0: the Settings
// view's "Open settings folder" button).
func platOpenFolder(dir string) error {
	return exec.Command("explorer.exe", dir).Start()
}

func platProcessName(pid uint32) string {
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 512)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImage.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:size]))
}

func platListWindows() []winTarget {
	var out []winTarget
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var rc rect
		procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if rc.Right-rc.Left <= 0 || rc.Bottom-rc.Top <= 0 {
			// No real on-screen size: a helper/system window, skip it.
			// (Zero-title windows are NOT skipped: WinUI frame windows
			// like JW Library report an empty Win32 title — the name
			// only exists at the UI Automation level — so a title test
			// here would drop the very windows we need to find.)
			return 1
		}
		title := ""
		if n, _, _ := procGetWindowTextLength.Call(hwnd); n > 0 {
			tbuf := make([]uint16, n+2)
			procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&tbuf[0])), uintptr(len(tbuf)))
			title = syscall.UTF16ToString(tbuf)
		}
		cbuf := make([]uint16, 256)
		procGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&cbuf[0])), uintptr(len(cbuf)))
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		iconic, _, _ := procIsIconic.Call(hwnd)
		exstyle, _, _ := procGetWindowLongPtr.Call(hwnd, uintptr(gwlExstyle))
		out = append(out, winTarget{
			HWND:      hwnd,
			PID:       pid,
			Process:   platProcessName(pid),
			Title:     title,
			Class:     syscall.UTF16ToString(cbuf),
			X:         rc.Left,
			Y:         rc.Top,
			W:         rc.Right - rc.Left,
			H:         rc.Bottom - rc.Top,
			Minimized: iconic != 0,
			Topmost:   exstyle&wsExTopmost != 0,
		})
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return out
}

func platListDisplays() []displayInfo {
	var out []displayInfo
	cb := syscall.NewCallback(func(hmon uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
		var mi monitorInfoEx
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		r, _, _ := procGetMonitorInfo.Call(hmon, uintptr(unsafe.Pointer(&mi)))
		if r == 0 {
			return 1
		}
		out = append(out, displayInfo{
			Index:   len(out) + 1,
			Name:    syscall.UTF16ToString(mi.szDevice[:]),
			Primary: mi.dwFlags&monitorPrimary != 0,
			X:       mi.rcMonitor.Left,
			Y:       mi.rcMonitor.Top,
			W:       mi.rcMonitor.Right - mi.rcMonitor.Left,
			H:       mi.rcMonitor.Bottom - mi.rcMonitor.Top,
		})
		return 1
	})
	procEnumDisplayMonitors.Call(0, 0, cb, 0)
	return out
}

func platShowFullscreen(hwnd uintptr, d displayInfo) {
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	}
	// Move fully onto the target display first, then maximize there.
	procSetWindowPos.Call(hwnd, 0, uintptr(d.X), uintptr(d.Y), uintptr(d.W), uintptr(d.H), swpNoZOrder)
	procShowWindow.Call(hwnd, swMaximize)
	procSetForegroundWindow.Call(hwnd)
}

func platMinimize(hwnd uintptr) {
	procShowWindow.Call(hwnd, swMinimize)
}

// platMaximize (v3.11.0, for the window-maximize macro button):
// maximize in place, on whichever display the window already
// lives, and bring it to the front.
func platMaximize(hwnd uintptr) {
	procShowWindow.Call(hwnd, swMaximize)
	procSetForegroundWindow.Call(hwnd)
}

// platParkMinimized moves a window's restore position onto the given
// (main) display and minimizes it, so it ends up as a taskbar button
// whose home is the main display, off the program display.
func platParkMinimized(hwnd uintptr, d displayInfo) {
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	}
	var rc rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := rc.Right-rc.Left, rc.Bottom-rc.Top
	if w <= 0 || h <= 0 {
		w, h = 1280, 800
	}
	procSetWindowPos.Call(hwnd, 0, uintptr(d.X+40), uintptr(d.Y+40), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
	procShowWindow.Call(hwnd, swMinimize)
}
