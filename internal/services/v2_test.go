package services

// v2_test.go — tests for the v2.0.0 additions: settings migration,
// bind-address selection, ONVIF mapping/scaling, scanner assembly,
// the dead-man watchdog, status-API password secrecy, and the
// preview gateway's fMP4 / H.264 helpers.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ptzdecklite/internal/api"
	"ptzdecklite/internal/models"
)

// --- Settings migration: a realistic pre-v2 file loads unchanged ---

const preV2Settings = `{
  "port": 8088,
  "deckModel": "original",
  "brightness": 80,
  "camera": {
    "type": "visca-ip",
    "name": "Hall Camera",
    "ip": "172.16.1.250",
    "port": 52381,
    "username": "admin",
    "password": "admin",
    "comPort": "",
    "baud": 9600,
    "address": 1,
    "device": "",
    "uvcCommand": "",
    "oscHost": "127.0.0.1",
    "oscPort": 0,
    "addrPosition": "/POSITION",
    "addrXY": "/XY",
    "addrZoom": "/ZOOM",
    "addrCenter": "/CENTER",
    "addrPos": "/POS",
    "addrStore": "/STORE"
  },
  "serialDevice": {"name": "Mic Stand (Arduino)", "comPort": "COM3", "baud": 9600},
  "buttons": [
    {"key": 0, "label": "Wide", "symbol": "", "color": "#1f6feb", "textColor": "#ffffff", "image": "", "action": {"type": "preset-recall", "preset": 1}}
  ]
}`

