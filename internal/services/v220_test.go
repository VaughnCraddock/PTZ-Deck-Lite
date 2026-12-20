package services

// v220_test.go — tests for the v2.2.0 changes: the Dashboard QR
// code (qr.go), and the ATEM USB transport selection, framing and
// settings handling (atemusb.go, settings.go, server.go).

import (
	"bytes"
	"errors"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	zxqrcode "github.com/makiuchi-d/gozxing/qrcode"
	qrcode "github.com/skip2/go-qrcode"

	"ptzdecklite/internal/models"
)

// ---------- QR code ----------

// decodeQR really decodes a PNG back to the text it encodes, so
// the QR tests prove the code a phone would scan — not merely
// that some PNG bytes came back. (gozxing is a test-only
// dependency, imported only from this file.)
func decodeQR(t *testing.T, pngBytes []byte) string {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("QR PNG does not decode as an image: %v", err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatalf("gozxing bitmap: %v", err)
	}
	res, err := zxqrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		t.Fatalf("gozxing decode: %v", err)
	}
	return res.GetText()
}

func TestQRCodeEncodesExactlyTheLANURL(t *testing.T) {
	// A known IP/port must encode as exactly that URL — nothing
	// else rides along in the code (no tokens, no credentials).
	const want = "http://192.168.1.50:8088/"
	pngBytes, err := qrcode.Encode(want, qrcode.Medium, 256)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeQR(t, pngBytes); got != want {
		t.Fatalf("decoded QR = %q, want %q", got, want)
	}
}

func TestLANURLFromSubnets(t *testing.T) {
	subs := []subnetInfo{{Interface: "eth0", Address: "172.16.1.50", Subnet: "172.16.1", CIDR: "172.16.1.0/24"}}
	if got := lanURLFromSubnets(subs, 8088); got != "http://172.16.1.50:8088/" {
		t.Fatalf("lanURL = %q", got)
	}
	if got := lanURLFromSubnets(nil, 8088); got != "" {
		t.Fatalf("no interfaces must mean no URL, got %q", got)
	}
	if got := lanURLFromSubnets(subs, 0); got != "" {
		t.Fatalf("port 0 must mean no URL, got %q", got)
	}
}

