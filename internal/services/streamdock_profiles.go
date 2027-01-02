// streamdock_profiles.go — the model table for the whole
// VSDinside / Mirabox stream-dock family (v3.9.0), plus the
// user-declared "Universal" fallback for decks the table does
// not know.
//
// SOURCES. Only ONE entry is bench-verified on our own hardware:
// the N3 at 5548:1001 (PTZ Deck Interrogator, 2026-12-22/23 —
// the v3.6.0 driver). Everything else was transcribed from
// public data on 2026-12-28, per profile in its Source field:
//
//   - Bitfocus Companion's surface module
//     (bitfocus/companion-surface-mirabox-stream-dock):
//     src/models/*.ts (per-model USB IDs, input/output maps,
//     LCD sizes, icon rotations) and companion/HELP.md (layout
//     notes, the N4 strip's missing press/release events).
//   - OpenDeck community plugins: 4ndv/opendeck-akp03 (N3
//     family), buz-ch/opendeck-akp05 (N4 family),
//     pomeo/opendeck-mirabox-n1, AzAel76/k1pro-opendeck-suite
//     (supported-device lists, layout/protocol notes).
//   - The Mirabox Companion user guide (companion.free) and
//     mirabox.net's model guides for the model table.
//
// Every non-N3 entry therefore carries Verified=false and is
// labelled "from public data, not bench-verified" wherever the
// app shows it. When a model gets bench time, flip its flag —
// and only then.
//
// CONVENTIONS. Companion's iconRotation R is converted to the
// host-side clockwise pre-rotation as (360-R) mod 360, anchored
// on the one device we could check: the N3 (Companion 270, our
// bench-verified pre-rotation 90 CW). LCD input codes and BAT
// upload key numbers are transcribed per model — they are NOT
// interchangeable: on most of the larger decks the upload
// numbers run bottom-up while the input codes run top-down.
//
// ROUTING. A profile only describes hardware. Lite button
// indices are assigned row-major — picture keys first (Lite
// buttons 1..N), then the plain keys — and every one of them
// starts UNASSIGNED in the user's settings, like every other
// control in Lite (Vaughn's no-auto-assign rule). Knobs feed
// Lite dials 1..4 in order.
package services

import (
	"fmt"

	"ptzdecklite/internal/models"
)

// sdProfile is one built-in model entry. See the file header
// for where the data came from and what the fields mean.
type sdProfile struct {
	ID     string   // stable short id, e.g. "n3"
	Name   string   // display name
	Badges []string // other names the same hardware is sold under

	USBIDs [][2]uint16 // every known VID/PID for this hardware

	LCDCols, LCDRows int
	KeySize          int // picture-key pixels (square)
	PreRotateCW      int // host-side clockwise pre-rotation for uploads

	LCDCodes  []byte // input codes, row-major from top-left
	LCDUpload []byte // BAT key numbers, same row-major order
	// PlainCodes are the non-picture keys' input codes, in
	// Lite-index order (they follow the picture keys). Includes
	// side-screen keys and rockers where a model has them.
	PlainCodes []byte
	PlainDesc  string // human description for the editor

	KnobPush  []byte // per-knob push codes
	KnobLeft  []byte // per-knob turn-left codes
	KnobRight []byte // per-knob turn-right codes

	TouchStrip bool // has a touch interface (the N4's LCD strip)
	SideScreen bool // has an extra display (side/top) Lite does not paint
	Rockers    bool // XL-style rocker switches ride in PlainCodes
	// SynthStrip: the strip soft keys and the knob pushes send
	// no discrete press/release pair (Companion HELP.md, N4) —
	// the driver synthesizes a tap from the events that do
	// arrive.
	SynthStrip bool
	// SwipeLeft / SwipeRight are the touch-strip swipe codes,
	// 0 when the model has none.
	SwipeLeft, SwipeRight byte
	// PacketSize overrides the 1024-byte report size (one HSV
	// revision speaks 512-byte packets per Companion).
	PacketSize int
	// NeedsModeSwitch: the deck boots into a built-in layer
	// and needs a mode-switch command our verified command set
	// does not contain (the N1). The driver still tries the
	// standard recipe; the flag is surfaced so nobody is
	// surprised when the deck stays in its own layer.
	NeedsModeSwitch bool

	Verified bool   // bench-verified by us (only the N3)
	Source   string // provenance note, shown in the editor
}

