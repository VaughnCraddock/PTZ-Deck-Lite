//go:build windows

// tray_windows.go — the Windows system tray icon, pure Go, no CGo
// (same lazy-DLL syscall pattern as hid_windows.go / winmgr_windows.go,
// so the Windows .exe still cross-compiles from Linux).
//
// What it gives Vaughn (2026-12-04, from the Kingdom Hall setup):
//   - A visible icon by the clock with the tooltip "PTZ Deck Lite",
//     so he can SEE the app is running even though the build has no
//     console window (it is a GUI-subsystem .exe).
//   - Double-click the icon (or menu → Open settings) reopens the
//     settings page at http://localhost:8088 in the default browser.
//     Closing that browser tab never stops the app — the web server
//     and the deck listener keep running in the background.
//   - Menu → Restart relaunches the app (a fresh copy of the same
//     .exe, started with --tray-restart-wait) and shuts this one down.
//   - Menu → Quit stops the HTTP server and the deck listener and
//     exits the process.
//
// Plumbing: a hidden message-only window receives the tray callbacks
// (Shell_NotifyIcon), a message loop on a locked OS thread pumps them,
// and the right-click menu is a native popup (TrackPopupMenu).
package services

import (
	"bytes"
	"fmt"
	"image/png"
	"runtime"
	"syscall"
	"unsafe"

	"ptzdecklite/assets"
)

var (
	shell32DLL = syscall.NewLazyDLL("shell32.dll")
	gdi32DLL   = syscall.NewLazyDLL("gdi32.dll")

	procShellNotifyIcon  = shell32DLL.NewProc("Shell_NotifyIconW")
	procRegisterClassEx  = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32DLL.NewProc("CreateWindowExW")
	procDefWindowProc    = user32DLL.NewProc("DefWindowProcW")
	procDestroyWindow    = user32DLL.NewProc("DestroyWindow")
	procGetMessage       = user32DLL.NewProc("GetMessageW")
	procTranslateMessage = user32DLL.NewProc("TranslateMessage")
	procDispatchMessage  = user32DLL.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32DLL.NewProc("PostQuitMessage")
	procCreatePopupMenu  = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenu       = user32DLL.NewProc("AppendMenuW")
	procDestroyMenu      = user32DLL.NewProc("DestroyMenu")
	procTrackPopupMenu   = user32DLL.NewProc("TrackPopupMenu")
	procGetCursorPos     = user32DLL.NewProc("GetCursorPos")
	procCreateIconIndir  = user32DLL.NewProc("CreateIconIndirect")
	procGetModuleHandle  = kernel32DLL.NewProc("GetModuleHandleW")
	procCreateDIBSection = gdi32DLL.NewProc("CreateDIBSection")
	procCreateBitmap     = gdi32DLL.NewProc("CreateBitmap")
	procDeleteObject     = gdi32DLL.NewProc("DeleteObject")
)

const (
	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nimSetVersion = 0x00000004

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	notifyIconVersion4 = 4

	wmDestroy       = 0x0002
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B
	wmTrayCallback  = 0x8001 // WM_APP + 1: Shell_NotifyIcon callback

	mfString  = 0x00000000
	mfChecked = 0x00000008

	tpmLeftAlign   = 0x0000
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100

	// Menu item IDs.
	trayCmdOpen      = 1
	trayCmdRestart   = 2
	trayCmdQuit      = 3
	trayCmdNetwork   = 4
	trayCmdNumPad    = 5
	trayCmdAssistant = 6

	// HWND_MESSAGE ((HWND)-3): parent for a message-only window.
	hwndMessageParent = ^uintptr(2)
)

// notifyIconData mirrors NOTIFYICONDATAW (the full Vista+ layout;
// Go's field alignment matches the C struct, sizeof = 976 on amd64).
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeout         uint32 // doubles as uVersion for NIM_SETVERSION
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winPoint struct{ x, y int32 }

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type iconInfo struct {
	fIcon    int32 // BOOL
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

var (
	trayAct  trayActions
	trayHwnd uintptr
)

// startTray puts the icon in the tray and pumps its messages on a
// dedicated locked OS thread (Win32 message loops are per-thread).
// It never blocks the caller.
func startTray(a trayActions) {
	trayAct = a
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := runTrayLoop(); err != nil {
			fmt.Println("[tray]", err)
		}
	}()
}

