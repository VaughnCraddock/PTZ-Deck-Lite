package services

// streamdock_test.go — tests for the VSDinside Stream Dock N3
// protocol (streamdock_proto.go) and driver routing
// (streamdock.go). Every fixture is built from the bench-verified
// ground truth in the PTZ Deck Interrogator's N3 package
// (CODE-DOC.md / profile.json, captures of 2026-12-22/23): packet
// prefix and offsets, the init recipe order, the full input map,
// and the 64x64 pre-rotated JPEG upload format.

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"ptzdecklite/internal/models"
)

// sdName extracts the command name from a built packet (ASCII at
// offset 5, zero-padded).
func sdName(pkt []byte) string {
	rest := pkt[5:]
	if i := bytes.IndexByte(rest, 0); i >= 0 {
		rest = rest[:i]
	}
	return string(rest)
}

func TestSDPacketFraming(t *testing.T) {
	pkt, err := sdPacket("DIS")
	if err != nil {
		t.Fatalf("sdPacket(DIS): %v", err)
	}
	if len(pkt) != streamDockOutSize {
		t.Fatalf("packet length = %d, want %d", len(pkt), streamDockOutSize)
	}
	if !bytes.Equal(pkt[:5], []byte{0x43, 0x52, 0x54, 0x00, 0x00}) {
		t.Fatalf("prefix = % x, want 43 52 54 00 00 (CRT\\0\\0)", pkt[:5])
	}
	if got := sdName(pkt); got != "DIS" {
		t.Fatalf("command name = %q, want DIS", got)
	}
	for i := 8; i < len(pkt); i++ {
		if pkt[i] != 0 {
			t.Fatalf("byte %d = %#x, want zero padding", i, pkt[i])
		}
	}
	ka, err := sdPacket("CONNECT")
	if err != nil {
		t.Fatalf("sdPacket(CONNECT): %v", err)
	}
	if got := sdName(ka); got != "CONNECT" {
		t.Fatalf("keep-alive name = %q, want CONNECT", got)
	}
}

func TestSDPacketRefusesLOGAndUnknown(t *testing.T) {
	if _, err := sdPacket("LOG"); err == nil {
		t.Fatal("sdPacket(LOG) must be refused — LOG is never sent to this deck")
	}
	if _, err := sdPacket("XYZ"); err == nil {
		t.Fatal("sdPacket(XYZ) must be refused — not in the verified command set")
	}
	if _, err := sdPacket(""); err == nil {
		t.Fatal("sdPacket(\"\") must be refused")
	}
}

func TestSDBrightnessAndClearOffsets(t *testing.T) {
	lig := sdBrightnessPacket(100)
	if got := sdName(lig); got != "LIG" {
		t.Fatalf("name = %q, want LIG", got)
	}
	if lig[10] != 100 {
		t.Fatalf("LIG value at offset 10 = %d, want 100", lig[10])
	}
	if got := sdBrightnessPacket(150)[10]; got != 100 {
		t.Fatalf("LIG clamp high = %d, want 100", got)
	}
	if got := sdBrightnessPacket(-5)[10]; got != 0 {
		t.Fatalf("LIG clamp low = %d, want 0", got)
	}
	cle := sdClearPacket(0xFF)
	if got := sdName(cle); got != "CLE" {
		t.Fatalf("name = %q, want CLE", got)
	}
	if cle[11] != 0xFF {
		t.Fatalf("CLE key at offset 11 = %#x, want 0xFF (all keys)", cle[11])
	}
	if got := sdClearPacket(3)[11]; got != 3 {
		t.Fatalf("CLE key = %d, want 3", got)
	}
}