// sdTurnT is one knob-turn mapping in a resolved layout.
type sdTurnT struct {
	dial  int
	delta int
}

// sdLayout is a profile (built-in or user-declared) resolved
// into the maps the driver routes with.
type sdLayout struct {
	Name            string
	ProfileID       string // built-in id, or "universal"
	Verified        bool
	Universal       bool
	TouchStrip      bool
	NeedsModeSwitch bool
	KeySize         int
	PreRotateCW     int
	PacketSize      int // 0 = family default (1024)

	LCDCount  int
	UploadIDs []byte // BAT key number per picture key, Lite order

	KeyByCode  map[byte]int // input code -> Lite button index
	PushByCode map[byte]int // input code -> Lite dial index
	TurnByCode map[byte]sdTurnT
	SynthKeys  map[byte]bool // key codes whose press/release is synthesized
	SynthPush  map[byte]bool // knob-push codes likewise

	SwipeLeft, SwipeRight byte
}

// outSize resolves the report size for writes.
func (l *sdLayout) outSize() int {
	if l != nil && l.PacketSize > 0 {
		return l.PacketSize
	}
	return streamDockOutSize
}

// layout resolves a built-in profile into routing maps. Picture
// keys take Lite indices 0..LCDCount-1 row-major, plain keys
// follow, knobs map to dials in order.
func (p *sdProfile) layout() *sdLayout {
	l := &sdLayout{
		Name:            p.Name,
		ProfileID:       p.ID,
		Verified:        p.Verified,
		TouchStrip:      p.TouchStrip,
		NeedsModeSwitch: p.NeedsModeSwitch,
		KeySize:         p.KeySize,
		PreRotateCW:     p.PreRotateCW,
		PacketSize:      p.PacketSize,
		LCDCount:        len(p.LCDCodes),
		UploadIDs:       append([]byte(nil), p.LCDUpload...),
		KeyByCode:       map[byte]int{},
		PushByCode:      map[byte]int{},
		TurnByCode:      map[byte]sdTurnT{},
		SynthKeys:       map[byte]bool{},
		SynthPush:       map[byte]bool{},
		SwipeLeft:       p.SwipeLeft,
		SwipeRight:      p.SwipeRight,
	}
	for i, code := range p.LCDCodes {
		l.KeyByCode[code] = i
	}
	for i, code := range p.PlainCodes {
		l.KeyByCode[code] = len(p.LCDCodes) + i
	}
	for i, code := range p.KnobPush {
		l.PushByCode[code] = i
	}
	for i := range p.KnobLeft {
		if i < len(p.KnobLeft) {
			l.TurnByCode[p.KnobLeft[i]] = sdTurnT{dial: i, delta: -1}
		}
		if i < len(p.KnobRight) {
			l.TurnByCode[p.KnobRight[i]] = sdTurnT{dial: i, delta: +1}
		}
	}
	if p.SynthStrip {
		// The strip soft keys are the plain keys on the N4;
		// the knob pushes are synth too (HELP.md: soft keys
		// fire only on release, encoder pushes only on press —
		// Companion synthesizes the missing half, and so do
		// we, in streamdock.go's handleReport).
		for _, code := range p.PlainCodes {
			l.SynthKeys[code] = true
		}
		for _, code := range p.KnobPush {
			l.SynthPush[code] = true
		}
	}
	return l
}

