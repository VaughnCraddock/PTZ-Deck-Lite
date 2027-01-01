// server.go — the built-in web server and its JSON API.
// The editor page (frontend/src — the very same HTML/CSS/JS as the Node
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
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/api"
	"ptzdecklite/internal/models"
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
func bindAddrFor(s *models.Settings) string {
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
	_ = store.Save(s)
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

var (
	stateMu          sync.Mutex
	settings         *models.Settings
	lastPressed      = -1
	lastCameraResult *ActionResult
)

func model() models.EditorModel { return models.EditorModels[settings.DeckModel] }

type camStatus struct {
	Ready   bool   `json:"ready"`
	Message string `json:"message"`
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
	if models.SwitcherTransportIsUSB(sw) || sw.Name == "" || strings.TrimSpace(sw.Address) == "" {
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
	if models.SwitcherTransportIsUSB(sw) {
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
	sd := streamDock.infoSnapshot()
	msgTop := "Simulation mode: no deck detected (editor + camera test still work). Waiting for a Stream Deck to connect."
	if d.Connected || sd.Connected {
		msgTop = "Deck live."
	}
	return map[string]any{
		"activePage": settings.ActivePage,
		"pages":      settings.PageList(),
		"deckModel":  settings.DeckModel,
		"deck":       d,
		"streamDock": sd,
		// v3.9.0: the built-in stream-dock model table, for the
		// editor's read-only profile list.
		"streamDockProfiles": sdProfilesJSON(),
		"lastPressed":        lastPressed,
		"lastCameraResult":   lastCameraResult,
		"cameraType":         cameraTypeOf(settings.Camera),
		"cameraStatus":       camStatus{Ready: ready, Message: msg},
		"camera":             api.PublicCamera(settings.Camera),
		"cameraTest":         lastCameraTest(),
		"moveSpeed":          moveSpeedSnapshot(),
		"lutron":             lighting.Status(),
		"switcher":           switcherStatusObj(),
		"preview":            previewStatusObj(),
		"allowNetworkAccess": settings.AllowNetwork(),
		// v2.5.0: Number Pad Mode's honest capture state (enabled in
		// settings vs actually capturing, plus the last hook error).
		"numPad": numPadProd.Status(),
		// v3.11.0: relay mode state (enabled vs actually listening /
		// connected, the Touch frame, the last event line seen).
		"relay": relayStatusObj(),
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
	return handlePageKey(keyIndex, phase, source, nil)
}

func handlePageKey(keyIndex int, phase string, source string, expected *int) ActionResult {
	stateMu.Lock()
	s := settings
	if phase == "down" && expected != nil && *expected != s.ActivePage {
		stateMu.Unlock()
		return ActionResult{Error: "Page changed. Refresh the controls."}
	}
	cam, device, switcher := s.Camera, s.SerialDevice, s.Switcher
	b := *s.Button(keyIndex)
	if b.Action != nil {
		action := *b.Action
		b.Action = &action
	}
	if phase == "down" {
		lastPressed = keyIndex
	}
	id := pressID{source, keyIndex}
	if source == "web watchdog" {
		id.source = "web"
	}
	if phase == "down" {
		pressedActions[id] = b.Action
		if source == "web" {
			webKeyDown(keyIndex, b.Action.Type, time.Now())
		}
	} else if original, ok := pressedActions[id]; ok {
		b.Action = original
		delete(pressedActions, id)
	} else if phase == "up" && len(s.DeckPages) > 0 {
		stateMu.Unlock()
		return ActionResult{OK: true, Skipped: true}
	}
	stateMu.Unlock()
	if b.Action != nil && (b.Action.Type == "page-go" || b.Action.Type == "page-next" || b.Action.Type == "page-prev") {
		if phase != "down" {
			return ActionResult{OK: true, Skipped: true}
		}
		if err := changePage(pageRequest{Op: b.Action.Type, From: s.ActivePage, ID: b.Action.PageID}); err != nil {
			logf("[pages] %v", err)
			return ActionResult{Error: err.Error()}
		}
		return ActionResult{OK: true}
	}
	if source == "web" || source == "editor test" {
		deck.uiHold(s, keyIndex, source, phase)
		streamDock.uiHold(keyIndex, source, phase)
	}
	atype := "none"
	if b.Action != nil && b.Action.Type != "" {
		atype = b.Action.Type
	}
	logf("[key] #%d %s (%s) — label=%q action=%s", keyIndex+1, strings.ToUpper(phase), source, b.Label, atype)
	ctx := &actionCtx{
		serialDevice: device,
		switcher:     switcher,
		savePosition: func(pos map[string]int) {
			stateMu.Lock()
			defer stateMu.Unlock()
			if settings.ActivePage != s.ActivePage {
				return
			}
			bb := settings.EnsureButton(keyIndex)
			if bb.Action == nil {
				bb.Action = &models.Action{}
			}
			bb.Action.Type = "position-recall"
			p, t, z := pos["pan"], pos["tilt"], pos["zoom"]
			bb.Action.PosPan, bb.Action.PosTilt, bb.Action.PosZoom = &p, &t, &z
			_ = store.Save(settings)
			logf("[camera] Position saved onto button %d: pan=%d tilt=%d zoom=%d", keyIndex+1, p, t, z)
		},
	}
	var result ActionResult
	if atype == "video-key" {
		return ActionResult{OK: true, Skipped: true}

	} else {
		result = runCameraAction(cam, b.Action, phase, ctx)
	}
	outcome := "OK"
	if result.Skipped {
		outcome = "SKIPPED (nothing sent)"
	} else if !result.OK {
		outcome = "FAIL"
	}
	line := fmt.Sprintf("[camera] #%d %s via %s -> %s: %s", keyIndex+1, phase, cameraTypeOf(cam), targetDesc(cam), outcome)
	if strings.HasPrefix(atype, "atem-") {
		line = fmt.Sprintf("[switcher] #%d %s -> ATEM at %s: %s", keyIndex+1, phase, atemTargetAddress(switcher), outcome)
	}
	if phase == "down" && (atype == "preset-recall" || atype == "preset-save") {
		if note := presetMappingNote(cam, b.Action.PresetOr(1)); note != "" {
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
		// Held-key animation updates the physical key. A full deck repaint
		// here holds the HID lock and can delay another button's release.
	}
	return result
}

var ipRe = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`)
var subnetRe = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,3}$`)

// controller connects the web editor to the running devices and settings store.
type controller struct{}

func routes() http.Handler { return api.NewRouter(controller{}) }

func (controller) Bootstrap(w http.ResponseWriter, r *http.Request) {
	// Finding 1: bootstrap carries the REDACTED settings (camera
	// passwords blanked, passwordSet/streamPasswordSet booleans
	// instead) — every phone on the Dashboard/Buttons views gets
	// this, so the values must not be in it.
	api.WriteJSON(w, 200, map[string]any{
		"settings": api.RedactedSettings(editorPageSettings()), "models": models.EditorModels, "status": statusObj(),
		"cameraTypes": cameraTypes, "capabilities": cameraCapabilities,
		"version": appVersion,
	})
}

// Finding 1: the FULL settings, passwords included, for the local
// Settings editor only. The Settings view fetches this when it is
// opened and uses it as the base for saves, so a redacted
// bootstrap value can never overwrite a stored password with a
// blank. (v1 trust model: no password on the app, view separation
// is the boundary — same as /api/export being a deliberate act.)
func (controller) EditorSettings(w http.ResponseWriter, r *http.Request) {
	// v2.4.0: the Settings view also gets the settings file's
	// location (shown in the Backup box). Settings view only —
	// deliberately NOT in /api/bootstrap, which every LAN phone
	// receives.
	api.WriteJSON(w, 200, map[string]any{"settings": editorPageSettings(), "version": appVersion,
		"settingsPath": store.Path, "settingsDir": filepath.Dir(store.Path)})
}

func (controller) Status(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, statusObj())
}

// DependencyCheck (v3.4.0) returns the dependency check's
// last report — the quiet startup run's, or a later on-demand
// run's. Before any run has completed it answers ran:false
// with an empty item list. Runtime state only (depcheck.go).
func (controller) DependencyCheck(w http.ResponseWriter, r *http.Request) {
	rep, ok := lastDependencyCheck()
	if !ok {
		api.WriteJSON(w, 200, map[string]any{"ran": false, "ranAt": "", "items": []depCheckItem{}})
		return
	}
	api.WriteJSON(w, 200, map[string]any{"ran": true, "ranAt": rep.RanAt, "items": rep.Items})
}

// DependencyCheckRun (v3.4.0) runs the dependency checks now
// (the Settings page's "Check this PC" button) and returns
// the fresh report. The checks never send a command — see
// depcheck.go.
func (controller) DependencyCheckRun(w http.ResponseWriter, r *http.Request) {
	rep := runDependencyCheck()
	api.WriteJSON(w, 200, map[string]any{"ran": true, "ranAt": rep.RanAt, "items": rep.Items})
}

func setDialAssignment(next *models.Settings, control, action string) bool {
	if index, err := strconv.Atoi(control); err == nil {
		if index < 0 || index >= models.DialCount || !models.ValidDialFunction(action) {
			return false
		}
		next.Dials = models.MigrateDials(next.Dials)
		next.Dials[index].Function = action
		return true
	}
	next.Strip = models.MigrateStripGestures(next.Strip)
	switch control {
	case "display":
		if action != "camera" && action != "labels" {
			return false
		}
		next.Strip.Video = action == "camera"
	case "displayRotation":
		degrees, err := strconv.Atoi(action)
		if err != nil || (degrees != 0 && degrees != 90 && degrees != 180 && degrees != 270) {
			return false
		}
		next.Strip.VideoRotation = degrees
	case "tap":
		next.Strip.Tap = action
	case "longPress":
		next.Strip.LongPress = action
	case "swipeLeft":
		next.Strip.SwipeLeft = action
	case "swipeRight":
		next.Strip.SwipeRight = action
	default:
		return false
	}
	return next.Strip == models.MigrateStripGestures(next.Strip)
}

func (controller) DialAssignment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string          `json:"action"`
		Layout models.N4Layout `json:"layout"`
	}
	if err := json.Unmarshal(api.ReadBody(r), &body); err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Invalid dial assignment"})
		return
	}
	dialEngineProd.assignmentMu.Lock()
	defer dialEngineProd.assignmentMu.Unlock()
	stateMu.Lock()
	next := *settings
	control := r.PathValue("control")
	if control == "n4" {
		if body.Layout.Mode == "" || !body.Layout.Valid() {
			stateMu.Unlock()
			api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Check the display and image for each section."})
			return
		}
		next.Strip.N4 = body.Layout
	} else if !setDialAssignment(&next, control, body.Action) {
		stateMu.Unlock()
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Unsupported dial or strip assignment"})
		return
	}
	if err := store.Save(&next); err != nil {
		stateMu.Unlock()
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	settings = &next
	stateMu.Unlock()
	if control == "n4" {
		result := map[string]any{"ok": true}
		if err := streamDock.displayStrip(nil, true); err != nil {
			result["warning"] = "Layout saved, but the N4 did not accept the update. Try Repaint deck now."
			logf("[streamdock] Strip repaint failed: %v", err)
		}
		api.WriteJSON(w, 200, result)
		return
	}
	dialEngineProd.StopAll("dial assignment changed")
	repaintDialStrips()
	api.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (controller) SerialDevice(w http.ResponseWriter, r *http.Request) {
	var device models.SerialDevice
	if err := json.Unmarshal(api.ReadBody(r), &device); err != nil || strings.TrimSpace(device.ComPort) == "" || device.Baud <= 0 {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "A serial port and positive baud rate are required."})
		return
	}
	dialEngineProd.assignmentMu.Lock()
	defer dialEngineProd.assignmentMu.Unlock()
	dialEngineProd.StopAll("serial device changed")
	numPadProd.ReleaseAll("serial device changed")
	stateMu.Lock()
	defer stateMu.Unlock()
	next := *settings
	next.SerialDevice = device
	if err := store.Save(&next); err != nil {
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	settings = &next
	api.WriteJSON(w, 200, map[string]any{"ok": true})
}

// SerialDeviceTest checks the selected serial driver and sends the
// mic-stand controller's safe STOP command without saving settings.
func (controller) SerialDeviceTest(w http.ResponseWriter, r *http.Request) {
	var device models.SerialDevice
	if err := json.Unmarshal(api.ReadBody(r), &device); err != nil || strings.TrimSpace(device.ComPort) == "" || device.Baud <= 0 {
		logf("[test] USB serial test failed: choose a serial port and enter a positive baud rate")
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Choose a serial port and enter a positive baud rate."})
		return
	}
	logf("[test] USB serial test started on %s @ %d baud", strings.TrimSpace(device.ComPort), device.Baud)
	stateMu.Lock()
	cam := settings.Camera
	stateMu.Unlock()
	if err := serialDevicePortConflict(cam, device); err != nil {
		logf("[test] USB serial test failed: %v", err)
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	result := testSerialDevice(r.Context(), device)
	if result.Cancelled {
		logf("[test] USB serial test cancelled on %s — STOP was not sent", strings.TrimSpace(device.ComPort))
	} else if result.OK {
		logf("[test] USB serial test: OK — %s", result.Message)
	} else {
		logf("[test] USB serial test: FAILED — %s", result.Error)
	}
	status := 200
	if !result.OK {
		status = 400
	}
	api.WriteJSON(w, status, result)
}

func (controller) SaveSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		models.Settings
		Strip        *models.StripGestures `json:"strip"`
		SerialDevice *models.SerialDevice  `json:"serialDevice"`
	}
	if err := json.Unmarshal(api.ReadBody(r), &body); err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Invalid settings object"})
		return
	}
	next := body.Settings
	next.Camera = models.MigrateCamera(next.Camera)
	next.Switcher = models.MigrateSwitcher(next.Switcher)
	next.NumPad = models.MigrateNumPad(next.NumPad)
	// v2.3.0: a settings save can reassign dials or retarget the
	// camera — stop all dial motion BEFORE the new config lands,
	// so nothing is left moving under the old one.
	dialEngineProd.StopAll("settings saved")
	// v2.5.0: same rule for the number pad — release any held
	// pad keys against the OLD assignments before the swap.
	numPadProd.ReleaseAll("settings saved")
	if _, ok := models.EditorModels[next.DeckModel]; !ok {
		next.DeckModel = "original"
	}
	stateMu.Lock()
	if next.ActivePage != settings.ActivePage || next.LayoutRevision != settings.LayoutRevision {
		stateMu.Unlock()
		api.WriteJSON(w, 409, map[string]any{"ok": false, "error": "Page changed. Reopen the intended page before saving."})
		return
	}
	next.DeckPages, next.LastPageID = settings.DeckPages, settings.LastPageID
	next.Favorites = settings.Favorites
	// The editor saves dial assignments independently. Older clients may
	// still explicitly send these fields as part of a full settings save.
	if body.SerialDevice == nil {
		next.SerialDevice = settings.SerialDevice
	} else {
		next.SerialDevice = *body.SerialDevice
	}
	if next.Dials == nil {
		next.Dials = settings.Dials
	}
	next.Dials = models.MigrateDials(next.Dials)
	// v3.9.0: the Universal deck declarations are managed by
	// their own endpoint; a full-settings save that carries no
	// list (an older editor page) must not wipe them.
	if next.UniversalDecks == nil {
		next.UniversalDecks = settings.UniversalDecks
	}
	next.UniversalDecks = models.MigrateUniversalDecks(next.UniversalDecks)
	if next.DeckVendorIDs == nil {
		next.DeckVendorIDs = settings.DeckVendorIDs
	}
	if body.Strip == nil {
		next.Strip = settings.Strip
	} else {
		next.Strip = *body.Strip
	}
	next.Strip = models.MigrateStripGestures(next.Strip)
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
			if ob := settings.Button(nb.Key); ob != nil && ob.Image == nb.Image {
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
			if ob := settings.NumPadButton(nb.Key); ob != nil && ob.Image == nb.Image {
				nb.ImageData = ob.ImageData
			}
		}
	}
	if err := store.Save(&next); err != nil {
		stateMu.Unlock()
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	settings = &next
	s := settings
	stateMu.Unlock()
	syncUSBPreview(false)
	configureAtem()
	deck.repaint(s, lastPressed)
	streamDock.repaint(s, lastPressed)
	// v2.5.0: the save may have flipped Number Pad Mode or
	// changed pad assignments — bring the hook in line and
	// repaint the assistant window.
	numPadProd.ApplySettings(s)
	numPadProd.RefreshAssistant()
	relayProd.Configure(s.Relay)
	api.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (controller) Camera(w http.ResponseWriter, r *http.Request) {
	// v2.3.0: switching the camera stops dial motion first — the
	// old camera must never be left moving.
	dialEngineProd.StopAll("camera switch")
	var body map[string]json.RawMessage
	_ = json.Unmarshal(api.ReadBody(r), &body)
	stateMu.Lock()
	next := settings.Camera
	if raw, ok := body["usbPreview"]; ok {
		if err := json.Unmarshal(raw, &next.USBPreview); err != nil {
			stateMu.Unlock()
			api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Invalid USB preview setting"})
			return
		}
	}
	if raw, ok := body["type"]; ok {
		var t string
		_ = json.Unmarshal(raw, &t)
		if _, ok := cameraTypes[t]; !ok {
			stateMu.Unlock()
			api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Unknown camera type: " + t})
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
				api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "That does not look like an IP address"})
				return
			}
			next.IP = ip
		}
	}
	settings.Camera = models.MigrateCamera(next)
	s := settings
	stateMu.Unlock()
	syncUSBPreview(false)
	_ = store.Save(s)
	ready, msg := driverStatus(s.Camera)
	logf("[camera] Camera set: Type=%s — %s", s.Camera.Type, msg)
	// Finding 1: echo back the REDACTED camera (passwords only as
	// set/not-set booleans), never the stored values.
	api.WriteJSON(w, 200, map[string]any{"ok": true, "camera": api.PublicCamera(s.Camera), "cameraStatus": camStatus{Ready: ready, Message: msg}})
}

