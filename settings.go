// settings.go — the settings.json file: shape, defaults, migration.
// Everything the app remembers lives in ONE JSON file next to the .exe.
// The format is byte-compatible with the Node edition (a settings file can
// move between editions), with ONE addition: a button's uploaded picture is
// stored inside the file as base64 text (ImageData) instead of in an
// images/ folder — that's what keeps the Go edition at exactly 2 files.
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
// the Go edition needs no images folder — just the exe + settings.json.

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
	Buttons      []*Button    `json:"buttons"`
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
		Buttons:      []*Button{},
	}
}

var settingsPath string

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// loadSettings reads settings.json from beside the .exe (or from
// $PTZ_SETTINGS in tests), applies defaults/migration, and folds any
// neighbouring Node-edition images/ folder pictures into ImageData once.
func loadSettings() *Settings {
	settingsPath = filepath.Join(exeDir(), "settings.json")
	// When developing/testing, allow PTZ_SETTINGS to point elsewhere.
	if v := os.Getenv("PTZ_SETTINGS"); v != "" {
		settingsPath = v
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		// No settings file at all: a fresh install starts with the
		// standard switcher row (freshDefaultButtons). An EXISTING
		// file never gets buttons added to it — see below.
		s := defaultSettings()
		s.Buttons = freshDefaultButtons()
		return s
	}
	s := defaultSettings()
	if err := json.Unmarshal(data, s); err != nil {
		s = defaultSettings()
		return s
	}
	s.Camera = migrateCamera(s.Camera)
	s.Switcher = migrateSwitcher(s.Switcher)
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
	if s.Port == 0 {
		s.Port = 8088
	}
	importLegacyImages(s)
	return s
}

// importLegacyImages folds pictures from a neighbouring Node-edition
// images/ folder into ImageData once, so a migrated setup keeps its
// pictures while the Go edition itself never writes an images folder.
func importLegacyImages(s *Settings) {
	dir := filepath.Join(exeDir(), "images")
	for _, b := range s.Buttons {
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

// saveSettings writes the whole settings struct back as pretty JSON —
// the same formatting the Node edition used, so diffs stay readable.
func saveSettings(s *Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(settingsPath, data, 0o644)
}

func (s *Settings) button(key int) *Button {
	for _, b := range s.Buttons {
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