// The family's shared N3 code maps (bench-verified on the N3;
// the M18 and the K1 Pro reuse the plain-key codes per the
// public data).
var (
	sdN3LCDCodes = []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	sdN3Upload   = []byte{1, 2, 3, 4, 5, 6}
	sdN3Plain    = []byte{0x25, 0x30, 0x31}
	sdN3Push     = []byte{0x35, 0x33, 0x34}
	sdN3Left     = []byte{0x50, 0x90, 0x60}
	sdN3Right    = []byte{0x51, 0x91, 0x61}
	sdBottomUp15 = []byte{11, 12, 13, 14, 15, 6, 7, 8, 9, 10, 1, 2, 3, 4, 5}
	sdSeqCodes   = func(n int) []byte {
		out := make([]byte, n)
		for i := range out {
			out[i] = byte(i + 1)
		}
		return out
	}
	sdN4LCDCodes = []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a}
	sdN4Upload   = []byte{11, 12, 13, 14, 15, 6, 7, 8, 9, 10}
	sdN4SoftKeys = []byte{0x40, 0x41, 0x42, 0x43}
	sdN4Push     = []byte{0x37, 0x35, 0x33, 0x36}
	sdN4Left     = []byte{0xa0, 0x50, 0x90, 0x70}
	sdN4Right    = []byte{0xa1, 0x51, 0x91, 0x71}
	// HSV 293S family: picture-key codes run right-to-left in
	// each row; the upload numbers equal the input codes.
	sdHSVCodes = []byte{
		0x0d, 0x0a, 0x07, 0x04, 0x01,
		0x0e, 0x0b, 0x08, 0x05, 0x02,
		0x0f, 0x0c, 0x09, 0x06, 0x03,
	}
	sdHSVSide = []byte{0x10, 0x11, 0x12}
)