func TestQREndpointServesDecodableCodeWhenNetworkOn(t *testing.T) {
	on := true
	restore := swapSettings(t, &models.Settings{Port: 8088, DeckModel: "original", AllowNetworkAccess: &on, Buttons: []*models.Button{}})
	defer restore()
	want := lanURL()
	rec := httptest.NewRecorder()
	routes().ServeHTTP(rec, httptest.NewRequest("GET", "/api/qr.png", nil))
	if want == "" {
		// No LAN interface on this machine: the endpoint must
		// honestly 404 rather than serve a useless code.
		if rec.Code != 404 {
			t.Fatalf("no LAN address: code %d, want 404", rec.Code)
		}
		return
	}
	if rec.Code != 200 {
		t.Fatalf("qr code %d, body %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("qr content-type %q", ct)
	}
	if got := decodeQR(t, rec.Body.Bytes()); got != want {
		t.Fatalf("endpoint QR decodes to %q, want the status lanURL %q", got, want)
	}
	// The status object must carry the same URL the QR encodes.
	if st := statusObj(); st["lanURL"] != want {
		t.Fatalf("status lanURL = %v, want %v", st["lanURL"], want)
	}
}

func TestQREndpointHiddenWhenNetworkOff(t *testing.T) {
	off := false
	restore := swapSettings(t, &models.Settings{Port: 8088, DeckModel: "original", AllowNetworkAccess: &off, Buttons: []*models.Button{}})
	defer restore()
	rec := httptest.NewRecorder()
	routes().ServeHTTP(rec, httptest.NewRequest("GET", "/api/qr.png", nil))
	if rec.Code != 404 {
		t.Fatalf("network off: qr code %d, want 404 (body %q)", rec.Code, rec.Body.String())
	}
}

// ---------- USB framing ----------

func TestAtemUSBInitFrameBytes(t *testing.T) {
	// Per embassy-bmd-atem's usb::protocol (build_init): header
	// 00 01 00 01 + payload 00 01 10 92, one bulk transfer.
	want := []byte{0x00, 0x01, 0x00, 0x01, 0x00, 0x01, 0x10, 0x92}
	if got := buildAtemUSBInit(); !bytes.Equal(got, want) {
		t.Fatalf("init frame = % x, want % x", got, want)
	}
}

func TestAtemUSBDataAnnounceAndFlowBytes(t *testing.T) {
	// Host → device headers are 12 bytes with the u16 value
	// big-endian at the body END (pyatem send_packet behaviour).
	ann, err := buildAtemUSBDataAnnounce(12)
	if err != nil {
		t.Fatalf("announce: %v", err)
	}
	wantAnn := []byte{0x00, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0, 0x00, 0x0c}
	if !bytes.Equal(ann, wantAnn) {
		t.Fatalf("announce = % x, want % x", ann, wantAnn)
	}
	// A length the uint16 field cannot hold is an error, never a
	// silent truncation.
	if _, err := buildAtemUSBDataAnnounce(65536); err == nil {
		t.Fatal("announce of 65536 bytes must error, not truncate")
	}
	if _, err := buildAtemUSBDataAnnounce(65535); err != nil {
		t.Fatalf("announce of 65535 bytes must fit: %v", err)
	}
	flow := buildAtemUSBFlow(3)
	wantFlow := []byte{0x00, 0x03, 0x00, 0x01, 0, 0, 0, 0, 0, 0, 0x00, 0x03}
	if !bytes.Equal(flow, wantFlow) {
		t.Fatalf("flow = % x, want % x", flow, wantFlow)
	}
}

// feedParser pushes chunks through a fresh parser and collects
// the frames, the way the transport's read pump does.
func feedParser(chunks ...[]byte) []atemUSBFrame {
	p := &atemUSBStreamParser{}
	var out []atemUSBFrame
	for _, c := range chunks {
		out = append(out, p.push(c)...)
	}
	return out
}

func TestAtemUSBParserInitAckAndFlow(t *testing.T) {
	frames := feedParser(
		[]byte{0x02, 0x00, 0x01, 0x00},                               // init-ack
		[]byte{0x03, 0x00, 0x01, 0x00, 0x00, 0x05, 0, 0, 0, 0, 0, 0}, // flow: 5 blocks (BE at offset 4)
	)
	if len(frames) != 2 || frames[0].Type != atemUSBPktInitAck {
		t.Fatalf("frames = %+v, want init-ack then flow", frames)
	}
	if frames[1].Type != atemUSBPktFlow || frames[1].Blocks != 5 {
		t.Fatalf("flow frame = %+v, want 5 blocks", frames[1])
	}
}

func TestAtemUSBParserDataChunkSplitAcrossTransfers(t *testing.T) {
	atoms := buildAtemPacket(0, 0, 0, 0, []atemCommand{atemCmdSetProgram(2)})[atemHeaderLen:]
	// Device → host announce: 04 00 01 00 + LE length at offset 4,
	// then the atoms — delivered here split mid-header and
	// mid-atoms, as bulk transfers may split anywhere.
	ann := []byte{0x04, 0x00, 0x01, 0x00, byte(len(atoms)), 0x00, 0, 0, 0, 0, 0, 0}
	frames := feedParser(ann[:5], ann[5:], atoms[:3], atoms[3:])
	if len(frames) != 1 || frames[0].Type != atemUSBPktData {
		t.Fatalf("frames = %+v, want one data frame", frames)
	}
	if !bytes.Equal(frames[0].Atoms, atoms) {
		t.Fatalf("atoms = % x, want % x", frames[0].Atoms, atoms)
	}
	// And the atoms must parse back into the original command.
	pkt, err := parseAtemPacket(buildAtemPacket(0, 0, 0, 0, []atemCommand{atemCmdSetProgram(2)}))
	if err != nil || len(pkt.Commands) != 1 || pkt.Commands[0].Name != "CPgI" {
		t.Fatalf("round-trip packet = %+v, %v", pkt, err)
	}
}

func TestAtemUSBExtractCompleteAtomsCarriesPartial(t *testing.T) {
	full := buildAtemPacket(0, 0, 0, 0, []atemCommand{atemCmdCut(), atemCmdAuto()})[atemHeaderLen:]
	complete, rest := extractCompleteAtoms(full[:len(full)-3])
	if !bytes.Equal(complete, full[:12]) || !bytes.Equal(rest, full[12:len(full)-3]) {
		t.Fatalf("split = % x / % x, want the CUT record complete and the AUTO record carried", complete, rest)
	}
	complete, rest = extractCompleteAtoms(full)
	if !bytes.Equal(complete, full) || len(rest) != 0 {
		t.Fatalf("whole = % x / % x", complete, rest)
	}
}

// ---------- USB transport adapter over a fake bulk link ----------

type fakeUSBBulkLink struct {
	mu      sync.Mutex
	written [][]byte
	inCh    chan []byte
	closed  bool
}

func newFakeUSBBulkLink() *fakeUSBBulkLink { return &fakeUSBBulkLink{inCh: make(chan []byte, 32)} }

func (f *fakeUSBBulkLink) WriteTransfer(b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]byte, len(b))
	copy(cp, b)
	f.written = append(f.written, cp)
	return nil
}

