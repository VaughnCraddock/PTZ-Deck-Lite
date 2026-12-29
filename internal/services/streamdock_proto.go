// streamdock_proto.go — the VSDinside Stream Dock N3 wire protocol,
// in pure functions (no I/O), so every byte can be unit-tested.
//
// Ground truth: this deck was interrogated on our own bench
// (PTZ Deck Interrogator, 2026-12-22/23 — see the N3 package's
// CODE-DOC.md and profile.json in the PTZ-Deck-Interrogator repo,
// and the stage-4 ESP32 relay firmware that drives the same deck).
// Everything below is measured from that hardware, not from a
// vendor SDK:
//
//   - USB VID 0x5548, PID 0x1001; vendor HID interface (usage page
//     0xFFA0). Host->deck reports are 1024 bytes, deck->host 512.
//   - A command report is the 5-byte prefix "CRT\0\0" (43 52 54 00
//     00), the command name in ASCII at offset 5, zero padding.
//   - Init recipe, in order: DIS, CLE (all keys), LBLIG, LIG 100,
//     CLE (all keys), then one image upload per LCD key.
//   - Keep-alive: a CONNECT report every 8 seconds.
//   - Image upload: a BAT header (JPEG length as big-endian 32-bit
//     at offsets 8..11 — its low 16 bits sit at bytes 10..11 — and
//     the key number, 1..6, at offset 12), then the JPEG in bare
//     1024-byte chunks, then STP to commit. Nothing displays until
//     STP. Key images are 64x64 JPEGs. The deck renders uploads
//     rotated 90 degrees counter-clockwise, so the host pre-rotates
//     90 degrees clockwise (visually confirmed upright 2026-12-23).
//   - Input reports: "ACK" at bytes 0..2, control code at byte 9,
//     state at byte 10 (1 = press, 0 = release). Knob turns are
//     code-only reports (state 0), one report per detent.
//   - LIG carries the brightness percent at offset 10; CLE carries
//     the key at offset 11, 0xFF meaning all keys.
//
// HARD RULE: the LOG command is never sent to this deck. In the
// community driver LOG is the center-screen upload and whether it
// writes to the deck's flash is unconfirmed — so the command
// builder below refuses it by name, along with anything else that
// is not in the verified command set.
package services

import (
	"encoding/binary"
	"fmt"
	"image"

	"golang.org/x/image/draw"
)

// N3 identity and report geometry.
const (
	streamDockVendorID  = 0x5548
	streamDockProductID = 0x1001
	streamDockName      = "VSDinside Stream Dock N3"
	streamDockOutSize   = 1024 // host -> deck report bytes
	streamDockInSize    = 512  // deck -> host report bytes
	streamDockKeySize   = 64   // LCD key images are 64x64 JPEGs
	streamDockKeyCount  = 6    // LCD keys 1..6
)

// sdPrefix is the "CRT\0\0" command prefix (43 52 54 00 00).
var sdPrefix = []byte{0x43, 0x52, 0x54, 0x00, 0x00}

// sdCommandSet is the verified N3 command set. Anything outside it
// (LOG included) is refused by sdPacket.
var sdCommandSet = map[string]bool{
	"DIS":     true, // wake / display on
	"CLE":     true, // clear one key (offset 11) or all (0xFF)
	"LBLIG":   true, // the init "LBL" packet — sent verbatim, semantics unknown
	"LIG":     true, // brightness, percent at offset 10
	"BAT":     true, // image upload header
	"STP":     true, // commit an upload / a clear
	"CONNECT": true, // keep-alive
}

// sdPacket builds one 1024-byte command report: prefix, command
// name at offset 5, zeros elsewhere. It refuses LOG by name and
// any command outside the verified set.
func sdPacket(name string) ([]byte, error) { return sdPacketSized(name, streamDockOutSize) }