func TestSettingsMigrationPreV2(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(p, []byte(preV2Settings), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Setenv("PTZ_SETTINGS", p)
	defer os.Unsetenv("PTZ_SETTINGS")
	s := store.Load()
	// New fields arrive empty/defaulted...
	if s.Camera.PreviewURL != "" || s.Camera.StreamUsername != "" || s.Camera.StreamPassword != "" {
		t.Fatalf("new camera fields should default empty, got %+v", s.Camera)
	}
	// ...allowNetworkAccess absent must mean ON...
	if !s.AllowNetwork() {
		t.Fatal("allowNetworkAccess absent must default to ON")
	}
	// ...and every existing value is untouched.
	if s.Camera.Type != "visca-ip" || s.Camera.IP != "172.16.1.250" || s.Camera.Port != 52381 || s.Camera.Password != "admin" {
		t.Fatalf("existing camera values changed: %+v", s.Camera)
	}
	if len(s.Buttons) != 1 || s.Button(0).Action.Type != "preset-recall" || s.Button(0).Label != "Wide" {
		t.Fatalf("buttons changed: %+v", s.Buttons)
	}
	// Round-trip: saving keeps the old data and writes the new shape.
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	var back models.Settings
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Camera.IP != "172.16.1.250" || len(back.Buttons) != 1 {
		t.Fatalf("round-trip lost data: %+v", back.Camera)
	}
	// Explicit false must be honoured (not treated as absent).
	off := false
	s2 := &models.Settings{AllowNetworkAccess: &off}
	if s2.AllowNetwork() {
		t.Fatal("explicit allowNetworkAccess=false must be OFF")
	}
}

// --- Bind address selection ---

func TestBindAddrFor(t *testing.T) {
	tru, fls := true, false
	if got := bindAddrFor(&models.Settings{Port: 8088}); got != ":8088" {
		t.Fatalf("absent field: got %s want :8088", got)
	}
	if got := bindAddrFor(&models.Settings{Port: 8088, AllowNetworkAccess: &tru}); got != ":8088" {
		t.Fatalf("on: got %s", got)
	}
	if got := bindAddrFor(&models.Settings{Port: 8088, AllowNetworkAccess: &fls}); got != "127.0.0.1:8088" {
		t.Fatalf("off: got %s want 127.0.0.1:8088", got)
	}
}

// --- ONVIF preset mapping + velocity scaling ---

func TestOnvifPresetTokenMapping(t *testing.T) {
	presets := []onvifPreset{{Token: "2", Name: "Lectern"}, {Token: "10", Name: "Wide"}, {Token: "1", Name: "Home"}}
	// Stable sorted order by token: "1","10","2" -> N=1:"1", N=2:"10", N=3:"2"
	if got := onvifPresetToken(presets, 1); got != "1" {
		t.Fatalf("N=1 got %s", got)
	}
	if got := onvifPresetToken(presets, 2); got != "10" {
		t.Fatalf("N=2 got %s", got)
	}
	if got := onvifPresetToken(presets, 3); got != "2" {
		t.Fatalf("N=3 got %s", got)
	}
	if got := onvifPresetToken(presets, 99); got != "2" {
		t.Fatalf("clamp high got %s", got)
	}
	if got := onvifPresetToken(nil, 1); got != "" {
		t.Fatalf("empty list got %q", got)
	}
}

func TestOnvifVelocityScaling(t *testing.T) {
	if v := onvifMoveVelocity(24); v != 1.0 {
		t.Fatalf("move 24 -> %v", v)
	}
	if v := onvifMoveVelocity(12); v != 0.5 {
		t.Fatalf("move 12 -> %v", v)
	}
	if v := onvifMoveVelocity(0); v != 0 {
		t.Fatalf("move 0 -> %v", v)
	}
	if v := onvifMoveVelocity(99); v != 1.0 {
		t.Fatalf("move clamp -> %v", v)
	}
	if v := onvifZoomVelocity(7); v != 1.0 {
		t.Fatalf("zoom 7 -> %v", v)
	}
	if v := onvifZoomVelocity(0); v != 0 {
		t.Fatalf("zoom 0 -> %v", v)
	}
}

// --- Scanner result assembly ---

func TestAssembleScanResult(t *testing.T) {
	start := time.Now()
	r := assembleScanResult("192.168.1.50", probeFindings{
		viscaPort: 52381, onvif: true, onvifPort: 2000, onvifModel: "ADKIDO PTZ",
		rtspURLs: []string{"rtsp://192.168.1.50:554/live/av1"},
	}, start)
	if r == nil {
		t.Fatal("expected a result")
	}
	if r.Kind != "PTZ camera (ONVIF + VISCA over IP)" {
		t.Fatalf("kind = %s", r.Kind)
	}
	if len(r.Protocols) != 3 || r.ViscaPort != 52381 || r.OnvifPort != 2000 {
		t.Fatalf("protocols/ports wrong: %+v", r)
	}
	if len(r.StreamURLs) != 1 {
		t.Fatalf("streams: %+v", r.StreamURLs)
	}
	if got := assembleScanResult("192.168.1.51", probeFindings{}, start); got != nil {
		t.Fatalf("empty findings must give nil, got %+v", got)
	}
	// HTTP-only keeps the legacy PTZOptics flag.
	r2 := assembleScanResult("192.168.1.52", probeFindings{http: &scanResult{LikelyPtzOptics: true, Status: 200}}, start)
	if r2 == nil || !r2.LikelyPtzOptics || r2.WebURL != "http://192.168.1.52/" {
		t.Fatalf("http assembly wrong: %+v", r2)
	}
}

// --- Watchdog synthesizes key-up ---

func TestWatchdogSynthesizesKeyUp(t *testing.T) {
	var released []int
	old := synthesizeKeyUp
	synthesizeKeyUp = func(key int) { released = append(released, key) }
	defer func() { synthesizeKeyUp = old }()

	now := time.Now()
	webKeyDown(3, "move-up", now)
	webKeyDown(4, "preset-recall", now) // not momentary: must NOT be synthesized
	if got := watchdogCheck(now.Add(500 * time.Millisecond)); len(got) != 0 {
		t.Fatalf("too-early watchdog fired: %v", got)
	}
	got := watchdogCheck(now.Add(2 * time.Second))
	if len(got) != 1 || got[0] != 3 {
		t.Fatalf("watchdog released %v, want [3]", got)
	}
	if len(released) != 1 || released[0] != 3 {
		t.Fatalf("synthesized ups = %v", released)
	}
	// A heartbeat keeps the hold alive.
	webKeyDown(5, "zoom-in", now)
	webKeyBeat(5, now.Add(1400*time.Millisecond))
	if got := watchdogCheck(now.Add(2 * time.Second)); len(got) != 0 {
		t.Fatalf("heartbeat should have kept key 5 alive, fired %v", got)
	}
	webKeyUp(5)
	webKeyUp(4)
}

// --- Status API never leaks password values ---

func TestStatusNeverContainsPasswords(t *testing.T) {
	old := settings
	settings = &models.Settings{
		Port: 8088, DeckModel: "original",
		Camera: models.Camera{Type: "onvif", Name: "Hall", IP: "172.16.1.250", Port: 2000,
			Username: "admin", Password: "s3cret-cam-pw", StreamUsername: "streamer", StreamPassword: "s3cret-stream-pw"},
		Buttons: []*models.Button{},
	}
	defer func() { settings = old }()
	raw, _ := json.Marshal(statusObj())
	s := string(raw)
	if strings.Contains(s, "s3cret-cam-pw") || strings.Contains(s, "s3cret-stream-pw") {
		t.Fatalf("status leaked a password value: %s", s)
	}
	if !strings.Contains(s, `"passwordSet":true`) || !strings.Contains(s, `"streamPasswordSet":true`) {
		t.Fatalf("status should carry set/not-set booleans: %s", s)
	}
	// stripUserinfo must remove credentials from any shown URL.
	if got := api.StripUserinfo("rtsp://admin:pw123@192.168.1.9:554/live/av1"); strings.Contains(got, "pw123") || strings.Contains(got, "admin") {
		t.Fatalf("stripUserinfo failed: %s", got)
	}
}

// --- fMP4 helpers ---

func TestFMP4Boxes(t *testing.T) {
	sps := []byte{0x67, 0x64, 0x00, 0x28, 0xac, 0xb4, 0x03, 0xc0, 0x11, 0x3f, 0x2c, 0x88, 0x60, 0x0f, 0x08, 0x08, 0x0a, 0x00, 0x00, 0x03, 0x00, 0x02, 0x00, 0x00, 0x03, 0x00, 0x79, 0x1e, 0x2c, 0x5c, 0x80}
	pps := []byte{0x68, 0xee, 0x38, 0x80}
	init := fmp4InitSegment(sps, pps)
	if !bytes.Contains(init, []byte("ftyp")) || !bytes.Contains(init, []byte("moov")) || !bytes.Contains(init, []byte("avcC")) {
		t.Fatal("init segment missing ftyp/moov/avcC")
	}
	if !bytes.Contains(init, sps) || !bytes.Contains(init, pps) {
		t.Fatal("init segment must embed SPS/PPS")
	}
	au, key := accessUnitToAVCC([][]byte{{0x65, 1, 2, 3}, {0x41, 9}})
	if !key {
		t.Fatal("IDR NAL (type 5) must mark keyframe")
	}
	if binary.BigEndian.Uint32(au) != 4 {
		t.Fatalf("AVCC length prefix wrong: %v", au[:4])
	}
	seg := fmp4MediaSegment(1, 0, au, key)
	moofSize := int(binary.BigEndian.Uint32(seg))
	if string(seg[4:8]) != "moof" {
		t.Fatalf("segment must start with moof, got %q", seg[4:8])
	}
	if string(seg[moofSize+4:moofSize+8]) != "mdat" {
		t.Fatal("mdat must follow moof")
	}
	// trun data-offset must equal moof size + mdat header (8).
	found := false
	for i := 0; i+4 <= moofSize; i++ {
		if string(seg[i:i+4]) == "trun" {
			// fullbox: version/flags(4) then data-offset(4) then count(4)
			off := binary.BigEndian.Uint32(seg[i+8:])
			if int(off) != moofSize+8 {
				t.Fatalf("trun data-offset %d, want %d", off, moofSize+8)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no trun box found")
	}
}

// --- H.264 depacketizer ---

func TestH264Depacketizer(t *testing.T) {
	d := &h264Depacketizer{}
	// Single NAL.
	out := d.feed([]byte{0x65, 1, 2})
	if len(out) != 1 || out[0][0] != 0x65 {
		t.Fatalf("single nal: %v", out)
	}
	// STAP-A carrying SPS+PPS.
	stap := []byte{0x78, 0, 3, 0x67, 1, 2, 0, 2, 0x68, 3}
	out = d.feed(stap)
	if len(out) != 2 || out[0][0] != 0x67 || out[1][0] != 0x68 {
		t.Fatalf("stap-a: %v", out)
	}
	// FU-A: start + end fragments of an IDR.
	d2 := &h264Depacketizer{}
	if out := d2.feed([]byte{0x7c, 0x85, 10, 11}); len(out) != 0 {
		t.Fatalf("fu start should emit nothing yet: %v", out)
	}
	out = d2.feed([]byte{0x7c, 0x45, 12, 13})
	if len(out) != 1 || out[0][0] != 0x65 || len(out[0]) != 5 {
		t.Fatalf("fu-a reassembly: %v", out)
	}
}

// --- SDP parsing ---

func TestParseSDP(t *testing.T) {
	sdp := "v=0\r\nm=video 0 RTP/AVP 96\r\na=control:trackID=1\r\na=fmtp:96 packetization-mode=1; sprop-parameter-sets=Z0IAHtoCgPaE=,aM48gA==\r\n"
	control, sps, pps := parseSDP(sdp)
	if control != "trackID=1" {
		t.Fatalf("control = %q", control)
	}
	if len(sps) == 0 || sps[0] != 0x67 || len(pps) == 0 || pps[0] != 0x68 {
		t.Fatalf("sps/pps wrong: %x %x", sps, pps)
	}
	if got := resolveRTSPURL("rtsp://cam/live/av1", "trackID=1"); got != "rtsp://cam/live/av1/trackID=1" {
		t.Fatalf("resolve: %s", got)
	}
}

// --- /api/key drives the same handleKey path ---

func TestWebKeyEndpoint(t *testing.T) {
	old := settings
	settings = &models.Settings{Port: 8088, DeckModel: "original",
		Camera:  models.Camera{Type: "visca-ip", IP: "", Port: 52381}, // no IP: action fails safe, handler still runs
		Buttons: []*models.Button{{Key: 2, Label: "Up", Color: "#111", TextColor: "#fff", Action: &models.Action{Type: "move-up"}}}}
	defer func() { settings = old }()
	h := routes()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/key", strings.NewReader(`{"index":2,"down":true}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("/api/key down: code %d body %s", rec.Code, rec.Body.String())
	}
	if lastPressed != 2 {
		t.Fatalf("lastPressed = %d, want 2 (web press must sync the highlight)", lastPressed)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/key", strings.NewReader(`{"index":2,"down":false}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("/api/key up: code %d", rec.Code)
	}
	// Network access endpoint exists and validates input.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/network-access", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("/api/network-access without allow should 400, got %d", rec.Code)
	}
	// Preview status endpoint + favicon.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/preview", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "configured") {
		t.Fatalf("/api/preview: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/favicon.ico", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.Len() == 0 {
		t.Fatalf("/favicon.ico: %d len %d", rec.Code, rec.Body.Len())
	}
	var _ = http.MethodGet
}