func (controller) SerialPorts(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, map[string]any{"ports": listSerialPorts()})
}

func (controller) UVCDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := uvcListDevices()
	if err != nil {
		api.WriteJSON(w, 503, map[string]any{"error": err.Error(), "devices": []uvcDevice{}})
		return
	}
	api.WriteJSON(w, 200, map[string]any{"devices": devices})
}

func (controller) CapturePosition(w http.ResponseWriter, r *http.Request) {
	_ = api.ReadBody(r)
	pos := getCameraPosition(settings.Camera)
	if pos == nil {
		api.WriteJSON(w, 200, map[string]any{"ok": false, "error": "This camera type stores presets in the camera itself — use a Preset Save button instead."})
		return
	}
	api.WriteJSON(w, 200, map[string]any{"ok": true, "position": pos})
}

func (controller) Subnets(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, map[string]any{"subnets": localSubnets()})
}

func (controller) Scan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Subnet string `json:"subnet"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	subnet := strings.TrimSpace(body.Subnet)
	if subnet == "" {
		subs := localSubnets()
		if len(subs) == 0 {
			api.WriteJSON(w, 200, map[string]any{"ok": false, "error": "No network subnet detected on this PC"})
			return
		}
		subnet = subs[0].Subnet
	}
	if !subnetRe.MatchString(subnet) {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Subnet must look like 192.168.1"})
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
	api.WriteJSON(w, 200, map[string]any{"ok": true, "subnet": subnet, "scannedMs": ms, "results": results})
}

func (controller) Repaint(w http.ResponseWriter, r *http.Request) {
	_ = api.ReadBody(r)
	res := deck.repaint(settings, lastPressed)
	sdRes := streamDock.repaint(settings, lastPressed)
	api.WriteJSON(w, 200, map[string]any{"ok": true, "deck": res, "streamDock": sdRes})
}

func (controller) CameraTest(w http.ResponseWriter, r *http.Request) {
	_ = api.ReadBody(r)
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
	api.WriteJSON(w, 200, out)
}

func (controller) Switcher(w http.ResponseWriter, r *http.Request) {
	var body map[string]json.RawMessage
	_ = json.Unmarshal(api.ReadBody(r), &body)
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
			api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Unknown switcher transport \"" + v + "\" — pick Ethernet or USB"})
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
			api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "That does not look like an IP address"})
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
	settings.Switcher = models.MigrateSwitcher(next)
	s := settings
	stateMu.Unlock()
	_ = store.Save(s)
	configureAtem()
	logf("[switcher] Switcher set: enabled=%v transport=%s address=%s", s.Switcher.Enabled, s.Switcher.Transport, atemTargetAddress(s.Switcher))
	api.WriteJSON(w, 200, map[string]any{"ok": true, "switcher": switcherStatusObj()})
}

func (controller) SwitcherTest(w http.ResponseWriter, r *http.Request) {
	_ = api.ReadBody(r)
	res := runSwitcherTestNow()
	out := map[string]any{"ok": res.OK, "info": res.Message, "test": res}
	if !res.OK {
		out["error"] = res.Message
	}
	api.WriteJSON(w, 200, out)
}

func (controller) NetworkAccess(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Allow *bool `json:"allow"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	if body.Allow == nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Missing allow field"})
		return
	}
	stateMu.Lock()
	prevAllow := settings.AllowNetworkAccess
	settings.AllowNetworkAccess = body.Allow
	s := settings
	stateMu.Unlock()
	_ = store.Save(s)
	if err := restartWebServer(prevAllow); err != nil {
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": "Web server restart failed: " + err.Error()})
		return
	}
	logf("[app] Network access %s — web server now binds %s", map[bool]string{true: "ON", false: "OFF"}[*body.Allow], bindAddrFor(s))
	api.WriteJSON(w, 200, map[string]any{"ok": true, "allowNetworkAccess": s.AllowNetwork(), "bind": bindAddrFor(s)})
}