// sdPacketSized is sdPacket at an explicit report size. Most of
// the family speaks 1024-byte reports; one HSV revision speaks
// 512 (Companion's HSV-293S-2, v3.9.0). The command set and the
// LOG refusal apply at every size.
func sdPacketSized(name string, size int) ([]byte, error) {
	if name == "LOG" {
		return nil, fmt.Errorf("streamdock: LOG is never sent to this deck (unconfirmed flash behaviour)")
	}
	if !sdCommandSet[name] {
		return nil, fmt.Errorf("streamdock: command %q is not in the verified N3 command set", name)
	}
	if size <= 0 {
		size = streamDockOutSize
	}
	pkt := make([]byte, size)
	copy(pkt, sdPrefix)
	copy(pkt[5:], name)
	return pkt, nil
}

// sdClearPacket builds a CLE report. key is 1..6, or 0xFF for all
// keys (the init recipe uses all-keys; a clear only takes effect
// once STP commits it).
func sdClearPacket(key byte) []byte { return sdClearPacketSized(key, streamDockOutSize) }

// sdClearPacketSized is sdClearPacket at an explicit report size.
func sdClearPacketSized(key byte, size int) []byte {
	pkt, _ := sdPacketSized("CLE", size)
	pkt[11] = key
	return pkt
}

// sdBrightnessPacket builds a LIG report with the brightness
// percent (0..100) at offset 10.
func sdBrightnessPacket(pct int) []byte { return sdBrightnessPacketSized(pct, streamDockOutSize) }

// sdBrightnessPacketSized is sdBrightnessPacket at an explicit
// report size.
func sdBrightnessPacketSized(pct int, size int) []byte {
	pkt, _ := sdPacketSized("LIG", size)
	pkt[10] = byte(clampI(pct, 0, 100))
	return pkt
}

// sdInitPackets returns the verified connect recipe, in order:
// DIS, CLE all, LBLIG, LIG 100, CLE all. The six key-image uploads
// follow (the driver's repaint sends them, right after the recipe's
// own LIG 100, at the user's brightness setting).
func sdInitPackets() [][]byte { return sdInitPacketsSized(streamDockOutSize) }

// sdInitPacketsSized is sdInitPackets at an explicit report
// size. The recipe itself is the N3-verified one; it is the only
// connect recipe this family is known to accept, so every
// profile (v3.9.0) starts from it.
func sdInitPacketsSized(size int) [][]byte {
	dis, _ := sdPacketSized("DIS", size)
	lbl, _ := sdPacketSized("LBLIG", size)
	return [][]byte{
		dis,
		sdClearPacketSized(0xFF, size),
		lbl,
		sdBrightnessPacketSized(100, size),
		sdClearPacketSized(0xFF, size),
	}
}

// sdImagePackets frames one key image upload: the BAT header, the
// JPEG in bare 1024-byte chunks (last chunk zero-padded), and the
// STP commit. It keeps the original N3 contract: keys 1..6 only.
func sdImagePackets(key int, jpeg []byte) ([][]byte, error) {
	if key < 1 || key > streamDockKeyCount {
		return nil, fmt.Errorf("streamdock: key %d out of range 1..%d", key, streamDockKeyCount)
	}
	return sdImagePacketsFor(streamDockKeyCount, streamDockOutSize, key, jpeg)
}

// sdImagePacketsFor is sdImagePackets parameterized (v3.9.0):
// keyCount is the deck's picture-key count (the valid BAT key
// range is 1..keyCount on the N3, but larger family models
// number their upload slots beyond the key count — the XL
// reaches 32 — so the range check is against the profile's own
// upload numbering, capped by maxUploadID), and size is the
// report size the JPEG is chunked into.
func sdImagePacketsFor(keyCount int, size int, key int, jpeg []byte) ([][]byte, error) {
	if size <= 0 {
		size = streamDockOutSize
	}
	if key < 1 || key > 255 {
		return nil, fmt.Errorf("streamdock: upload key %d out of range 1..255", key)
	}
	_ = keyCount // kept for call-site clarity; the range check is the byte range above
	hdr, err := sdPacketSized("BAT", size)
	if err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint32(hdr[8:12], uint32(len(jpeg)))
	hdr[12] = byte(key)
	packets := [][]byte{hdr}
	for off := 0; off < len(jpeg); off += size {
		chunk := make([]byte, size)
		end := off + size
		if end > len(jpeg) {
			end = len(jpeg)
		}
		copy(chunk, jpeg[off:end])
		packets = append(packets, chunk)
	}
	stp, err := sdPacketSized("STP", size)
	if err != nil {
		return nil, err
	}
	return append(packets, stp), nil
}

