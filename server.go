// server.go — the built-in web server and its JSON API.
// The editor page (assets/public — the very same HTML/CSS/JS as the Node
// edition, embedded into the .exe with //go:embed) talks to the /api/*
// endpoints below; they're the same paths and shapes as the Node server,
// so the page didn't need a single change. Highlights:
//
//	POST /api/camera    retargets the camera INSTANTLY (no restart) —
//	                    the next button press uses the new address.
//	POST /api/upload    stores a button picture inside settings.json.
//	POST /api/scan      runs the subnet camera scan.
//	GET  /api/preview/N renders button N exactly as the deck will show it.
//
// State note: settings are guarded by a mutex because the deck's key
// events, editor saves and repaint calls can overlap.
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- web server lifecycle (v2.0.0) ----------
// The web server can be restarted in place when the network-access
// switch flips: ON binds all interfaces, OFF binds localhost only.
// The deck listener is a separate path and is never touched here.

var (
	webMu  sync.Mutex
	webSrv *http.Server
	webLn  net.Listener
)

// bindAddrFor picks the listen address for the settings: all
// interfaces when network access is allowed, localhost only when not.
func bindAddrFor(s *Settings) string {
	port := 8088
	if s != nil && s.Port != 0 {
		port = s.Port
	}
	if s != nil && !s.AllowNetwork() {
		return fmt.Sprintf("127.0.0.1:%d", port)
	}
	return fmt.Sprintf(":%d", port)
}

// webListen is indirected so tests can simulate listen failures
// (Finding 7 rollback test); production is plain net.Listen.
var webListen = net.Listen

// webRetryDelay paces restartWebServer's listen retries; a var so
// tests can shrink it.
var webRetryDelay = 300 * time.Millisecond

func startWebServer() error {
	webMu.Lock()
	defer webMu.Unlock()
	addr := bindAddrFor(settings)
	ln, err := webListen("tcp", addr)
	if err != nil {
		return err
	}
	webLn = ln
	webSrv = &http.Server{Addr: addr, Handler: routes()}
	go func() {
		if err := webSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Println("Server error:", err)
		}
	}()
	return nil
}

// restartWebServer shuts the current web server down and re-listens
// with the current settings. Used when the network-access toggle
// flips; the physical deck path is unaffected.
//
// Finding 7: the caller has ALREADY persisted the new toggle value
// when this runs, so a failed re-listen would leave the app with no
// web server at all while settings claim the new state. To avoid
// that: retry the listen a few times (a just-released socket can lag
// a moment), and if it still fails, ROLL BACK — restore prevAllow
// (the value in force before the toggle, nil = field absent),
// persist it, and bring the server back up on the previous bind.
// The returned error is non-nil in that case, so the API caller is
// told the toggle did not take effect; a server IS listening again
// on the old bind.
func restartWebServer(prevAllow *bool) error {
	webMu.Lock()
	old := webSrv
	webMu.Unlock()
	if old != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = old.Shutdown(ctx)
		cancel()
	}
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			time.Sleep(webRetryDelay)
		}
		if err = startWebServer(); err == nil {
			return nil
		}
	}
	// Roll back to the previous toggle value and bind.
	stateMu.Lock()
	settings.AllowNetworkAccess = prevAllow
	s := settings
	stateMu.Unlock()
	_ = saveSettings(s)
	if rbErr := startWebServer(); rbErr != nil {
		return fmt.Errorf("web server restart failed (%v) and rollback listen also failed: %w", err, rbErr)
	}
	return fmt.Errorf("web server restart failed (%v) — network-access change rolled back, server is listening on the previous bind", err)
}

func shutdownWebServer() {
	webMu.Lock()
	srv := webSrv
	webMu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}

//go:embed assets/public
var publicFS embed.FS

var (
	stateMu          sync.Mutex
	settings         *Settings
	lastPressed      = -1
	lastCameraResult *ActionResult
)

func model() EditorModel { return editorModels[settings.DeckModel] }

type camStatus struct {
	Ready   bool   `json:"ready"`
	Message string `json:"message"`
}

// publicCamera returns the camera settings for display: every field
// read-only, with passwords represented ONLY as set/not-set booleans.
// The password values themselves never leave the server (v2.0.0).
func publicCamera(c Camera) map[string]any {
	return map[string]any{
		"type": c.Type, "name": c.Name, "ip": c.IP, "port": c.Port,
		"username": c.Username, "passwordSet": c.Password != "",
		"comPort": c.ComPort, "baud": c.Baud, "address": c.Address,
		"device": c.Device, "uvcCommand": c.UvcCommand,
		"oscHost": c.OscHost, "oscPort": c.OscPort,
		"addrPosition": c.AddrPosition, "addrXY": c.AddrXY, "addrZoom": c.AddrZoom,
		"addrCenter": c.AddrCenter, "addrPos": c.AddrPos, "addrStore": c.AddrStore,
		"previewUrl": stripUserinfo(c.PreviewURL), "streamUsername": c.StreamUsername,
		"streamPasswordSet": c.StreamPassword != "",
	}
}

// redactedSettings returns a JSON-shaped copy of the settings with
// the camera passwords BLANKED and replaced by set/not-set booleans
// (Finding 1). /api/bootstrap serves this to every page — including
// phones on the Dashboard/Buttons views — so the password values
// never leave the PC except through /api/editor-settings, which only
// the Settings view fetches when it is opened.
func redactedSettings(s *Settings) map[string]any {
	raw, _ := json.Marshal(s)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return map[string]any{}
	}
	if cam, ok := m["camera"].(map[string]any); ok {
		pw, _ := cam["password"].(string)
		spw, _ := cam["streamPassword"].(string)
		cam["password"] = ""
		cam["streamPassword"] = ""
		cam["passwordSet"] = pw != ""
		cam["streamPasswordSet"] = spw != ""
	}
	return m
}