// v2.4.0: start on login (SETTINGS-APPDATA-DESIGN.md §8). The
// order of operations is the honesty requirement: (1) the
// startup-entry (registry) change happens FIRST — if it fails,
// nothing else changes and the answer says so; (2) only then is
// the setting updated and saved, and if the SAVE fails the
// registry change is rolled back, so the setting, the file and
// the startup entry never end up claiming different states
// silently. POST-only, like the other toggles.
func (controller) StartOnLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	if body.Enabled == nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Missing enabled field"})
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
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Could not turn start on login " + word + ": " + regErr.Error()})
		return
	}
	// (2) Setting + save, with registry rollback on save failure.
	stateMu.Lock()
	prev := settings.StartOnLogin
	settings.StartOnLogin = enabled
	s := settings
	stateMu.Unlock()
	if err := store.Save(s); err != nil {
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
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": "Start on login could not be saved: " + err.Error()})
		return
	}
	logf("[app] Start on login %s", strings.ToUpper(word))
	api.WriteJSON(w, 200, map[string]any{"ok": true, "startOnLogin": enabled})
}

func (controller) Key(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Page  *int `json:"page"`
		Index int  `json:"index"`
		Key   *int `json:"key"`
		Down  bool `json:"down"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	key := body.Index
	if body.Key != nil {
		key = *body.Key
	}
	if body.Down {
		result := handlePageKey(key, "down", "web", body.Page)
		api.WriteJSON(w, 200, map[string]any{"ok": true, "camera": result})
		return
	}
	webKeyUp(key)
	result := handleKey(key, "up", "web")
	api.WriteJSON(w, 200, map[string]any{"ok": true, "camera": result})
}

func (controller) KeyHeartbeat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Index int `json:"index"`
		Key   int `json:"key"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	key := body.Index
	if body.Key != 0 {
		key = body.Key
	}
	webKeyBeat(key, time.Now())
	deck.uiHold(nil, key, "web", "heartbeat")
	streamDock.uiHold(key, "web", "heartbeat")
	api.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (controller) ONVIFPresets(w http.ResponseWriter, r *http.Request) {
	if cameraTypeOf(settings.Camera) != "onvif" {
		api.WriteJSON(w, 200, map[string]any{"ok": false, "error": "Camera type is not ONVIF", "presets": []any{}})
		return
	}
	presets, err := onvifFor(settings.Camera).getPresets()
	if err != nil {
		api.WriteJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "presets": []any{}})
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
	api.WriteJSON(w, 200, map[string]any{"ok": true, "presets": rows})
}

