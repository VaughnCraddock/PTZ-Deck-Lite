// settings.go — the settings.json file: shape, defaults, migration.
// Everything the app remembers lives in ONE JSON file in the user's
// AppData folder (v2.4.0 — see SETTINGS-APPDATA-DESIGN.md); before
// v2.4.0 it sat next to the .exe, and a file found there is migrated
// to AppData automatically on first run (the old file is left in
// place, untouched). The format is byte-compatible with the Node
// edition (a settings file can move between editions), with ONE
// addition: a button's uploaded picture is stored inside the file as
// base64 text (ImageData) instead of in an images/ folder — that's
// what keeps the deliverable at just the exe.
//
// Go idea on display: struct tags (`json:"..."`) tell the JSON encoder the
// exact key names, and pointer fields (*int) let us tell "not set" apart
// from an honest 0 — a preset numbered 0 is real, a missing one is not.
package models

import (
	"fmt"
	"strings"
)

// Settings mirrors the Node edition's settings.json exactly, so a settings
// file moves between editions unchanged. One Go-edition addition:
// Button.ImageData holds an uploaded picture INSIDE the file (base64), so
// the Go edition needs no images folder — just the exe.

type Action struct {
	PageID     int    `json:"pageId,omitempty"`
	LutronZone string `json:"lutronZone,omitempty"`
	Type       string `json:"type"`
	Preset     *int   `json:"preset,omitempty"`
	PanSpeed   *int   `json:"panSpeed,omitempty"`
	TiltSpeed  *int   `json:"tiltSpeed,omitempty"`
	Speed      *int   `json:"speed,omitempty"`
	PosPan     *int   `json:"posPan,omitempty"`
	PosTilt    *int   `json:"posTilt,omitempty"`
	PosZoom    *int   `json:"posZoom,omitempty"`
	OscAddress string `json:"oscAddress,omitempty"`
	OscArgs    string `json:"oscArgs,omitempty"`
	// Fine nudge (pulse) mode for movement buttons (move-*/zoom-*/
	// focus-*), added in v1.1.0: when Nudge is set true, a tap sends
	// the drive command for just PulseMs milliseconds and then stops
	// on its own — one tiny step per tap — instead of moving for as
	// long as the key is held. Both fields are optional: a settings
	// file without them behaves exactly as before (hold-to-move).
	Nudge          *bool  `json:"nudge,omitempty"`
	PulseMs        *int   `json:"pulseMs,omitempty"`
	SerialDown     string `json:"serialDown,omitempty"`
	SerialUp       string `json:"serialUp,omitempty"`
	SerialEncoding string `json:"serialEncoding,omitempty"`
	SerialEol      string `json:"serialEol,omitempty"`
	// Window-control buttons (winmgr.go): "window-show" puts one app's
	// window fullscreen on the chosen display; "window-toggle" swaps two
	// apps' windows on that display. WinApp names a built-in window rule
	// ("jwlibrary" / "zoom") or "custom", which matches WinProcess +
	// WinTitle instead. The *2 fields are the toggle's second window.
	WinApp      string `json:"winApp,omitempty"`
	WinProcess  string `json:"winProcess,omitempty"`
	WinTitle    string `json:"winTitle,omitempty"`
	WinApp2     string `json:"winApp2,omitempty"`
	WinProcess2 string `json:"winProcess2,omitempty"`
	WinTitle2   string `json:"winTitle2,omitempty"`
	WinDisplay  *int   `json:"winDisplay,omitempty"` // 1-based, as listed in the editor's display dropdown
	// Switcher buttons (v2.1.0, atem.go): "atem-program" takes this
	// input straight to air, "atem-preview" loads it into preview;
	// "atem-cut" / "atem-auto" ignore it. 1-based, matching the
	// numbers printed on the ATEM itself (1 = Camera, 2 = Media in
	// the standard Kingdom Hall layout).
	AtemInput *int `json:"atemInput,omitempty"`
	// Macro buttons (v3.11.0, macros.go): "app-launch" starts
	// AppPath (with AppArgs as its argument string); "key-send"
	// types the keystroke named by Keys (e.g. "ctrl+shift+t",
	// "F5", "alt+F4", "win+d"); "media-key" presses the media key
	// named by MediaKey ("play-pause", "next", "prev", "stop",
	// "vol-up", "vol-down", "mute"). Window minimize / maximize
	// reuse the Win* fields above, like window-show / window-toggle.
	AppPath  string `json:"appPath,omitempty"`
	AppArgs  string `json:"appArgs,omitempty"`
	Keys     string `json:"keys,omitempty"`
	MediaKey string `json:"mediaKey,omitempty"`
}

func (a *Action) AtemInputOr(d int) int {
	if a != nil && a.AtemInput != nil {
		return *a.AtemInput
	}
	return d
}

