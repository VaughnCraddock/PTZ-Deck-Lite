//go:build windows

// macros_windows.go — the Windows half of the macro buttons:
// launch programs with ShellExecute, type keystrokes and media
// keys with SendInput. All through lazy DLL calls, no CGo, same
// pattern as winmgr_windows.go.
package services

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	// shell32DLL itself is declared in tray_windows.go.
	procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")
	procSendInput     = user32DLL.NewProc("SendInput")
)

func platMacroErr() error { return nil }

const (
	inputKeyboard = 1

	keyeventfExtended = 0x0001
	keyeventfKeyUp    = 0x0002

	swShowNormal = 1
)

// keybdInput mirrors KEYBDINPUT, padded out to the INPUT union's
// full 32 bytes (MOUSEINPUT's size) so the array stride SendInput
// computes matches the real struct.
type keybdInput struct {
	Vk, Scan    uint16
	Flags, Time uint32
	_           uint32
	ExtraInfo   uintptr
	_           [8]byte
}

type input struct {
	Type uint32
	_    [4]byte
	Ki   keybdInput
}

func sendInputs(in []input) error {
	if len(in) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), uintptr(unsafe.Sizeof(input{})))
	if int(n) != len(in) {
		return fmt.Errorf("SendInput sent %d of %d events (%v)", n, len(in), err)
	}
	return nil
}

func kbdEvent(vk uint16, up bool, extended bool) input {
	var flags uint32
	if extended {
		flags |= keyeventfExtended
	}
	if up {
		flags |= keyeventfKeyUp
	}
	return input{Type: inputKeyboard, Ki: keybdInput{Vk: vk, Flags: flags}}
}

// vkForKey resolves a parsed key (macros.go) to a virtual-key
// code, and whether it is one of the extended keys.
func vkForKey(key string) (uint16, bool) {
	if len(key) == 1 {
		c := key[0]
		switch {
		case c >= 'A' && c <= 'Z':
			return uint16(c), false
		case c >= '0' && c <= '9':
			return uint16(c), false
		}
	}
	if isFKey(key) {
		var n int
		fmt.Sscanf(key, "F%d", &n)
		return uint16(0x70 + n - 1), false
	}
	switch key {
	case "enter":
		return 0x0D, false
	case "esc", "escape":
		return 0x1B, false
	case "tab":
		return 0x09, false
	case "space":
		return 0x20, false
	case "backspace":
		return 0x08, false
	case "delete":
		return 0x2E, true
	case "insert":
		return 0x2D, true
	case "home":
		return 0x24, true
	case "end":
		return 0x23, true
	case "pageup":
		return 0x21, true
	case "pagedown":
		return 0x22, true
	case "up":
		return 0x26, true
	case "down":
		return 0x28, true
	case "left":
		return 0x25, true
	case "right":
		return 0x27, true
	case "printscreen":
		return 0x2C, true
	case "capslock":
		return 0x14, false
	case "numlock":
		return 0x90, true
	case "pause":
		return 0x13, false
	case "scrolllock":
		return 0x91, false
	}
	return 0, false
}

func vkForMod(mod string) uint16 {
	switch mod {
	case "ctrl":
		return 0x11
	case "alt":
		return 0x12
	case "shift":
		return 0x10
	case "win":
		return 0x5B
	}
	return 0
}

// platSendKeys types one parsed keystroke: modifiers down, the
// key down and up, modifiers back up in reverse order.
func platSendKeys(spec keySpec) error {
	vk, ext := vkForKey(spec.key)
	if vk == 0 {
		return fmt.Errorf("no virtual key for %q", spec.key)
	}
	var in []input
	for _, m := range spec.mods {
		mv := vkForMod(m)
		if mv == 0 {
			return fmt.Errorf("no virtual key for modifier %q", m)
		}
		in = append(in, kbdEvent(mv, false, m == "win"))
	}
	in = append(in, kbdEvent(vk, false, ext), kbdEvent(vk, true, ext))
	for i := len(spec.mods) - 1; i >= 0; i-- {
		in = append(in, kbdEvent(vkForMod(spec.mods[i]), true, spec.mods[i] == "win"))
	}
	return sendInputs(in)
}

// platMediaKey presses one media key (down + up).
func platMediaKey(name string) error {
	var vk uint16
	switch name {
	case "play-pause":
		vk = 0xB3
	case "next":
		vk = 0xB0
	case "prev":
		vk = 0xB1
	case "stop":
		vk = 0xB2
	case "vol-up":
		vk = 0xAF
	case "vol-down":
		vk = 0xAE
	case "mute":
		vk = 0xAD
	default:
		return fmt.Errorf("unknown media key %q", name)
	}
	return sendInputs([]input{kbdEvent(vk, false, false), kbdEvent(vk, true, false)})
}

// platLaunchApp starts a program (or opens a document / URL) via
// ShellExecute — the same call Explorer makes on a double-click,
// so paths, bare program names and arguments all behave the way
// the user expects from Windows itself.
func platLaunchApp(path, args string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var params *uint16
	if args != "" {
		params, err = syscall.UTF16PtrFromString(args)
		if err != nil {
			return err
		}
	}
	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		0,
		swShowNormal,
	)
	if ret <= 32 {
		return fmt.Errorf("ShellExecute failed with code %d", ret)
	}
	return nil
}
