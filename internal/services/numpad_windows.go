//go:build windows

// numpad_windows.go — the Windows half of Number Pad Mode
// (NUMPAD-DESIGN.md): a WH_KEYBOARD_LL low-level keyboard hook and
// the always-on-top assistant window, pure Go, no CGo — the same
// lazy-DLL syscall pattern as hid_windows.go / tray_windows.go.
//
// One dedicated OS thread owns both the hook and the window: a
// low-level hook needs a message loop on its installing thread,
// and a window receives its messages from its creating thread's
// loop, so one loop serves both. The hook callback itself does
// nothing but decide + enqueue (low-level hooks have a system
// timeout — a slow callback gets silently unhooked by Windows);
// all dispatch happens on the controller's goroutine (numpad.go).
package services

import (
	"fmt"
	"hash/fnv"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"ptzdecklite/internal/models"
)

var (
	procSetWindowsHookEx    = user32DLL.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32DLL.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32DLL.NewProc("CallNextHookEx")
	procGetCurrentThreadID  = kernel32DLL.NewProc("GetCurrentThreadId")
	procPostThreadMessage   = user32DLL.NewProc("PostThreadMessageW")
	procPostMessage         = user32DLL.NewProc("PostMessageW")
	procGetClientRect       = user32DLL.NewProc("GetClientRect")
	procInvalidateRect      = user32DLL.NewProc("InvalidateRect")
	procBeginPaint          = user32DLL.NewProc("BeginPaint")
	procEndPaint            = user32DLL.NewProc("EndPaint")
	procCreateCompatibleDC  = gdi32DLL.NewProc("CreateCompatibleDC")
	procDeleteDC            = gdi32DLL.NewProc("DeleteDC")
	procSelectObject        = gdi32DLL.NewProc("SelectObject")
	procStretchBlt          = gdi32DLL.NewProc("StretchBlt")
	procSetStretchBltMode   = gdi32DLL.NewProc("SetStretchBltMode")
	procCreateSolidBrush    = gdi32DLL.NewProc("CreateSolidBrush")
	procFillRect            = user32DLL.NewProc("FillRect")
	procFrameRect           = user32DLL.NewProc("FrameRect")
	procDrawText            = user32DLL.NewProc("DrawTextW")
	procSetBkMode           = gdi32DLL.NewProc("SetBkMode")
	procSetTextColor        = gdi32DLL.NewProc("SetTextColor")
	procSystemParameters    = user32DLL.NewProc("SystemParametersInfoW")
)

const (
	whKeyboardLL = 13
	hcAction     = 0

	llkhfExtended = 0x01
	llkhfInjected = 0x10

	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105
	wmQuitMsg    = 0x0012
	wmPaint      = 0x000F
	wmClose      = 0x0010
	wmMove       = 0x0003
	wmMouseActiv = 0x0021
	wmEraseBkgnd = 0x0014

	maNoActivate = 3

	wsCaption    = 0x00C00000
	wsSysMenu    = 0x00080000
	wsExToolWin  = 0x00000080
	wsExNoActive = 0x08000000
	// wsExTopmost (0x08) is already defined in winmgr_windows.go.

	swHide           = 0
	swShowNoActivate = 4

	spiGetWorkArea = 0x0030

	dtCenter     = 0x0001
	dtVCenter    = 0x0004
	dtSingleLine = 0x0020
	dtNoPrefix   = 0x0800

	bkTransparent = 1
	colorOnColor  = 3 // SetStretchBltMode value

	// App-private messages on the assistant window.
	wmAssistantRefresh = 0x8003 // WM_APP + 3: assignments changed, repaint
	wmAssistantShow    = 0x8004 // WM_APP + 4: wParam 1 = show, 0 = hide
)

// kbdLLHookStruct mirrors KBDLLHOOKSTRUCT.
type kbdLLHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

// npActiveCtl is the controller the hook callback feeds. Set just
// before the hook is installed and cleared after it is removed;
// only one hook ever exists (the manager owns the lifecycle).
var npActiveCtl *numPadController