func (controller) Preview(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, previewStatusObj())
}

func (controller) TestButton(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Page  *int   `json:"page"`
		Key   int    `json:"key"`
		Phase string `json:"phase"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	phase := "down"
	if body.Phase == "up" {
		phase = "up"
	}
	result := handlePageKey(body.Key, phase, "editor test", body.Page)
	api.WriteJSON(w, 200, map[string]any{"ok": true, "camera": result})
}

func (controller) Log(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, map[string]any{"events": logSnapshot()})
}

func (controller) LogClear(w http.ResponseWriter, r *http.Request) {
	_ = api.ReadBody(r)
	logClear()
	logf("[log] Activity log cleared from the editor")
	api.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (controller) Upload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Page *int   `json:"page"`
		Key  int    `json:"key"`
		Ext  string `json:"ext"`
		Data string `json:"data"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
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
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Unsupported image type"})
		return
	}
	filename := fmt.Sprintf("key-%d.%s", body.Key, ext)
	// Go edition: the picture lives inside settings.json (ImageData),
	// keeping the deliverable at just the exe.
	stateMu.Lock()
	if body.Page != nil && settings.ActivePage != *body.Page {
		stateMu.Unlock()
		api.WriteJSON(w, 409, map[string]any{"ok": false, "error": "Page changed during upload."})
		return
	}
	b := settings.EnsureButton(body.Key)
	b.Image = filename
	b.ImageData = body.Data
	s := settings
	err := store.Save(s)
	stateMu.Unlock()
	if err != nil {
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	api.WriteJSON(w, 200, map[string]any{"ok": true, "filename": filename})
}