// sdBuiltInProfiles is the integrated model table. Order is
// detection order, though no VID+PID appears in two profiles
// (a unit test keeps that true).
var sdBuiltInProfiles = []*sdProfile{
	{
		ID: "n3", Name: "Stream Dock N3",
		Badges: []string{"VSDinside Stream Dock N3", "Mirabox Stream Dock N3", "TreasLin N3",
			"Ajazz AKP03", "Ajazz AKP03E", "Ajazz AKP03R", "Soomfon Stream Controller SE / CN002",
			"Mars Gaming MSD-TWO", "Redragon Skyrider SS-551"},
		USBIDs: [][2]uint16{
			{0x5548, 0x1001}, // ours — bench-verified
			{0x6602, 0x1000}, {0x6602, 0x1002}, {0x6602, 0x1003},
			{0x6603, 0x1002}, {0x6603, 0x1003},
			{0x0300, 0x1001}, {0x0300, 0x1002}, {0x0300, 0x1003},
			{0x0300, 0x3002}, {0x0300, 0x3003},
			{0x1500, 0x3001}, {0x0B00, 0x1001}, {0x0200, 0x2000},
		},
		LCDCols: 3, LCDRows: 2, KeySize: 64, PreRotateCW: 90,
		LCDCodes: sdN3LCDCodes, LCDUpload: sdN3Upload,
		PlainCodes: sdN3Plain, PlainDesc: "1 row of 3 under the picture keys",
		KnobPush: sdN3Push, KnobLeft: sdN3Left, KnobRight: sdN3Right,
		Verified: true,
		Source:   "Layout bench-verified on our own VSDinside N3 (5548:1001) with PTZ Deck Interrogator, 2026-12-22/23. The other USB IDs and badges are from Bitfocus Companion's surface module (N3-293N3, Ajazz-AKP03E, soomfon-CN002) and 4ndv/opendeck-akp03's device list — same hardware, not separately bench-verified.",
	},
	{
		ID: "n4", Name: "Stream Dock N4",
		Badges: []string{"Mirabox Stream Dock N4", "VSDinside Stream Dock N4", "Mirabox Stream Dock N4E",
			"Ajazz AKP05", "Ajazz AKP05E", "Soomfon CN003", "Streonor S10 Pro",
			"Mars Gaming MSD-Pro", "Redragon SS552"},
		USBIDs: [][2]uint16{
			{0x6602, 0x1001}, {0x6603, 0x1007}, {0x5548, 0x1004},
			{0x0300, 0x3004}, {0x0300, 0x3006},
			{0x1500, 0x3002}, {0x1500, 0x3007}, {0x0B00, 0x1003}, {0x0200, 0x3001},
		},
		LCDCols: 5, LCDRows: 2, KeySize: 112, PreRotateCW: 180,
		LCDCodes: sdN4LCDCodes, LCDUpload: sdN4Upload,
		PlainCodes: sdN4SoftKeys, PlainDesc: "4 touch soft keys on the LCD strip",
		KnobPush: sdN4Push, KnobLeft: sdN4Left, KnobRight: sdN4Right,
		TouchStrip: true, SynthStrip: true, SwipeLeft: 0x38, SwipeRight: 0x39,
		Source: "Bitfocus Companion surface module (N4-1234) and HELP.md; USB IDs also from buz-ch/opendeck-akp05's device list. Strip display supported on VSDinside N4 (5548:1004). A second hardware variant (Companion's N4-1245) uses the same codes with the strip controls in different physical columns.",
	},
	{
		ID: "n4pro", Name: "Stream Dock N4 Pro",
		Badges: []string{"VSDinside Stream Dock N4 Pro", "Mirabox Stream Dock N4 Pro",
			"Mirabox Stream Dock N4 Pro E", "Ajazz AKP05E Pro"},
		USBIDs: [][2]uint16{
			{0x5548, 0x1023}, {0x5548, 0x1008}, {0x5548, 0x1021}, {0x0300, 0x3013},
		},
		LCDCols: 5, LCDRows: 2, KeySize: 112, PreRotateCW: 180,
		LCDCodes: sdN4LCDCodes, LCDUpload: sdN4Upload,
		PlainCodes: sdN4SoftKeys, PlainDesc: "4 touch soft keys on the LCD strip",
		KnobPush: sdN4Push, KnobLeft: sdN4Left, KnobRight: sdN4Right,
		TouchStrip: true, SynthStrip: true, SwipeLeft: 0x38, SwipeRight: 0x39,
		Source: "Layout = the N4 layout (Bitfocus Companion's Mirabox-N4-Pro definition reuses N4-1234). USB IDs from buz-ch/opendeck-akp05 and Companion. The public sources disagree on the badge for 5548:1021 (N4 Pro E vs Mirabox N4 Pro); the layout is the same either way. From public data, not bench-verified.",
	},
	{
		ID: "293v3", Name: "Stream Dock 293V3",
		Badges:  []string{"Mirabox Stream Dock 293V3"},
		USBIDs:  [][2]uint16{{0x6603, 0x1005}, {0x6603, 0x1006}},
		LCDCols: 5, LCDRows: 3, KeySize: 112, PreRotateCW: 180,
		LCDCodes: sdSeqCodes(15), LCDUpload: sdBottomUp15,
		Source: "Bitfocus Companion surface module (293V3). From public data, not bench-verified.",
	},
	{
		ID: "xl", Name: "Stream Dock XL",
		Badges:  []string{"Mirabox Stream Dock XL"},
		USBIDs:  [][2]uint16{{0x5548, 0x1028}, {0x5548, 0x1031}},
		LCDCols: 8, LCDRows: 4, KeySize: 80, PreRotateCW: 180,
		LCDCodes:   sdSeqCodes(32),
		LCDUpload:  []byte{25, 26, 27, 28, 29, 30, 31, 32, 17, 18, 19, 20, 21, 22, 23, 24, 9, 10, 11, 12, 13, 14, 15, 16, 1, 2, 3, 4, 5, 6, 7, 8},
		PlainCodes: []byte{0x21, 0x22, 0x23, 0x24, 0x25, 0x26},
		PlainDesc:  "2 rocker switches (3 positions each)",
		Rockers:    true,
		Source:     "Bitfocus Companion surface module (Mirabox-XL) and HELP.md. The rockers ride as plain keys; the LED strips are not driven. From public data, not bench-verified.",
	},
	{
		ID: "hsv293s", Name: "Stream Dock HSV 293S",
		Badges:  []string{"Mirabox Stream Dock HSV 293S"},
		USBIDs:  [][2]uint16{{0x6602, 0x1014}, {0x6603, 0x1014}},
		LCDCols: 5, LCDRows: 3, KeySize: 100, PreRotateCW: 270,
		LCDCodes: sdHSVCodes, LCDUpload: sdHSVCodes,
		PlainCodes: sdHSVSide, PlainDesc: "3 side-screen keys (right edge)",
		SideScreen: true,
		Source:     "Bitfocus Companion surface module (HSV-293S). Picture-key codes run right-to-left per row. Companion lists the side-screen keys as push-type inputs; if a unit sends no release events, that will show at the first bench check. From public data, not bench-verified.",
	},
	{
		ID: "akp153", Name: "Ajazz AKP153",
		Badges:  []string{"Ajazz AKP-153"},
		USBIDs:  [][2]uint16{{0x5548, 0x6674}, {0x0300, 0x1010}},
		LCDCols: 5, LCDRows: 3, KeySize: 85, PreRotateCW: 270,
		LCDCodes: sdHSVCodes, LCDUpload: sdHSVCodes,
		PlainCodes: sdHSVSide, PlainDesc: "3 side-screen keys (right edge)",
		SideScreen: true, PacketSize: 512,
		Source: "Bitfocus Companion surface module (Ajazz-AKP153, reusing HSV-293S-2 — the 512-byte-packet revision with 85px keys). From public data, not bench-verified.",
	},
	{
		ID: "hsv293s-soomfon", Name: "Stream Dock HSV 293S (Soomfon variant)",
		Badges:  []string{"Soomfon Stream Dock 293S"},
		USBIDs:  [][2]uint16{{0x1500, 0x3003}},
		LCDCols: 5, LCDRows: 3, KeySize: 96, PreRotateCW: 270,
		LCDCodes: sdHSVCodes, LCDUpload: sdHSVCodes,
		PlainCodes: sdHSVSide, PlainDesc: "3 side-screen keys (right edge)",
		SideScreen: true,
		Source:     "Bitfocus Companion surface module (HSV-293S-3 — the 96px-key revision). From public data, not bench-verified.",
	},
	{
		ID: "akp153e", Name: "Ajazz AKP153E",
		Badges:  []string{"Ajazz AKP-153E"},
		USBIDs:  [][2]uint16{{0x0300, 0x3010}},
		LCDCols: 5, LCDRows: 3, KeySize: 96, PreRotateCW: 270,
		LCDCodes: sdHSVCodes, LCDUpload: sdHSVCodes,
		PlainCodes: sdHSVSide, PlainDesc: "3 side-screen keys (right edge)",
		SideScreen: true,
		Source:     "Bitfocus Companion surface module (Ajazz-AKP153E, reusing HSV-293S-3). From public data, not bench-verified.",
	},
	{
		ID: "s15", Name: "Streonor S15",
		Badges:  []string{"Streonor S15"},
		USBIDs:  [][2]uint16{{0x1500, 0x3005}},
		LCDCols: 5, LCDRows: 3, KeySize: 94, PreRotateCW: 270,
		LCDCodes: sdHSVCodes, LCDUpload: sdHSVCodes,
		SideScreen: true,
		Source:     "Bitfocus Companion surface module (Streonor-S15 — HSV 293S hardware with a display-only side strip, so no side keys are routed). From public data, not bench-verified.",
	},
	{
		ID: "m18v3", Name: "Stream Dock M18V3",
		Badges:  []string{"Mirabox Stream Dock M18V3"},
		USBIDs:  [][2]uint16{{0x6603, 0x1012}},
		LCDCols: 5, LCDRows: 3, KeySize: 60, PreRotateCW: 0,
		LCDCodes: sdSeqCodes(15), LCDUpload: sdBottomUp15,
		PlainCodes: sdN3Plain, PlainDesc: "1 row of 3 under the picture keys",
		Source: "Bitfocus Companion surface module (M18V3) and HELP.md. From public data, not bench-verified.",
	},
	{
		ID: "m18", Name: "VSDinside Stream Dock M18",
		Badges:  []string{"VSDinside Stream Dock M18"},
		USBIDs:  [][2]uint16{{0x5548, 0x1000}},
		LCDCols: 5, LCDRows: 3, KeySize: 60, PreRotateCW: 0,
		LCDCodes: sdSeqCodes(15), LCDUpload: sdBottomUp15,
		PlainCodes: sdN3Plain, PlainDesc: "1 row of 3 under the picture keys",
		Source: "Bitfocus Companion surface module (VSDinside-M18). From public data, not bench-verified.",
	},
	{
		ID: "n1", Name: "Stream Dock N1",
		Badges:  []string{"Mirabox Stream Dock N1"},
		USBIDs:  [][2]uint16{{0x6603, 0x1000}},
		LCDCols: 3, LCDRows: 5, KeySize: 100, PreRotateCW: 90,
		LCDCodes: sdSeqCodes(15), LCDUpload: sdSeqCodes(15),
		PlainCodes: []byte{30, 31}, PlainDesc: "2 buttons beside the knob (top row)",
		KnobPush: []byte{35}, KnobLeft: []byte{50}, KnobRight: []byte{51},
		SideScreen: true, NeedsModeSwitch: true,
		Source: "Bitfocus Companion surface module (N1) and pomeo/opendeck-mirabox-n1. The N1 boots into a built-in numpad layer and needs a mode-switch command our verified command set does not contain — flagged, expect it to stay in its own layer until that command is captured. Companion writes this model's control codes as decimal numbers (transcribed as-is; the knob/button codes may be hex in the original capture), and the sources disagree on key size (Companion 100px, OpenDeck 108x104) and rotation (Companion 270, OpenDeck upright). Least certain entry in the table.",
	},
	{
		ID: "k1pro", Name: "Stream Dock K1 Pro",
		Badges:  []string{"HOTSPOTEK K1 Pro", "Mirabox Stream Dock K1 Pro"},
		USBIDs:  [][2]uint16{{0x6603, 0x1015}},
		LCDCols: 3, LCDRows: 2, KeySize: 64, PreRotateCW: 90,
		LCDCodes: sdN3LCDCodes, LCDUpload: sdN3Upload,
		KnobPush: sdN3Push, KnobLeft: sdN3Left, KnobRight: sdN3Right,
		Source: "AzAel76/k1pro-opendeck-suite: 6603:1015, 6 LCD keys at 64x64, 3 knobs, CRT protocol v3, RGB ring (not driven). The control codes are assumed from the N3 family map — the sources we harvested do not publish them. From public data, not bench-verified.",
	},
}