func runTrayLoop() error {
	hInstance, _, _ := procGetModuleHandle.Call(0)
	className, err := syscall.UTF16PtrFromString("PTZDeckLiteTrayWindow")
	if err != nil {
		return err
	}
	var wc wndClassEx
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	wc.lpfnWndProc = syscall.NewCallback(trayWndProc)
	wc.hInstance = hInstance
	wc.lpszClassName = className
	if r, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW failed: %v", callErr)
	}
	title, _ := syscall.UTF16PtrFromString("PTZ Deck Lite")
	hwnd, _, callErr := procCreateWindowEx.Call(0,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0, hwndMessageParent, 0, hInstance, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %v", callErr)
	}
	trayHwnd = hwnd

	var nid notifyIconData
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = makeTrayIcon()
	tip, _ := syscall.UTF16FromString("PTZ Deck Lite v" + appVersion)
	copy(nid.szTip[:], tip)
	if r, _, _ := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r == 0 {
		return fmt.Errorf("Shell_NotifyIconW(NIM_ADD) failed")
	}
	// Modern (v4) callback behaviour, then keep the icon's data around
	// so WM_DESTROY can remove the icon again.
	nid.uTimeout = notifyIconVersion4
	procShellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&nid)))
	fmt.Println("[tray] Icon is in the system tray — right-click it for Open settings / Restart / Quit.")

	var m winMsg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || r == ^uintptr(0) { // WM_QUIT or error
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	return nil
}

func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmTrayCallback:
		// With NOTIFYICON_VERSION_4 the event is in the low word of
		// lParam; masking keeps this correct for v3 callbacks too.
		switch lParam & 0xFFFF {
		case wmLButtonDblClk:
			if trayAct.openSettings != nil {
				trayAct.openSettings()
			}
		case wmContextMenu, wmRButtonUp:
			trayShowMenu(hwnd)
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
	return r
}

// trayShowMenu pops the right-click menu at the cursor and acts on
// the pick. TPM_RETURNCMD makes TrackPopupMenu hand back the chosen
// item ID instead of posting WM_COMMAND.
func trayShowMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	add := func(id uintptr, text string) {
		t, _ := syscall.UTF16PtrFromString(text)
		procAppendMenu.Call(menu, mfString, id, uintptr(unsafe.Pointer(t)))
	}
	addChecked := func(id uintptr, text string, checked bool) {
		t, _ := syscall.UTF16PtrFromString(text)
		flags := uintptr(mfString)
		if checked {
			flags |= mfChecked
		}
		procAppendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(t)))
	}
	add(trayCmdOpen, "Open settings")
	if trayAct.networkAccess != nil {
		addChecked(trayCmdNetwork, "Allow network access (phones/tablets)", trayAct.networkAccess())
	}
	if trayAct.numPadEnabled != nil {
		// Honest tick (v2.5.0 fix pass): the menu is rebuilt on
		// every right-click, so it can reflect capture truth at
		// this moment — the setting being on is not the same as
		// the hook running. Enabled-but-not-capturing shows
		// unticked with the reason in the label; the click still
		// toggles the setting exactly as before.
		label := "Number Pad Mode"
		checked := trayAct.numPadEnabled()
		if checked && trayAct.numPadActive != nil && !trayAct.numPadActive() {
			label = "Number Pad Mode — NOT capturing (see Settings)"
			checked = false
		}
		addChecked(trayCmdNumPad, label, checked)
	}
	if trayAct.toggleAssistant != nil {
		add(trayCmdAssistant, "Show/hide number pad window")
	}
	add(trayCmdRestart, "Restart")
	add(trayCmdQuit, "Quit")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// Without this the menu would not dismiss when clicking elsewhere.
	procSetForegroundWindow.Call(hwnd)
	sel, _, _ := procTrackPopupMenu.Call(menu,
		tpmLeftAlign|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	switch sel {
	case trayCmdOpen:
		if trayAct.openSettings != nil {
			trayAct.openSettings()
		}
	case trayCmdNetwork:
		if trayAct.setNetworkAccess != nil && trayAct.networkAccess != nil {
			trayAct.setNetworkAccess(!trayAct.networkAccess())
		}
	case trayCmdNumPad:
		if trayAct.setNumPadEnabled != nil && trayAct.numPadEnabled != nil {
			trayAct.setNumPadEnabled(!trayAct.numPadEnabled())
		}
	case trayCmdAssistant:
		if trayAct.toggleAssistant != nil {
			trayAct.toggleAssistant()
		}
	case trayCmdRestart:
		if trayAct.restart != nil {
			trayAct.restart()
		}
		procDestroyWindow.Call(hwnd)
	case trayCmdQuit:
		if trayAct.quit != nil {
			trayAct.quit()
		}
		procDestroyWindow.Call(hwnd)
	}
}