// sdDecodeInput decodes one deck->host report. ok is false for
// anything that is not an input report (reports start with "ACK";
// the code is byte 9, the state byte 10). Parsing never panics on
// truncated or hostile input.
func sdDecodeInput(rep []byte) (code byte, state byte, ok bool) {
	if len(rep) < 11 {
		return 0, 0, false
	}
	if rep[0] != 'A' || rep[1] != 'C' || rep[2] != 'K' {
		return 0, 0, false
	}
	return rep[9], rep[10], true
}

// sdKeyIndexByCode maps press/release control codes to Lite button
// indices. The six LCD keys (deck labels 1A, 2A, 3A, 1B, 2B, 3B)
// are Lite buttons 1..6 (indices 0..5); the bottom row (1C, 2C,
// 3C) are Lite buttons 7..9 (indices 6..8) — on a grid model with
// fewer buttons they are simply unassigned until the user assigns
// them, like any other Lite button (no auto-assign).
var sdKeyIndexByCode = map[byte]int{
	0x01: 0, // 1A (LCD key 1)
	0x02: 1, // 2A (LCD key 2)
	0x03: 2, // 3A (LCD key 3)
	0x04: 3, // 1B (LCD key 4)
	0x05: 4, // 2B (LCD key 5)
	0x06: 5, // 3B (LCD key 6)
	0x25: 6, // 1C
	0x30: 7, // 2C
	0x31: 8, // 3C
}

// sdKnobPushDial maps knob push codes to Lite dial indices:
// K1 -> dial 0, K2 -> dial 1, K3 -> dial 2 (Lite's fourth dial
// slot simply has no knob on this deck).
var sdKnobPushDial = map[byte]int{
	0x35: 0, // K1 push
	0x33: 1, // K2 push
	0x34: 2, // K3 push
}

// sdKnobTurn maps knob turn codes to (Lite dial index, delta).
// One report is one detent: right = +1, left = -1.
var sdKnobTurn = map[byte]struct {
	dial  int
	delta int
}{
	0x50: {0, -1}, // K1 left
	0x51: {0, +1}, // K1 right
	0x90: {1, -1}, // K2 left
	0x91: {1, +1}, // K2 right
	0x60: {2, -1}, // K3 left
	0x61: {2, +1}, // K3 right
}

// sdPrepareKeyImage turns a rendered key image into the exact
// bytes the deck displays: scaled to 64x64 if needed, pre-rotated
// 90 degrees clockwise (the deck renders uploads 90 degrees
// counter-clockwise), JPEG-encoded.
func sdPrepareKeyImage(img image.Image) []byte {
	return sdPrepareKeyImageFor(img, streamDockKeySize, 90)
}

// sdPrepareKeyImageFor is sdPrepareKeyImage parameterized
// (v3.9.0): the picture-key size and the clockwise pre-rotation
// come from the deck's profile. A pre-rotation of 0 skips the
// rotation entirely (the M18 family renders uploads upright per
// the public data).
func sdPrepareKeyImageFor(img image.Image, size int, preRotateCW int) []byte {
	if size <= 0 {
		size = streamDockKeySize
	}
	norm := image.NewNRGBA(image.Rect(0, 0, size, size))
	if img.Bounds().Dx() == size && img.Bounds().Dy() == size {
		draw.Draw(norm, norm.Bounds(), img, img.Bounds().Min, draw.Src)
	} else {
		draw.ApproxBiLinear.Scale(norm, norm.Bounds(), img, img.Bounds(), draw.Src, nil)
	}
	if preRotateCW%360 != 0 {
		return encodeJPEG(rotateLayer(norm, preRotateCW), 85)
	}
	return encodeJPEG(norm, 85)
}