// sdProfileForUSB returns the built-in profile claiming this
// VID+PID, or nil.
func sdProfileForUSB(vid, pid uint16) *sdProfile {
	for _, p := range sdBuiltInProfiles {
		for _, id := range p.USBIDs {
			if id[0] == vid && id[1] == pid {
				return p
			}
		}
	}
	return nil
}

// sdUniversalLayout resolves a user declaration into a layout.
// The control codes are the family's known patterns, best
// effort: picture keys sequential from 0x01 with upload numbers
// to match, the family's three plain-key codes when exactly
// three plain keys are declared (the N3/M18 pattern), otherwise
// sequential codes after the picture keys, and knob codes from
// the N3 (knobs 1-3) and N4 (knob 4) maps. A declaration for a
// deck whose real codes differ will connect and repaint but may
// not route — that is what the built-in table is for, and the
// editor says so next to the form.
func sdUniversalLayout(u models.UniversalDeckProfile) *sdLayout {
	name := u.Name
	if name == "" {
		name = fmt.Sprintf("Universal deck (%04X:%04X)", u.VID, u.PID)
	}
	l := &sdLayout{
		Name:        name,
		ProfileID:   "universal",
		Universal:   true,
		TouchStrip:  u.Touch,
		KeySize:     u.KeySizeOr(),
		PreRotateCW: 90, // the family's anchor (N3) behaviour
		LCDCount:    u.LCDCount(),
		KeyByCode:   map[byte]int{},
		PushByCode:  map[byte]int{},
		TurnByCode:  map[byte]sdTurnT{},
		SynthKeys:   map[byte]bool{},
		SynthPush:   map[byte]bool{},
	}
	for i := 0; i < l.LCDCount; i++ {
		code := byte(0x01 + i)
		l.KeyByCode[code] = i
		l.UploadIDs = append(l.UploadIDs, byte(i+1))
	}
	plain := u.PlainCount()
	if plain == 3 {
		for i, code := range sdN3Plain {
			l.KeyByCode[code] = l.LCDCount + i
		}
	} else {
		for i := 0; i < plain; i++ {
			l.KeyByCode[byte(0x01+l.LCDCount+i)] = l.LCDCount + i
		}
	}
	push := []byte{0x35, 0x33, 0x34, 0x37}
	left := []byte{0x50, 0x90, 0x60, 0xa0}
	right := []byte{0x51, 0x91, 0x61, 0xa1}
	for i := 0; i < u.Knobs && i < len(push); i++ {
		l.PushByCode[push[i]] = i
		l.TurnByCode[left[i]] = sdTurnT{dial: i, delta: -1}
		l.TurnByCode[right[i]] = sdTurnT{dial: i, delta: +1}
	}
	return l
}

