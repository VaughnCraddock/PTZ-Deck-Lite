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
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Settings mirrors the Node edition's settings.json exactly, so a settings
// file moves between editions unchanged. One Go-edition addition:
// Button.ImageData holds an uploaded picture INSIDE the file (base64), so
// the Go edition needs no images folder — just the exe.

type Action struct {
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
	return clampI(*a.PulseMs, minPulseMs, maxPulseMs)
}

// isMomentaryAction reports whether an action type is one of the
// hold-to-move kinds (pan/tilt moves, zoom, focus) — the only kinds
// a nudge pulse applies to. One-shot actions (presets, home) already
// fire once per press.
func isMomentaryAction(t string) bool {
	return strings.HasPrefix(t, "move-") || strings.HasPrefix(t, "zoom-") || strings.HasPrefix(t, "focus-")
}

type Button struct {
	Key       int     `json:"key"`
	Label     string  `json:"label"`
	Symbol    string  `json:"symbol"`
	Color     string  `json:"color"`
	TextColor string  `json:"textColor"`
	Image     string  `json:"image"`
	ImageData string  `json:"imageData,omitempty"` // Go edition: picture stored in-file (base64)
	Action    *Action `json:"action"`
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
// editor. migrateDials therefore pads a missing/short section with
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
	dialCount  = 4 // Stream Deck + has exactly 4 encoders
)

func validDialFunction(f string) bool {
	switch f {
	case DialPan, DialTilt, DialZoom, DialPodium, DialUnused:
		return true
	}
	return false
}

// unassignedDials is the dial section every fresh or pre-v2.3.0
// settings file gets: all four dials unassigned.
func unassignedDials() []DialConfig {
	out := make([]DialConfig, dialCount)
	for i := range out {
		out[i] = DialConfig{Index: i, Function: DialUnused}
	}
	return out
}

