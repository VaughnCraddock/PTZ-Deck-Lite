package services

import (
	"testing"

	"ptzdecklite/internal/models"
)

// The built-in table must be internally consistent: no VID+PID
// in two profiles, code maps that match the declared grids, and
// upload numbers for every picture key.
func TestSDProfileTableIntegrity(t *testing.T) {
	seen := map[[2]uint16]string{}
	for _, p := range sdBuiltInProfiles {
		if p.ID == "" || p.Name == "" || p.Source == "" {
			t.Errorf("profile %q: id, name and source are required", p.ID)
		}
		if len(p.USBIDs) == 0 {
			t.Errorf("profile %s: no USB IDs", p.ID)
		}
		for _, id := range p.USBIDs {
			if other, dup := seen[id]; dup {
				t.Errorf("USB %04X:%04X claimed by both %s and %s", id[0], id[1], other, p.ID)
			}
			seen[id] = p.ID
		}
		if len(p.LCDCodes) != p.LCDCols*p.LCDRows {
			t.Errorf("profile %s: %d LCD codes for a %dx%d grid", p.ID, len(p.LCDCodes), p.LCDCols, p.LCDRows)
		}
		if len(p.LCDUpload) != len(p.LCDCodes) {
			t.Errorf("profile %s: %d upload IDs for %d LCD codes", p.ID, len(p.LCDUpload), len(p.LCDCodes))
		}
		if len(p.KnobLeft) != len(p.KnobPush) || len(p.KnobRight) != len(p.KnobPush) {
			t.Errorf("profile %s: knob push/left/right counts differ", p.ID)
		}
		// No input code may route to two different controls.
		l := p.layout()
		total := len(p.LCDCodes) + len(p.PlainCodes)
		if len(l.KeyByCode) != total {
			t.Errorf("profile %s: %d key codes routed, want %d (a code is duplicated)", p.ID, len(l.KeyByCode), total)
		}
		for code, idx := range l.KeyByCode {
			if _, clash := l.PushByCode[code]; clash {
				t.Errorf("profile %s: code %#x is both a key and a knob push", p.ID, code)
			}
			if _, clash := l.TurnByCode[code]; clash {
				t.Errorf("profile %s: code %#x is both a key and a knob turn", p.ID, code)
			}
			if idx < 0 || idx >= total {
				t.Errorf("profile %s: code %#x routed to out-of-range button %d", p.ID, code, idx)
			}
		}
		for _, up := range l.UploadIDs {
			if up == 0 {
				t.Errorf("profile %s: upload ID 0 is not a valid BAT key number", p.ID)
			}
		}
	}
}

// The N3 regression anchor: 5548:1001 resolves to the verified
// profile, and its layout reproduces the v3.6.0 static maps
// exactly.
func TestSDN3ProfileMatchesLegacyMaps(t *testing.T) {
	p := sdProfileForUSB(0x5548, 0x1001)
	if p == nil || p.ID != "n3" || !p.Verified {
		t.Fatalf("5548:1001 -> %+v, want the verified n3 profile", p)
	}
	l := p.layout()
	if l.LCDCount != streamDockKeyCount || l.KeySize != streamDockKeySize || l.PreRotateCW != 90 {
		t.Errorf("n3 layout: count %d size %d rot %d", l.LCDCount, l.KeySize, l.PreRotateCW)
	}
	for code, idx := range sdKeyIndexByCode {
		if l.KeyByCode[code] != idx {
			t.Errorf("n3 layout: key code %#x -> %d, legacy map says %d", code, l.KeyByCode[code], idx)
		}
	}
	for code, dial := range sdKnobPushDial {
		if l.PushByCode[code] != dial {
			t.Errorf("n3 layout: push code %#x -> dial %d, legacy says %d", code, l.PushByCode[code], dial)
		}
	}
	for code, turn := range sdKnobTurn {
		got := l.TurnByCode[code]
		if got.dial != turn.dial || got.delta != turn.delta {
			t.Errorf("n3 layout: turn code %#x -> %+v, legacy says %+v", code, got, turn)
		}
	}
	for i, up := range l.UploadIDs {
		if int(up) != i+1 {
			t.Errorf("n3 layout: upload[%d] = %d, want %d", i, up, i+1)
		}
	}
}

