// macros.go — PC macro buttons (v3.11.0): "app-launch" starts a
// program, "key-send" types a keystroke or hotkey, "media-key"
// presses a media key (play/pause, next, previous, stop, volume,
// mute). Window minimize / maximize live with the other window
// actions in winmgr.go — they pick a window the same way.
//
// Like the window buttons, these are one-shot actions: only the
// press ("down") does anything. The platform halves live in
// macros_windows.go (real SendInput / ShellExecute) and
// macros_other.go (stubs that report the limitation — macros
// drive the PC the app runs on, and the shipped PC is Windows).
package services

import (
	"fmt"
	"strings"

	"ptzdecklite/internal/models"
)

// mediaKeyNames is the media-key vocabulary the editor offers.
var mediaKeyNames = []string{"play-pause", "next", "prev", "stop", "vol-up", "vol-down", "mute"}

func validMediaKey(name string) bool {
	for _, n := range mediaKeyNames {
		if n == name {
			return true
		}
	}
	return false
}

// keySpec is one parsed keystroke: modifier names (lowercase:
// "ctrl", "alt", "shift", "win") plus the key itself (a single
// character, or a named key like "F5", "enter", "pageup").
type keySpec struct {
	mods []string
	key  string
}

// namedKeys is the non-character key vocabulary for key-send,
// keyed by the lowercase name the user types.
var namedKeys = map[string]bool{
	"enter": true, "esc": true, "escape": true, "tab": true,
	"space": true, "backspace": true, "delete": true, "insert": true,
	"home": true, "end": true, "pageup": true, "pagedown": true,
	"up": true, "down": true, "left": true, "right": true,
	"printscreen": true, "capslock": true, "numlock": true,
	"pause": true, "scrolllock": true,
}

// parseKeySpec parses a keystroke string: modifiers joined with
// "+", ending in one key — "ctrl+shift+t", "alt+F4", "F5",
// "win+d", "ctrl+alt+delete". A literal "+" key is not supported
// (spell it as the word "plus" is not either — keep it simple).
func parseKeySpec(s string) (keySpec, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return keySpec{}, fmt.Errorf("no keystroke set — type one like ctrl+shift+t or F5")
	}
	parts := strings.Split(s, "+")
	spec := keySpec{}
	for i, p := range parts {
		p = strings.TrimSpace(p)
		last := i == len(parts)-1
		switch strings.ToLower(p) {
		case "ctrl", "control":
			if last {
				return keySpec{}, fmt.Errorf("%q is only a modifier — add a key after it", p)
			}
			spec.mods = append(spec.mods, "ctrl")
		case "alt":
			if last {
				return keySpec{}, fmt.Errorf("%q is only a modifier — add a key after it", p)
			}
			spec.mods = append(spec.mods, "alt")
		case "shift":
			if last {
				return keySpec{}, fmt.Errorf("%q is only a modifier — add a key after it", p)
			}
			spec.mods = append(spec.mods, "shift")
		case "win", "windows", "meta", "super":
			if last {
				return keySpec{}, fmt.Errorf("%q is only a modifier — add a key after it", p)
			}
			spec.mods = append(spec.mods, "win")
		default:
			if !last {
				return keySpec{}, fmt.Errorf("%q is not a modifier — only the last part may be a key", p)
			}
			key := p
			if len(key) == 1 {
				spec.key = strings.ToUpper(key)
			} else if namedKeys[strings.ToLower(key)] {
				spec.key = strings.ToLower(key)
			} else if isFKey(key) {
				spec.key = strings.ToUpper(key)
			} else {
				return keySpec{}, fmt.Errorf("unknown key %q — use a letter, a digit, an F-key (F1–F24) or a named key (enter, esc, tab, space, arrows, …)", p)
			}
		}
	}
	if spec.key == "" {
		return keySpec{}, fmt.Errorf("no key in %q — end the keystroke with the key itself", s)
	}
	return spec, nil
}

func isFKey(s string) bool {
	if len(s) < 2 || (s[0] != 'f' && s[0] != 'F') {
		return false
	}
	n := 0
	for _, c := range s[1:] {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n >= 1 && n <= 24
}

// runMacroAction executes a macro button press. One-shot: the
// release ("up") is acknowledged and ignored.
func runMacroAction(a *models.Action, phase string) ActionResult {
	if phase != "down" {
		return ActionResult{OK: true, Skipped: true}
	}
	if err := platMacroErr(); err != nil {
		return ActionResult{OK: false, Error: err.Error()}
	}
	switch a.Type {
	case "app-launch":
		path := strings.TrimSpace(a.AppPath)
		if path == "" {
			return ActionResult{OK: false, Error: "No app set — give the button the program to start"}
		}
		if err := platLaunchApp(path, strings.TrimSpace(a.AppArgs)); err != nil {
			return ActionResult{OK: false, Error: fmt.Sprintf("Could not start %s: %v", path, err)}
		}
		logf("[macro] Launched %s %s", path, a.AppArgs)
		return ActionResult{OK: true, Query: "launched " + path}
	case "key-send":
		spec, err := parseKeySpec(a.Keys)
		if err != nil {
			return ActionResult{OK: false, Error: err.Error()}
		}
		if err := platSendKeys(spec); err != nil {
			return ActionResult{OK: false, Error: err.Error()}
		}
		logf("[macro] Sent keystroke %s", a.Keys)
		return ActionResult{OK: true, Query: "sent keys " + a.Keys}
	case "media-key":
		if !validMediaKey(a.MediaKey) {
			return ActionResult{OK: false, Error: fmt.Sprintf("Unknown media key %q — pick one of: %s", a.MediaKey, strings.Join(mediaKeyNames, ", "))}
		}
		if err := platMediaKey(a.MediaKey); err != nil {
			return ActionResult{OK: false, Error: err.Error()}
		}
		logf("[macro] Media key %s", a.MediaKey)
		return ActionResult{OK: true, Query: "media " + a.MediaKey}
	}
	return ActionResult{OK: false, Error: "Unknown macro action"}
}