// sdResolveLayout is the detection order, in one place: an
// exact built-in profile match first, then the user's Universal
// declaration for the device. A declaration can never shadow a
// built-in model. Returns nil when Lite knows nothing about
// the device.
func sdResolveLayout(s *models.Settings, vid, pid uint16, serial string) *sdLayout {
	if p := sdProfileForUSB(vid, pid); p != nil {
		return p.layout()
	}
	if u, ok := s.UniversalDeckFor(vid, pid, serial); ok {
		return sdUniversalLayout(u)
	}
	return nil
}

// editorModelIDForProfile maps a built-in profile to the
// editor model that lays out its grid (v3.13.0 unified model
// picker). The N4 keeps its original hand-built editor model
// ("vsd-n4"); every other profile's editor model is
// namespaced "sd-<profile id>", which also keeps the profile
// "xl" (Mirabox Stream Dock XL) distinct from the editor
// "xl" (Elgato Stream Deck XL). The frontend mirrors this
// mapping when a connected dock syncs the editor layout.
func editorModelIDForProfile(profileID string) string {
	if profileID == "n4" {
		return "vsd-n4"
	}
	return "sd-" + profileID
}

// sdProfileJSON is the editor-facing summary of one built-in
// profile (status endpoint + settings panel).
type sdProfileJSON struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Badges     []string `json:"badges"`
	USBIDs     []string `json:"usbIds"`
	LCD        string   `json:"lcd"`
	KeySize    int      `json:"keySize"`
	Plain      int      `json:"plain"`
	Knobs      int      `json:"knobs"`
	TouchStrip bool     `json:"touchStrip"`
	SideScreen bool     `json:"sideScreen"`
	Verified   bool     `json:"verified"`
	Source     string   `json:"source"`
}

// sdProfilesJSON summarises the whole built-in table for the
// editor's read-only model list.
func sdProfilesJSON() []sdProfileJSON {
	out := make([]sdProfileJSON, 0, len(sdBuiltInProfiles))
	for _, p := range sdBuiltInProfiles {
		ids := make([]string, 0, len(p.USBIDs))
		for _, id := range p.USBIDs {
			ids = append(ids, fmt.Sprintf("%04X:%04X", id[0], id[1]))
		}
		out = append(out, sdProfileJSON{
			ID: p.ID, Name: p.Name, Badges: p.Badges, USBIDs: ids,
			LCD:        fmt.Sprintf("%d x %d", p.LCDCols, p.LCDRows),
			KeySize:    p.KeySize,
			Plain:      len(p.PlainCodes),
			Knobs:      len(p.KnobPush),
			TouchStrip: p.TouchStrip,
			SideScreen: p.SideScreen,
			Verified:   p.Verified,
			Source:     p.Source,
		})
	}
	return out
}