func (controller) Displays(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, map[string]any{"ok": true, "displays": platListDisplays()})
}

func (controller) Windows(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, 200, map[string]any{"ok": true, "windows": platListWindows()})
}

// Serialize the complete settings under the lock, including inactive pages
// and artwork. The editor's smaller page summary is not a backup.
func (controller) ExportSettings() ([]byte, error) {
	stateMu.Lock()
	defer stateMu.Unlock()
	return json.MarshalIndent(settings, "", "  ")
}

func (controller) RestoreSettings(raw []byte) error {
	next := store.Parse(raw)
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
		if nb.ImageData == "" && next.ActivePage == settings.ActivePage {
			if ob := settings.Button(nb.Key); ob != nil && ob.Image == nb.Image {
				nb.ImageData = ob.ImageData
			}
		}
	}
	prev := settings
	settings = next
	s := settings
	stateMu.Unlock()
	if err := store.Save(s); err != nil {
		// The import did not land on disk, so it must not land
		// in memory either — otherwise the two silently diverge
		// and the import vanishes on the next restart while the
		// user was told it worked. Roll the swap back and say so.
		stateMu.Lock()
		settings = prev
		stateMu.Unlock()
		logf("[app] Imported settings could not be saved (%v) — import rolled back, nothing was changed", err)
		return err
	}
	syncUSBPreview(false)
	configureAtem()
	deck.repaint(s, lastPressed)
	streamDock.repaint(s, lastPressed)
	// v2.5.0: a restore can flip Number Pad Mode too — bring
	// the hook in line with the restored settings.
	numPadProd.ApplySettings(s)
	numPadProd.RefreshAssistant()
	relayProd.Configure(s.Relay)
	return nil
}