// ---------- cross-site request guard (Finding 2) ----------
// A web page open on the AV PC (or any LAN device) can fire a
// cross-origin "simple request" POST (text/plain, no preflight) at
// this server and flip settings — the browser will happily send it
// even though it cannot read the response. So every POST /api/* is
// guarded: when an Origin header is present it must name exactly
// this server's own host (host:port as sent in Host); Origin "null"
// is rejected outright. Requests with no Origin (curl, same-origin
// non-browser clients) are allowed. JSON POST endpoints must also
// carry Content-Type: application/json — a cross-site simple request
// cannot set that header without a preflight, which the Origin
// check then governs. (Checked /api/upload's handler: it takes a
// JSON body like every other POST here, so no endpoint is exempt.)

func originMatchesHost(origin, host string) bool {
	if origin == "" || origin == "null" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Host == host
}

func apiGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Baseline security headers on every response (v2.0.0 launch pass).
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/") {
			if origin := r.Header.Get("Origin"); origin != "" && !originMatchesHost(origin, r.Host) {
				sendJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Cross-origin request rejected"})
				return
			}
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mt != "application/json" {
				sendJSON(w, http.StatusUnsupportedMediaType, map[string]any{"ok": false, "error": "POST /api/* requires Content-Type: application/json"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- ATEM switcher status (v2.1.0) ----------

// lastScanResults holds the most recent /api/scan results in memory
// so the moved-ATEM hint can compare them against the configured
// switcher between scans.
var (
	scanMu          sync.Mutex
	lastScanResults []scanResult
)

func rememberScanResults(r []scanResult) {
	scanMu.Lock()
	defer scanMu.Unlock()
	lastScanResults = r
}

// movedAtemHint implements the design's moved-ATEM recovery: the
// configured switcher is not answering (last test failed or no live
// session), the app remembers the switcher's reported name, and the
// most recent scan found an ATEM with that same name at a DIFFERENT
// address. Returns nil when there is nothing to offer.
func movedAtemHint() map[string]any {
	stateMu.Lock()
	sw := settings.Switcher
	stateMu.Unlock()
	// The moved-ATEM hint is an Ethernet idea (same switcher, new
	// address); on USB there is no address to have moved.
	if switcherTransportIsUSB(sw) || sw.Name == "" || strings.TrimSpace(sw.Address) == "" {
		return nil
	}
	if st, ok := switcherClient.connectedTo(atemTargetAddress(sw)); ok && st.Connected {
		return nil // it answers where it should — nothing moved
	}
	if t := lastSwitcherTest(); t != nil && t.OK {
		return nil
	}
	scanMu.Lock()
	defer scanMu.Unlock()
	for _, r := range lastScanResults {
		if r.Atem && r.SwitcherName == sw.Name && r.IP != sw.Address {
			return map[string]any{"ip": r.IP, "name": r.SwitcherName, "configuredAddress": sw.Address}
		}
	}
	return nil
}

func switcherStatusObj() map[string]any {
	stateMu.Lock()
	sw := settings.Switcher
	stateMu.Unlock()
	// On USB there is no network address; present the target the
	// way the rest of the app names it ("USB") so the Dashboard
	// card reads sensibly instead of showing a blank address.
	addr := sw.Address
	if switcherTransportIsUSB(sw) {
		addr = atemTargetAddress(sw)
	}
	obj := map[string]any{
		"enabled":   sw.Enabled,
		"transport": sw.Transport,
		"address":   addr,
		"port":      sw.Port,
		"name":      sw.Name,
		"connected": false,
		"test":      lastSwitcherTest(),
	}
	if st, ok := switcherClient.currentState(); ok && st.Connected {
		inputs := []atemInputInfo{}
		for i := 1; i <= 8; i++ {
			if info, has := st.Inputs[i]; has {
				inputs = append(inputs, info)
			}
		}
		obj["connected"] = true
		obj["productName"] = st.ProductName
		obj["version"] = st.Version
		obj["program"] = st.Program
		obj["preview"] = st.Preview
		obj["programName"] = st.inputName(st.Program)
		obj["previewName"] = st.inputName(st.Preview)
		obj["inputs"] = inputs
	}
	if hint := movedAtemHint(); hint != nil {
		obj["movedHint"] = hint
	}
	return obj
}

func statusObj() map[string]any {
	ready, msg := driverStatus(settings.Camera)
	d := deck.infoSnapshot()
	msgTop := "Simulation mode: no deck detected (editor + camera test still work). Restart after plugging a deck in."
	if d.Connected {
		msgTop = "Deck live."
	}
	return map[string]any{
		"deck":               d,
		"lastPressed":        lastPressed,
		"lastCameraResult":   lastCameraResult,
		"cameraType":         cameraTypeOf(settings.Camera),
		"cameraStatus":       camStatus{Ready: ready, Message: msg},
		"camera":             publicCamera(settings.Camera),
		"cameraTest":         lastCameraTest(),
		"switcher":           switcherStatusObj(),
		"preview":            previewStatusObj(),
		"allowNetworkAccess": settings.AllowNetwork(),
		// v2.5.0: Number Pad Mode's honest capture state (enabled in
		// settings vs actually capturing, plus the last hook error).
		"numPad": numPadProd.Status(),
		// lanURL (v2.2.0, qr.go): the address phones/tablets on
		// this network should open, computed server-side from the
		// PC's own interfaces — the browser's location.hostname
		// says "localhost" when the Dashboard is opened on the PC
		// itself. The Dashboard displays this and the QR code
		// encodes exactly this string.
		"lanURL":  lanURL(),
		"version": appVersion,
		"message": msgTop,
	}
}

// handleKey processes one key press end-to-end: remember it (for the
// gold border), run the camera action, and repaint the highlight.
// source says where the press came from — "deck" for a physical
// Stream Deck key, "editor test" for the editor's Test button — and
// every press plus its camera dispatch result goes to the activity
// log (log.go), so a press that "does nothing" leaves a trace.
func handleKey(keyIndex int, phase string, source string) ActionResult {
	stateMu.Lock()
	s := settings
	if phase == "down" {
		lastPressed = keyIndex
	}
	stateMu.Unlock()
	b := s.button(keyIndex)
	atype := "none"
	if b.Action != nil && b.Action.Type != "" {
		atype = b.Action.Type
	}
	logf("[key] #%d %s (%s) — label=%q action=%s", keyIndex+1, strings.ToUpper(phase), source, b.Label, atype)
	ctx := &actionCtx{
		serialDevice: s.SerialDevice,
		switcher:     s.Switcher,
		savePosition: func(pos map[string]int) {
			stateMu.Lock()
			defer stateMu.Unlock()
			bb := s.ensureButton(keyIndex)
			if bb.Action == nil {
				bb.Action = &Action{}
			}
			bb.Action.Type = "position-recall"
			p, t, z := pos["pan"], pos["tilt"], pos["zoom"]
			bb.Action.PosPan, bb.Action.PosTilt, bb.Action.PosZoom = &p, &t, &z
			_ = saveSettings(s)
			logf("[camera] Position saved onto button %d: pan=%d tilt=%d zoom=%d", keyIndex+1, p, t, z)
		},
	}
	result := runCameraAction(s.Camera, b.Action, phase, ctx)
	outcome := "OK"
	if result.Skipped {
		outcome = "SKIPPED (nothing sent)"
	} else if !result.OK {
		outcome = "FAIL"
	}
	line := fmt.Sprintf("[camera] #%d %s via %s -> %s: %s", keyIndex+1, phase, cameraTypeOf(s.Camera), targetDesc(s.Camera), outcome)
	if strings.HasPrefix(atype, "atem-") {
		line = fmt.Sprintf("[switcher] #%d %s -> ATEM at %s: %s", keyIndex+1, phase, atemTargetAddress(s.Switcher), outcome)
	}
	if phase == "down" && (atype == "preset-recall" || atype == "preset-save") {
		if note := presetMappingNote(s.Camera, b.Action.PresetOr(1)); note != "" {
			line += " — " + note
		}
	}
	if result.Query != "" {
		line += " — " + result.Query
	}
	if result.Error != "" {
		line += " — error: " + result.Error
	}
	logf("%s", line)
	if phase == "down" {
		stateMu.Lock()
		lastCameraResult = &result
		stateMu.Unlock()
		if deck.infoSnapshot().Connected {
			deck.repaint(s, keyIndex)
		}
	}
	return result
}

func sendJSON(w http.ResponseWriter, code int, obj any) {
	body, _ := json.Marshal(obj)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

func readBody(r *http.Request) []byte {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 25*1024*1024))
	return raw
}

var ipRe = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`)
var subnetRe = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,3}$`)

func routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		// Finding 1: bootstrap carries the REDACTED settings (camera
		// passwords blanked, passwordSet/streamPasswordSet booleans
		// instead) — every phone on the Dashboard/Buttons views gets
		// this, so the values must not be in it.
		sendJSON(w, 200, map[string]any{
			"settings": redactedSettings(settings), "models": editorModels, "status": statusObj(),
			"cameraTypes": cameraTypes, "capabilities": cameraCapabilities,
			"version": appVersion,
		})
	})
	// Finding 1: the FULL settings, passwords included, for the local
	// Settings editor only. The Settings view fetches this when it is
	// opened and uses it as the base for saves, so a redacted
	// bootstrap value can never overwrite a stored password with a
	// blank. (v1 trust model: no password on the app, view separation
	// is the boundary — same as /api/export being a deliberate act.)
	mux.HandleFunc("GET /api/editor-settings", func(w http.ResponseWriter, r *http.Request) {
		// v2.4.0: the Settings view also gets the settings file's
		// location (shown in the Backup box). Settings view only —
		// deliberately NOT in /api/bootstrap, which every LAN phone
		// receives.
		sendJSON(w, 200, map[string]any{"settings": settings, "version": appVersion,
			"settingsPath": settingsPath, "settingsDir": filepath.Dir(settingsPath)})
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, statusObj())
	})
	// v2.2.0: the Dashboard QR code (qr.go). A GET with no body, so
	// the POST content-type guard above does not apply to it.
	mux.HandleFunc("GET /api/qr.png", handleQRCode)
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var next Settings
		if err := json.Unmarshal(readBody(r), &next); err != nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Invalid settings object"})
			return
		}
		next.Camera = migrateCamera(next.Camera)
		next.Switcher = migrateSwitcher(next.Switcher)
		next.Dials = migrateDials(next.Dials)
		next.Strip = migrateStripGestures(next.Strip)
		next.NumPad = migrateNumPad(next.NumPad)
		// v2.3.0: a settings save can reassign dials or retarget the
		// camera — stop all dial motion BEFORE the new config lands,
		// so nothing is left moving under the old one.
		dialEngineProd.StopAll("settings saved")
		// v2.5.0: same rule for the number pad — release any held
		// pad keys against the OLD assignments before the swap.
		numPadProd.ReleaseAll("settings saved")
		if _, ok := editorModels[next.DeckModel]; !ok {
			next.DeckModel = "original"
		}
		stateMu.Lock()
		// Preserve stored picture data across a full-settings save: the
		// editor page works from a snapshot taken before any upload, so its
		// save would otherwise wipe the ImageData an upload just stored
		// (the button kept its filename but rendered as a solid colour).
		// A button whose picture was removed (Image == "") loses its data.
		for i := range next.Buttons {
			nb := next.Buttons[i]
			if nb.Image == "" {
				nb.ImageData = ""
				continue
			}
			if nb.ImageData == "" {
				if ob := settings.button(nb.Key); ob != nil && ob.Image == nb.Image {
					nb.ImageData = ob.ImageData
				}
			}
		}
		// Same picture preservation for number-pad keys (v2.5.0).
		for i := range next.NumPad.Keys {
			nb := next.NumPad.Keys[i]
			if nb == nil {
				continue
			}
			if nb.Image == "" {
				nb.ImageData = ""
				continue
			}
			if nb.ImageData == "" {
				if ob := settings.numPadButton(nb.Key); ob != nil && ob.Image == nb.Image {
					nb.ImageData = ob.ImageData
				}
			}
		}
		settings = &next
		s := settings
		stateMu.Unlock()
		_ = saveSettings(s)
		configureAtem()
		deck.repaint(s, lastPressed)
		// v2.5.0: the save may have flipped Number Pad Mode or
		// changed pad assignments — bring the hook in line and
		// repaint the assistant window.
		numPadProd.ApplySettings(s)
		numPadProd.RefreshAssistant()
		sendJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/camera", func(w http.ResponseWriter, r *http.Request) {
		// v2.3.0: switching the camera stops dial motion first — the
		// old camera must never be left moving.
		dialEngineProd.StopAll("camera switch")
		var body map[string]json.RawMessage
		_ = json.Unmarshal(readBody(r), &body)
		stateMu.Lock()
		next := settings.Camera
		if raw, ok := body["type"]; ok {
			var t string
			_ = json.Unmarshal(raw, &t)
			if _, ok := cameraTypes[t]; !ok {
				stateMu.Unlock()
				sendJSON(w, 400, map[string]any{"ok": false, "error": "Unknown camera type: " + t})
				return
			}
			next.Type = t
		}
		strFields := map[string]*string{
			"name": &next.Name, "ip": &next.IP, "username": &next.Username, "password": &next.Password,
			"previewUrl": &next.PreviewURL, "streamUsername": &next.StreamUsername, "streamPassword": &next.StreamPassword,
			"comPort": &next.ComPort, "device": &next.Device, "uvcCommand": &next.UvcCommand,
			"oscHost": &next.OscHost, "addrPosition": &next.AddrPosition, "addrXY": &next.AddrXY,
			"addrZoom": &next.AddrZoom, "addrCenter": &next.AddrCenter, "addrPos": &next.AddrPos, "addrStore": &next.AddrStore,
		}
		for k, ptr := range strFields {
			if raw, ok := body[k]; ok {
				var v string
				if err := json.Unmarshal(raw, &v); err == nil {
					*ptr = v
				}
			}
		}
		numFields := map[string]*int{
			"port": &next.Port, "baud": &next.Baud, "address": &next.Address, "oscPort": &next.OscPort,
		}
		for k, ptr := range numFields {
			if raw, ok := body[k]; ok {
				var v float64
				if err := json.Unmarshal(raw, &v); err == nil && v != 0 {
					*ptr = int(v)
				}
			}
		}
		if next.Type == "ptzoptics-http" {
			if raw, ok := body["ip"]; ok {
				var ip string
				_ = json.Unmarshal(raw, &ip)
				ip = strings.TrimSpace(ip)
				if !ipRe.MatchString(ip) {
					stateMu.Unlock()
					sendJSON(w, 400, map[string]any{"ok": false, "error": "That does not look like an IP address"})
					return
				}
				next.IP = ip
			}
		}
		settings.Camera = migrateCamera(next)
		s := settings
		stateMu.Unlock()
		_ = saveSettings(s)
		ready, msg := driverStatus(s.Camera)
		logf("[camera] Camera set: Type=%s — %s", s.Camera.Type, msg)
		// Finding 1: echo back the REDACTED camera (passwords only as
		// set/not-set booleans), never the stored values.
		sendJSON(w, 200, map[string]any{"ok": true, "camera": publicCamera(s.Camera), "cameraStatus": camStatus{Ready: ready, Message: msg}})
	})
	mux.HandleFunc("GET /api/serial-ports", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, map[string]any{"ports": listSerialPorts()})
	})
	mux.HandleFunc("GET /api/uvc-devices", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, map[string]any{"devices": uvcListDevices()})
	})
	mux.HandleFunc("POST /api/capture-position", func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(r)
		pos := getCameraPosition(settings.Camera)
		if pos == nil {
			sendJSON(w, 200, map[string]any{"ok": false, "error": "This camera type stores presets in the camera itself — use a Preset Save button instead."})
			return
		}
		sendJSON(w, 200, map[string]any{"ok": true, "position": pos})
	})
	mux.HandleFunc("GET /api/subnets", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, map[string]any{"subnets": localSubnets()})
	})
	mux.HandleFunc("POST /api/scan", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Subnet string `json:"subnet"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		subnet := strings.TrimSpace(body.Subnet)
		if subnet == "" {
			subs := localSubnets()
			if len(subs) == 0 {
				sendJSON(w, 200, map[string]any{"ok": false, "error": "No network subnet detected on this PC"})
				return
			}
			subnet = subs[0].Subnet
		}
		if !subnetRe.MatchString(subnet) {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Subnet must look like 192.168.1"})
			return
		}
		fmt.Printf("[scan] Scanning %s.0/24 for cameras…\n", subnet)
		started := time.Now()
		results := scanSubnet(subnet)
		ms := time.Since(started).Milliseconds()
		ptz := 0
		for _, x := range results {
			if x.LikelyPtzOptics {
				ptz++
			}
		}
		fmt.Printf("[scan] Done in %dms — %d web devices, %d likely PTZOptics\n", ms, len(results), ptz)
		rememberScanResults(results)
		sendJSON(w, 200, map[string]any{"ok": true, "subnet": subnet, "scannedMs": ms, "results": results})
	})
	mux.HandleFunc("POST /api/repaint", func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(r)
		res := deck.repaint(settings, lastPressed)
		sendJSON(w, 200, map[string]any{"ok": true, "deck": res})
	})
	mux.HandleFunc("POST /api/camera-test", func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(r)
		// v2.0.0: a REAL per-driver test (cameratest.go), not just the
		// configured message.
		res := runCameraTestNow()
		out := map[string]any{"ok": res.OK, "info": res.Message, "test": res}
		if res.HTTPStatus != 0 {
			out["status"] = res.HTTPStatus
		}
		if !res.OK {
			out["error"] = res.Message
		}
		sendJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/switcher", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		_ = json.Unmarshal(readBody(r), &body)
		stateMu.Lock()
		next := settings.Switcher
		if raw, ok := body["enabled"]; ok {
			var v bool
			if err := json.Unmarshal(raw, &v); err == nil {
				next.Enabled = v
			}
		}
		if raw, ok := body["transport"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			v = strings.TrimSpace(strings.ToLower(v))
			if v != "" && v != "ethernet" && v != "usb" {
				stateMu.Unlock()
				sendJSON(w, 400, map[string]any{"ok": false, "error": "Unknown switcher transport \"" + v + "\" — pick Ethernet or USB"})
				return
			}
			if v != "" {
				next.Transport = v
			}
		}
		if raw, ok := body["address"]; ok {
			var v string
			_ = json.Unmarshal(raw, &v)
			v = strings.TrimSpace(v)
			if v != "" && !ipRe.MatchString(v) {
				stateMu.Unlock()
				sendJSON(w, 400, map[string]any{"ok": false, "error": "That does not look like an IP address"})
				return
			}
			next.Address = v
		}
		if raw, ok := body["port"]; ok {
			var v float64
			if err := json.Unmarshal(raw, &v); err == nil && v > 0 && v < 65536 {
				next.Port = int(v)
			}
		}
		settings.Switcher = migrateSwitcher(next)
		s := settings
		stateMu.Unlock()
		_ = saveSettings(s)
		configureAtem()
		logf("[switcher] Switcher set: enabled=%v transport=%s address=%s", s.Switcher.Enabled, s.Switcher.Transport, atemTargetAddress(s.Switcher))
		sendJSON(w, 200, map[string]any{"ok": true, "switcher": switcherStatusObj()})
	})
	mux.HandleFunc("POST /api/switcher-test", func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(r)
		res := runSwitcherTestNow()
		out := map[string]any{"ok": res.OK, "info": res.Message, "test": res}
		if !res.OK {
			out["error"] = res.Message
		}
		sendJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/network-access", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Allow *bool `json:"allow"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		if body.Allow == nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Missing allow field"})
			return
		}
		stateMu.Lock()
		prevAllow := settings.AllowNetworkAccess
		settings.AllowNetworkAccess = body.Allow
		s := settings
		stateMu.Unlock()
		_ = saveSettings(s)
		if err := restartWebServer(prevAllow); err != nil {
			sendJSON(w, 500, map[string]any{"ok": false, "error": "Web server restart failed: " + err.Error()})
			return
		}
		logf("[app] Network access %s — web server now binds %s", map[bool]string{true: "ON", false: "OFF"}[*body.Allow], bindAddrFor(s))
		sendJSON(w, 200, map[string]any{"ok": true, "allowNetworkAccess": s.AllowNetwork(), "bind": bindAddrFor(s)})
	})
	// v2.4.0: start on login (SETTINGS-APPDATA-DESIGN.md §8). The
	// order of operations is the honesty requirement: (1) the
	// startup-entry (registry) change happens FIRST — if it fails,
	// nothing else changes and the answer says so; (2) only then is
	// the setting updated and saved, and if the SAVE fails the
	// registry change is rolled back, so the setting, the file and
	// the startup entry never end up claiming different states
	// silently. POST-only, like the other toggles.
	mux.HandleFunc("POST /api/start-on-login", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		if body.Enabled == nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Missing enabled field"})
			return
		}
		enabled := *body.Enabled
		word := "off"
		if enabled {
			word = "on"
		}
		// Snapshot the startup entry's ACTUAL state before changing
		// anything (v2.4.0 fix pass, F2): if the save below fails,
		// the rollback must restore exactly this — the entry on the
		// machine can legitimately differ from what the setting
		// implies (a stale path from a moved exe, an entry removed
		// by hand), and re-deriving Enable/Disable from the setting
		// would "restore" a state that never existed.
		prevCmd, prevPresent := autostartProd.Current()
		// (1) Registry first.
		var regErr error
		var exe string
		if enabled {
			exe, regErr = executablePath()
			if regErr == nil {
				regErr = autostartProd.Enable(autostartCommand(exe))
			}
		} else {
			regErr = autostartProd.Disable()
		}
		if regErr != nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Could not turn start on login " + word + ": " + regErr.Error()})
			return
		}
		// (2) Setting + save, with registry rollback on save failure.
		stateMu.Lock()
		prev := settings.StartOnLogin
		settings.StartOnLogin = enabled
		s := settings
		stateMu.Unlock()
		if err := saveSettings(s); err != nil {
			stateMu.Lock()
			settings.StartOnLogin = prev
			stateMu.Unlock()
			// Restore the SNAPSHOT taken before the change, not a
			// state re-derived from the previous setting value.
			var rbErr error
			if prevPresent {
				rbErr = autostartProd.Enable(prevCmd)
			} else {
				rbErr = autostartProd.Disable()
			}
			if rbErr != nil {
				logf("[app] Start on login save failed (%v) and the startup entry could not be put back: %v", err, rbErr)
			} else {
				logf("[app] Start on login save failed (%v) — startup entry put back to match", err)
			}
			sendJSON(w, 500, map[string]any{"ok": false, "error": "Start on login could not be saved: " + err.Error()})
			return
		}
		logf("[app] Start on login %s", strings.ToUpper(word))
		sendJSON(w, 200, map[string]any{"ok": true, "startOnLogin": enabled})
	})
	mux.HandleFunc("POST /api/key", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index int  `json:"index"`
			Key   *int `json:"key"`
			Down  bool `json:"down"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		key := body.Index
		if body.Key != nil {
			key = *body.Key
		}
		if body.Down {
			b := settings.button(key)
			atype := "none"
			if b.Action != nil {
				atype = b.Action.Type
			}
			webKeyDown(key, atype, time.Now())
			result := handleKey(key, "down", "web")
			sendJSON(w, 200, map[string]any{"ok": true, "camera": result})
			return
		}
		webKeyUp(key)
		result := handleKey(key, "up", "web")
		sendJSON(w, 200, map[string]any{"ok": true, "camera": result})
	})
	mux.HandleFunc("POST /api/key-heartbeat", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index int `json:"index"`
			Key   int `json:"key"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		key := body.Index
		if body.Key != 0 {
			key = body.Key
		}
		webKeyBeat(key, time.Now())
		sendJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/onvif/presets", func(w http.ResponseWriter, r *http.Request) {
		if cameraTypeOf(settings.Camera) != "onvif" {
			sendJSON(w, 200, map[string]any{"ok": false, "error": "Camera type is not ONVIF", "presets": []any{}})
			return
		}
		presets, err := onvifFor(settings.Camera).getPresets()
		if err != nil {
			sendJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "presets": []any{}})
			return
		}
		type row struct {
			Index int    `json:"index"`
			Token string `json:"token"`
			Name  string `json:"name"`
		}
		rows := []row{}
		for i, p := range presets {
			rows = append(rows, row{Index: i + 1, Token: p.Token, Name: p.Name})
		}
		sendJSON(w, 200, map[string]any{"ok": true, "presets": rows})
	})
	mux.HandleFunc("GET /api/preview", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, previewStatusObj())
	})
	mux.HandleFunc("GET /api/preview/snapshot.jpg", handlePreviewSnapshot)
	mux.HandleFunc("GET /api/preview/stream", handlePreviewStream)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(faviconICO)
	})
	mux.HandleFunc("GET /icon-192.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(icon192PNG)
	})
	mux.HandleFunc("GET /icon-512.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(icon512PNG)
	})
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(pwaManifest))
	})
	mux.HandleFunc("POST /api/test-button", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key   int    `json:"key"`
			Phase string `json:"phase"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		phase := "down"
		if body.Phase == "up" {
			phase = "up"
		}
		result := handleKey(body.Key, phase, "editor test")
		sendJSON(w, 200, map[string]any{"ok": true, "camera": result})
	})
	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, map[string]any{"events": logSnapshot()})
	})
	mux.HandleFunc("POST /api/log-clear", func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(r)
		logClear()
		logf("[log] Activity log cleared from the editor")
		sendJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/upload", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key  int    `json:"key"`
			Ext  string `json:"ext"`
			Data string `json:"data"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		ext := strings.Map(func(c rune) rune {
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
				return c
			}
			return -1
		}, strings.ToLower(body.Ext))
		if ext == "" {
			ext = "png"
		}
		switch ext {
		case "png", "jpg", "jpeg", "webp", "gif", "bmp":
		default:
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Unsupported image type"})
			return
		}
		filename := fmt.Sprintf("key-%d.%s", body.Key, ext)
		// Go edition: the picture lives inside settings.json (ImageData),
		// keeping the deliverable at just the exe.
		stateMu.Lock()
		b := settings.ensureButton(body.Key)
		b.Image = filename
		b.ImageData = body.Data
		s := settings
		stateMu.Unlock()
		_ = saveSettings(s)
		sendJSON(w, 200, map[string]any{"ok": true, "filename": filename})
	})
	mux.HandleFunc("GET /api/displays", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, map[string]any{"ok": true, "displays": platListDisplays()})
	})
	mux.HandleFunc("GET /api/windows", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, 200, map[string]any{"ok": true, "windows": platListWindows()})
	})
	// Finding 1: export is POST-only so the Finding-2 Origin guard
	// covers it (a cross-site page cannot trigger a backup download
	// with a simple GET navigation either). The exported JSON itself
	// stays COMPLETE — passwords included — because downloading a
	// backup is the user's deliberate act, as in v1.
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "Export is POST-only"})
	})
	mux.HandleFunc("POST /api/export", func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.MarshalIndent(settings, "", "  ")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="ptz-deck-lite-settings.json"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(200)
		_, _ = w.Write(body)
	})
	// v2.4.0: backup import (SETTINGS-APPDATA-DESIGN.md §5). The UI
	// posts the chosen file's RAW contents. Validation happens BEFORE
	// anything live changes — (1) the body must be a JSON object,
	// (2) it must carry at least one known top-level settings key,
	// (3) it is parsed through the same pipeline as a file load — so
	// a rejected import leaves the in-memory settings AND the file on
	// disk untouched. POST-only, like export, so the Finding-2 guard
	// covers it.
	mux.HandleFunc("GET /api/import", func(w http.ResponseWriter, r *http.Request) {
		sendJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "Import is POST-only"})
	})
	mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		raw := readBody(r)
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "That doesn't look like a PTZ Deck Lite settings backup"})
			return
		}
		// Key matching here is CASE-INSENSITIVE on purpose (v2.4.0
		// fix pass round 2): Go's encoding/json matches struct
		// fields case-insensitively, so a backup key "Buttons" or
		// "BUTTONS" lands on the same Settings field as "buttons".
		// Any check that only looked for the exact-case spelling
		// could be bypassed by re-casing the key.
		known := false
		for key := range obj {
			for _, k := range knownSettingsKeys {
				if strings.EqualFold(key, k) {
					known = true
					break
				}
			}
			if known {
				break
			}
		}
		if !known {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "That doesn't look like a PTZ Deck Lite settings backup"})
			return
		}
		// A known key set to JSON null must ALSO be refused (v2.4.0
		// fix pass, F1): null unmarshals silently into every Go type,
		// so the probe below cannot see it — {"buttons":null} passes
		// the probe, parseSettings then resets that section to
		// defaults, and the save overwrites the live settings file
		// with those defaults. Silent data loss. The only keys where
		// null is a legitimate value are the two pointer fields,
		// startupPreset and allowNetworkAccess. Round 2: the match
		// is case-insensitive (strings.EqualFold) for BOTH the known
		// keys and the pointer-field exemption, because the original
		// exact-match version was bypassed by {"Buttons":null} /
		// {"BUTTONS":null} / {"Dials":null} — the null still landed
		// on the struct field and wiped that section.
		for key, rawVal := range obj {
			if string(bytes.TrimSpace(rawVal)) != "null" {
				continue
			}
			if strings.EqualFold(key, "startupPreset") || strings.EqualFold(key, "allowNetworkAccess") {
				continue
			}
			for _, k := range knownSettingsKeys {
				if strings.EqualFold(key, k) {
					sendJSON(w, 400, map[string]any{"ok": false, "error": "That backup has an empty (\"null\") \"" + k + "\" section — nothing was changed"})
					return
				}
			}
		}
		// A buttons array containing a null ELEMENT must also be
		// refused (round 2): buttons is a []*Button, so a null
		// element unmarshals to a nil *Button, which used to panic
		// parseSettings (nil dereference in importLegacyImages)
		// and kill the request with no JSON answer. The key match
		// is case-insensitive for the same reason as above. (Dials
		// needs no such check: it is a []DialConfig of values, so a
		// null element becomes a zero DialConfig that migrateDials
		// normalises to "unused" — no pointer, no panic.)
		for key, rawVal := range obj {
			if !strings.EqualFold(key, "buttons") {
				continue
			}
			var elems []json.RawMessage
			if err := json.Unmarshal(rawVal, &elems); err != nil {
				continue // not an array — the probe unmarshal below refuses it
			}
			for _, el := range elems {
				if string(bytes.TrimSpace(el)) == "null" {
					sendJSON(w, 400, map[string]any{"ok": false, "error": "That backup has an empty (\"null\") entry in its \"buttons\" section — nothing was changed"})
					return
				}
			}
		}
		// A known key with the WRONG TYPE ({"port":"abc"}) must also
		// be refused: parseSettings deliberately swallows unmarshal
		// errors and falls back to factory defaults (the right
		// behaviour for a corrupt file at load time), but here those
		// defaults would overwrite the live settings AND the file —
		// silent data loss. Probe-unmarshal into a throwaway value
		// first; loadSettings' own behaviour is unchanged.
		var probe Settings
		if err := json.Unmarshal(raw, &probe); err != nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "That backup's contents don't match the settings format — nothing was changed"})
			return
		}
		next := parseSettings(raw)
		// A restore can reassign dials or retarget the camera — stop
		// all dial motion BEFORE the new config lands (same rule as
		// POST /api/settings).
		dialEngineProd.StopAll("settings imported")
		// v2.5.0: same dead-man rule for held number-pad keys.
		numPadProd.ReleaseAll("settings imported")
		stateMu.Lock()
		// Same button-picture preservation as POST /api/settings: a
		// backup whose button still names a picture this PC already
		// holds the data for keeps the picture.
		for i := range next.Buttons {
			nb := next.Buttons[i]
			if nb.Image == "" {
				nb.ImageData = ""
				continue
			}
			if nb.ImageData == "" {
				if ob := settings.button(nb.Key); ob != nil && ob.Image == nb.Image {
					nb.ImageData = ob.ImageData
				}
			}
		}
		prev := settings
		settings = next
		s := settings
		stateMu.Unlock()
		if err := saveSettings(s); err != nil {
			// The import did not land on disk, so it must not land
			// in memory either — otherwise the two silently diverge
			// and the import vanishes on the next restart while the
			// user was told it worked. Roll the swap back and say so.
			stateMu.Lock()
			settings = prev
			stateMu.Unlock()
			logf("[app] Imported settings could not be saved (%v) — import rolled back, nothing was changed", err)
			sendJSON(w, 500, map[string]any{"ok": false, "error": "Imported settings could not be saved: " + err.Error()})
			return
		}
		configureAtem()
		deck.repaint(s, lastPressed)
		// v2.5.0: a restore can flip Number Pad Mode too — bring
		// the hook in line with the restored settings.
		numPadProd.ApplySettings(s)
		numPadProd.RefreshAssistant()
		sendJSON(w, 200, map[string]any{"ok": true})
	})
	// v2.4.0: the single-instance stop endpoint (§9). NOT part of
	// the UI and never usable from the LAN: it answers only
	// LOOPBACK requests presenting this run's random token (the
	// X-PTZ-Instance-Token header, written to the instance file in
	// the settings folder — a file only this PC can read), and it
	// triggers the exact same quit path as the tray's Quit. A
	// second copy uses it after the user answers Yes to the
	// already-running prompt.
	mux.HandleFunc("POST /api/internal/quit", func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !ip.IsLoopback() {
			sendJSON(w, 403, map[string]any{"ok": false, "error": "Forbidden"})
			return
		}
		if !instanceTokenOK(r.Header.Get("X-PTZ-Instance-Token")) {
			sendJSON(w, 403, map[string]any{"ok": false, "error": "Forbidden"})
			return
		}
		// v2.4.0 fix pass, F3: if the quit path is not wired yet
		// (this copy is still starting up), say so with a 503 —
		// answering 200 and then dropping the request would tell
		// the waiting copy "stop delivered" while nothing stops,
		// and it would sit out its full timeout on a false promise.
		// A 503 makes signalRunningCopyToStop report "not
		// delivered", and the waiting copy now re-sends, so the
		// request lands once startup finishes wiring the handler.
		f := instanceQuitFunc
		if f == nil {
			sendJSON(w, 503, map[string]any{"ok": false, "error": "This copy is still starting up — the stop request was not accepted"})
			return
		}
		sendJSON(w, 200, map[string]any{"ok": true})
		logf("[app] Stop requested by a newly launched copy — shutting down so it can start")
		// Brief delay so this response is fully out before the
		// shutdown sequence stops the web server.
		go func() {
			time.Sleep(50 * time.Millisecond)
			f()
		}()
	})
	// v2.4.0: open the folder that holds the settings file (Windows
	// Explorer; other platforms answer with a plain error and the
	// Settings view shows the path as text).
	mux.HandleFunc("POST /api/open-settings-folder", func(w http.ResponseWriter, r *http.Request) {
		_ = readBody(r)
		if err := platOpenFolder(filepath.Dir(settingsPath)); err != nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		sendJSON(w, 200, map[string]any{"ok": true})
	})
	// v2.5.0: Number Pad Mode endpoints (NUMPAD-DESIGN.md). The
	// toggle applies IMMEDIATELY (like start-on-login): the hook
	// installs/uninstalls the moment it flips, and the answer
	// carries the honest capture status — enabled in settings is
	// not the same as actually capturing, and the response says
	// which one it is.
	mux.HandleFunc("POST /api/numpad", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		if body.Enabled == nil {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Missing enabled field"})
			return
		}
		applyNumPadEnabled(*body.Enabled)
		st := numPadProd.Status()
		logf("[numpad] Number Pad Mode toggled from the editor: enabled=%v active=%v", st.Enabled, st.Active)
		sendJSON(w, 200, map[string]any{"ok": true, "numPad": st})
	})
	mux.HandleFunc("POST /api/numpad-assistant", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Show *bool `json:"show"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		if body.Show != nil {
			setNumPadAssistantVisible(*body.Show)
		} else {
			toggleNumPadAssistant()
		}
		sendJSON(w, 200, map[string]any{"ok": true, "assistantVisible": numPadProd.AssistantVisible()})
	})
	mux.HandleFunc("POST /api/numpad-test", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index int    `json:"index"`
			Phase string `json:"phase"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		if body.Index < 0 || body.Index >= numPadKeyCount {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "No such number-pad key"})
			return
		}
		phase := "down"
		if body.Phase == "up" {
			phase = "up"
		}
		result := handleNumPadKey(body.Index, phase)
		sendJSON(w, 200, map[string]any{"ok": true, "camera": result})
	})
	mux.HandleFunc("POST /api/numpad-upload", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index int    `json:"index"`
			Ext   string `json:"ext"`
			Data  string `json:"data"`
		}
		_ = json.Unmarshal(readBody(r), &body)
		if body.Index < 0 || body.Index >= numPadKeyCount {
			sendJSON(w, 400, map[string]any{"ok": false, "error": "No such number-pad key"})
			return
		}
		ext := strings.Map(func(c rune) rune {
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
				return c
			}
			return -1
		}, strings.ToLower(body.Ext))
		if ext == "" {
			ext = "png"
		}
		switch ext {
		case "png", "jpg", "jpeg", "webp", "gif", "bmp":
		default:
			sendJSON(w, 400, map[string]any{"ok": false, "error": "Unsupported image type"})
			return
		}
		filename := fmt.Sprintf("numpad-%d.%s", body.Index, ext)
		stateMu.Lock()
		b := settings.ensureNumPadButton(body.Index)
		b.Image = filename
		b.ImageData = body.Data
		s := settings
		stateMu.Unlock()
		_ = saveSettings(s)
		numPadProd.RefreshAssistant()
		sendJSON(w, 200, map[string]any{"ok": true, "filename": filename})
	})
	mux.HandleFunc("GET /api/numpad-preview/{key}", func(w http.ResponseWriter, r *http.Request) {
		key, err := strconv.Atoi(r.PathValue("key"))
		if err != nil || key < 0 || key >= numPadKeyCount {
			sendJSON(w, 404, map[string]any{"ok": false, "error": "No such number-pad key"})
			return
		}
		size := model().IconSize
		if di := deck.infoSnapshot(); di.Connected {
			size = di.IconSize
		}
		png := renderKeyPNG(settings.numPadButton(key), size, numPadProd.IsDown(key))
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		_, _ = w.Write(png)
	})
	mux.HandleFunc("GET /api/preview/{key}", func(w http.ResponseWriter, r *http.Request) {
		key, _ := strconv.Atoi(r.PathValue("key"))
		size := model().IconSize
		if di := deck.infoSnapshot(); di.Connected {
			size = di.IconSize
		}
		png := renderKeyPNG(settings.button(key), size, key == lastPressed)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		_, _ = w.Write(png)
	})

	sub, _ := fs.Sub(publicFS, "assets/public")
	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("/", fileServer)
	return apiGuard(mux)
}