var npHookCallback = syscall.NewCallback(npHookProc)

// npHookProc is the WH_KEYBOARD_LL callback. It must be fast: read
// the event, run the pure decision, enqueue if swallowed, return.
// No I/O, no logging, no camera work happens here.
// lParam arrives as unsafe.Pointer (not uintptr) so the struct
// cast below is a pointer-to-pointer conversion — the uintptr
// form trips go vet's unsafeptr check (fix pass, finding 7).
func npHookProc(nCode int, wParam uintptr, lParam unsafe.Pointer) uintptr {
	if nCode == hcAction {
		if ctl := npActiveCtl; ctl != nil {
			down := wParam == wmKeyDown || wParam == wmSysKeyDown
			up := wParam == wmKeyUp || wParam == wmSysKeyUp
			if down || up {
				ks := (*kbdLLHookStruct)(lParam)
				ev := rawKeyEvent{
					Scan:     uint16(ks.scanCode),
					Extended: ks.flags&llkhfExtended != 0,
					Down:     down,
					Injected: ks.flags&llkhfInjected != 0,
				}
				if idx, swallow := ctl.Decide(ev); swallow {
					ctl.EnqueueKey(idx, down)
					return 1 // swallow: the keystroke goes no further
				}
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, uintptr(lParam))
	return r
}

// winNumPad is the Windows numPadPlatform: hook thread + assistant
// window state. Fields touched by the window thread are only
// touched there, except where atomics/messages say otherwise.
type winNumPad struct {
	mu        sync.Mutex
	running   bool
	threadID  uint32
	hwnd      uintptr
	done      chan struct{}
	ctl       *numPadController
	wantShow  atomic.Bool
	visible   atomic.Bool
	classOnce sync.Once
	classErr  error

	// Assistant bitmap cache (window thread only).
	cellBmp [models.NumPadKeyCount]uintptr
	cellSig [models.NumPadKeyCount]string
}

func newPlatformNumPad() numPadPlatform { return &winNumPad{} }

// Start installs the hook on a fresh dedicated thread and blocks
// until the install result is known — a failure is returned, never
// hidden, so the manager can report the mode as not capturing.
//
// Idempotent (fix pass, finding 6): the running flag is claimed
// under the mutex BEFORE the thread spawns, so concurrent Starts
// cannot each spawn a hook thread (Stop only ever quits the last
// thread — a second thread would leak a live hook). A failed start
// releases the claim again.
func (w *winNumPad) Start(ctl *numPadController) error {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return nil
	}
	w.running = true
	w.ctl = ctl
	w.done = make(chan struct{})
	w.mu.Unlock()

	ctl.onState = func(idx int, down bool) { w.repaint() }
	npActiveCtl = ctl
	result := make(chan error, 1)
	go w.run(result)
	if err := <-result; err != nil {
		npActiveCtl = nil
		<-w.done
		w.mu.Lock()
		w.running = false
		w.mu.Unlock()
		return err
	}
	return nil
}

func (w *winNumPad) run(result chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(w.done)

	tid, _, _ := procGetCurrentThreadID.Call()
	w.mu.Lock()
	w.threadID = uint32(tid)
	w.mu.Unlock()

	hMod, _, _ := procGetModuleHandle.Call(0)
	hook, _, callErr := procSetWindowsHookEx.Call(whKeyboardLL, npHookCallback, hMod, 0)
	if hook == 0 {
		result <- fmt.Errorf("SetWindowsHookExW(WH_KEYBOARD_LL) failed: %v", callErr)
		return
	}
	// The assistant window lives on this same thread. A window
	// failure is NOT fatal to capture — log it and carry on with
	// the hook alone.
	if hwnd := w.createAssistantWindow(); hwnd != 0 {
		w.mu.Lock()
		w.hwnd = hwnd
		w.mu.Unlock()
		if w.wantShow.Load() {
			procShowWindow.Call(hwnd, swShowNoActivate)
			w.visible.Store(true)
		}
	} else {
		logf("[numpad] The on-screen number pad window could not be created — key capture still works")
	}
	result <- nil

	var m winMsg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || r == ^uintptr(0) { // WM_QUIT or error
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	procUnhookWindowsHookEx.Call(hook)
	npActiveCtl = nil
	w.mu.Lock()
	hwnd := w.hwnd
	w.hwnd = 0
	w.mu.Unlock()
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
	}
	w.visible.Store(false)
}

// Stop posts WM_QUIT to the hook thread and waits for it to finish
// (unhook + window teardown happen on that thread).
func (w *winNumPad) Stop() {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return
	}
	w.running = false
	tid := w.threadID
	done := w.done
	w.mu.Unlock()
	procPostThreadMessage.Call(uintptr(tid), wmQuitMsg, 0, 0)
	<-done
	numPadFlushAssistantPos()
}

