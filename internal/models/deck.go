// models.go — two model tables.
//  1. EditorModels: the grids the web editor shows.
//  2. HwModels: real USB hardware, keyed by USB product ID, transcribed
//     from the @elgato-stream-deck/core library the Node edition ships —
//     so the Go edition speaks to exactly the decks the Node one supports,
//     with the same per-generation image formats (JPEG vs BMP) and the
//     same input-report layout (where the key states live in each packet).
package models

// Editor layouts are independent of the USB driver that owns the device.
type EditorModel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Columns  int    `json:"columns"`
	Rows     int    `json:"rows"`
	KeyCount int    `json:"keyCount"`
	IconSize int    `json:"iconSize"`
	// Dials is how many of Lite's four dial slots the deck's
	// knobs feed (0 = no knobs). The editor shows the dial
	// panel when it is positive (v3.13.0; before that the panel
	// was gated on a hard-coded pair of model IDs).
	Dials int `json:"dials,omitempty"`
}

var EditorModels = map[string]EditorModel{
	"vsd-n4":   {ID: "vsd-n4", Name: "VSDinside N4 (10 keys, 4 knobs)", Columns: 5, Rows: 2, KeyCount: 10, IconSize: 112, Dials: 4},
	"mini":     {ID: "mini", Name: "Stream Deck Mini (6 keys)", Columns: 3, Rows: 2, KeyCount: 6, IconSize: 80},
	"original": {ID: "original", Name: "Stream Deck Original / MK.2 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 72},
	"xl":       {ID: "xl", Name: "Stream Deck XL (32 keys)", Columns: 8, Rows: 4, KeyCount: 32, IconSize: 96},
	"plus":     {ID: "plus", Name: "Stream Deck + (8 keys, 4 dials + touch strip)", Columns: 4, Rows: 2, KeyCount: 8, IconSize: 120, Dials: 4},
	"neo":      {ID: "neo", Name: "Stream Deck Neo (8 keys)", Columns: 4, Rows: 2, KeyCount: 8, IconSize: 96},

	// The stream-dock family (v3.13.0): one editor model per
	// built-in profile in internal/services'
	// sdBuiltInProfiles, so every built-in model is selectable
	// in the unified model picker. IDs are namespaced "sd-" —
	// the profile "xl" (Mirabox Stream Dock XL) must not
	// collide with the Elgato "xl" above — except the N4,
	// whose editor model is the original hand-built "vsd-n4".
	// Grid = the profile's LCD grid, KeyCount = picture keys
	// only (the vsd-n4 precedent: its strip soft keys are not
	// editor buttons), IconSize = the profile's key size,
	// Dials = knob count (Lite has four dial slots). Plain
	// keys, side-screen keys and rockers have no EditorModel
	// representation; a connected dock is still driven at its
	// real size by its profile. TestEveryStreamDockProfile-
	// HasMatchingEditorModel (internal/services) pins this
	// table to the profile table.
	"sd-n3":              {ID: "sd-n3", Name: "Stream Dock N3 (6 keys, 3 knobs)", Columns: 3, Rows: 2, KeyCount: 6, IconSize: 64, Dials: 3},
	"sd-n4pro":           {ID: "sd-n4pro", Name: "Stream Dock N4 Pro (10 keys, 4 knobs)", Columns: 5, Rows: 2, KeyCount: 10, IconSize: 112, Dials: 4},
	"sd-293v3":           {ID: "sd-293v3", Name: "Stream Dock 293V3 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 112},
	"sd-xl":              {ID: "sd-xl", Name: "Stream Dock XL (32 keys)", Columns: 8, Rows: 4, KeyCount: 32, IconSize: 80},
	"sd-hsv293s":         {ID: "sd-hsv293s", Name: "Stream Dock HSV 293S (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 100},
	"sd-akp153":          {ID: "sd-akp153", Name: "Ajazz AKP153 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 85},
	"sd-hsv293s-soomfon": {ID: "sd-hsv293s-soomfon", Name: "Stream Dock HSV 293S (Soomfon variant) (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 96},
	"sd-akp153e":         {ID: "sd-akp153e", Name: "Ajazz AKP153E (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 96},
	"sd-s15":             {ID: "sd-s15", Name: "Streonor S15 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 94},
	"sd-m18v3":           {ID: "sd-m18v3", Name: "Stream Dock M18V3 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 60},
	"sd-m18":             {ID: "sd-m18", Name: "VSDinside Stream Dock M18 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 60},
	"sd-n1":              {ID: "sd-n1", Name: "Stream Dock N1 (15 keys, 1 knob)", Columns: 3, Rows: 5, KeyCount: 15, IconSize: 100, Dials: 1},
	"sd-k1pro":           {ID: "sd-k1pro", Name: "Stream Dock K1 Pro (6 keys, 3 knobs)", Columns: 3, Rows: 2, KeyCount: 6, IconSize: 64, Dials: 3},
}

// Hardware models, transcribed from the @elgato-stream-deck/core v7 model
// registry (the same library the Node edition ships):
//
//	Gen2 (JPEG keys): Mini*, XL, Original V2/MK.2, Plus, Neo
//	  — 1024-byte reports, 8-byte header, key states at byte 4 of input.
//	  (*Mini is the exception: it is a Gen1-protocol device — BMP keys,
//	    16-byte header in 1024-byte reports, gen1 brightness report.)
//	Gen1 (BMP keys): original Stream Deck (0x0060) — two 8191-byte packets.
type HwModel struct {
	UprightKeyJPEG bool // key JPEG uses the rendered orientation on this hardware
	Name           string
	Gen            int // 1 = BMP original, 2 = JPEG, 3 = BMP mini-style (gen1 header, 1024B packets)
	KeyCount       int
	IconSize       int
	KeyDataStart   int // byte offset of key states within the input report
	// DialCount / strip size (v2.3.0): only the Plus has encoders
	// and an LCD strip today (800x100, one segment — definitions.js
	// in the Node library). Zero means "no dials, no strip".
	DialCount int
	LcdWidth  int
	LcdHeight int
}

var HwModels = map[uint16]HwModel{
	0x0060: {Name: "Stream Deck", Gen: 1, KeyCount: 15, IconSize: 72, KeyDataStart: 1},
	0x0063: {Name: "Stream Deck Mini", Gen: 3, KeyCount: 6, IconSize: 80, KeyDataStart: 1},
	0x0090: {Name: "Stream Deck Mini", Gen: 3, KeyCount: 6, IconSize: 80, KeyDataStart: 1},
	0x00b3: {Name: "Stream Deck Mini", Gen: 3, KeyCount: 6, IconSize: 80, KeyDataStart: 1},
	0x006c: {Name: "Stream Deck XL", Gen: 2, KeyCount: 32, IconSize: 96, KeyDataStart: 4},
	0x008f: {Name: "Stream Deck XL", Gen: 2, KeyCount: 32, IconSize: 96, KeyDataStart: 4},
	0x006d: {Name: "Stream Deck", Gen: 2, KeyCount: 15, IconSize: 72, KeyDataStart: 4},
	0x0080: {Name: "Stream Deck MK.2", Gen: 2, KeyCount: 15, IconSize: 72, KeyDataStart: 4},
	0x00a5: {Name: "Stream Deck MK.2 (Scissor)", Gen: 2, KeyCount: 15, IconSize: 72, KeyDataStart: 4},
	0x0084: {UprightKeyJPEG: true, Name: "Stream Deck +", Gen: 2, KeyCount: 8, IconSize: 120, KeyDataStart: 4, DialCount: 4, LcdWidth: 800, LcdHeight: 100},
	0x009a: {Name: "Stream Deck Neo", Gen: 2, KeyCount: 8, IconSize: 96, KeyDataStart: 4},
}

const ElgatoVendorID = 0x0fd9