func (f *fakeUSBBulkLink) ReadTransfer() ([]byte, error) {
	b, ok := <-f.inCh
	if !ok {
		return nil, errors.New("fake link closed")
	}
	return b, nil
}

func (f *fakeUSBBulkLink) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.inCh)
	}
	return nil
}

func (f *fakeUSBBulkLink) writes() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.written...)
}

func newFakeUSBTransport(t *testing.T) (*usbAtemTransport, *fakeUSBBulkLink) {
	t.Helper()
	link := newFakeUSBBulkLink()
	tr := &usbAtemTransport{link: link, packets: make(chan []byte, 16), done: make(chan struct{})}
	go tr.readPump()
	t.Cleanup(func() { tr.Close() })
	return tr, link
}

func TestAtemUSBSendTranslatesPackets(t *testing.T) {
	tr, link := newFakeUSBTransport(t)
	// Hello → the USB init packet, and nothing else.
	if err := tr.Send(atemHelloPacket()); err != nil {
		t.Fatal(err)
	}
	// A command packet → announce + bare atoms (no 12-byte header).
	cmdPkt := buildAtemPacket(atemFlagAckRequest, 7, 0, 1, []atemCommand{atemCmdSetPreview(1)})
	if err := tr.Send(cmdPkt); err != nil {
		t.Fatal(err)
	}
	// An ACK packet → a zero-length keepalive transfer.
	ackPkt := buildAtemPacket(atemFlagIsAck, 7, 1, 0, nil)
	if err := tr.Send(ackPkt); err != nil {
		t.Fatal(err)
	}
	w := link.writes()
	if len(w) != 4 {
		t.Fatalf("wrote %d transfers, want 4 (init, announce, atoms, ZLP)", len(w))
	}
	if !bytes.Equal(w[0], buildAtemUSBInit()) {
		t.Fatalf("transfer 0 = % x, want the init packet", w[0])
	}
	atoms := cmdPkt[atemHeaderLen:]
	wantAnn, err := buildAtemUSBDataAnnounce(len(atoms))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w[1], wantAnn) {
		t.Fatalf("transfer 1 = % x, want the data announce", w[1])
	}
	if !bytes.Equal(w[2], atoms) {
		t.Fatalf("transfer 2 = % x, want the bare atoms % x", w[2], atoms)
	}
	if len(w[3]) != 0 {
		t.Fatalf("transfer 3 = % x, want a zero-length keepalive", w[3])
	}
}