func (w *winNumPad) SetAssistantVisible(v bool) {
	w.wantShow.Store(v)
	w.mu.Lock()
	hwnd := w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		wp := uintptr(0)
		if v {
			wp = 1
		}
		procPostMessage.Call(hwnd, wmAssistantShow, wp, 0)
	} else if !v {
		w.visible.Store(false)
	}
}

func (w *winNumPad) AssistantVisible() bool { return w.visible.Load() }

func (w *winNumPad) RefreshAssistant() {
	w.mu.Lock()
	hwnd := w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		procPostMessage.Call(hwnd, wmAssistantRefresh, 0, 0)
	}
}

func (w *winNumPad) repaint() {
	w.mu.Lock()
	hwnd := w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		procInvalidateRect.Call(hwnd, 0, 1)
	}
}

// ---------- the assistant window ----------

const (
	npWinW = 300
	npWinH = 380
)

func (w *winNumPad) createAssistantWindow() uintptr {
	w.classOnce.Do(func() {
		className, err := syscall.UTF16PtrFromString("PTZDeckLiteNumPadWindow")
		if err != nil {
			w.classErr = err
			return
		}
		hInstance, _, _ := procGetModuleHandle.Call(0)
		var wc wndClassEx
		wc.cbSize = uint32(unsafe.Sizeof(wc))
		wc.lpfnWndProc = syscall.NewCallback(npAssistantWndProc)
		wc.hInstance = hInstance
		wc.lpszClassName = className
		if r, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			w.classErr = fmt.Errorf("RegisterClassExW failed: %v", callErr)
		}
	})
	if w.classErr != nil {
		logf("[numpad] Assistant window class: %v", w.classErr)
		return 0
	}
	className, _ := syscall.UTF16PtrFromString("PTZDeckLiteNumPadWindow")
	title, _ := syscall.UTF16PtrFromString("PTZ Deck Lite — Number Pad")
	hInstance, _, _ := procGetModuleHandle.Call(0)

	// Position: the saved position when there is one, else the
	// bottom-right of the work area.
	x, y := int32(80), int32(80)
	stateMu.Lock()
	if settings != nil && settings.NumPad.AssistantX != nil && settings.NumPad.AssistantY != nil {
		x, y = int32(*settings.NumPad.AssistantX), int32(*settings.NumPad.AssistantY)
	} else {
		var work rect
		if r, _, _ := procSystemParameters.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); r != 0 {
			x = work.Right - npWinW - 12
			y = work.Bottom - npWinH - 12
		}
	}
	stateMu.Unlock()

	exStyle := uintptr(wsExTopmost | wsExToolWin | wsExNoActive)
	style := uintptr(wsCaption | wsSysMenu)
	hwnd, _, callErr := procCreateWindowEx.Call(exStyle,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		style, uintptr(x), uintptr(y), npWinW, npWinH, 0, 0, hInstance, 0)
	if hwnd == 0 {
		logf("[numpad] CreateWindowExW for the assistant window failed: %v", callErr)
		return 0
	}
	return hwnd
}

