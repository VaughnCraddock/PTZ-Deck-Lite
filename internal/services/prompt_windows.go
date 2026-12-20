//go:build windows

// prompt_windows.go — the already-running prompt on Windows: a
// native MessageBox with Yes / No / Cancel buttons (user32 via the
// same lazy-DLL pattern as the tray code). Anything that is not an
// explicit Yes or No — Cancel, the dialog being closed, ESC, or
// the call failing — maps to promptCancel: no action, quiet exit.
package services

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	promptUser32DLL       = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW       = promptUser32DLL.NewProc("MessageBoxW")
	mbYesNoCancel         = uintptr(0x00000003) // MB_YESNOCANCEL
	mbOK                  = uintptr(0x00000000) // MB_OK
	mbIconQuestion        = uintptr(0x00000020) // MB_ICONQUESTION
	mbIconInformation     = uintptr(0x00000040) // MB_ICONINFORMATION
	mbSetForeground       = uintptr(0x00010000) // MB_SETFOREGROUND
	idYes             int = 6                   // IDYES
	idNo              int = 7                   // IDNO
)

func platMessageBox(text, caption string, flags uintptr) int {
	t, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return 0
	}
	c, err := syscall.UTF16PtrFromString(caption)
	if err != nil {
		return 0
	}
	r, _, _ := procMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return int(r)
}

func platPromptAlreadyRunning() promptChoice {
	r := platMessageBox(
		"PTZ Deck Lite is already running. Stop the running copy and start this one instead?",
		"PTZ Deck Lite",
		mbYesNoCancel|mbIconQuestion|mbSetForeground)
	switch r {
	case idYes:
		return promptYes
	case idNo:
		return promptNo
	default:
		// IDCANCEL, the dialog closed any other way, or a failed
		// call: Cancel — no action at all.
		return promptCancel
	}
}

func platNotifyInstance(msg string) {
	fmt.Println(msg)
	platMessageBox(msg, "PTZ Deck Lite", mbOK|mbIconInformation|mbSetForeground)
}
