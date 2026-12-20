package services

// main_test.go — the safety net. Every test pins down a piece of behaviour
// that was verified in the Node edition, so the Go port can't silently
// drift: exact VISCA bytes, exact OSC encoding, exact Stream Deck packet
// headers, the mic-stand payloads, the scanner rules, and the renderer's
// wire format. Run them with:  go test ./...
//
// Go idea: tests are just functions named TestXxx in a *_test.go file;
// t.Fatalf stops that test with a message. No framework needed.

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

func ip(v int) *int { return &v }

// --- VISCA: byte-exact packets -------------------------------------------

func TestViscaPackets(t *testing.T) {
	cam := models.Camera{Type: "visca-serial", ComPort: "COM3", Baud: 9600, Address: 1}
	cases := []struct {
		action *models.Action
		phase  string
		want   string
	}{
		{&models.Action{Type: "move-up", PanSpeed: ip(10), TiltSpeed: ip(10)}, "down", "81010601140a0103ff"}, // pan/tilt speeds 20/10? see below
		{&models.Action{Type: "move-up"}, "up", "8101060100000303ff"},
		{&models.Action{Type: "zoom-in", Speed: ip(5)}, "down", "8101040725ff"},
		{&models.Action{Type: "zoom-in"}, "up", "8101040700ff"},
		// Presets are 1-based in the app, 0-based on the VISCA wire
		// (Vaughn, 2026-12-04): app preset 3 -> camera preset 2.
		{&models.Action{Type: "preset-recall", Preset: ip(3)}, "down", "8101043f0202ff"},
		{&models.Action{Type: "preset-save", Preset: ip(2)}, "down", "8101043f0101ff"},
		{&models.Action{Type: "preset-recall", Preset: ip(1)}, "down", "8101043f0200ff"},
		{&models.Action{Type: "home"}, "down", "81010604ff"},
	}
	// First case expects default-proof bytes: pan clamped from PanOr(10)=10 (0x0a), tilt 10 (0x0a)
	cases[0].want = "810106010a0a0301ff" // pan=10 tilt=10 panDir=stop tiltDir=up
	for i, c := range cases {
		got := hex.EncodeToString(viscaPacket(cam, c.action, c.phase))
		if got != c.want {
			t.Fatalf("case %d (%s %s): got %s want %s", i, c.action.Type, c.phase, got, c.want)
		}
	}
}

// --- Mic stand serial payloads --------------------------------------------

func TestSerialPayloads(t *testing.T) {
	raise := &models.Action{Type: "serial-send", SerialDown: "FWD", SerialUp: "STOP", SerialEncoding: "text", SerialEol: "lf"}
	if got := string(serialPayload(raise, "down")); got != "FWD\n" {
		t.Fatalf("raise down payload = %q", got)
	}
	if got := string(serialPayload(raise, "up")); got != "STOP\n" {
		t.Fatalf("raise up payload = %q", got)
	}
	crlf := &models.Action{Type: "serial-send", SerialDown: "FWD", SerialEncoding: "text", SerialEol: "crlf"}
	if got := string(serialPayload(crlf, "down")); got != "FWD\r\n" {
		t.Fatalf("crlf payload = %q", got)
	}
	// One-shot button (empty release) must send nothing on release.
	stop := &models.Action{Type: "serial-send", SerialDown: "STOP", SerialUp: "", SerialEncoding: "text", SerialEol: "lf"}
	if got := serialPayload(stop, "up"); got != nil {
		t.Fatalf("one-shot release should be nil, got %q", got)
	}
	hexA := &models.Action{Type: "serial-send", SerialDown: "81 01 FF", SerialEncoding: "hex"}
	if got := hex.EncodeToString(serialPayload(hexA, "down")); got != "8101ff" {
		t.Fatalf("hex payload = %s", got)
	}
}

// --- OSC encoding round-trip -----------------------------------------------

func TestOscEncode(t *testing.T) {
	pkt := oscEncode("/POSITION", []oscArg{{T: "i", I: 10}, {T: "i", I: -5}, {T: "i", I: 42}})
	// address must be NUL-terminated and 4-aligned, then tags ",iii"
	if !bytes.HasPrefix(pkt, []byte("/POSITION\x00\x00\x00")) {
		t.Fatalf("bad address field: % x", pkt[:12])
	}
	tags := pkt[12:20]
	if string(tags) != ",iii\x00\x00\x00\x00" {
		t.Fatalf("bad tags: %q", tags)
	}
	vals := []int32{10, -5, 42}
	for i, v := range vals {
		got := int32(binary.BigEndian.Uint32(pkt[20+i*4:]))
		if got != v {
			t.Fatalf("arg %d = %d want %d", i, got, v)
		}
	}
	if len(pkt)%4 != 0 {
		t.Fatalf("OSC packet must be 4-aligned, len %d", len(pkt))
	}
}