// npAssistantWndProc handles the assistant window's messages. The
// window never activates (WS_EX_NOACTIVATE + MA_NOACTIVATE), its
// close box hides it instead of destroying it, and clicks do
// nothing — it is a display, not a control surface.
func npAssistantWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	plat, _ := numPadProd.plat.(*winNumPad)
	switch msg {
	case wmMouseActiv:
		return maNoActivate
	case wmEraseBkgnd:
		return 1 // the paint handler fills everything
	case wmAssistantShow:
		if plat != nil {
			if wParam == 1 {
				procShowWindow.Call(hwnd, swShowNoActivate)
				plat.visible.Store(true)
			} else {
				procShowWindow.Call(hwnd, swHide)
				plat.visible.Store(false)
			}
		}
		return 0
	case wmAssistantRefresh:
		procInvalidateRect.Call(hwnd, 0, 1)
		return 0
	case wmPaint:
		if plat != nil {
			plat.paintAssistant(hwnd)
		}
		return 0
	case wmMove:
		x := int32(int16(lParam & 0xFFFF))
		y := int32(int16((lParam >> 16) & 0xFFFF))
		saveAssistantPos(int(x), int(y))
		return 0
	case wmClose:
		// Hide, never destroy: the mode (and the app) keep running.
		procShowWindow.Call(hwnd, swHide)
		if plat != nil {
			plat.visible.Store(false)
			plat.wantShow.Store(false)
		}
		assistantHiddenByUser()
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
	return r
}

// npCellRect computes one cell's rectangle inside a client area of
// the given size, using the physical grid layout from padKeys.
func npCellRect(clientW, clientH int, d padKeyDef) rect {
	const pad, gap = 6, 4
	cw := (clientW - 2*pad - 3*gap) / 4
	ch := (clientH - 2*pad - 4*gap) / 5
	x := pad + d.Col*(cw+gap)
	y := pad + d.Row*(ch+gap)
	wd := cw*d.ColSpan + gap*(d.ColSpan-1)
	ht := ch*d.RowSpan + gap*(d.RowSpan-1)
	return rect{Left: int32(x), Top: int32(y), Right: int32(x + wd), Bottom: int32(y + ht)}
}

type npPaintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

// paintAssistant draws the whole pad grid into the window: each
// assigned cell shows the button's rendered image (render.go —
// the same pixels the deck and web previews show); unassigned
// cells are greyed and read "Not set"; a physically held key's
// cell gets a gold frame. Rendered bitmaps are cached per cell
// and rebuilt only when the button (or its down state) changes.
func (w *winNumPad) paintAssistant(hwnd uintptr) {
	var ps npPaintStruct
	dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var client rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
	cw, ch := int(client.Right), int(client.Bottom)
	if cw <= 0 || ch <= 0 {
		return
	}
	bgBrush, _, _ := procCreateSolidBrush.Call(0x00241c14) // dark slate, BGR
	full := rect{0, 0, client.Right, client.Bottom}
	procFillRect.Call(dc, uintptr(unsafe.Pointer(&full)), bgBrush)
	procDeleteObject.Call(bgBrush)

	stateMu.Lock()
	s := settings
	stateMu.Unlock()

	procSetBkMode.Call(dc, bkTransparent)
	for i, def := range padKeys {
		cell := npCellRect(cw, ch, def)
		assigned := s != nil && s.NumPadAssigned(i)
		if !assigned {
			w.drawUnassignedCell(dc, cell, def)
			continue
		}
		b := s.NumPadButton(i)
		down := numPadProd.IsDown(i)
		sig := npCellSignature(b, down)
		bmp := w.cellBmp[i]
		if bmp == 0 || w.cellSig[i] != sig {
			if bmp != 0 {
				procDeleteObject.Call(bmp)
				w.cellBmp[i] = 0
			}
			bmp = npImageToBitmap(renderKeyImage(b, 96, false))
			w.cellBmp[i] = bmp
			w.cellSig[i] = sig
		}
		if bmp != 0 {
			memDC, _, _ := procCreateCompatibleDC.Call(dc)
			if memDC != 0 {
				old, _, _ := procSelectObject.Call(memDC, bmp)
				procSetStretchBltMode.Call(dc, colorOnColor)
				procStretchBlt.Call(dc,
					uintptr(cell.Left+2), uintptr(cell.Top+2),
					uintptr(cell.Right-cell.Left-4), uintptr(cell.Bottom-cell.Top-4),
					memDC, 0, 0, 96, 96, 0x00CC0020) // SRCCOPY
				procSelectObject.Call(memDC, old)
				procDeleteDC.Call(memDC)
			}
		}
		if down {
			gold, _, _ := procCreateSolidBrush.Call(0x0000D7FF) // gold, BGR
			for t := int32(0); t < 3; t++ {
				fr := rect{cell.Left + t, cell.Top + t, cell.Right - t, cell.Bottom - t}
				procFrameRect.Call(dc, uintptr(unsafe.Pointer(&fr)), gold)
			}
			procDeleteObject.Call(gold)
		}
	}
}