// migrateDials normalises a loaded dial section: exactly dialCount
// entries, position i carrying index i, unknown functions coerced
// to "unused". A user's saved assignments pass through unchanged.
func migrateDials(in []DialConfig) []DialConfig {
	out := unassignedDials()
	for i := 0; i < dialCount && i < len(in); i++ {
		if validDialFunction(in[i].Function) {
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
	StripStopAll   = "stop-all"   // tap / long-press / swipe
	StripPressDial = "press-dial" // tap / long-press only (needs a segment)
	StripFineAll   = "fine-all"   // swipe only (no single segment)
)

func validStripAction(a string) bool {
	switch a {
	case StripUnused, StripStopAll, StripPressDial, StripFineAll:
		return true
	}
	return false
}

// StripGestures holds the user's assignments for Stream Deck +
// strip touches. All four start unassigned.
type StripGestures struct {
	Tap        string `json:"tap"`
	LongPress  string `json:"longPress"`
	SwipeLeft  string `json:"swipeLeft"`
	SwipeRight string `json:"swipeRight"`
}

func stripDefaults() StripGestures {
	return StripGestures{Tap: StripUnused, LongPress: StripUnused, SwipeLeft: StripUnused, SwipeRight: StripUnused}
}

// migrateStripGestures coerces unknown values to "unused" and keeps
// each gesture to actions that make sense for it: "press-dial"
// needs a tapped segment (swipes can't carry it) and "fine-all" is
// a whole-strip action (a single-segment tap can't carry it).
func migrateStripGestures(g StripGestures) StripGestures {
	d := stripDefaults()
	if validStripAction(g.Tap) && g.Tap != StripFineAll {
		d.Tap = g.Tap
	}
	if validStripAction(g.LongPress) && g.LongPress != StripFineAll {
		d.LongPress = g.LongPress
	}
	if validStripAction(g.SwipeLeft) && g.SwipeLeft != StripPressDial {
		d.SwipeLeft = g.SwipeLeft
	}
	if validStripAction(g.SwipeRight) && g.SwipeRight != StripPressDial {
		d.SwipeRight = g.SwipeRight
	}
	return d
}

// dialFunction returns the assigned function for dial i, or
// DialUnused when out of range / unconfigured.
func (s *Settings) dialFunction(i int) string {
	if s == nil || i < 0 || i >= len(s.Dials) {
		return DialUnused
	}
	if f := s.Dials[i].Function; validDialFunction(f) {
		return f
	}
	return DialUnused
}

// NumPadSettings is the Number Pad Mode section (v2.5.0,
// NUMPAD-DESIGN.md). Keys holds exactly numPadKeyCount entries in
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

// numPadKeyCount is the number of keys on a standard number pad.
const numPadKeyCount = 17

// unassignedNumPad is the pad section every fresh or pre-v2.5.0
// settings file gets: mode off, all 17 keys unassigned.
func unassignedNumPad() NumPadSettings {
	return NumPadSettings{Enabled: false, Keys: make([]*Button, numPadKeyCount)}
}

// migrateNumPad normalises a loaded pad section: exactly
// numPadKeyCount key entries (short arrays padded with nils, long
// ones truncated), each stored entry's Key field set to its grid
// index. A user's saved assignments pass through unchanged.
func migrateNumPad(np NumPadSettings) NumPadSettings {
	out := NumPadSettings{
		Enabled:       np.Enabled,
		ShowAssistant: np.ShowAssistant,
		AssistantX:    np.AssistantX,
		AssistantY:    np.AssistantY,
		Keys:          make([]*Button, numPadKeyCount),
	}
	for i := 0; i < numPadKeyCount && i < len(np.Keys); i++ {
		if np.Keys[i] != nil {
			b := np.Keys[i]
			b.Key = i
			out.Keys[i] = b
		}
	}
	return out
}

// numPadButton returns the stored button for pad key idx, or a
// synthetic unassigned one (mirrors Settings.button for deck keys).
func (s *Settings) numPadButton(idx int) *Button {
	if s != nil && idx >= 0 && idx < len(s.NumPad.Keys) {
		if b := s.NumPad.Keys[idx]; b != nil {
			if b.Action == nil {
				b.Action = &Action{Type: "none"}
			}
			return b
		}
	}
	return &Button{Key: idx, Label: "", Symbol: "", Color: "#000000", TextColor: "#ffffff", Image: "", Action: &Action{Type: "none"}}
}

// ensureNumPadButton returns the stored button for pad key idx,
// creating + storing it when the slot is still unassigned.
func (s *Settings) ensureNumPadButton(idx int) *Button {
	if idx < 0 || idx >= numPadKeyCount {
		return &Button{Key: idx, Action: &Action{Type: "none"}}
	}
	if len(s.NumPad.Keys) != numPadKeyCount {
		s.NumPad = migrateNumPad(s.NumPad)
	}
	if s.NumPad.Keys[idx] == nil {
		s.NumPad.Keys[idx] = &Button{Key: idx, Color: "#111111", TextColor: "#ffffff", Action: &Action{Type: "none"}}
	}
	if s.NumPad.Keys[idx].Action == nil {
		s.NumPad.Keys[idx].Action = &Action{Type: "none"}
	}
	return s.NumPad.Keys[idx]
}

// numPadAssigned reports whether pad key idx has a real assignment:
// a stored button whose action type is set and is not "none". A
// key with only a label/picture but the "— Nothing —" action is
// NOT assigned — in Number Pad Mode it passes through untouched
// (NUMPAD-DESIGN.md section 2).
func (s *Settings) numPadAssigned(idx int) bool {
	if s == nil || idx < 0 || idx >= len(s.NumPad.Keys) {
		return false
	}
	b := s.NumPad.Keys[idx]
	return b != nil && b.Action != nil && b.Action.Type != "" && b.Action.Type != "none"
}

// Switcher is the ATEM video switcher section (v2.1.0, atem.go).
// Settings files written before v2.1.0 have no "switcher" key at
// all; loadSettings starts from defaultSettings(), so an absent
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

func switcherDefaults() Switcher {
	return Switcher{Enabled: false, Transport: "ethernet", Address: "", Port: 9910, Name: ""}
}

// migrateSwitcher fills zero fields of a loaded switcher section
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

// switcherTransportIsUSB reports whether sw selects the USB
// transport, robust to a not-yet-migrated in-memory value.
func switcherTransportIsUSB(sw Switcher) bool {
	return normalizedTransport(sw.Transport) == "usb"
}

func migrateSwitcher(sw Switcher) Switcher {
	d := switcherDefaults()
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

// knownSettingsKeys lists EVERY top-level JSON key of the Settings
// struct above. The backup-import endpoint uses it both to recognise
// a backup and to reject null sections (see POST /api/import). Keep
// it in step with the struct: a new settings field belongs here too.
var knownSettingsKeys = []string{
	"port", "deckModel", "brightness", "camera", "serialDevice",
	"switcher", "dials", "strip", "buttons", "startupPreset",
	"allowNetworkAccess", "startOnLogin", "numPad",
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

func cameraDefaults() Camera {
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

// migrateCamera fills any zero fields of c from the defaults, mirroring the
// Node edition's {...CAMERA_DEFAULTS, ...saved} merge.
func migrateCamera(c Camera) Camera {
	d := cameraDefaults()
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

// freshDefaultButtons is the layout a BRAND-NEW settings file
// starts with (v2.1.0): the standard Kingdom Hall switcher row —
// CAMERA and MEDIA take ATEM inputs 1 and 2 to air, with CUT and
// AUTO beside them — the same four the editor's ATEM quick-picks
// produce. This is used only when no settings file exists at all;
// an existing file's buttons are never touched by it.
func freshDefaultButtons() []*Button {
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

func defaultSettings() *Settings {
	return &Settings{
		Port: 8088, DeckModel: "original", Brightness: 80,
		Camera:       cameraDefaults(),
		SerialDevice: SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600},
		Switcher:     switcherDefaults(),
		Dials:        unassignedDials(),
		Strip:        stripDefaults(),
		NumPad:       unassignedNumPad(),
		Buttons:      []*Button{},
	}
}

var settingsPath string

// settingsSource is a short human-readable note on where the loaded
// settings came from, set by loadSettings on every run and included
// in its startup log line (SETTINGS-APPDATA-DESIGN.md §2).
var settingsSource string

// exeDir is a package-level var (not a plain func) so tests can point
// the "folder beside the exe" at a temp dir; production behaviour is
// exactly what the func did before. Callers keep calling exeDir().
var exeDir = func() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// settingsDir resolves the folder that holds settings.json when
// $PTZ_SETTINGS is not in play (SETTINGS-APPDATA-DESIGN.md §1), in
// order: $LOCALAPPDATA, then os.UserConfigDir() — each joined with
// the "PTZ Deck Lite" subfolder (on Windows the first yields
// %LOCALAPPDATA%\PTZ Deck Lite\settings.json) — then the home-dir
// fallback ".ptz-deck-lite", then the exe folder itself as a last
// resort. Env vars are read at call time so tests can steer the
// result with t.Setenv.
func settingsDir() string {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "PTZ Deck Lite")
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "PTZ Deck Lite")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".ptz-deck-lite")
	}
	logf("[app] WARNING: no AppData/config/home folder could be resolved — settings fall back to the folder beside the exe")
	return exeDir()
}

// loadSettings resolves the settings file (AppData since v2.4.0,
// with the one-time migration from beside the exe), reads it, and
// applies defaults/migration via parseSettings. $PTZ_SETTINGS names
// the file directly (tests/dev): no migration, no folder creation.
func loadSettings() *Settings {
	if v := os.Getenv("PTZ_SETTINGS"); v != "" {
		settingsPath = v
		settingsSource = "test override ($PTZ_SETTINGS)"
		s := loadSettingsFile(settingsPath)
		logf("[app] Settings file: %s (%s)", settingsPath, settingsSource)
		return s
	}
	newPath := filepath.Join(settingsDir(), "settings.json")
	oldPath := filepath.Join(exeDir(), "settings.json")
	_, newErr := os.Stat(newPath)
	_, oldErr := os.Stat(oldPath)
	switch {
	case newErr == nil:
		// Normal v2.4.0+ run (also the both-exist case: AppData wins,
		// the old file is ignored and left untouched).
		settingsPath = newPath
		settingsSource = "AppData settings file"
	case oldErr == nil:
		// MIGRATE: copy the old file's bytes to the new path with the
		// atomic-write helper, then load from the new file. The old
		// file is never deleted or modified. If the copy fails, fall
		// back to the old path for this run; migration retries on the
		// next start.
		data, rerr := os.ReadFile(oldPath)
		var werr error
		if rerr != nil {
			werr = rerr
		} else {
			werr = writeSettingsAtomic(newPath, data)
		}
		if werr != nil {
			logf("[app] Could not copy settings to %s (%v) — using the file beside the exe for this run; migration will retry next start", newPath, werr)
			settingsPath = oldPath
			settingsSource = "file beside the exe (AppData copy failed)"
		} else {
			settingsPath = newPath
			settingsSource = "migrated from the file beside the exe"
		}
	default:
		// Fresh install: defaults WITH the standard switcher row,
		// written to the new file immediately so the file and folder
		// exist from the first run. An EXISTING file never gets
		// buttons added to it — see parseSettings.
		settingsPath = newPath
		settingsSource = "fresh defaults — no settings file found"
		s := defaultSettings()
		s.Buttons = freshDefaultButtons()
		if err := saveSettings(s); err != nil {
			logf("[app] Could not write fresh settings to %s: %v", newPath, err)
		}
		logf("[app] Settings file: %s (%s)", settingsPath, settingsSource)
		return s
	}
	s := loadSettingsFile(settingsPath)
	logf("[app] Settings file: %s (%s)", settingsPath, settingsSource)
	return s
}

// loadSettingsFile reads one settings file and runs it through the
// parse/migrate pipeline. A file that cannot be read at all behaves
// as it always has: fresh defaults WITH the standard switcher row.
func loadSettingsFile(path string) *Settings {
	data, err := os.ReadFile(path)
	if err != nil {
		s := defaultSettings()
		s.Buttons = freshDefaultButtons()
		return s
	}
	return parseSettings(data)
}

// parseSettings is the shared parse+migrate pipeline for settings
// bytes, used by loadSettings and by the backup-import endpoint:
// seed from defaults, unmarshal over them, then apply the camera /
// switcher / dial / strip migrations, serial defaults, the
// nil-buttons rule, deck-model validation, the port default and the
// legacy-images fold-in. An UNPARSEABLE body yields plain defaults
// with NO fresh buttons (the asymmetry is deliberate and preserved:
// a corrupt existing file must not gain buttons it never had).
func parseSettings(data []byte) *Settings {
	s := defaultSettings()
	if err := json.Unmarshal(data, s); err != nil {
		return defaultSettings()
	}
	// Nil button elements must never survive this pipeline
	// (v2.4.0 fix pass round 2): buttons is a []*Button, so a
	// hand-corrupted settings file — or a backup — carrying
	// {"buttons":[null]} unmarshals a nil *Button, and the first
	// code that ranged over the buttons and dereferenced one
	// (importLegacyImages) panicked, which on the file-load path
	// would be a startup crash. Choice: DROP nil elements here —
	// a null entry carries no key, label or action worth keeping,
	// and dropping it keeps every later buttons loop safe without
	// inventing a phantom button. (Dials needs no equivalent:
	// []DialConfig holds values, so a null dial element becomes a
	// zero DialConfig that migrateDials normalises to "unused".)
	if s.Buttons != nil {
		kept := make([]*Button, 0, len(s.Buttons))
		for _, b := range s.Buttons {
			if b != nil {
				kept = append(kept, b)
			}
		}
		s.Buttons = kept
	}
	s.Camera = migrateCamera(s.Camera)
	s.Switcher = migrateSwitcher(s.Switcher)
	s.Dials = migrateDials(s.Dials)
	s.Strip = migrateStripGestures(s.Strip)
	s.NumPad = migrateNumPad(s.NumPad)
	if s.SerialDevice.ComPort == "" && s.SerialDevice.Name == "" && s.SerialDevice.Baud == 0 {
		s.SerialDevice = SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600}
	}
	if s.SerialDevice.Baud == 0 {
		s.SerialDevice.Baud = 9600
	}
	if s.Buttons == nil {
		s.Buttons = []*Button{}
	}
	if _, ok := editorModels[s.DeckModel]; !ok {
		s.DeckModel = "original"
	}
	// An out-of-range port must be repaired here, on every load
	// path: left through, it would persist and brick the NEXT
	// launch (the web server cannot listen on port 99999 or -1
	// and the app exits). 0 was the only case repaired before
	// v2.4.0's adversarial review.
	if s.Port < 1 || s.Port > 65535 {
		s.Port = 8088
	}
	s.Brightness = clampI(s.Brightness, 0, 100)
	importLegacyImages(s)
	return s
}

// importLegacyImages folds pictures from a neighbouring Node-edition
// images/ folder into ImageData once, so a migrated setup keeps its
// pictures while the Go edition itself never writes an images folder.
func importLegacyImages(s *Settings) {
	dir := filepath.Join(exeDir(), "images")
	for _, b := range s.Buttons {
		if b == nil {
			continue // defence in depth: parseSettings already drops nil buttons
		}
		if b.ImageData != "" || b.Image == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, filepath.Base(b.Image)))
		if err != nil {
			continue
		}
		b.ImageData = encodeBase64(raw)
	}
}

// writeSettingsAtomic writes data to path crash-safely: create the
// folder if needed, write a temp file in the SAME folder, then rename
// it over the target — a crash mid-write leaves either the old
// complete file or the new complete one, never a torn one. The file
// lands with 0644 permissions. saveSettings and the AppData migration
// copy both go through here (SETTINGS-APPDATA-DESIGN.md §4).
func writeSettingsAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "settings-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once the rename has happened
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// saveSettings writes the whole settings struct back as pretty JSON —
// the same formatting the Node edition used, so diffs stay readable —
// via the atomic-write helper, so a crash can never tear the file.
func saveSettings(s *Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeSettingsAtomic(settingsPath, data)
}

func (s *Settings) button(key int) *Button {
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
	return &Button{Key: key, Label: "", Symbol: "", Color: "#000000", TextColor: "#ffffff", Image: "", Action: &Action{Type: "none"}}
}

// ensureButton returns the stored button for key, creating + appending it.
func (s *Settings) ensureButton(key int) *Button {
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