// --- HTTP driver against a fake PTZOptics camera ---------------------------

func TestHttpDriverFakeCamera(t *testing.T) {
	var gotPath string
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		w.WriteHeader(200)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1", Port: port}
	r := runCameraAction(cam, &models.Action{Type: "preset-recall", Preset: ip(1)}, "down", &actionCtx{})
	if !r.OK || !strings.Contains(gotPath, "poscall&1") {
		t.Fatalf("preset recall: ok=%v path=%s", r.OK, gotPath)
	}
	r = runCameraAction(cam, &models.Action{Type: "zoom-in", Speed: ip(5)}, "down", &actionCtx{})
	if !strings.Contains(gotPath, "zoomin&5") {
		t.Fatalf("zoom down path=%s", gotPath)
	}
	r = runCameraAction(cam, &models.Action{Type: "zoom-in"}, "up", &actionCtx{})
	if !strings.Contains(gotPath, "zoomstop") {
		t.Fatalf("zoom up path=%s", gotPath)
	}
}

// --- Serial routing: serial-send bypasses the camera -----------------------

func TestSerialBypassesCamera(t *testing.T) {
	var sent []byte
	var sentPath string
	old := serialWrite
	serialWrite = func(path string, baud int, data []byte, waitForBoot bool) error {
		sentPath = path
		sent = append([]byte{}, data...)
		return nil
	}
	defer func() { serialWrite = old }()
	ctx := &actionCtx{serialDevice: models.SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600}}
	r := runCameraAction(models.Camera{Type: "ptzoptics-http", IP: "10.0.0.99"}, &models.Action{Type: "serial-send", SerialDown: "FWD", SerialEol: "lf"}, "down", ctx)
	if !r.OK || sentPath != "COM3" || string(sent) != "FWD\n" {
		t.Fatalf("serial bypass: ok=%v path=%s data=%q", r.OK, sentPath, sent)
	}
}

// --- Stream Deck protocol: fake HID transport -------------------------------

type fakeTransport struct {
	writes   [][]byte
	features [][]byte
}

func (f *fakeTransport) Write(b []byte) error {
	f.writes = append(f.writes, append([]byte{}, b...))
	return nil
}
func (f *fakeTransport) SetFeature(b []byte) error {
	f.features = append(f.features, append([]byte{}, b...))
	return nil
}
func (f *fakeTransport) ReadLoop(func([]byte)) {}
func (f *fakeTransport) Close() error          { return nil }

func TestDeckGen2Packets(t *testing.T) {
	ft := &fakeTransport{}
	d := &deckT{transport: ft, hw: models.HwModels[0x006c]} // XL
	img := renderButton(&models.Button{Label: "Wide", Color: "#1f6feb", TextColor: "#ffffff", Action: &models.Action{Type: "none"}}, 96, false)
	if err := d.fillKey(2, img); err != nil {
		t.Fatal(err)
	}
	if len(ft.writes) == 0 {
		t.Fatal("no packets written")
	}
	// Reassemble the JPEG payload from the packet bodies and validate it.
	var payload []byte
	for i, pkt := range ft.writes {
		if len(pkt) != 1024 || pkt[0] != 0x02 || pkt[1] != 0x07 || pkt[2] != 2 {
			t.Fatalf("packet %d header wrong: % x", i, pkt[:8])
		}
		bodyLen := int(binary.LittleEndian.Uint16(pkt[4:]))
		part := int(binary.LittleEndian.Uint16(pkt[6:]))
		if part != i {
			t.Fatalf("part numbering: got %d want %d", part, i)
		}
		isLast := pkt[3] == 1
		if isLast != (i == len(ft.writes)-1) {
			t.Fatalf("isLast flag wrong on packet %d", i)
		}
		payload = append(payload, pkt[8:8+bodyLen]...)
	}
	dec, err := jpeg.Decode(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("payload is not a valid JPEG: %v", err)
	}
	if dec.Bounds().Dx() != 96 {
		t.Fatalf("jpeg size %d", dec.Bounds().Dx())
	}
	// Brightness feature report (gen2): 03 08 <pct> 0...
	_ = d.setBrightness(80)
	if len(ft.features) != 1 || ft.features[0][0] != 0x03 || ft.features[0][1] != 0x08 || ft.features[0][2] != 80 || len(ft.features[0]) != 32 {
		t.Fatalf("gen2 brightness report wrong: % x", ft.features)
	}
}