// v2.4.0: the single-instance stop endpoint (§9). NOT part of
// the UI and never usable from the LAN: it answers only
// LOOPBACK requests presenting this run's random token (the
// X-PTZ-Instance-Token header, written to the instance file in
// the settings folder — a file only this PC can read), and it
// triggers the exact same quit path as the tray's Quit. A
// second copy uses it after the user answers Yes to the
// already-running prompt.
func (controller) InternalQuit(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() {
		api.WriteJSON(w, 403, map[string]any{"ok": false, "error": "Forbidden"})
		return
	}
	if !instanceTokenOK(r.Header.Get("X-PTZ-Instance-Token")) {
		api.WriteJSON(w, 403, map[string]any{"ok": false, "error": "Forbidden"})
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
		api.WriteJSON(w, 503, map[string]any{"ok": false, "error": "This copy is still starting up — the stop request was not accepted"})
		return
	}
	api.WriteJSON(w, 200, map[string]any{"ok": true})
	logf("[app] Stop requested by a newly launched copy — shutting down so it can start")
	// Brief delay so this response is fully out before the
	// shutdown sequence stops the web server.
	go func() {
		time.Sleep(50 * time.Millisecond)
		f()
	}()
}

// v2.4.0: open the folder that holds the settings file (Windows
// Explorer; other platforms answer with a plain error and the
// Settings view shows the path as text).
func (controller) OpenSettingsFolder(w http.ResponseWriter, r *http.Request) {
	_ = api.ReadBody(r)
	if err := platOpenFolder(filepath.Dir(store.Path)); err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	api.WriteJSON(w, 200, map[string]any{"ok": true})
}