// drawUnassignedCell paints a greyed cell with the key's name and
// "Not set" (Vaughn's wording for unassigned, as on the strip).
func (w *winNumPad) drawUnassignedCell(dc uintptr, cell rect, def padKeyDef) {
	brush, _, _ := procCreateSolidBrush.Call(0x00332c24) // muted slate, BGR
	procFillRect.Call(dc, uintptr(unsafe.Pointer(&cell)), brush)
	procDeleteObject.Call(brush)

	half := (cell.Bottom - cell.Top) / 2
	nameRect := rect{cell.Left, cell.Top + 2, cell.Right, cell.Top + half}
	noteRect := rect{cell.Left, cell.Top + half, cell.Right, cell.Bottom - 2}
	procSetTextColor.Call(dc, 0x00B5A39A) // light grey, BGR
	npDrawText(dc, def.Short, &nameRect)
	procSetTextColor.Call(dc, 0x00857D70) // dimmer grey, BGR
	npDrawText(dc, "Not set", &noteRect)
}

func npDrawText(dc uintptr, text string, r *rect) {
	u16, err := syscall.UTF16FromString(text)
	if err != nil {
		return
	}
	procDrawText.Call(dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(^uint(0)), // -1: null-terminated
		uintptr(unsafe.Pointer(r)), dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
}

// npCellSignature fingerprints everything that changes a cell's
// picture: the button's text/colour/picture fields and its down
// state. The picture data itself is hashed (it can be large).
func npCellSignature(b *models.Button, down bool) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(b.ImageData))
	return fmt.Sprintf("%s|%s|%s|%s|%s|%d|%d|%d|%x|%v",
		b.Label, b.Symbol, b.Color, b.TextColor, b.Image, b.ImageRotation, b.TextRotation, len(b.ImageData), h.Sum32(), down)
}

// npImageToBitmap converts an image to a top-down 32bpp HBITMAP
// via a DIB section — the same technique as the tray icon
// (makeTrayIcon in tray_windows.go).
func npImageToBitmap(img image.Image) uintptr {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	size := b.Dx()
	if size <= 0 || b.Dy() != size {
		return 0
	}
	px := make([]byte, size*size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			i := (y*size + x) * 4
			px[i+0] = byte(bl >> 8)
			px[i+1] = byte(g >> 8)
			px[i+2] = byte(r >> 8)
			px[i+3] = byte(a >> 8)
		}
	}
	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(size)
	bi.bmiHeader.biHeight = -int32(size) // top-down
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	var bits unsafe.Pointer
	hbm, _, _ := procCreateDIBSection.Call(0,
		uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return 0
	}
	dst := unsafe.Slice((*byte)(bits), size*size*4)
	copy(dst, px)
	return hbm
}