// Detection order: a built-in profile beats a user declaration
// for the same VID+PID; a declaration is used only when no
// built-in claims the device.
func TestSDResolutionOrderBuiltinBeatsUniversal(t *testing.T) {
	s := &models.Settings{UniversalDecks: []models.UniversalDeckProfile{
		{VID: 0x5548, PID: 0x1001, Name: "Shadow attempt", LCDRows: 1, LCDCols: 1},
		{VID: 0x5548, PID: 0x1023, Name: "Also shadowed", LCDRows: 1, LCDCols: 1},
		{VID: 0x5548, PID: 0x7777, Name: "Mystery deck", LCDRows: 2, LCDCols: 5, PlainRows: 1, PlainCols: 3, Knobs: 2, KeySize: 96},
	}}
	if l := sdResolveLayout(s, 0x5548, 0x1001, ""); l == nil || l.ProfileID != "n3" || l.Universal {
		t.Errorf("5548:1001 resolved to %+v, want built-in n3", l)
	}
	if l := sdResolveLayout(s, 0x5548, 0x1023, ""); l == nil || l.ProfileID != "n4pro" || l.Universal {
		t.Errorf("5548:1023 resolved to %+v, want built-in n4pro", l)
	}
	l := sdResolveLayout(s, 0x5548, 0x7777, "")
	if l == nil || !l.Universal || l.LCDCount != 10 || l.KeySize != 96 {
		t.Fatalf("5548:7777 resolved to %+v, want the universal declaration", l)
	}
	if sdResolveLayout(s, 0x5548, 0x4242, "") != nil {
		t.Error("5548:4242 resolved, want nil (unknown deck)")
	}
}

// The N4's synthesized-event routing: a soft-key report is one
// tap (down+up), a knob-push report is one press tap, and a turn
// still routes as a rotate.
func TestSDN4SynthRouting(t *testing.T) {
	p := sdProfileForUSB(0x5548, 0x1023)
	if p == nil || p.ID != "n4pro" {
		t.Fatalf("5548:1023 -> %+v, want n4pro", p)
	}
	d := &streamDockT{keyDown: map[byte]bool{}, layout: p.layout()}
	var keys []string
	var dials []dialEvent
	d.onKey = func(key int, phase string) { keys = append(keys, phase) }
	d.onDial = func(ev dialEvent) { dials = append(dials, ev) }
	mk := func(code, state byte) []byte {
		rep := make([]byte, 512)
		copy(rep, []byte("ACK"))
		rep[9] = code
		rep[10] = state
		return rep
	}
	// Soft key 1 (0x40) reports a release only: one tap on Lite
	// button index 10 (after the 10 picture keys).
	d.handleReport(mk(0x40, 0))
	if len(keys) != 2 || keys[0] != "down" || keys[1] != "up" {
		t.Errorf("soft key synth: phases %v, want [down up]", keys)
	}
	// Knob 1 push (0x37) reports a press only: one press tap.
	d.handleReport(mk(0x37, 1))
	if len(dials) != 2 || dials[0].Kind != dialEvPress || !dials[0].Pressed || dials[1].Pressed {
		t.Errorf("knob push synth: %+v, want press true then false", dials)
	}
	// A turn routes normally.
	d.handleReport(mk(0xa1, 1))
	if len(dials) != 3 || dials[2].Kind != dialEvRotate || dials[2].Dial != 0 || dials[2].Delta != 1 {
		t.Errorf("knob turn: %+v", dials)
	}
	// A swipe routes as a strip gesture.
	d.handleReport(mk(0x39, 1))
	if len(dials) != 4 || dials[3].Kind != dialEvLCDSwipe || dials[3].X2 <= dials[3].X {
		t.Errorf("swipe right: %+v", dials)
	}
}

