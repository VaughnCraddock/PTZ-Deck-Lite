// models.go — two model tables.
//  1. EditorModels: the grids the web editor shows (same 5 as the Node app).
//  2. HwModels: real USB hardware, keyed by USB product ID, transcribed
//     from the @elgato-stream-deck/core library the Node edition ships —
//     so the Go edition speaks to exactly the decks the Node one supports,
//     with the same per-generation image formats (JPEG vs BMP) and the
//     same input-report layout (where the key states live in each packet).
package models

// Editor models — identical to the Node edition's models.js.
type EditorModel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Columns   int    `json:"columns"`
	Rows      int    `json:"rows"`
	KeyCount  int    `json:"keyCount"`
	IconSize  int    `json:"iconSize"`
	DialCount int    `json:"dialCount,omitempty"`
}

var EditorModels = map[string]EditorModel{
	"mini":     {ID: "mini", Name: "Stream Deck Mini (6 keys)", Columns: 3, Rows: 2, KeyCount: 6, IconSize: 80},
	"original": {ID: "original", Name: "Stream Deck Original / MK.2 (15 keys)", Columns: 5, Rows: 3, KeyCount: 15, IconSize: 72},
	"xl":       {ID: "xl", Name: "Stream Deck XL (32 keys)", Columns: 8, Rows: 4, KeyCount: 32, IconSize: 96},
	"plus":     {ID: "plus", Name: "Stream Deck + (8 keys, 4 dials + touch strip)", Columns: 4, Rows: 2, KeyCount: 8, IconSize: 120, DialCount: 4},
	"vsd-n4":   {ID: "vsd-n4", Name: "VSDinside N4 (10 keys, 4 knobs)", Columns: 5, Rows: 2, KeyCount: 10, IconSize: 112, DialCount: 4},
	"neo":      {ID: "neo", Name: "Stream Deck Neo (8 keys)", Columns: 4, Rows: 2, KeyCount: 8, IconSize: 96},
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
	VSDN4          bool // Mirabox/Ajazz AKP05-family CRT protocol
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

const VSDinsideVendorID = 0x5548

// VSDModels is separate from HwModels because different vendors reuse PIDs.
var VSDModels = map[uint32]HwModel{
	uint32(VSDinsideVendorID)<<16 | 0x1004: {
		Name: "VSDinside N4", VSDN4: true, KeyCount: 10, IconSize: 112,
		DialCount: 4, LcdWidth: 800, LcdHeight: 100,
	},
}

func LookupHwModel(vendorID, productID uint16) (HwModel, bool) {
	if vendorID == ElgatoVendorID {
		model, ok := HwModels[productID]
		return model, ok
	}
	model, ok := VSDModels[uint32(vendorID)<<16|uint32(productID)]
	return model, ok
}