// v2.5.0: Number Pad Mode endpoints (NUMPAD-DESIGN.md). The
// toggle applies IMMEDIATELY (like start-on-login): the hook
// installs/uninstalls the moment it flips, and the answer
// carries the honest capture status — enabled in settings is
// not the same as actually capturing, and the response says
// which one it is.
func (controller) NumPad(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	if body.Enabled == nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Missing enabled field"})
		return
	}
	applyNumPadEnabled(*body.Enabled)
	st := numPadProd.Status()
	logf("[numpad] Number Pad Mode toggled from the editor: enabled=%v active=%v", st.Enabled, st.Active)
	api.WriteJSON(w, 200, map[string]any{"ok": true, "numPad": st})
}

// v3.11.0: Relay mode settings (relay.go). Like the number pad
// toggle, this applies IMMEDIATELY: the listeners / connections
// restart to match the posted section, the section is saved, and
// the answer carries the honest relay status — enabled in
// settings is not the same as actually connected, and the
// response says which one it is. A body field that is absent
// keeps its saved value, so the editor can post the whole
// section or just the toggle.
func (controller) Relay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled    *bool                     `json:"enabled"`
		ListenPort *int                      `json:"listenPort"`
		TouchHost  *string                   `json:"touchHost"`
		SerialPort *string                   `json:"serialPort"`
		SerialBaud *int                      `json:"serialBaud"`
		Actions    map[string]*models.Action `json:"actions"`
	}
	if err := json.Unmarshal(api.ReadBody(r), &body); err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Invalid relay settings"})
		return
	}
	stateMu.Lock()
	cfg := settings.Relay
	if body.Enabled != nil {
		cfg.Enabled = *body.Enabled
	}
	if body.ListenPort != nil {
		cfg.ListenPort = *body.ListenPort
	}
	if body.TouchHost != nil {
		cfg.TouchHost = *body.TouchHost
	}
	if body.SerialPort != nil {
		cfg.SerialPort = *body.SerialPort
	}
	if body.SerialBaud != nil {
		cfg.SerialBaud = *body.SerialBaud
	}
	if body.Actions != nil {
		cfg.Actions = body.Actions
	}
	settings.Relay = cfg
	s := settings
	stateMu.Unlock()
	if err := store.Save(s); err != nil {
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": "Relay settings could not be saved: " + err.Error()})
		return
	}
	relayProd.Configure(cfg)
	st := relayStatusObj()
	logf("[relay] Relay settings applied from the editor: enabled=%v listening=%v connected=%v", st.Enabled, st.Listening, st.Connected)
	api.WriteJSON(w, 200, map[string]any{"ok": true, "relay": st})
}

