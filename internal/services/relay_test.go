package services

// relay_test.go — the EVT wire parsing, the stick-to-drive
// mapping and the v=2 action vocabulary. The fixtures are the
// lines from the format spec (BENCH-DEVKIT.md stage 6 and the
// Touch firmware's DESIGN.md), including the exact packets the
// v3.7.0 fixture replay produced.

import "testing"

func TestParseEVTLine(t *testing.T) {
	good := []struct {
		line, src string
		version   int
		key, want string
	}{
		{"EVT v=1 src=link state=on orient=touch", "link", 1, "orient", "touch"},
		{"EVT v=1 src=link state=off orient=bench", "link", 1, "state", "off"},
		{"EVT v=1 src=stick x=0 y=0", "stick", 1, "x", "0"},
		{"EVT v=1 src=stick x=-450 y=1000", "stick", 1, "y", "1000"},
		{"EVT v=1 src=dpad btn=up state=down", "dpad", 1, "btn", "up"},
		{"EVT v=1 src=deck key=2B state=up", "deck", 1, "key", "2B"},
		{"EVT v=1 src=deck knob=K2 dir=left", "deck", 1, "dir", "left"},
		{"EVT v=2 src=action name=preset-recall-1 state=down", "action", 2, "name", "preset-recall-1"},
	}
	for _, c := range good {
		ev, ok := parseEVTLine(c.line)
		if !ok {
			t.Errorf("parseEVTLine(%q): not ok", c.line)
			continue
		}
		if ev.src != c.src || ev.version != c.version || ev.kv[c.key] != c.want {
			t.Errorf("parseEVTLine(%q) = %+v, want src=%s v=%d %s=%s", c.line, ev, c.src, c.version, c.key, c.want)
		}
	}
	for _, bad := range []string{
		"", "hello", "EVT", "EVT v=3 src=stick x=1 y=2",
		"EVT v=1 x=1 y=2", // no src
		"[link] EVT event stream ON",
	} {
		if _, ok := parseEVTLine(bad); ok {
			t.Errorf("parseEVTLine(%q): ok, want rejected", bad)
		}
	}
}

func TestStickDriveFor(t *testing.T) {
	cases := []struct {
		x, y      int
		typ       string
		pan, tilt int
		active    bool
	}{
		{0, 0, "", 0, 0, false},
		{1000, 0, "move-right", 24, 1, true},
		{-1000, 0, "move-left", 24, 1, true},
		{0, 1000, "move-up", 1, 20, true},
		{0, -1000, "move-down", 1, 20, true},
		{500, 500, "move-up-right", 12, 10, true},
		{-250, -500, "move-down-left", 6, 10, true},
		{40, 0, "move-right", 1, 1, true}, // smallest deflection clamps to speed 1
	}
	for _, c := range cases {
		typ, pan, tilt, active := stickDriveFor(c.x, c.y)
		if typ != c.typ || pan != c.pan || tilt != c.tilt || active != c.active {
			t.Errorf("stickDriveFor(%d,%d) = (%q,%d,%d,%v), want (%q,%d,%d,%v)",
				c.x, c.y, typ, pan, tilt, active, c.typ, c.pan, c.tilt, c.active)
		}
	}
}

func TestEVTActionFor(t *testing.T) {
	// Preset recall carries its number.
	a, hold, handled := evtActionFor("preset-recall-3")
	if !handled || hold || a == nil || a.Type != "preset-recall" || a.PresetOr(0) != 3 {
		t.Errorf("preset-recall-3 = (%+v,%v,%v)", a, hold, handled)
	}
	a, hold, handled = evtActionFor("preset-save-8")
	if !handled || hold || a == nil || a.Type != "preset-save" || a.PresetOr(0) != 8 {
		t.Errorf("preset-save-8 = (%+v,%v,%v)", a, hold, handled)
	}
	// Hold actions follow the line's edges.
	for name, typ := range map[string]string{
		"pan-left": "move-left", "pan-right": "move-right",
		"tilt-up": "move-up", "tilt-down": "move-down",
		"zoom-in": "zoom-in", "zoom-out": "zoom-out",
	} {
		a, hold, handled := evtActionFor(name)
		if !handled || !hold || a == nil || a.Type != typ {
			t.Errorf("%s = (%+v,%v,%v), want hold %s", name, a, hold, handled, typ)
		}
	}
	// The boom is the serial stand, using its documented lines.
	a, hold, handled = evtActionFor("boom-up")
	if !handled || !hold || a == nil || a.Type != "serial-send" || a.SerialDown != "FWD" || a.SerialUp != "STOP" {
		t.Errorf("boom-up = (%+v,%v,%v)", a, hold, handled)
	}
	a, _, _ = evtActionFor("boom-down")
	if a == nil || a.SerialDown != "REV" {
		t.Errorf("boom-down = %+v", a)
	}
	// Known no-ops: handled, nil action.
	for _, name := range []string{"camera-next", "camera-prev", "link-toggle", "none"} {
		a, _, handled := evtActionFor(name)
		if !handled || a != nil {
			t.Errorf("%s = (%+v,%v), want handled no-op", name, a, handled)
		}
	}
	// Outside the vocabulary.
	for _, name := range []string{"", "preset-recall-9", "preset-recall-0", "explode", "preset-recall-x"} {
		if _, _, handled := evtActionFor(name); handled {
			t.Errorf("%q: handled, want unknown", name)
		}
	}
}