func TestAtemUSBReceiveSynthesizesSessionPackets(t *testing.T) {
	tr, link := newFakeUSBTransport(t)
	// The switcher answers init with an ack, then pushes a state
	// chunk announcing program input 2.
	link.inCh <- []byte{0x02, 0x00, 0x01, 0x00}
	atoms := buildAtemPacket(0, 0, 0, 0, []atemCommand{{Name: "PrgI", Payload: []byte{0, 0, 0, 2}}})[atemHeaderLen:]
	ann := []byte{0x04, 0x00, 0x01, 0x00, byte(len(atoms)), 0x00, 0, 0, 0, 0, 0, 0}
	link.inCh <- append(append([]byte{}, ann...), atoms...)

	raw, err := tr.Receive()
	if err != nil {
		t.Fatalf("receive init-ack packet: %v", err)
	}
	pkt, err := parseAtemPacket(raw)
	if err != nil || pkt.SessionID != atemUSBSyntheticSessionID || len(pkt.Commands) != 0 {
		t.Fatalf("init-ack packet = %+v, %v", pkt, err)
	}
	raw, err = tr.Receive()
	if err != nil {
		t.Fatalf("receive state packet: %v", err)
	}
	pkt, err = parseAtemPacket(raw)
	if err != nil || len(pkt.Commands) != 1 || pkt.Commands[0].Name != "PrgI" {
		t.Fatalf("state packet = %+v, %v", pkt, err)
	}
	st := newAtemState()
	st.apply(pkt.Commands[0])
	if st.Program != 2 {
		t.Fatalf("state program = %d, want 2", st.Program)
	}
	// Nothing more arrives: Receive must honour the timeout
	// contract the session pump relies on.
	if _, err = tr.Receive(); !errors.Is(err, errAtemTimeout) {
		t.Fatalf("idle receive err = %v, want errAtemTimeout", err)
	}
}

// ---------- transport factory ----------

func TestDialAtemTransportSelectsBySettings(t *testing.T) {
	// Ethernet still dials UDP (a loopback dial succeeds without
	// anything listening — UDP is connectionless).
	tr, err := dialAtemTransport(models.Switcher{Transport: "ethernet", Address: "127.0.0.1", Port: 9910})
	if err != nil {
		t.Fatalf("ethernet dial: %v", err)
	}
	if _, ok := tr.(*udpAtemTransport); !ok {
		t.Fatalf("ethernet transport = %T, want *udpAtemTransport", tr)
	}
	tr.Close()

	if runtime.GOOS == "windows" {
		t.Skip("the USB platform-error path only exists on non-Windows builds")
	}
	// USB on this platform: the clear platform error, not a panic
	// and not a silent fall back to Ethernet.
	_, err = dialAtemTransport(models.Switcher{Transport: "usb"})
	if !errors.Is(err, errAtemUSBNeedsWindows) {
		t.Fatalf("usb dial err = %v, want the needs-Windows error", err)
	}
	// The connection test routes through the same factory, so it
	// surfaces the same error instead of claiming "no answer".
	if _, err := atemProbeSwitcher(models.Switcher{Transport: "usb"}, 100*time.Millisecond); !errors.Is(err, errAtemUSBNeedsWindows) {
		t.Fatalf("usb probe err = %v, want the needs-Windows error", err)
	}
	if got := atemTargetAddress(models.Switcher{Transport: "usb"}); got != "USB" {
		t.Fatalf("usb target = %q, want \"USB\"", got)
	}
}

// ---------- API + settings ----------