// A universal layout synthesizes the family code patterns:
// picture keys sequential, three plain keys on the family codes,
// knobs on the N3/N4 maps.
func TestSDUniversalLayoutSynthesis(t *testing.T) {
	u := models.UniversalDeckProfile{VID: 0x6603, PID: 0x9999, LCDRows: 2, LCDCols: 3, PlainRows: 1, PlainCols: 3, Knobs: 4, Touch: true}
	l := sdUniversalLayout(u)
	if l.LCDCount != 6 || len(l.UploadIDs) != 6 {
		t.Fatalf("universal LCD: %d keys, %d uploads", l.LCDCount, len(l.UploadIDs))
	}
	if l.KeyByCode[0x25] != 6 || l.KeyByCode[0x30] != 7 || l.KeyByCode[0x31] != 8 {
		t.Errorf("universal plain keys: %v", l.KeyByCode)
	}
	if l.PushByCode[0x37] != 3 || l.TurnByCode[0xa0].dial != 3 {
		t.Errorf("universal knob 4: push %v turn %v", l.PushByCode, l.TurnByCode)
	}
	if !l.TouchStrip || l.KeySize != models.DefaultDeckSize {
		t.Errorf("universal touch/size: %v %d", l.TouchStrip, l.KeySize)
	}
}

// Declaration persistence rules: migration clamps and dedupes,
// serial matching narrows correctly, and the vendor set defaults
// to the family.
func TestSDUniversalDeclarationRules(t *testing.T) {
	in := []models.UniversalDeckProfile{
		{VID: 0, PID: 1}, // dropped: no VID
		{VID: 0x5548, PID: 0x7777, LCDRows: 99, Knobs: 42, KeySize: 9999},
		{VID: 0x5548, PID: 0x7777}, // duplicate key: dropped
		{VID: 0x5548, PID: 0x7777, Serial: "ABC"},
	}
	out := models.MigrateUniversalDecks(in)
	if len(out) != 2 {
		t.Fatalf("migrate: %d entries, want 2", len(out))
	}
	if out[0].LCDRows != models.MaxDeckGridDim || out[0].Knobs != models.MaxDeckKnobs || out[0].KeySize != models.DefaultDeckSize {
		t.Errorf("migrate clamps: %+v", out[0])
	}
	s := &models.Settings{UniversalDecks: out}
	if _, ok := s.UniversalDeckFor(0x5548, 0x7777, "ABC"); !ok {
		t.Error("serial entry should match its serial")
	}
	if got, ok := s.UniversalDeckFor(0x5548, 0x7777, "OTHER"); !ok || got.Serial != "" {
		t.Errorf("other serial -> %+v ok=%v, want the serial-less entry", got, ok)
	}
	if _, ok := s.UniversalDeckFor(0x5548, 0x7777, ""); !ok {
		t.Error("no serial should match the serial-less entry")
	}
	set := s.DeckVIDSet()
	for _, vid := range []uint16{0x5548, 0x6602, 0x6603, 0x0300, 0x1500, 0x0B00, 0x0200} {
		if !set[vid] {
			t.Errorf("default vendor set missing %#x", vid)
		}
	}
	s.DeckVendorIDs = []int{0x5548}
	if s.DeckVIDSet()[0x6602] {
		t.Error("a stored vendor list must replace the defaults")
	}
}

// The sized packet builders honour the 512-byte profile variant
// and keep the LOG refusal at every size.
func TestSDPacketSizedVariants(t *testing.T) {
	pkts := sdInitPacketsSized(512)
	if len(pkts) != 5 {
		t.Fatalf("init recipe: %d packets", len(pkts))
	}
	for i, p := range pkts {
		if len(p) != 512 {
			t.Errorf("init packet %d: %d bytes, want 512", i, len(p))
		}
	}
	img, err := sdImagePacketsFor(15, 512, 15, []byte{1, 2, 3})
	if err != nil || len(img) != 3 {
		t.Errorf("image packets: %v %+v", err, img)
	}
	if _, err := sdPacketSized("LOG", 512); err == nil {
		t.Error("LOG must be refused at 512 bytes too")
	}
}