func TestDeckGen1AndMini(t *testing.T) {
	// Original deck: exactly two 8191-byte packets.
	ft := &fakeTransport{}
	d := &deckT{transport: ft, hw: models.HwModels[0x0060]}
	img := renderButton(&models.Button{Label: "Home", Color: "#333333", TextColor: "#ffffff", Action: &models.Action{Type: "none"}}, 72, false)
	if err := d.fillKey(0, img); err != nil {
		t.Fatal(err)
	}
	if len(ft.writes) != 2 || len(ft.writes[0]) != 8191 || ft.writes[0][2] != 1 || ft.writes[1][2] != 2 || ft.writes[1][4] != 1 || ft.writes[0][5] != 1 {
		t.Fatalf("gen1 packets wrong: n=%d", len(ft.writes))
	}
	_ = d.setBrightness(50)
	if len(ft.features) != 1 || ft.features[0][0] != 0x05 || ft.features[0][1] != 0x55 || ft.features[0][5] != 50 {
		t.Fatalf("gen1 brightness wrong: % x", ft.features)
	}
	// Mini: 1024-byte packets, 16-byte header, key index+1 at byte 5.
	ft2 := &fakeTransport{}
	d2 := &deckT{transport: ft2, hw: models.HwModels[0x0063]}
	img2 := renderButton(&models.Button{Label: "Up", Symbol: "▲", Color: "#333333", TextColor: "#ffffff", Action: &models.Action{Type: "none"}}, 80, false)
	if err := d2.fillKey(3, img2); err != nil {
		t.Fatal(err)
	}
	if len(ft2.writes) == 0 || len(ft2.writes[0]) != 1024 || ft2.writes[0][1] != 0x01 || ft2.writes[0][5] != 4 {
		t.Fatalf("mini packets wrong")
	}
}

func TestDeckInputParsing(t *testing.T) {
	// Finding 9: events fire on the deck's dispatch goroutine, so the
	// capture must be synchronized — a mutex-guarded slice, waited on
	// with a deadline instead of a bare sleep + unsynchronized read
	// (which is what `go test -race` flagged).
	var mu sync.Mutex
	var events []string
	d := &deckT{hw: models.HwModels[0x006c], keyStates: make([]bool, 32)}
	d.onKey = func(key int, phase string) {
		mu.Lock()
		events = append(events, phase)
		mu.Unlock()
	}
	// Gen2: report id 0x01, three pad bytes, then key states from byte 4.
	rep := make([]byte, 64)
	rep[0] = 0x01
	rep[4] = 1 // key 0 down
	d.handleReport(rep)
	rep[4] = 0
	d.handleReport(rep)
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	got := append([]string{}, events...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "down" || got[1] != "up" {
		t.Fatalf("events = %v", got)
	}
}

// --- Renderer wire formats ---------------------------------------------------

func TestRenderAndBmp(t *testing.T) {
	b := &models.Button{Label: "Lectern", Symbol: "▲", Color: "#2ea043", TextColor: "#ffffff", Action: &models.Action{Type: "none"}}
	pngBytes := renderPNG(b, 72, false)
	img, _, err := image.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || img.Width != 72 {
		t.Fatalf("preview png: %v %d", err, img.Width)
	}
	bmp := bmpBytes(renderButton(b, 72, false))
	want := 54 + 72*72*3
	if len(bmp) != want || bmp[0] != 'B' || bmp[1] != 'M' {
		t.Fatalf("bmp len %d want %d", len(bmp), want)
	}
	if ppm := binary.LittleEndian.Uint32(bmp[38:]); ppm != 2835 {
		t.Fatalf("bmp ppm %d", ppm)
	}
}

// --- Scanner: fake camera on loopback port 80 --------------------------------

func TestScannerFakeCamera(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:80")
	if err != nil {
		t.Skip("cannot bind :80 in this environment")
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "PTZOptics")
		_, _ = w.Write([]byte("<html><title>PTZOptics Camera</title></html>"))
	})}
	go srv.Serve(ln)
	defer srv.Close()
	time.Sleep(100 * time.Millisecond)
	r := scanProbe("127.0.0.1")
	if r == nil || !r.LikelyPtzOptics {
		t.Fatalf("fake camera not identified: %+v", r)
	}
}

func TestRepaintPreservesVideoFrames(t *testing.T) {
	transport := &fakeTransport{}
	d := &deckT{transport: transport, hw: models.HwModels[0x006c], videoFrames: map[int]bool{0: true, videoStripTarget: true}}
	d.hw.KeyCount = 2
	d.hw.LcdWidth = stripWidth
	s := &models.Settings{Buttons: []*models.Button{{Key: 0, Action: &models.Action{Type: "video-key"}}}}
	s.Strip.Video = true
	if result := d.repaint(s, 1); result["ok"] != true {
		t.Fatal(result)
	}
	if len(transport.writes) == 0 {
		t.Fatal("ordinary key was not repainted")
	}
	for _, pkt := range transport.writes {
		if pkt[1] != 0x07 || pkt[2] != 1 {
			t.Fatalf("repaint overwrote a video display: %x", pkt[:8])
		}
	}
	s.Strip.Video = false
	s.Buttons[0].Action.Type = "none"
	if result := d.repaint(s, 1); result["ok"] != true || len(d.videoFrames) != 0 {
		t.Fatalf("video assignments were not released: %v", result)
	}
}