func TestPostSwitcherAcceptsUSB(t *testing.T) {
	restore := swapSettings(t, &models.Settings{
		Port: 8088, DeckModel: "original", Brightness: 80,
		Camera:   models.CameraDefaults(),
		Switcher: models.SwitcherDefaults(),
		Buttons:  []*models.Button{},
	})
	defer restore()
	h := routes()
	rec := postJSON(h, "/api/switcher", `{"enabled":true,"transport":"usb"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("POST usb switcher code %d, body %q", rec.Code, rec.Body.String())
	}
	if settings.Switcher.Transport != "usb" || !settings.Switcher.Enabled {
		t.Fatalf("stored switcher = %+v, want enabled usb", settings.Switcher)
	}
	if !strings.Contains(rec.Body.String(), `"transport":"usb"`) || !strings.Contains(rec.Body.String(), `"address":"USB"`) {
		t.Fatalf("status echo should present USB sensibly: %s", rec.Body.String())
	}
	// A nonsense transport is still rejected clearly.
	rec = postJSON(h, "/api/switcher", `{"transport":"smoke-signals"}`, nil)
	if rec.Code != 400 {
		t.Fatalf("POST bad transport code %d, want 400", rec.Code)
	}
	// And Ethernet still round-trips.
	rec = postJSON(h, "/api/switcher", `{"transport":"ethernet","address":"192.168.1.240","port":9910}`, nil)
	if rec.Code != 200 || settings.Switcher.Transport != "ethernet" || settings.Switcher.Address != "192.168.1.240" {
		t.Fatalf("ethernet POST = %d %+v", rec.Code, settings.Switcher)
	}
}

func TestSwitcherUSBRoundTripPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	t.Setenv("PTZ_SETTINGS", path)
	// loadSettings points the package's settingsPath at the env
	// path; only then does saveSettings write to the same file.
	s := store.Load()
	s.Switcher = models.Switcher{Enabled: true, Transport: "usb", Address: "", Port: 9910, Name: "ATEM Mini"}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	back := store.Load()
	if back.Switcher != s.Switcher {
		t.Fatalf("round-trip switcher = %+v, want %+v", back.Switcher, s.Switcher)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// ---------- adversarial-review fixes (v2.2.0 should-fixes) ----------

func TestMigrateSwitcherNormalizesTransportCase(t *testing.T) {
	cases := map[string]string{
		"USB":            "usb",
		" usb ":          "usb",
		"usb":            "usb",
		"Ethernet":       "ethernet",
		" ETHERNET ":     "ethernet",
		"ethernet":       "ethernet",
		"carrier-pigeon": "ethernet",
		"":               "ethernet",
	}
	for in, want := range cases {
		if got := models.MigrateSwitcher(models.Switcher{Transport: in, Port: 9910}).Transport; got != want {
			t.Fatalf("migrateSwitcher(%q).Transport = %q, want %q", in, got, want)
		}
	}
	// The status helpers must read a not-yet-migrated value the
	// same way migration will.
	if !models.SwitcherTransportIsUSB(models.Switcher{Transport: " USB "}) {
		t.Fatal("switcherTransportIsUSB must accept an un-normalised USB value")
	}
	if models.SwitcherTransportIsUSB(models.Switcher{Transport: "Ethernet"}) {
		t.Fatal("switcherTransportIsUSB must not call Ethernet USB")
	}
}

func TestLANURLPrefersRFC1918OverCGNATAndLinkLocal(t *testing.T) {
	mk := func(addrs ...string) []subnetInfo {
		var out []subnetInfo
		for i, a := range addrs {
			parts := strings.Split(a, ".")
			out = append(out, subnetInfo{Interface: string(rune('a' + i)), Address: a, Subnet: strings.Join(parts[:3], ".")})
		}
		return out
	}
	// A Tailscale/CGNAT address enumerated first must not win
	// over the real LAN address.
	if got := lanURLFromSubnets(mk("100.64.1.9", "192.168.1.50"), 8088); got != "http://192.168.1.50:8088/" {
		t.Fatalf("CGNAT-first lanURL = %q, want the 192.168 address", got)
	}
	if got := lanURLFromSubnets(mk("169.254.1.9", "10.0.0.7"), 8088); got != "http://10.0.0.7:8088/" {
		t.Fatalf("link-local-first lanURL = %q, want the 10.x address", got)
	}
	// Fallbacks, in preference order, when no RFC1918 exists.
	if got := lanURLFromSubnets(mk("169.254.1.9", "100.64.1.9"), 8088); got != "http://100.64.1.9:8088/" {
		t.Fatalf("CGNAT fallback lanURL = %q", got)
	}
	if got := lanURLFromSubnets(mk("100.64.1.9"), 8088); got != "http://100.64.1.9:8088/" {
		t.Fatalf("only-CGNAT lanURL = %q", got)
	}
	if got := lanURLFromSubnets(mk("169.254.1.9"), 8088); got != "http://169.254.1.9:8088/" {
		t.Fatalf("only-link-local lanURL = %q", got)
	}
}

func TestAtemUSBAtomBufCappedOnDesync(t *testing.T) {
	tr := &usbAtemTransport{}
	// Each chunk's first record header claims 60000 bytes but
	// only 40000 ever arrive, so nothing completes and the
	// pending buffer would grow without bound without the cap.
	chunk := make([]byte, 40000)
	chunk[0], chunk[1] = 0xEA, 0x60 // 60000, big-endian
	for i := 0; i < 40; i++ {
		if complete := tr.absorbAtoms(chunk); len(complete) != 0 {
			t.Fatalf("call %d: incomplete records must not complete, got %d bytes", i, len(complete))
		}
		if len(tr.atomBuf) > atemUSBMaxAtomsLen {
			t.Fatalf("call %d: atomBuf grew to %d, past the %d cap", i, len(tr.atomBuf), atemUSBMaxAtomsLen)
		}
	}
	// 40 × 40000 B far exceeds the 1 MiB cap, so the buffer must
	// have been dropped (resync), not merely stopped growing.
	if len(tr.atomBuf) != 0 {
		t.Fatalf("atomBuf = %d bytes after exceeding the cap, want dropped to 0", len(tr.atomBuf))
	}
}

// stubAtemTransport is a no-op atemTransport for building a
// manager-owned session in tests without any wire.
type stubAtemTransport struct{}

func (stubAtemTransport) Send([]byte) error        { return nil }
func (stubAtemTransport) Receive() ([]byte, error) { return nil, errAtemTimeout }
func (stubAtemTransport) Close() error             { return nil }

func TestUSBSwitcherTestDefersToManagerAndNeverDials(t *testing.T) {
	origManager := switcherClient
	origDial := atemUSBDial
	dials := 0
	atemUSBDial = func() (atemTransport, error) {
		dials++
		return nil, errors.New("test must not dial USB")
	}
	t.Cleanup(func() { switcherClient, atemUSBDial = origManager, origDial })

	sw := models.Switcher{Enabled: true, Transport: "usb", Port: 9910}

	// Manager connected: the test reports the live state, OK,
	// without a second claim on the device.
	sess := newAtemSession(stubAtemTransport{})
	sess.state.Connected = true
	sess.state.ProductName = "ATEM Mini"
	sess.state.Program = 2
	sess.state.Preview = 1
	switcherClient = &atemManager{session: sess, addr: "USB", cfg: sw}
	r := testSwitcher(sw)
	if !r.OK || r.Name != "ATEM Mini" || r.Program != 2 {
		t.Fatalf("connected USB test = %+v, want OK from the manager's state", r)
	}
	if dials != 0 {
		t.Fatalf("connected USB test dialled %d times, want 0", dials)
	}

	// Manager not connected: not-OK, quoting the manager's last
	// error — still without dialling.
	mgr := &atemManager{cfg: sw}
	mgr.lastErr, mgr.lastErrTarget = "the ATEM's USB control interface is busy", "USB"
	switcherClient = mgr
	r = testSwitcher(sw)
	if r.OK {
		t.Fatalf("disconnected USB test = %+v, want not-OK", r)
	}
	if !strings.Contains(r.Message, "busy") {
		t.Fatalf("disconnected USB test message = %q, want the manager's last error quoted", r.Message)
	}
	if dials != 0 {
		t.Fatalf("disconnected USB test dialled %d times, want 0", dials)
	}
}