func (a *Action) PresetOr(d int) int {
	if a != nil && a.Preset != nil {
		return *a.Preset
	}
	return d
}
func (a *Action) PanOr(d int) int {
	if a != nil && a.PanSpeed != nil {
		return *a.PanSpeed
	}
	return d
}
func (a *Action) TiltOr(d int) int {
	if a != nil && a.TiltSpeed != nil {
		return *a.TiltSpeed
	}
	return d
}
func (a *Action) SpeedOr(d int) int {
	if a != nil && a.Speed != nil {
		return *a.Speed
	}
	return d
}
func (a *Action) PosPanOr(d int) int {
	if a != nil && a.PosPan != nil {
		return *a.PosPan
	}
	return d
}
func (a *Action) PosTiltOr(d int) int {
	if a != nil && a.PosTilt != nil {
		return *a.PosTilt
	}
	return d
}
func (a *Action) PosZoomOr(d int) int {
	if a != nil && a.PosZoom != nil {
		return *a.PosZoom
	}
	return d
}

// Nudge pulse bounds: shorter than ~30 ms is under one camera frame
// and may not register at all; longer than a second is a hold, not a
// nudge. The default (120 ms) at a low speed is one small, visible
// step — the "extremely fine control" Vaughn asked for on 2026-12-04.
const (
	defaultPulseMs = 120
	minPulseMs     = 30
	maxPulseMs     = 1000
)

// NudgeOn reports whether this action is a fine-nudge (tap = one tiny
// step) movement instead of a hold-to-move one.
func (a *Action) NudgeOn() bool {
	return a != nil && a.Nudge != nil && *a.Nudge
}

// PulseOr resolves the nudge step length in milliseconds: the stored
// value clamped into [minPulseMs, maxPulseMs], or the default when
// the button never set one.
func (a *Action) PulseOr() int {
	if a == nil || a.PulseMs == nil {
		return defaultPulseMs
	}
	return min(max(*a.PulseMs, minPulseMs), maxPulseMs)
}

// IsMomentaryAction reports whether an action type is one of the
// hold-to-move kinds (pan/tilt moves, zoom, focus) — the only kinds
// a nudge pulse applies to. One-shot actions (presets, home) already
// fire once per press.
func IsMomentaryAction(t string) bool {
	return strings.HasPrefix(t, "move-") || strings.HasPrefix(t, "zoom-") || strings.HasPrefix(t, "focus-")
}

type Button struct {
	Key           int     `json:"key"`
	Label         string  `json:"label"`
	Symbol        string  `json:"symbol"`
	Color         string  `json:"color"`
	TextColor     string  `json:"textColor"`
	Image         string  `json:"image"`
	TextRotation  int     `json:"textRotation,omitempty"`
	VideoRotation int     `json:"videoRotation,omitempty"`
	ImageRotation int     `json:"imageRotation,omitempty"` // clockwise degrees, applied to the picture only
	ImageData     string  `json:"imageData,omitempty"`     // Go edition: picture stored in-file (base64)
	Action        *Action `json:"action"`
}