// v3.9.0: Universal deck declarations (streamdock_profiles.go).
// One declaration per call: "save" inserts or replaces the entry
// with the same (VID, PID, serial); "delete" removes it. The
// stream-dock monitor rescans every 2 seconds, so a declaration
// saved for a plugged-in unknown deck takes effect on its own -
// nothing here reconfigures a connected deck.
func (controller) UniversalDeck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action  string                      `json:"action"`
		Profile models.UniversalDeckProfile `json:"profile"`
	}
	if err := json.Unmarshal(api.ReadBody(r), &body); err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Invalid universal deck object"})
		return
	}
	if body.Action == "save" && body.Profile.VID == 0 {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "A declaration needs a vendor ID"})
		return
	}
	if body.Action != "save" && body.Action != "delete" {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Unknown action"})
		return
	}
	stateMu.Lock()
	list := make([]models.UniversalDeckProfile, 0, len(settings.UniversalDecks)+1)
	replaced := false
	for _, p := range settings.UniversalDecks {
		same := p.VID == body.Profile.VID && p.PID == body.Profile.PID && p.Serial == body.Profile.Serial
		switch {
		case same && body.Action == "save":
			list = append(list, body.Profile)
			replaced = true
		case same: // delete: drop it
		default:
			list = append(list, p)
		}
	}
	if body.Action == "save" && !replaced {
		list = append(list, body.Profile)
	}
	settings.UniversalDecks = models.MigrateUniversalDecks(list)
	s := settings
	stateMu.Unlock()
	if err := store.Save(s); err != nil {
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	logf("[streamdock] Universal deck declaration %s: %04X:%04X (%d declared)", body.Action, body.Profile.VID, body.Profile.PID, len(s.UniversalDecks))
	api.WriteJSON(w, 200, map[string]any{"ok": true, "universalDecks": s.UniversalDecks})
}

func (controller) NumPadAssistant(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Show *bool `json:"show"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	if body.Show != nil {
		setNumPadAssistantVisible(*body.Show)
	} else {
		toggleNumPadAssistant()
	}
	api.WriteJSON(w, 200, map[string]any{"ok": true, "assistantVisible": numPadProd.AssistantVisible()})
}

func (controller) NumPadTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Index int    `json:"index"`
		Phase string `json:"phase"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	if body.Index < 0 || body.Index >= models.NumPadKeyCount {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "No such number-pad key"})
		return
	}
	phase := "down"
	if body.Phase == "up" {
		phase = "up"
	}
	result := handleNumPadKey(body.Index, phase)
	api.WriteJSON(w, 200, map[string]any{"ok": true, "camera": result})
}

func (controller) NumPadUpload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Index int    `json:"index"`
		Ext   string `json:"ext"`
		Data  string `json:"data"`
	}
	_ = json.Unmarshal(api.ReadBody(r), &body)
	if body.Index < 0 || body.Index >= models.NumPadKeyCount {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "No such number-pad key"})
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
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "Unsupported image type"})
		return
	}
	filename := fmt.Sprintf("numpad-%d.%s", body.Index, ext)
	stateMu.Lock()
	b := settings.EnsureNumPadButton(body.Index)
	b.Image = filename
	b.ImageData = body.Data
	s := settings
	stateMu.Unlock()
	_ = store.Save(s)
	numPadProd.RefreshAssistant()
	api.WriteJSON(w, 200, map[string]any{"ok": true, "filename": filename})
}

func (controller) NumPadPreview(w http.ResponseWriter, r *http.Request) {
	key, err := strconv.Atoi(r.PathValue("key"))
	if err != nil || key < 0 || key >= models.NumPadKeyCount {
		api.WriteJSON(w, 404, map[string]any{"ok": false, "error": "No such number-pad key"})
		return
	}
	size := model().IconSize
	if di := deck.infoSnapshot(); di.Connected {
		size = di.IconSize
	}
	png := renderKeyPNG(settings.NumPadButton(key), size, numPadProd.IsDown(key))
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(png)
}

func (controller) KeyPreview(w http.ResponseWriter, r *http.Request) {
	key, _ := strconv.Atoi(r.PathValue("key"))
	size := model().IconSize
	if di := deck.infoSnapshot(); di.Connected {
		size = di.IconSize
	}
	png := renderKeyPNG(settings.Button(key), size, false)
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(png)
}
