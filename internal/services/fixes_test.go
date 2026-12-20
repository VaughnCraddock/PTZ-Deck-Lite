package services

// fixes_test.go — tests for the v2.0.0 adversarial-review fixes:
// bootstrap/editor-settings password redaction (F1), the cross-site
// request guard (F2), the ONVIF client cache key (F4), the preview
// memory caps (F5), the web-server restart rollback (F7), and the
// watchdog's physical-deck check (F8).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

// swapSettings installs s as the global settings with a throwaway
// settings file, and returns a restore function.
func swapSettings(t *testing.T, s *models.Settings) func() {
	t.Helper()
	oldSettings, oldPath := settings, store.Path
	settings = s
	store.Path = filepath.Join(t.TempDir(), "settings.json")
	return func() { settings, store.Path = oldSettings, oldPath }
}

func postJSON(h http.Handler, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// --- Finding 1: bootstrap redacted, editor-settings full, saves keep passwords ---

func TestBootstrapRedactsPasswordsEditorSettingsFull(t *testing.T) {
	restore := swapSettings(t, &models.Settings{
		Port: 8088, DeckModel: "original", Brightness: 80,
		Camera: models.Camera{Type: "onvif", Name: "Hall", IP: "172.16.1.250", Port: 2000,
			Username: "admin", Password: "sentinel-cam-pw", StreamUsername: "streamer", StreamPassword: "sentinel-stream-pw"},
		Buttons: []*models.Button{},
	})
	defer restore()
	h := routes()

	// Bootstrap: no password values anywhere, set-booleans present.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/bootstrap", nil))
	if rec.Code != 200 {
		t.Fatalf("bootstrap code %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "sentinel-cam-pw") || strings.Contains(body, "sentinel-stream-pw") {
		t.Fatalf("bootstrap leaked a password value: %s", body)
	}
	if !strings.Contains(body, `"passwordSet":true`) || !strings.Contains(body, `"streamPasswordSet":true`) {
		t.Fatalf("bootstrap should carry passwordSet booleans: %s", body)
	}

	// Editor-settings: the full settings, passwords included.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/editor-settings", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "sentinel-cam-pw") {
		t.Fatalf("editor-settings should carry the full settings: %d %s", rec.Code, rec.Body.String())
	}

	// Save the way the fixed app.js does: take the editor-settings
	// copy as the base, change an unrelated field, POST it back.
	// The stored passwords must survive.
	var ed struct {
		Settings models.Settings `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ed); err != nil {
		t.Fatal(err)
	}
	ed.Settings.Brightness = 42
	payload, _ := json.Marshal(ed.Settings)
	rec = postJSON(h, "/api/settings", string(payload), nil)
	if rec.Code != 200 {
		t.Fatalf("settings save code %d: %s", rec.Code, rec.Body.String())
	}
	if settings.Camera.Password != "sentinel-cam-pw" || settings.Camera.StreamPassword != "sentinel-stream-pw" {
		t.Fatalf("save lost the passwords: %+v", settings.Camera)
	}
	if settings.Brightness != 42 {
		t.Fatalf("save did not apply the edit: brightness %d", settings.Brightness)
	}
}

func TestCameraPostResponseRedacted(t *testing.T) {
	restore := swapSettings(t, &models.Settings{
		Port: 8088, DeckModel: "original",
		Camera:  models.Camera{Type: "ptzoptics-http", Name: "Hall", IP: "172.16.1.250", Port: 80},
		Buttons: []*models.Button{},
	})
	defer restore()
	h := routes()
	rec := postJSON(h, "/api/camera", `{"password":"brand-new-pw","streamPassword":"brand-new-stream-pw"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("camera post code %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "brand-new-pw") || strings.Contains(rec.Body.String(), "brand-new-stream-pw") {
		t.Fatalf("camera POST response leaked a password: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"passwordSet":true`) {
		t.Fatalf("camera POST response should carry passwordSet: %s", rec.Body.String())
	}
	// ...while the values really were stored server-side.
	if settings.Camera.Password != "brand-new-pw" || settings.Camera.StreamPassword != "brand-new-stream-pw" {
		t.Fatalf("camera POST did not store the passwords: %+v", settings.Camera)
	}
}

func TestExportIsPostOnlyAndComplete(t *testing.T) {
	restore := swapSettings(t, &models.Settings{
		Port: 8088, DeckModel: "original",
		Camera:  models.Camera{Type: "onvif", Password: "sentinel-cam-pw", StreamPassword: "sentinel-stream-pw"},
		Buttons: []*models.Button{},
	})
	defer restore()
	h := routes()
	// GET must no longer serve the export.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/export", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/export should be 405, got %d", rec.Code)
	}
	// POST returns the COMPLETE settings (deliberate backup action).
	rec = postJSON(h, "/api/export", `{}`, nil)
	if rec.Code != 200 {
		t.Fatalf("POST /api/export code %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "sentinel-cam-pw") || !strings.Contains(rec.Body.String(), "sentinel-stream-pw") {
		t.Fatalf("export must stay complete: %s", rec.Body.String())
	}
}

// --- Finding 2: cross-site request guard ---

func TestAPIGuardOriginAndContentType(t *testing.T) {
	restore := swapSettings(t, &models.Settings{
		Port: 8088, DeckModel: "original", Brightness: 80,
		Camera:  models.Camera{Type: "ptzoptics-http"},
		Buttons: []*models.Button{},
	})
	defer restore()
	h := routes()

	// Cross-origin POST is rejected...
	rec := postJSON(h, "/api/log-clear", `{}`, map[string]string{"Origin": "http://evil.example"})
	if rec.Code != 403 {
		t.Fatalf("cross-origin POST: got %d want 403", rec.Code)
	}
	// ...Origin "null" is rejected...
	rec = postJSON(h, "/api/log-clear", `{}`, map[string]string{"Origin": "null"})
	if rec.Code != 403 {
		t.Fatalf("Origin null: got %d want 403", rec.Code)
	}
	// ...a cross-origin network-access POST must NOT flip the setting.
	before := settings.AllowNetworkAccess
	rec = postJSON(h, "/api/network-access", `{"allow":false}`, map[string]string{"Origin": "http://evil.example"})
	if rec.Code != 403 {
		t.Fatalf("cross-origin network-access: got %d want 403", rec.Code)
	}
	if fmt.Sprint(settings.AllowNetworkAccess) != fmt.Sprint(before) || !settings.AllowNetwork() {
		t.Fatalf("cross-origin POST flipped network access: %v", settings.AllowNetworkAccess)
	}
	// Same-origin POST (Origin host == Host) succeeds. httptest's
	// default Host is example.com.
	rec = postJSON(h, "/api/log-clear", `{}`, map[string]string{"Origin": "http://example.com"})
	if rec.Code != 200 {
		t.Fatalf("same-origin POST: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
	// No-Origin POST (curl / non-browser client) succeeds.
	rec = postJSON(h, "/api/log-clear", `{}`, nil)
	if rec.Code != 200 {
		t.Fatalf("no-origin POST: got %d want 200", rec.Code)
	}
	// Wrong Content-Type is rejected even with no Origin — this is
	// what a cross-site "simple request" (text/plain) looks like.
	req := httptest.NewRequest("POST", "/api/log-clear", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 415 {
		t.Fatalf("text/plain POST: got %d want 415", rec.Code)
	}
	// GETs are untouched by the guard.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/status", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /api/status: got %d", rec.Code)
	}
}

// --- Finding 4: ONVIF cache key includes the password ---

func TestOnvifCacheKeyChangesWithPassword(t *testing.T) {
	base := models.Camera{Type: "onvif", IP: "10.99.98.97", Port: 2000, Username: "admin", Password: "pw-one"}
	a := onvifFor(base)
	if onvifFor(base) != a {
		t.Fatal("same camera+password must return the cached client")
	}
	changed := base
	changed.Password = "pw-two"
	if onvifFor(changed) == a {
		t.Fatal("a password change must yield a different cached client")
	}
	if onvifCacheKey(base) == onvifCacheKey(changed) {
		t.Fatal("cache keys must differ when the password differs")
	}
	if strings.Contains(onvifCacheKey(base), "pw-one") {
		t.Fatal("cache key must never contain the password itself")
	}
}

// --- Finding 5: preview memory caps ---

func TestFUACapDropsOversizedRun(t *testing.T) {
	d := &h264Depacketizer{}
	// Start fragment of an IDR (type 5), then middle fragments
	// forever — no end fragment ever arrives.
	if out := d.feed(append([]byte{0x7c, 0x85}, make([]byte, 100)...)); len(out) != 0 {
		t.Fatalf("start fragment emitted early: %v", out)
	}
	mid := append([]byte{0x7c, 0x05}, make([]byte, 64*1024)...)
	for i := 0; i < 200 && d.fuBuf != nil; i++ {
		d.feed(mid)
	}
	if d.fuBuf != nil {
		t.Fatalf("FU-A buffer was not dropped at the cap; len=%d", len(d.fuBuf))
	}
	// After the drop, a stray end fragment assembles nothing.
	if out := d.feed([]byte{0x7c, 0x45, 1, 2}); len(out) != 0 {
		t.Fatalf("end fragment after cap-drop emitted %v", out)
	}
	// And a well-formed start+end still reassembles.
	d2 := &h264Depacketizer{}
	d2.feed([]byte{0x7c, 0x85, 10})
	if out := d2.feed([]byte{0x7c, 0x45, 11}); len(out) != 1 || len(out[0]) != 3 {
		t.Fatalf("normal FU-A reassembly broke: %v", out)
	}
}

func TestRTSPResponseContentLengthCap(t *testing.T) {
	big := "RTSP/1.0 200 OK\r\nCSeq: 1\r\nContent-Length: 2000000\r\n\r\n"
	cl := &rtspClient{br: bufio.NewReader(strings.NewReader(big))}
	if _, _, _, err := cl.readResponse(); err == nil {
		t.Fatal("oversized Content-Length must be rejected")
	}
	small := "RTSP/1.0 200 OK\r\nCSeq: 1\r\nContent-Length: 4\r\n\r\nabcd"
	cl = &rtspClient{br: bufio.NewReader(strings.NewReader(small))}
	code, _, body, err := cl.readResponse()
	if err != nil || code != 200 || string(body) != "abcd" {
		t.Fatalf("small response broke: code=%d body=%q err=%v", code, body, err)
	}
}

// --- Finding 7: restart rollback ---

func TestRestartWebServerRollback(t *testing.T) {
	restore := swapSettings(t, nil)
	defer restore()
	oldListen, oldDelay := webListen, webRetryDelay
	defer func() { webListen, webRetryDelay = oldListen, oldDelay }()
	defer shutdownWebServer()

	// A free port to work on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	off, on := false, true
	settings = &models.Settings{Port: port, DeckModel: "original", AllowNetworkAccess: &off, Buttons: []*models.Button{}}
	if err := startWebServer(); err != nil {
		t.Fatalf("initial start: %v", err)
	}
	statusOK := func() bool {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == 200
	}
	if !statusOK() {
		t.Fatal("server not answering after initial start")
	}

	// Toggle ON (persisted first, exactly like the handler), but the
	// wildcard listen now always fails.
	prevAllow := settings.AllowNetworkAccess
	settings.AllowNetworkAccess = &on
	_ = store.Save(settings)
	webRetryDelay = time.Millisecond
	webListen = func(network, addr string) (net.Listener, error) {
		if strings.HasPrefix(addr, ":") {
			return nil, fmt.Errorf("simulated listen failure on %s", addr)
		}
		return net.Listen(network, addr)
	}
	err = restartWebServer(prevAllow)
	if err == nil {
		t.Fatal("restart should report failure when the new bind cannot listen")
	}
	// Rolled back: the persisted/effective value is OFF again...
	if settings.AllowNetwork() {
		t.Fatal("rollback did not restore the previous allowNetworkAccess value")
	}
	raw, _ := os.ReadFile(store.Path)
	if strings.Contains(string(raw), `"allowNetworkAccess": true`) {
		t.Fatalf("rollback was not persisted: %s", raw)
	}
	// ...and a server is actually listening on the previous bind.
	if !statusOK() {
		t.Fatal("no server listening on the previous bind after rollback")
	}
}

// --- Finding 8: watchdog leaves deck-held keys alone ---

func TestWatchdogSkipsDeckHeldKey(t *testing.T) {
	var released []int
	oldSynth, oldHeld := synthesizeKeyUp, deckKeyHeld
	synthesizeKeyUp = func(key int) { released = append(released, key) }
	defer func() { synthesizeKeyUp, deckKeyHeld = oldSynth, oldHeld }()

	now := time.Now()
	deckKeyHeld = func(key int) bool { return key == 7 }
	webKeyDown(7, "move-up", now)
	webKeyDown(8, "move-up", now)
	got := watchdogCheck(now.Add(2 * time.Second))
	if len(got) != 1 || got[0] != 8 {
		t.Fatalf("watchdog released %v, want only [8] (7 is held on the physical deck)", got)
	}
	if len(released) != 1 || released[0] != 8 {
		t.Fatalf("synthesized ups = %v", released)
	}
	// Once the deck lets go, the next pass releases the web hold.
	deckKeyHeld = func(key int) bool { return false }
	got = watchdogCheck(now.Add(3 * time.Second))
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("after deck release, watchdog released %v, want [7]", got)
	}
}
