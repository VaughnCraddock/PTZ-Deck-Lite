package services

// macros_test.go — the keystroke parser and the media-key
// vocabulary. The parser is the safety surface of the key-send
// button: anything it cannot name exactly must be refused, never
// half-typed at the PC.

import "testing"

func TestParseKeySpec(t *testing.T) {
	good := []struct {
		in   string
		mods []string
		key  string
	}{
		{"F5", nil, "F5"},
		{"f12", nil, "F12"},
		{"a", nil, "A"},
		{"7", nil, "7"},
		{"enter", nil, "enter"},
		{"ctrl+shift+t", []string{"ctrl", "shift"}, "T"},
		{"alt+F4", []string{"alt"}, "F4"},
		{"win+d", []string{"win"}, "D"},
		{"ctrl+alt+delete", []string{"ctrl", "alt"}, "delete"},
		{"shift+pageup", []string{"shift"}, "pageup"},
		{"control + c", []string{"ctrl"}, "C"},
	}
	for _, c := range good {
		spec, err := parseKeySpec(c.in)
		if err != nil {
			t.Errorf("parseKeySpec(%q): %v", c.in, err)
			continue
		}
		if spec.key != c.key || len(spec.mods) != len(c.mods) {
			t.Errorf("parseKeySpec(%q) = %+v, want key %q mods %v", c.in, spec, c.key, c.mods)
			continue
		}
		for i, m := range c.mods {
			if spec.mods[i] != m {
				t.Errorf("parseKeySpec(%q) mods = %v, want %v", c.in, spec.mods, c.mods)
			}
		}
	}
	for _, bad := range []string{
		"", "   ", "ctrl", "ctrl+alt", "ctrl+", "+a",
		"banana", "ctrl+banana", "a+b", "F25", "F0", "ctrl++a",
	} {
		if _, err := parseKeySpec(bad); err == nil {
			t.Errorf("parseKeySpec(%q): no error, want refusal", bad)
		}
	}
}

func TestValidMediaKey(t *testing.T) {
	for _, n := range mediaKeyNames {
		if !validMediaKey(n) {
			t.Errorf("validMediaKey(%q) = false", n)
		}
	}
	for _, n := range []string{"", "play", "volume-up", "PLAY-PAUSE"} {
		if validMediaKey(n) {
			t.Errorf("validMediaKey(%q) = true, want false", n)
		}
	}
}