// makeTrayIcon builds the tray HICON at runtime — no .ico file, no
// extra deliverable (the 2-file rule). Pixels come from the embedded
// concept-3 artwork (icon-32.png, v2.0.0); if that ever fails to
// decode, it falls back to the original drawn glyph: a dark rounded
// square, a gold ring (a camera lens), and a white centre dot, drawn
// with 4x4 supersampling so the edges are smooth at tray size.
func makeTrayIcon() uintptr {
	const size = 32
	const ss = 4 // supersamples per axis
	// px holds BGRA bytes, matching a 32bpp top-down DIB.
	px := make([]byte, size*size*4)
	pngOK := false
	if img, err := png.Decode(bytes.NewReader(assets.Icon32PNG)); err == nil && img.Bounds().Dx() == size && img.Bounds().Dy() == size {
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				r, g, b, a := img.At(x, y).RGBA()
				i := (y*size + x) * 4
				px[i+0] = byte(b >> 8)
				px[i+1] = byte(g >> 8)
				px[i+2] = byte(r >> 8)
				px[i+3] = byte(a >> 8)
			}
		}
		pngOK = true
	}
	if !pngOK {
		inside := func(x, y float64, inset, radius float64) bool {
			// Rounded-rect test for the square [inset, size-inset).
			if x < inset || x >= size-inset || y < inset || y >= size-inset {
				return false
			}
			cx := max(inset+radius, min(size-inset-radius, x))
			cy := max(inset+radius, min(size-inset-radius, y))
			dx, dy := x-cx, y-cy
			return dx*dx+dy*dy <= radius*radius
		}
		// Composite: colour = average over covered samples, alpha =
		// coverage fraction * 255.
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				var sumR, sumG, sumB, cov float64
				for sy := 0; sy < ss; sy++ {
					for sx := 0; sx < ss; sx++ {
						fx := float64(x) + (float64(sx)+0.5)/ss
						fy := float64(y) + (float64(sy)+0.5)/ss
						if !inside(fx, fy, 0.5, 7) {
							continue
						}
						cov++
						r, g, b := 23.0, 26.0, 33.0
						dx, dy := fx-size/2, fy-size/2
						d2 := dx*dx + dy*dy
						switch {
						case d2 <= 3.4*3.4:
							r, g, b = 245, 245, 245
						case d2 <= 8.8*8.8:
							r, g, b = 233, 178, 34
						}
						sumR += r
						sumG += g
						sumB += b
					}
				}
				i := (y*size + x) * 4
				if cov > 0 {
					px[i+0] = byte(sumB / cov)
					px[i+1] = byte(sumG / cov)
					px[i+2] = byte(sumR / cov)
					px[i+3] = byte(cov / (ss * ss) * 255)
				}
			}
		}
	}

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = size
	bi.bmiHeader.biHeight = -size // top-down, matches px order
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	var bits unsafe.Pointer
	hbmColor, _, _ := procCreateDIBSection.Call(0,
		uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmColor == 0 || bits == nil {
		return 0
	}
	dst := unsafe.Slice((*byte)(bits), size*size*4)
	copy(dst, px)

	// AND mask: bit set = transparent. 32px wide → 4 bytes per row.
	mask := make([]byte, size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if px[(y*size+x)*4+3] < 128 {
				mask[y*4+x/8] |= 1 << (7 - uint(x%8))
			}
		}
	}
	hbmMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	if hbmMask == 0 {
		procDeleteObject.Call(hbmColor)
		return 0
	}
	ii := iconInfo{fIcon: 1, hbmMask: hbmMask, hbmColor: hbmColor}
	hIcon, _, _ := procCreateIconIndir.Call(uintptr(unsafe.Pointer(&ii)))
	procDeleteObject.Call(hbmColor)
	procDeleteObject.Call(hbmMask)
	return hIcon
}