type unplugTestTransport struct {
	fakeTransport
	unplug chan struct{}
}

func (t *unplugTestTransport) ReadLoop(func([]byte)) { <-t.unplug }

func TestDeckOpenWarningOncePerDevice(t *testing.T) {
	enumerate, open := hidEnumerateFn, hidOpenFn
	defer func() { hidEnumerateFn, hidOpenFn = enumerate, open }()
	logClear()
	defer logClear()
	devices := []hidDeviceInfo{
		{Path: "first", VendorID: models.ElgatoVendorID, ProductID: 0x006c},
		{Path: "second", VendorID: models.ElgatoVendorID, ProductID: 0x006c},
	}
	hidEnumerateFn = func() []hidDeviceInfo { return devices }
	hidOpenFn = func(string) (hidTransport, error) { return nil, errors.New("busy") }
	d := &deckT{}
	for i := 0; i < 3; i++ {
		if d.connect() {
			t.Fatal("unexpected connection")
		}
	}
	if got := len(logSnapshot()); got != 2 {
		t.Fatalf("got %d warnings, want 2", got)
	}
	devices = devices[1:]
	d.connect()
	devices = append(devices, hidDeviceInfo{Path: "first", VendorID: models.ElgatoVendorID, ProductID: 0x006c})
	d.connect()
	if got := len(logSnapshot()); got != 3 {
		t.Fatalf("got %d warnings after reconnection, want 3", got)
	}
}

func TestDeckDiscoveryAfterLaunchAndReconnect(t *testing.T) {
	enumerate, open := hidEnumerateFn, hidOpenFn
	defer func() { hidEnumerateFn, hidOpenFn = enumerate, open }()
	var devices []hidDeviceInfo
	hidEnumerateFn = func() []hidDeviceInfo { return devices }
	var tr *unplugTestTransport
	hidOpenFn = func(string) (hidTransport, error) {
		tr = &unplugTestTransport{unplug: make(chan struct{})}
		return tr, nil
	}
	d := &deckT{}
	if d.connect() {
		t.Fatal("connected without hardware")
	}
	devices = []hidDeviceInfo{{Path: "fake", VendorID: models.ElgatoVendorID, ProductID: 0x006c}}
	for i := 0; i < 2; i++ {
		if !d.connect() || !d.infoSnapshot().Connected || d.connect() {
			t.Fatal("expected exactly one active connection")
		}
		close(tr.unplug)
		deadline := time.Now().Add(time.Second)
		for d.infoSnapshot().Connected {
			if time.Now().After(deadline) {
				t.Fatal("unplug was not detected")
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestPlusKeyOrientation(t *testing.T) {
	for _, id := range []uint16{0x0084, 0x006c} {
		ft := &fakeTransport{}
		d := deckT{hw: models.HwModels[id], transport: ft}
		size := d.hw.IconSize
		img := image.NewGray(image.Rect(0, 0, size, size))
		for i := 0; i < size*size/2; i++ {
			img.Pix[i] = 255
		}
		if err := d.fillKey(0, img); err != nil {
			t.Fatal(err)
		}
		var payload []byte
		for _, pkt := range ft.writes {
			n := int(binary.LittleEndian.Uint16(pkt[4:]))
			payload = append(payload, pkt[8:8+n]...)
		}
		frame, err := jpeg.Decode(bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		top, _, _, _ := frame.At(size/2, size/4).RGBA()
		bottom, _, _, _ := frame.At(size/2, 3*size/4).RGBA()
		if (id == 0x0084 && top <= bottom) || (id == 0x006c && top >= bottom) {
			t.Fatalf("incorrect key orientation for product %04x", id)
		}
	}
}

func TestUIHoldDrawsAndReleasesDeckRing(t *testing.T) {
	ft := &fakeTransport{}
	d := deckT{transport: ft, hw: models.HwModels[0x006c], keyStates: make([]bool, 32)}
	s := &models.Settings{}
	d.uiHold(s, 0, "web", "down")
	if len(ft.writes) == 0 || !d.pulsePainted[0] {
		t.Fatal("web press did not paint the key")
	}
	if d.keyHeld(0) {
		t.Fatal("web press counted as a hardware press")
	}
	d.keyStates[0] = true
	d.uiHold(s, 0, "web", "up")
	if !d.pulsePainted[0] {
		t.Fatal("web release erased a physical hold")
	}
	d.keyStates[0] = false
	d.uiHold(s, 0, "editor test", "down")
	ft.writes = nil
	d.uiHold(s, 0, "editor test", "up")
	if len(ft.writes) == 0 || d.pulsePainted[0] {
		t.Fatal("release failed to restore artwork")
	}
}