func TestSDInitRecipeOrder(t *testing.T) {
	pkts := sdInitPackets()
	want := []string{"DIS", "CLE", "LBLIG", "LIG", "CLE"}
	if len(pkts) != len(want) {
		t.Fatalf("init recipe has %d packets, want %d", len(pkts), len(want))
	}
	for i, w := range want {
		if got := sdName(pkts[i]); got != w {
			t.Fatalf("init step %d = %q, want %q (recipe order is DIS, CLE all, LBLIG, LIG 100, CLE all)", i, got, w)
		}
		if sdName(pkts[i]) == "LOG" {
			t.Fatal("init recipe must never contain LOG")
		}
	}
	if pkts[1][11] != 0xFF || pkts[4][11] != 0xFF {
		t.Fatal("both CLE steps must clear all keys (0xFF at offset 11)")
	}
	if pkts[3][10] != 100 {
		t.Fatalf("recipe LIG value = %d, want 100", pkts[3][10])
	}
}

func TestSDImagePacketsFraming(t *testing.T) {
	// A 2500-byte stand-in JPEG: SOI marker then filler.
	img := make([]byte, 2500)
	img[0], img[1] = 0xFF, 0xD8
	for i := 2; i < len(img); i++ {
		img[i] = byte(i % 251)
	}
	pkts, err := sdImagePackets(4, img)
	if err != nil {
		t.Fatalf("sdImagePackets: %v", err)
	}
	// header + ceil(2500/1024)=3 chunks + STP
	if len(pkts) != 5 {
		t.Fatalf("packet count = %d, want 5 (BAT + 3 chunks + STP)", len(pkts))
	}
	hdr := pkts[0]
	if got := sdName(hdr); got != "BAT" {
		t.Fatalf("first packet = %q, want BAT header", got)
	}
	// Length is a big-endian 32-bit at offsets 8..11; its low 16
	// bits (bytes 10..11) are the framing the bench relay verified.
	if got := int(hdr[8])<<24 | int(hdr[9])<<16 | int(hdr[10])<<8 | int(hdr[11]); got != 2500 {
		t.Fatalf("BAT length field = %d, want 2500", got)
	}
	if hdr[12] != 4 {
		t.Fatalf("BAT key at offset 12 = %d, want 4", hdr[12])
	}
	// Chunks are bare: chunk 1 starts with the JPEG bytes
	// themselves (no header), and the stream reassembles exactly.
	var joined []byte
	for _, c := range pkts[1 : len(pkts)-1] {
		if len(c) != streamDockOutSize {
			t.Fatalf("chunk length = %d, want %d", len(c), streamDockOutSize)
		}
		joined = append(joined, c...)
	}
	if !bytes.Equal(joined[:len(img)], img) {
		t.Fatal("chunk payload does not reassemble to the original JPEG")
	}
	for _, b := range joined[len(img):] {
		if b != 0 {
			t.Fatal("last chunk must be zero-padded")
		}
	}
	if got := sdName(pkts[len(pkts)-1]); got != "STP" {
		t.Fatalf("last packet = %q, want STP commit", got)
	}
	if _, err := sdImagePackets(0, img); err == nil {
		t.Fatal("key 0 must be rejected")
	}
	if _, err := sdImagePackets(7, img); err == nil {
		t.Fatal("key 7 must be rejected (only 6 LCD keys)")
	}
}

// sdReport builds one deck->host input report in the verified
// shape: "ACK" at 0..2, "OK" at 5..6, code at 9, state at 10.
func sdReport(code, state byte) []byte {
	rep := make([]byte, streamDockInSize)
	copy(rep, "ACK")
	copy(rep[5:], "OK")
	rep[9] = code
	rep[10] = state
	return rep
}