type Camera struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	IP         string `json:"ip"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	ComPort    string `json:"comPort"`
	Baud       int    `json:"baud"`
	Address    int    `json:"address"`
	Device     string `json:"device"`
	UvcCommand string `json:"uvcCommand"`
	// Preview stream (v2.0.0): PreviewURL is the camera video feed the
	// dashboard preview plays (RTSP or HTTP/MJPEG/snapshot). It is
	// served to the browser BY THIS APP (preview.go) — the browser
	// never sees it with credentials attached. StreamUsername /
	// StreamPassword log into the STREAM when it differs from the
	// control login; empty means "same as Username/Password".
	PreviewURL     string `json:"previewUrl"`
	USBPreview     bool   `json:"usbPreview,omitempty"`
	StreamUsername string `json:"streamUsername"`
	StreamPassword string `json:"streamPassword"`
	OscHost        string `json:"oscHost"`
	OscPort        int    `json:"oscPort"`
	AddrPosition   string `json:"addrPosition"`
	AddrXY         string `json:"addrXY"`
	AddrZoom       string `json:"addrZoom"`
	AddrCenter     string `json:"addrCenter"`
	AddrPos        string `json:"addrPos"`
	AddrStore      string `json:"addrStore"`
}

type SerialDevice struct {
	Name    string `json:"name"`
	ComPort string `json:"comPort"`
	Baud    int    `json:"baud"`
	// SpeedArg (v2.3.0): the podium stand firmware variant that
	// accepts a speed argument ("FWD 120"). False (the default, and
	// what every pre-v2.3.0 file means) is the plain FWD/REV/STOP
	// sketch, for which dial control emulates speed by pulse/duty
	// cycle instead — see DIALS-DESIGN.md section 4.
	SpeedArg bool `json:"speedArg,omitempty"`
}

// DialConfig is one Stream Deck + dial assignment (v2.3.0).
// Function is one of "pan", "tilt", "zoom", "podium", "unused".
//
// NO DEFAULT ASSIGNMENTS (Vaughn, 2026-12-13): every dial starts
// "unused" and does nothing until the user picks a function in the
// editor. MigrateDials therefore pads a missing/short section with
// "unused" — never with a guessed function.
type DialConfig struct {
	Index    int    `json:"index"`
	Function string `json:"function"`
}

const (
	DialUnused = "unused"
	DialPan    = "pan"
	DialTilt   = "tilt"
	DialZoom   = "zoom"
	DialPodium = "podium"
	DialCount  = 4 // Stream Deck + has exactly 4 encoders
)

func ValidDialFunction(f string) bool {
	switch f {
	case DialPan, DialTilt, DialZoom, DialPodium, DialUnused:
		return true
	}
	return false
}

// UnassignedDials is the dial section every fresh or pre-v2.3.0
// settings file gets: all four dials unassigned.
func UnassignedDials() []DialConfig {
	out := make([]DialConfig, DialCount)
	for i := range out {
		out[i] = DialConfig{Index: i, Function: DialUnused}
	}
	return out
}

// MigrateDials normalises a loaded dial section: exactly dialCount
// entries, position i carrying index i, unknown functions coerced
// to "unused". A user's saved assignments pass through unchanged.
func MigrateDials(in []DialConfig) []DialConfig {
	out := UnassignedDials()
	for i := 0; i < DialCount && i < len(in); i++ {
		if ValidDialFunction(in[i].Function) {
			out[i].Function = in[i].Function
		}
	}
	return out
}

// Strip gesture actions (v2.3.0). The same no-defaults rule as the
// dials applies (Vaughn, 2026-12-13): every gesture starts
// "unused" and does nothing until the user assigns it in the
// editor. The choosable list is deliberately small and limited to
// what the strip reports genuinely support (tap/long-press carry a
// position, so they can name a segment; a swipe carries a start and
// end position, so it can name a direction — see DIALS-DESIGN.md).
const (
	StripUnused    = "unused"
	StripVideo     = "video-strip"
	StripStopAll   = "stop-all"   // tap / long-press / swipe
	StripPressDial = "press-dial" // tap / long-press only (needs a segment)
	StripFineAll   = "fine-all"   // swipe only (no single segment)
)

func ValidStripAction(a string) bool {
	switch a {
	case StripUnused, StripStopAll, StripPressDial, StripFineAll:
		return true
	}
	return false
}

func ValidSwipeAction(a string) bool {
	switch a {
	case StripUnused, StripStopAll, StripFineAll, "page-next", "page-prev", "page-go":
		return true
	}
	return false
}

// StripGestures holds strip assignments. The N4 and Stream Deck +
// share swipe actions. All four gestures start unassigned.
type StripGestures struct {
	N4            N4Layout `json:"n4"`
	Video         bool     `json:"video,omitempty"`
	VideoRotation int      `json:"videoRotation,omitempty"`
	Tap           string   `json:"tap"`
	LongPress     string   `json:"longPress"`
	SwipeLeft     string   `json:"swipeLeft"`
	SwipeRight    string   `json:"swipeRight"`
}

func StripDefaults() StripGestures {
	return StripGestures{Tap: StripUnused, LongPress: StripUnused, SwipeLeft: StripUnused, SwipeRight: StripUnused}
}

// MigrateStripGestures coerces unknown values to "unused" and keeps
// each gesture to actions that make sense for it: "press-dial"
// needs a tapped segment (swipes can't carry it) and "fine-all" is
// a whole-strip action (a single-segment tap can't carry it).
func MigrateStripGestures(g StripGestures) StripGestures {
	d := StripDefaults()
	if g.N4.Valid() {
		d.N4 = g.N4
	}
	d.Video = g.Video || g.Tap == StripVideo || g.LongPress == StripVideo || g.SwipeLeft == StripVideo || g.SwipeRight == StripVideo
	d.VideoRotation = g.VideoRotation
	if ValidStripAction(g.Tap) && g.Tap != StripFineAll {
		d.Tap = g.Tap
	}
	if ValidStripAction(g.LongPress) && g.LongPress != StripFineAll {
		d.LongPress = g.LongPress
	}
	if ValidSwipeAction(g.SwipeLeft) {
		d.SwipeLeft = g.SwipeLeft
	}
	if ValidSwipeAction(g.SwipeRight) {
		d.SwipeRight = g.SwipeRight
	}
	return d
}

// DialFunction returns the assigned function for dial i, or
// DialUnused when out of range / unconfigured.
func (s *Settings) DialFunction(i int) string {
	if s == nil || i < 0 || i >= len(s.Dials) {
		return DialUnused
	}
	if f := s.Dials[i].Function; ValidDialFunction(f) {
		return f
	}
	return DialUnused
}

// NumPadSettings is the Number Pad Mode section (v2.5.0,
// NUMPAD-DESIGN.md). Keys holds exactly NumPadKeyCount entries in
// physical grid order once migrated; a nil entry — or one whose
// action is unset/"none" — is an UNASSIGNED key.
//
// NO DEFAULT ASSIGNMENTS (Vaughn's standing rule, same as the
// dials): every pad key starts unassigned and the mode itself
// starts OFF. Enabled is a plain bool on purpose, with the
// startOnLogin convention: ABSENT MEANS OFF — a pre-v2.5.0
// settings file has no "numPad" key and must not gain keyboard
// capture by upgrading.
type NumPadSettings struct {
	Enabled bool      `json:"enabled"`
	Keys    []*Button `json:"keys"`
	// ShowAssistant is the user's show/hide preference for the
	// on-screen assistant window. Turning the mode on always shows
	// the window (and sets this true); the manual toggle and the
	// window's close box update it.
	ShowAssistant bool `json:"showAssistant,omitempty"`
	// AssistantX / AssistantY remember the assistant window's
	// position (screen coordinates of its top-left corner). nil =
	// never placed by the user; the window opens at its default
	// corner (bottom-right of the work area).
	AssistantX *int `json:"assistantX,omitempty"`
	AssistantY *int `json:"assistantY,omitempty"`
}

// RelaySettings (v3.11.0) — PTZ Deck Touch relay mode (relay.go).
// When Enabled, Lite takes control instructions from a PTZ Deck
// Touch (or any sender of the same event lines) and executes them
// against the configured camera and button actions. The wire
// format is the Touch event stream documented in the Touch
// firmware (BENCH-DEVKIT.md stage 6 + the v1.2 action stream):
// "EVT v=1 src=..." lines (link hello/goodbye, the stick, raw
// controls) and "EVT v=2 src=action name=<action> state=<down|up>"
// lines (controls the user assigned an action to ON THE TOUCH —
// the Touch ships all-unassigned, per the no-auto-assign rule).
//
// Three inputs, all feeding the one line handler:
//   - ListenPort: Lite listens on this TCP port; a Touch (or a
//     bridge for one) connects and sends event lines.
//   - TouchHost: optional "host:port" — Lite connects OUT to a
//     Touch console instead (the shipping Touch firmware serves
//     its consoles; it does not dial out). Same stream either way.
//   - SerialPort: optional serial input (e.g. an Arduino on a
//     podium PC forwarding the same lines), at SerialBaud.
//
// Actions maps a raw v=1 control name to the button Action it
// fires: "dpad-up", "center-left", "key", "psh", "key0",
// "deck-1A" (deck keys by their printed names), "knob-K1"
// (push), "knob-K1-left" / "knob-K1-right" (turns), "dial-left" /
// "dial-right". ABSENT MEANS UNASSIGNED: the control is logged
// and does nothing — the standing no-auto-assign rule. The stick
// needs no assignment: it always drives the configured camera,
// and the v=2 action names carry their own meaning.
type RelaySettings struct {
	Enabled    bool               `json:"enabled"`
	ListenPort int                `json:"listenPort,omitempty"`
	TouchHost  string             `json:"touchHost,omitempty"`
	SerialPort string             `json:"serialPort,omitempty"`
	SerialBaud int                `json:"serialBaud,omitempty"`
	Actions    map[string]*Action `json:"actions,omitempty"`
}

// RelayListenPortOr resolves the listen port: unset means the
// default 23230 (the Touch console family lives on 2323; Lite's
// listener sits one decade up so the two never collide on one PC).
func (r RelaySettings) RelayListenPortOr() int {
	if r.ListenPort > 0 {
		return r.ListenPort
	}
	return 23230
}

// RelaySerialBaudOr resolves the serial input baud: unset means
// 115200, the Touch console baud.
func (r RelaySettings) RelaySerialBaudOr() int {
	if r.SerialBaud > 0 {
		return r.SerialBaud
	}
	return 115200
}

// NumPadKeyCount is the number of keys on a standard number pad.
const NumPadKeyCount = 17

// unassignedNumPad is the pad section every fresh or pre-v2.5.0
// settings file gets: mode off, all 17 keys unassigned.
func unassignedNumPad() NumPadSettings {
	return NumPadSettings{Enabled: false, Keys: make([]*Button, NumPadKeyCount)}
}

// MigrateNumPad normalises a loaded pad section: exactly
// NumPadKeyCount key entries (short arrays padded with nils, long
// ones truncated), each stored entry's Key field set to its grid
// index. A user's saved assignments pass through unchanged.
func MigrateNumPad(np NumPadSettings) NumPadSettings {
	out := NumPadSettings{
		Enabled:       np.Enabled,
		ShowAssistant: np.ShowAssistant,
		AssistantX:    np.AssistantX,
		AssistantY:    np.AssistantY,
		Keys:          make([]*Button, NumPadKeyCount),
	}
	for i := 0; i < NumPadKeyCount && i < len(np.Keys); i++ {
		if np.Keys[i] != nil {
			b := np.Keys[i]
			b.Key = i
			out.Keys[i] = b
		}
	}
	return out
}

// NumPadButton returns the stored button for pad key idx, or a
// synthetic unassigned one (mirrors Settings.button for deck keys).
func (s *Settings) NumPadButton(idx int) *Button {
	if s != nil && idx >= 0 && idx < len(s.NumPad.Keys) {
		if b := s.NumPad.Keys[idx]; b != nil {
			if b.Action == nil {
				copy := *b
				copy.Action = &Action{Type: "none"}
				return &copy
			}
			return b
		}
	}
	return &Button{Key: idx, Label: "", Symbol: "", Color: "#000000", TextColor: "#ffffff", Image: "", Action: &Action{Type: "none"}}
}

// EnsureNumPadButton returns the stored button for pad key idx,
// creating + storing it when the slot is still unassigned.
func (s *Settings) EnsureNumPadButton(idx int) *Button {
	if idx < 0 || idx >= NumPadKeyCount {
		return &Button{Key: idx, Action: &Action{Type: "none"}}
	}
	if len(s.NumPad.Keys) != NumPadKeyCount {
		s.NumPad = MigrateNumPad(s.NumPad)
	}
	if s.NumPad.Keys[idx] == nil {
		s.NumPad.Keys[idx] = &Button{Key: idx, Color: "#111111", TextColor: "#ffffff", Action: &Action{Type: "none"}}
	}
	if s.NumPad.Keys[idx].Action == nil {
		s.NumPad.Keys[idx].Action = &Action{Type: "none"}
	}
	return s.NumPad.Keys[idx]
}

// NumPadAssigned reports whether pad key idx has a real assignment:
// a stored button whose action type is set and is not "none". A
// key with only a label/picture but the "— Nothing —" action is
// NOT assigned — in Number Pad Mode it passes through untouched
// (NUMPAD-DESIGN.md section 2).
func (s *Settings) NumPadAssigned(idx int) bool {
	if s == nil || idx < 0 || idx >= len(s.NumPad.Keys) {
		return false
	}
	b := s.NumPad.Keys[idx]
	return b != nil && b.Action != nil && b.Action.Type != "" && b.Action.Type != "none"
}

// UniversalDeckProfile is one user-declared layout for a
// VSDinside / Mirabox-family stream dock that Lite has no
// built-in profile for (v3.9.0, streamdock_profiles.go). The
// user declares the deck's shape — how many picture (LCD) keys
// in how many rows and columns, how many plain keys, how many
// knobs, whether it has a touch strip, and the picture-key size
// — and Lite drives it with the family protocol, best effort
// from the family's known control codes.
//
// The declaration is keyed by USB VID+PID, with Serial narrowing
// it to one physical unit when the deck reports a serial number
// (two identical no-name decks can then carry different
// layouts). Built-in profiles always win over a declaration for
// the same VID+PID: a declaration can never shadow a model Lite
// actually knows.
//
// NO DEFAULT ASSIGNMENTS applies here too: a universal deck's
// keys and knobs start unassigned, exactly like every other
// control in Lite — the declaration only says what the hardware
// IS, never what its controls DO.
type UniversalDeckProfile struct {
	VID    uint16 `json:"vid"`
	PID    uint16 `json:"pid"`
	Serial string `json:"serial,omitempty"`
	Name   string `json:"name,omitempty"`
	// Picture (LCD) keys as rows x columns.
	LCDRows int `json:"lcdRows"`
	LCDCols int `json:"lcdCols"`
	// Plain (non-picture) keys as rows x columns.
	PlainRows int `json:"plainRows"`
	PlainCols int `json:"plainCols"`
	// Knobs is the rotary-encoder count (0..8).
	Knobs int `json:"knobs"`
	// Touch declares a touch interface (e.g. the N4's LCD
	// strip). Stored and shown in the editor; strip input is
	// routed as gestures, the strip display is not painted.
	Touch bool `json:"touch,omitempty"`
	// KeySize is the picture-key pixel size (square). 0 means
	// the family default, 64.
	KeySize int `json:"keySize,omitempty"`
}

// Bounds for a declared layout: generous ceilings, not a model
// table — anything bigger is a typo, not a deck.
const (
	MaxDeckGridDim  = 16
	MaxDeckKnobs    = 8
	MinDeckKeySize  = 16
	MaxDeckKeySize  = 512
	DefaultDeckSize = 64
)

// MigrateUniversalDecks normalises the declared-profile list on
// every load/save path: entries with no VID are dropped (they can
// never match a device), numbers are clamped into the bounds
// above, and duplicate (VID, PID, Serial) entries collapse to the
// first. A user's real declarations pass through unchanged.
func MigrateUniversalDecks(in []UniversalDeckProfile) []UniversalDeckProfile {
	var out []UniversalDeckProfile
	seen := map[string]bool{}
	for _, p := range in {
		if p.VID == 0 {
			continue
		}
		key := fmt.Sprintf("%04x:%04x:%s", p.VID, p.PID, p.Serial)
		if seen[key] {
			continue
		}
		seen[key] = true
		p.LCDRows = clampDim(p.LCDRows)
		p.LCDCols = clampDim(p.LCDCols)
		p.PlainRows = clampDim(p.PlainRows)
		p.PlainCols = clampDim(p.PlainCols)
		if p.Knobs < 0 {
			p.Knobs = 0
		}
		if p.Knobs > MaxDeckKnobs {
			p.Knobs = MaxDeckKnobs
		}
		if p.KeySize != 0 && (p.KeySize < MinDeckKeySize || p.KeySize > MaxDeckKeySize) {
			p.KeySize = DefaultDeckSize
		}
		out = append(out, p)
	}
	return out
}

func clampDim(n int) int {
	if n < 0 {
		return 0
	}
	if n > MaxDeckGridDim {
		return MaxDeckGridDim
	}
	return n
}

// LCDCount / PlainCount are the declared grid sizes as key counts.
func (p UniversalDeckProfile) LCDCount() int   { return p.LCDRows * p.LCDCols }
func (p UniversalDeckProfile) PlainCount() int { return p.PlainRows * p.PlainCols }

// KeySizeOr resolves the declared picture-key size: the family
// default (64) when the declaration left it unset.
func (p UniversalDeckProfile) KeySizeOr() int {
	if p.KeySize == 0 {
		return DefaultDeckSize
	}
	return p.KeySize
}

// UniversalDeckFor finds the declaration for one physical deck:
// an entry whose serial matches the deck's reported serial wins
// first; otherwise the first VID+PID entry with no serial of its
// own. A serial-carrying entry never matches a deck reporting a
// different (or no) serial.
func (s *Settings) UniversalDeckFor(vid, pid uint16, serial string) (UniversalDeckProfile, bool) {
	if s == nil {
		return UniversalDeckProfile{}, false
	}
	if serial != "" {
		for _, p := range s.UniversalDecks {
			if p.VID == vid && p.PID == pid && p.Serial == serial {
				return p, true
			}
		}
	}
	for _, p := range s.UniversalDecks {
		if p.VID == vid && p.PID == pid && p.Serial == "" {
			return p, true
		}
	}
	return UniversalDeckProfile{}, false
}

// DefaultDeckVendorIDs is the USB vendor set the stream-dock
// enumerator watches by default (v3.9.0): the VSDinside /
// Mirabox family and its rebadges — 0x5548 VSDinside/TreasLin,
// 0x6602 + 0x6603 Mirabox, 0x0300 Ajazz, 0x1500 Soomfon,
// 0x0B00 Mars Gaming, 0x0200 Redragon. A device must ALSO sit on
// the vendor HID usage page (0xFFA0) to be considered a deck.
var DefaultDeckVendorIDs = []int{0x5548, 0x6602, 0x6603, 0x0300, 0x1500, 0x0B00, 0x0200}

// DeckVIDSet resolves the effective vendor set: the user's
// stored list when they set one, the family defaults otherwise.
// Stored values are decimal-or-hex JSON numbers as written by
// the editor; out-of-range values are dropped here so a
// hand-edited file cannot widen the set by accident.
func (s *Settings) DeckVIDSet() map[uint16]bool {
	ids := DefaultDeckVendorIDs
	if s != nil && len(s.DeckVendorIDs) > 0 {
		ids = s.DeckVendorIDs
	}
	out := map[uint16]bool{}
	for _, id := range ids {
		if id > 0 && id <= 0xFFFF {
			out[uint16(id)] = true
		}
	}
	return out
}

// Switcher is the ATEM video switcher section (v2.1.0, atem.go).
// Settings files written before v2.1.0 have no "switcher" key at
// all; loadSettings starts from DefaultSettings(), so an absent
// section lands on the defaults below — disabled, Ethernet, port
// 9910 — and nothing about the existing setup changes.
type Switcher struct {
	Enabled bool `json:"enabled"`
	// Transport is "ethernet" (the recommended wire) or "usb"
	// (v2.2.0, EXPERIMENTAL: the ATEM Mini's USB-C tunnel protocol,
	// atemusb.go — Windows only, and it needs a one-time WinUSB
	// driver change on the PC). migrateSwitcher coerces any other
	// value to "ethernet", so the field can never claim a wire the
	// app cannot actually speak.
	Transport string `json:"transport"`
	Address   string `json:"address"`
	Port      int    `json:"port"`
	// Name is the product name the switcher last reported about
	// itself ("ATEM Mini"). The app fills it in from the connection
	// test; the scanner's moved-ATEM hint compares against it.
	Name string `json:"name"`
}

func SwitcherDefaults() Switcher {
	return Switcher{Enabled: false, Transport: "ethernet", Address: "", Port: 9910, Name: ""}
}

// MigrateSwitcher fills zero fields of a loaded switcher section
// from the defaults (an existing file may carry a partial section)
// and coerces values this version cannot honor — a hand-edited or
// imported file claiming transport "carrier-pigeon" or port 99999
// must not silently load: anything that is not one of the two wires
// this version speaks becomes Ethernet, and an out-of-range port
// becomes the ATEM default. (Adversarial review finding #4:
// validation must hold on EVERY load/save path, not just
// POST /api/switcher.)
//
// v2.2.0: "usb" is a real transport now (experimental — see
// atemusb.go), so it survives migration alongside "ethernet". The
// port is unused on USB (there is no address to dial); the stored
// value is still range-checked and kept, harmless, so flipping the
// transport back to Ethernet restores the port the user had.
// normalizedTransport canonicalises a transport value for
// comparison: hand-edited or imported settings may carry any case
// or stray spaces ("USB", " usb "), and every layer must read
// them the same way.
func normalizedTransport(t string) string {
	return strings.TrimSpace(strings.ToLower(t))
}

// SwitcherTransportIsUSB reports whether sw selects the USB
// transport, robust to a not-yet-migrated in-memory value.
func SwitcherTransportIsUSB(sw Switcher) bool {
	return normalizedTransport(sw.Transport) == "usb"
}

func MigrateSwitcher(sw Switcher) Switcher {
	d := SwitcherDefaults()
	// Normalise FIRST (case/space-insensitive), so every load/save
	// path inherits the same reading — a hand-edited "USB" must
	// not be silently coerced to Ethernet here while another path
	// honours it.
	sw.Transport = normalizedTransport(sw.Transport)
	if sw.Transport != "ethernet" && sw.Transport != "usb" {
		sw.Transport = d.Transport
	}
	if sw.Port < 1 || sw.Port > 65535 {
		sw.Port = d.Port
	}
	return sw
}

type Settings struct {
	Favorites      []DeckFavorite `json:"favorites,omitempty"`
	LayoutRevision uint64         `json:"layoutRevision,omitempty"`
	// Buttons always holds the live layout, including for legacy clients.
	ActivePage   int          `json:"activePage"`
	DeckPages    []DeckPage   `json:"deckPages,omitempty"`
	LastPageID   int          `json:"lastPageId,omitempty"`
	Port         int          `json:"port"`
	DeckModel    string       `json:"deckModel"`
	Brightness   int          `json:"brightness"`
	Camera       Camera       `json:"camera"`
	SerialDevice SerialDevice `json:"serialDevice"`
	Switcher     Switcher     `json:"switcher"`
	// Dials (v2.3.0): Stream Deck + dial assignments. Files written
	// before v2.3.0 have no "dials" key; loadSettings starts from
	// defaultSettings(), so an absent section lands on all-unassigned
	// (Vaughn's no-defaults rule, 2026-12-13) and nothing changes
	// until the user assigns a dial in the editor.
	Dials []DialConfig `json:"dials"`
	// Strip (v2.3.0): strip gesture assignments. Pre-v2.3.0 files
	// have no "strip" key and land on all-unassigned, like dials.
	Strip StripGestures `json:"strip"`
	// NumPad (v2.5.0): Number Pad Mode. Pre-v2.5.0 files have no
	// "numPad" key; loadSettings starts from defaultSettings(), so
	// an absent section lands on mode OFF with the whole pad
	// unassigned (Vaughn's no-defaults rule) and nothing about the
	// keyboard changes until the user turns the mode on.
	NumPad  NumPadSettings `json:"numPad"`
	Buttons []*Button      `json:"buttons"`
	// Relay (v3.11.0): PTZ Deck Touch relay mode. Pre-v3.11.0
	// files have no "relay" key; loadSettings starts from
	// defaultSettings(), so an absent section lands on mode OFF
	// with nothing assigned (Vaughn's no-defaults rule) and no
	// listener opens until the user turns the mode on.
	Relay RelaySettings `json:"relay"`
	// UniversalDecks (v3.9.0): user-declared layouts for
	// VSDinside / Mirabox-family decks Lite has no built-in
	// profile for. Pre-v3.9.0 files have no "universalDecks"
	// key and simply have no declarations — detection of known
	// models is unaffected.
	UniversalDecks []UniversalDeckProfile `json:"universalDecks,omitempty"`
	// DeckVendorIDs (v3.9.0): the USB vendor IDs the stream
	// dock enumerator watches, as JSON numbers. ABSENT MEANS
	// THE FAMILY DEFAULTS (DeckVIDSet) — narrowing or widening
	// the set is the user's explicit edit, never an upgrade
	// side effect.
	DeckVendorIDs []int `json:"deckVendorIDs,omitempty"`
	// StartupPreset: on launch the app sends the camera to this preset
	// (app numbering, from 1). nil = never chosen, defaults to 1;
	// 0 = off (don't move the camera at startup). Vaughn, 2026-12-04.
	StartupPreset *int `json:"startupPreset,omitempty"`
	// AllowNetworkAccess (v2.0.0): when true the web server binds all
	// interfaces so phones/tablets on the LAN can open the dashboard;
	// when false it binds 127.0.0.1 only. It is a *bool on purpose:
	// settings files written before v2.0.0 have no such field, and
	// ABSENT MUST MEAN ON — that is the behaviour those files run
	// with today, and the compatibility contract says it must not
	// change under them.
	AllowNetworkAccess *bool `json:"allowNetworkAccess,omitempty"`
	// StartOnLogin (v2.4.0): when true the app registers itself in
	// the per-user Windows Run key so it starts — minimized to the
	// tray — when the user signs in (SETTINGS-APPDATA-DESIGN.md §8,
	// autostart.go). It is a plain bool on purpose, and the
	// convention is the OPPOSITE of AllowNetworkAccess above:
	// ABSENT MEANS OFF, because a startup entry must never appear
	// unasked — settings files written before v2.4.0 have no such
	// field and must not gain a Run entry by upgrading.
	StartOnLogin bool `json:"startOnLogin,omitempty"`
}

// KnownSettingsKeys lists EVERY top-level JSON key of the Settings
// struct above. The backup-import endpoint uses it both to recognise
// a backup and to reject null sections (see POST /api/import). Keep
// it in step with the struct: a new settings field belongs here too.
var KnownSettingsKeys = []string{
	"favorites", "layoutRevision",
	"activePage", "deckPages", "lastPageId",
	"port", "deckModel", "brightness", "camera", "serialDevice",
	"switcher", "dials", "strip", "buttons", "startupPreset",
	"allowNetworkAccess", "startOnLogin", "numPad",
	"universalDecks", "deckVendorIDs", "relay",
}

// AllowNetwork reports the effective network-access switch: an
// absent field (any pre-v2 settings file) means ON.
func (s *Settings) AllowNetwork() bool {
	if s == nil || s.AllowNetworkAccess == nil {
		return true
	}
	return *s.AllowNetworkAccess
}

// StartupPresetOr resolves the startup preset: unset means preset 1.
func (s *Settings) StartupPresetOr() int {
	if s == nil || s.StartupPreset == nil {
		return 1
	}
	return *s.StartupPreset
}

func CameraDefaults() Camera {
	return Camera{
		Type: "ptzoptics-http", Name: "Main Camera",
		IP: "", Port: 80, Username: "", Password: "",
		ComPort: "", Baud: 9600, Address: 1,
		Device: "", UvcCommand: "",
		OscHost: "127.0.0.1", OscPort: 0,
		AddrPosition: "/POSITION", AddrXY: "/XY", AddrZoom: "/ZOOM",
		AddrCenter: "/CENTER", AddrPos: "/POS", AddrStore: "/STORE",
	}
}

// MigrateCamera fills any zero fields of c from the defaults, mirroring the
// Node edition's {...CAMERA_DEFAULTS, ...saved} merge.
func MigrateCamera(c Camera) Camera {
	d := CameraDefaults()
	if c.Type == "" {
		c.Type = d.Type
	}
	if c.Name == "" {
		c.Name = d.Name
	}
	if c.Port == 0 {
		c.Port = d.Port
	}
	if c.Baud == 0 {
		c.Baud = d.Baud
	}
	if c.Address == 0 {
		c.Address = d.Address
	}
	if c.OscHost == "" {
		c.OscHost = d.OscHost
	}
	if c.AddrPosition == "" {
		c.AddrPosition = d.AddrPosition
	}
	if c.AddrXY == "" {
		c.AddrXY = d.AddrXY
	}
	if c.AddrZoom == "" {
		c.AddrZoom = d.AddrZoom
	}
	if c.AddrCenter == "" {
		c.AddrCenter = d.AddrCenter
	}
	if c.AddrPos == "" {
		c.AddrPos = d.AddrPos
	}
	if c.AddrStore == "" {
		c.AddrStore = d.AddrStore
	}
	return c
}

// FreshDefaultButtons is the layout a BRAND-NEW settings file
// starts with (v2.1.0): the standard Kingdom Hall switcher row —
// CAMERA and MEDIA take ATEM inputs 1 and 2 to air, with CUT and
// AUTO beside them — the same four the editor's ATEM quick-picks
// produce. This is used only when no settings file exists at all;
// an existing file's buttons are never touched by it.
func FreshDefaultButtons() []*Button {
	in1, in2 := 1, 2
	mk := func(key int, label, color string, a *Action) *Button {
		return &Button{Key: key, Label: label, Symbol: "", Color: color, TextColor: "#ffffff", Image: "", Action: a}
	}
	return []*Button{
		mk(0, "Camera", "#8b1a1a", &Action{Type: "atem-program", AtemInput: &in1}),
		mk(1, "Media", "#1f6feb", &Action{Type: "atem-program", AtemInput: &in2}),
		mk(2, "CUT", "#333333", &Action{Type: "atem-cut"}),
		mk(3, "AUTO", "#333333", &Action{Type: "atem-auto"}),
	}
}

func DefaultSettings() *Settings {
	return &Settings{
		Port: 8088, DeckModel: "original", Brightness: 80,
		Camera:       CameraDefaults(),
		SerialDevice: SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600},
		Switcher:     SwitcherDefaults(),
		Dials:        UnassignedDials(),
		Strip:        StripDefaults(),
		NumPad:       unassignedNumPad(),
		Buttons:      []*Button{},
	}
}

func (s *Settings) Button(key int) *Button {
	for _, b := range s.Buttons {
		if b == nil {
			continue
		}
		if b.Key == key {
			if b.Action == nil {
				copy := *b
				copy.Action = &Action{Type: "none"}
				return &copy
			}
			return b
		}
	}
	return &Button{Key: key, Label: "", Symbol: "", Color: "#000000", TextColor: "#ffffff", Image: "", Action: &Action{Type: "none"}}
}

// EnsureButton returns the stored button for key, creating + appending it.
func (s *Settings) EnsureButton(key int) *Button {
	for _, b := range s.Buttons {
		if b == nil {
			continue
		}
		if b.Key == key {
			if b.Action == nil {
				b.Action = &Action{Type: "none"}
			}
			return b
		}
	}
	b := &Button{Key: key, Color: "#111111", TextColor: "#ffffff", Action: &Action{Type: "none"}}
	s.Buttons = append(s.Buttons, b)
	return b
}
