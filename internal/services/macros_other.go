//go:build !windows

// macros_other.go — non-Windows stubs for the macro buttons.
// Launching programs, typing keystrokes and pressing media keys
// on the PC are Windows features in this build; elsewhere the
// buttons report the limitation instead of failing silently (the
// winmgr_other.go pattern).
package services

import "errors"

func platMacroErr() error {
	return errors.New("Macro buttons (launch app / send keys / media keys) need the Windows build of PTZ Deck Lite")
}

func platLaunchApp(path, args string) error { return platMacroErr() }
func platSendKeys(spec keySpec) error       { return platMacroErr() }
func platMediaKey(name string) error        { return platMacroErr() }