func TestSDDecodeInputAndVerifiedMap(t *testing.T) {
	code, state, ok := sdDecodeInput(sdReport(0x01, 1))
	if !ok || code != 0x01 || state != 1 {
		t.Fatalf("decode = (%#x, %d, %v), want (0x01, 1, true)", code, state, ok)
	}
	if _, _, ok := sdDecodeInput([]byte{1, 2, 3}); ok {
		t.Fatal("truncated report must not decode")
	}
	bad := sdReport(0x01, 1)
	bad[0] = 'X'
	if _, _, ok := sdDecodeInput(bad); ok {
		t.Fatal("report without the ACK marker must not decode")
	}

	// The full bench-verified input map.
	wantKeys := map[byte]int{
		0x01: 0, 0x02: 1, 0x03: 2, 0x04: 3, 0x05: 4, 0x06: 5, // 1A 2A 3A 1B 2B 3B
		0x25: 6, 0x30: 7, 0x31: 8, // 1C 2C 3C
	}
	for c, want := range wantKeys {
		if got, ok := sdKeyIndexByCode[c]; !ok || got != want {
			t.Errorf("key code %#x -> (%d, %v), want index %d", c, got, ok, want)
		}
	}
	wantPush := map[byte]int{0x35: 0, 0x33: 1, 0x34: 2} // K1 K2 K3 pushes
	for c, want := range wantPush {
		if got, ok := sdKnobPushDial[c]; !ok || got != want {
			t.Errorf("push code %#x -> (%d, %v), want dial %d", c, got, ok, want)
		}
	}
	wantTurn := map[byte][2]int{
		0x50: {0, -1}, 0x51: {0, 1}, // K1 L/R
		0x90: {1, -1}, 0x91: {1, 1}, // K2 L/R
		0x60: {2, -1}, 0x61: {2, 1}, // K3 L/R
	}
	for c, want := range wantTurn {
		got, ok := sdKnobTurn[c]
		if !ok || got.dial != want[0] || got.delta != want[1] {
			t.Errorf("turn code %#x -> (%+v, %v), want dial %d delta %d", c, got, ok, want[0], want[1])
		}
	}
	// No code may live in two maps.
	for c := range sdKeyIndexByCode {
		if _, dup := sdKnobPushDial[c]; dup {
			t.Errorf("code %#x is both a key and a knob push", c)
		}
		if _, dup := sdKnobTurn[c]; dup {
			t.Errorf("code %#x is both a key and a knob turn", c)
		}
	}
}

func TestSDHandleReportRouting(t *testing.T) {
	d := &streamDockT{keyDown: map[byte]bool{}}
	var keys []struct {
		idx   int
		phase string
	}
	var dials []dialEvent
	d.onKey = func(idx int, phase string) {
		keys = append(keys, struct {
			idx   int
			phase string
		}{idx, phase})
	}
	d.onDial = func(ev dialEvent) { dials = append(dials, ev) }

	d.handleReport(sdReport(0x03, 1)) // 3A press -> button index 2 down
	d.handleReport(sdReport(0x03, 1)) // duplicate press report: no re-fire
	d.handleReport(sdReport(0x03, 0)) // release
	d.handleReport(sdReport(0x25, 1)) // 1C press -> button index 6 down
	d.handleReport(sdReport(0x51, 0)) // K1 turn right (state byte is 0 on turns)
	d.handleReport(sdReport(0x90, 0)) // K2 turn left
	d.handleReport(sdReport(0x34, 1)) // K3 push down -> dial 2 press
	d.handleReport(sdReport(0x34, 0)) // K3 push release
	d.handleReport([]byte{9, 9, 9})   // garbage: ignored

	if len(keys) != 3 {
		t.Fatalf("key events = %v, want 3 (down, up, down)", keys)
	}
	if keys[0].idx != 2 || keys[0].phase != "down" || keys[1].idx != 2 || keys[1].phase != "up" {
		t.Fatalf("3A routing wrong: %v", keys[:2])
	}
	if keys[2].idx != 6 || keys[2].phase != "down" {
		t.Fatalf("1C routing wrong: %v", keys[2])
	}
	if len(dials) != 4 {
		t.Fatalf("dial events = %v, want 4 (2 turns, press, release)", dials)
	}
	if dials[0].Kind != dialEvRotate || dials[0].Dial != 0 || dials[0].Delta != 1 {
		t.Fatalf("K1 right routing wrong: %+v", dials[0])
	}
	if dials[1].Kind != dialEvRotate || dials[1].Dial != 1 || dials[1].Delta != -1 {
		t.Fatalf("K2 left routing wrong: %+v", dials[1])
	}
	if dials[2].Kind != dialEvPress || dials[2].Dial != 2 || !dials[2].Pressed {
		t.Fatalf("K3 push routing wrong: %+v", dials[2])
	}
	if dials[3].Kind != dialEvPress || dials[3].Dial != 2 || dials[3].Pressed {
		t.Fatalf("K3 release routing wrong: %+v", dials[3])
	}
}

