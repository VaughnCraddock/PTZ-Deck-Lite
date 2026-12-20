//go:build !windows

// numpad_other.go — the non-Windows half of Number Pad Mode.
// The low-level keyboard hook and the assistant window are
// Windows-only (numpad_windows.go); on Linux/macOS builds Start
// returns a plain error, so the manager honestly reports the mode
// as enabled-but-not-capturing instead of pretending. All shared
// logic (table, decisions, state machine, settings) still runs —
// and is unit-tested — on every platform.
package services

// errNumPadUnsupported is defined in numpad.go (shared) so tests
// can reference it on Windows builds too.

type stubNumPad struct{ visible bool }

func newPlatformNumPad() numPadPlatform { return &stubNumPad{} }

func (s *stubNumPad) Start(ctl *numPadController) error { return errNumPadUnsupported }
func (s *stubNumPad) Stop()                             { s.visible = false }
func (s *stubNumPad) SetAssistantVisible(v bool)        { s.visible = v }
func (s *stubNumPad) AssistantVisible() bool            { return s.visible }
func (s *stubNumPad) RefreshAssistant()                 {}