func TestSDPrepareKeyImageRotationAndSize(t *testing.T) {
	// Black 64x64 with a white block in the top-left corner.
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			src.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	out, err := jpeg.Decode(bytes.NewReader(sdPrepareKeyImage(src)))
	if err != nil {
		t.Fatalf("prepared image is not a valid JPEG: %v", err)
	}
	if b := out.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Fatalf("prepared image size = %dx%d, want 64x64", b.Dx(), b.Dy())
	}
	bright := func(x, y int) bool {
		r, _, _, _ := out.At(x, y).RGBA()
		return r > 0x8000
	}
	// A 90-degree clockwise pre-rotation moves the top-left block
	// to the top-right (the deck then renders it back upright).
	if !bright(56, 8) {
		t.Error("marker block should land at the top-right after the CW pre-rotation")
	}
	if bright(8, 8) || bright(8, 56) || bright(56, 56) {
		t.Error("marker block leaked into a corner it does not belong in")
	}
	// A wrong-sized source is scaled to 64x64.
	small := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	out2, err := jpeg.Decode(bytes.NewReader(sdPrepareKeyImage(small)))
	if err != nil {
		t.Fatalf("scaled image is not a valid JPEG: %v", err)
	}
	if b := out2.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Fatalf("scaled image size = %dx%d, want 64x64", b.Dx(), b.Dy())
	}
}

// fakeSDTransport records writes for the repaint test.
type fakeSDTransport struct{ writes [][]byte }

func (f *fakeSDTransport) Write(b []byte) error {
	cp := make([]byte, len(b))
	copy(cp, b)
	f.writes = append(f.writes, cp)
	return nil
}
func (f *fakeSDTransport) SetFeature([]byte) error { return nil }
func (f *fakeSDTransport) ReadLoop(func([]byte))   {}
func (f *fakeSDTransport) Close() error            { return nil }

func TestSDRepaintPaintsSixKeys(t *testing.T) {
	ft := &fakeSDTransport{}
	d := &streamDockT{keyDown: map[byte]bool{}, transport: ft}
	s := models.DefaultSettings() // Brightness 80
	res := d.repaint(s, -1)
	if res["ok"] != true {
		t.Fatalf("repaint result = %v, want ok", res)
	}
	if len(ft.writes) == 0 || sdName(ft.writes[0]) != "LIG" {
		t.Fatalf("first repaint write must be LIG brightness, got %v writes", len(ft.writes))
	}
	if ft.writes[0][10] != 80 {
		t.Fatalf("repaint LIG value = %d, want the settings brightness 80", ft.writes[0][10])
	}
	// After the LIG: per key a BAT header (key at offset 12), at
	// least one chunk, and an STP — six keys, in order 1..6.
	var batKeys []int
	stps := 0
	for _, w := range ft.writes[1:] {
		switch sdName(w) {
		case "BAT":
			batKeys = append(batKeys, int(w[12]))
		case "STP":
			stps++
		}
	}
	if len(batKeys) != 6 || stps != 6 {
		t.Fatalf("BAT headers = %v, STP commits = %d, want 6 of each", batKeys, stps)
	}
	for i, k := range batKeys {
		if k != i+1 {
			t.Fatalf("BAT key order = %v, want 1..6 in order", batKeys)
		}
	}
	if d.infoSnapshot().LastRepaint != "ok" {
		t.Fatalf("LastRepaint = %q, want ok", d.infoSnapshot().LastRepaint)
	}
}
