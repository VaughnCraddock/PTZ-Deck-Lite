package services

// movespeed_test.go — deck-level move speed control (v3.2.0, Fine
// Control Spec). The spec's test list:
//   - fine mode scales the speeds sent by every driver's move
//     commands, and never reaches zoom/focus or preset commands;
//   - speed up / down / default step and clamp correctly
//     (pan 1-24, tilt 1-20, zoom 1-7);
//   - a nudge sends exactly one move and one stop, in that order,
//     with the stop sent even if the move errors;
//   - a held move always ends with a stop, with the new state in
//     play (including a fine-mode toggle landing mid-hold).
//
// The state is a package global, so every test here starts from
// applyDefault and restores it on cleanup — no test may leak a
// deck speed or fine mode into the rest of the suite.

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

func resetMoveSpeed(t *testing.T) {
	t.Helper()
	moveSpeed.applyDefault()
	t.Cleanup(func() { moveSpeed.applyDefault() })
}

// captureDriver is a driver test double that remembers every call
// WITH the action's resolved speeds — the recordingDriver in
// nudge_test.go only remembers phases.
type captureCall struct {
	phase string
	typ   string
	pan   int
	tilt  int
	speed int
}

type captureDriver struct {
	mu     sync.Mutex
	calls  []captureCall
	failOn string // phase that returns an error result
}

func (d *captureDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	d.mu.Lock()
	d.calls = append(d.calls, captureCall{phase, a.Type, a.PanOr(-1), a.TiltOr(-1), a.SpeedOr(-1)})
	d.mu.Unlock()
	if phase == d.failOn {
		return ActionResult{OK: false, Error: "fake failure on " + phase, Query: "fake " + phase}
	}
	return ActionResult{OK: true, Query: "fake " + phase}
}
func (d *captureDriver) status(cam models.Camera) (bool, string) { return true, "fake" }

func (d *captureDriver) phases() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.calls))
	for i, c := range d.calls {
		out[i] = c.phase
	}
	return out
}

// withCaptureDriver swaps one registry entry for a captureDriver.
func withCaptureDriver(t *testing.T, camType string) *captureDriver {
	t.Helper()
	fake := &captureDriver{}
	old := drivers[camType]
	drivers[camType] = fake
	t.Cleanup(func() { drivers[camType] = old })
	return fake
}

func speedPress(t *testing.T, typ string) ActionResult {
	t.Helper()
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	return runCameraAction(cam, &models.Action{Type: typ}, "down", &actionCtx{})
}

func TestMoveSpeedStepAndClamp(t *testing.T) {
	resetMoveSpeed(t)
	snap := moveSpeedSnapshot()
	if snap["pan"] != 10 || snap["tilt"] != 10 || snap["zoom"] != 5 || snap["override"] != false || snap["fine"] != false {
		t.Fatalf("launch state = %v, want pan 10 tilt 10 zoom 5, no override, fine off", snap)
	}
	// One step up engages the override at 11/11/6.
	res := speedPress(t, "speed-up")
	if !res.OK || res.Skipped {
		t.Fatalf("speed-up result = %+v", res)
	}
	snap = moveSpeedSnapshot()
	if snap["pan"] != 11 || snap["tilt"] != 11 || snap["zoom"] != 6 || snap["override"] != true {
		t.Fatalf("after one speed-up = %v, want 11/11/6 with override", snap)
	}
	// The release of a speed button must not step again.
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	res = runCameraAction(cam, &models.Action{Type: "speed-up"}, "up", &actionCtx{})
	if !res.Skipped {
		t.Fatalf("speed-up release = %+v, want Skipped", res)
	}
	if got := moveSpeedSnapshot()["pan"]; got != 11 {
		t.Fatalf("release stepped the speed: pan = %v, want 11", got)
	}
	// Clamp at the top of every range.
	for i := 0; i < 40; i++ {
		speedPress(t, "speed-up")
	}
	snap = moveSpeedSnapshot()
	if snap["pan"] != 24 || snap["tilt"] != 20 || snap["zoom"] != 7 {
		t.Fatalf("clamped top = %v, want pan 24 tilt 20 zoom 7", snap)
	}
	// Clamp at the bottom.
	for i := 0; i < 60; i++ {
		speedPress(t, "speed-down")
	}
	snap = moveSpeedSnapshot()
	if snap["pan"] != 1 || snap["tilt"] != 1 || snap["zoom"] != 1 {
		t.Fatalf("clamped bottom = %v, want 1/1/1", snap)
	}
	// Default hands speed back to the buttons.
	speedPress(t, "speed-default")
	snap = moveSpeedSnapshot()
	if snap["pan"] != 10 || snap["tilt"] != 10 || snap["zoom"] != 5 || snap["override"] != false {
		t.Fatalf("after speed-default = %v, want 10/10/5, override off", snap)
	}
	// Fine toggles on and off — and speed-default must not clear it.
	speedPress(t, "fine-mode")
	if moveSpeedSnapshot()["fine"] != true {
		t.Fatal("fine-mode press did not turn fine mode on")
	}
	speedPress(t, "speed-default")
	if moveSpeedSnapshot()["fine"] != true {
		t.Fatal("speed-default cleared fine mode — it has its own toggle")
	}
	speedPress(t, "fine-mode")
	if moveSpeedSnapshot()["fine"] != false {
		t.Fatal("second fine-mode press did not turn fine mode off")
	}
}

// Fine mode and the deck speed must reach the move commands of
// EVERY camera driver, through the one doorway. Each driver's
// registry entry is swapped for a capture double in turn.
func TestFineAndDeckSpeedReachEveryDriver(t *testing.T) {
	resetMoveSpeed(t)
	for _, camType := range []string{"ptzoptics-http", "visca-ip", "visca-serial", "onvif"} {
		fake := withCaptureDriver(t, camType)
		cam := models.Camera{Type: camType, IP: "127.0.0.1"}
		move := &models.Action{Type: "move-left", PanSpeed: ip(18), TiltSpeed: ip(14)}
		zoom := &models.Action{Type: "zoom-in", Speed: ip(4)}

		// Launch state: the button's own speeds pass through untouched.
		runCameraAction(cam, move, "down", &actionCtx{})
		if c := fake.calls[0]; c.pan != 18 || c.tilt != 14 {
			t.Fatalf("%s: untouched move speeds = %d/%d, want the button's 18/14", camType, c.pan, c.tilt)
		}
		// Fine mode: pan/tilt become 2 — and zoom keeps its own speed.
		speedPress(t, "fine-mode")
		runCameraAction(cam, move, "down", &actionCtx{})
		if c := fake.calls[1]; c.pan != fineMoveSpeed || c.tilt != fineMoveSpeed {
			t.Fatalf("%s: fine move speeds = %d/%d, want %d/%d", camType, c.pan, c.tilt, fineMoveSpeed, fineMoveSpeed)
		}
		runCameraAction(cam, zoom, "down", &actionCtx{})
		if c := fake.calls[2]; c.speed != 4 {
			t.Fatalf("%s: fine mode changed the zoom speed to %d, want the button's 4", camType, c.speed)
		}
		speedPress(t, "fine-mode") // fine off
		// Deck speed (one step up from home: 11/11/6) replaces both.
		speedPress(t, "speed-up")
		runCameraAction(cam, move, "down", &actionCtx{})
		if c := fake.calls[3]; c.pan != 11 || c.tilt != 11 {
			t.Fatalf("%s: deck-speed move = %d/%d, want 11/11", camType, c.pan, c.tilt)
		}
		runCameraAction(cam, zoom, "down", &actionCtx{})
		if c := fake.calls[4]; c.speed != 6 {
			t.Fatalf("%s: deck-speed zoom = %d, want 6", camType, c.speed)
		}
		speedPress(t, "speed-default")
		// The stored button action was never mutated by any of this.
		if *move.PanSpeed != 18 || *move.TiltSpeed != 14 || *zoom.Speed != 4 {
			t.Fatalf("%s: stored action mutated: %+v / %+v", camType, move, zoom)
		}
	}
}

// Fine mode must not reach preset commands at all.
func TestFineModeLeavesPresetsAlone(t *testing.T) {
	resetMoveSpeed(t)
	fake := withCaptureDriver(t, "ptzoptics-http")
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	speedPress(t, "fine-mode")
	speedPress(t, "speed-up")
	res := runCameraAction(cam, &models.Action{Type: "preset-recall", Preset: ip(3)}, "down", &actionCtx{})
	if !res.OK {
		t.Fatalf("preset result = %+v", res)
	}
	if len(fake.calls) != 1 || fake.calls[0].typ != "preset-recall" {
		t.Fatalf("driver calls = %+v, want one untouched preset-recall", fake.calls)
	}
}

// Wire level, HTTP driver: fine mode changes the actual CGI query.
func TestFineModeHTTPWireQuery(t *testing.T) {
	resetMoveSpeed(t)
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer srv.Close()
	hostport := strings.TrimPrefix(srv.URL, "http://")
	ipPart, portPart, _ := strings.Cut(hostport, ":")
	port, err := strconv.Atoi(portPart)
	if err != nil {
		t.Fatal(err)
	}
	cam := models.Camera{Type: "ptzoptics-http", IP: ipPart, Port: port}
	a := &models.Action{Type: "move-up", PanSpeed: ip(19), TiltSpeed: ip(17)}

	runCameraAction(cam, a, "down", &actionCtx{})
	speedPress(t, "fine-mode")
	runCameraAction(cam, a, "down", &actionCtx{})
	runCameraAction(cam, a, "up", &actionCtx{})

	mu.Lock()
	defer mu.Unlock()
	want := []string{"ptzcmd&up&19&17", "ptzcmd&up&2&2", "ptzcmd&ptzstop"}
	if len(queries) != len(want) {
		t.Fatalf("queries = %v, want %v", queries, want)
	}
	for i := range want {
		if queries[i] != want[i] {
			t.Fatalf("query %d = %q, want %q (all: %v)", i, queries[i], want[i], queries)
		}
	}
}

// Wire level, VISCA over IP: fine mode changes the actual drive
// packet's speed bytes.
func TestFineModeViscaIPWirePacket(t *testing.T) {
	resetMoveSpeed(t)
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	cam := models.Camera{Type: "visca-ip", IP: "127.0.0.1", Port: port, Address: 1}
	a := &models.Action{Type: "move-up", PanSpeed: ip(18), TiltSpeed: ip(12)}

	speedPress(t, "fine-mode")
	res := runCameraAction(cam, a, "down", &actionCtx{})
	if !res.OK {
		t.Fatalf("fine move result = %+v", res)
	}
	buf := make([]byte, 64)
	_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := pc.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("missing drive packet: %v", err)
	}
	fineAction := &models.Action{Type: "move-up", PanSpeed: ip(fineMoveSpeed), TiltSpeed: ip(fineMoveSpeed)}
	if want := viscaPacket(cam, fineAction, "down"); string(buf[:n]) != string(want) {
		t.Fatalf("drive packet = %x, want fine-speed packet %x", buf[:n], want)
	}
}

// The dial engine opts out: its synthetic actions keep their own
// speeds even with fine mode on and a deck speed set.
func TestDialActionsKeepTheirOwnSpeeds(t *testing.T) {
	resetMoveSpeed(t)
	fake := withCaptureDriver(t, "visca-ip")
	cam := models.Camera{Type: "visca-ip", IP: "127.0.0.1", Address: 1}
	speedPress(t, "fine-mode")
	speedPress(t, "speed-up")
	a := &models.Action{Type: "move-right", PanSpeed: ip(9), TiltSpeed: ip(9)}
	runCameraAction(cam, a, "down", &actionCtx{keepSpeeds: true})
	if c := fake.calls[0]; c.pan != 9 || c.tilt != 9 {
		t.Fatalf("dial action speeds = %d/%d, want its own 9/9", c.pan, c.tilt)
	}
}

func shortenNudge(t *testing.T) {
	t.Helper()
	old := nudgeStepDuration
	nudgeStepDuration = 30 * time.Millisecond
	t.Cleanup(func() { nudgeStepDuration = old })
}

func TestNudgeStepDurationIs200ms(t *testing.T) {
	if nudgeStepDuration != 200*time.Millisecond {
		t.Fatalf("nudgeStepDuration = %v, want the spec's fixed 200ms", nudgeStepDuration)
	}
}

func TestNudgeActionSendsOneMoveThenOneStop(t *testing.T) {
	resetMoveSpeed(t)
	shortenNudge(t)
	fake := withCaptureDriver(t, "ptzoptics-http")
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	// Even with a fast deck speed set, a nudge drives at fine speed.
	speedPress(t, "speed-up")
	speedPress(t, "speed-up")
	a := &models.Action{Type: "nudge-left", PanSpeed: ip(22), TiltSpeed: ip(20)}

	start := time.Now()
	res := runCameraAction(cam, a, "down", &actionCtx{})
	elapsed := time.Since(start)
	if !res.OK || res.Skipped {
		t.Fatalf("nudge press result = %+v, want OK and not skipped", res)
	}
	if elapsed < 25*time.Millisecond {
		t.Fatalf("nudge returned after %v — the step wait did not happen", elapsed)
	}
	if got := fake.phases(); len(got) != 2 || got[0] != "down" || got[1] != "up" {
		t.Fatalf("driver phases = %v, want exactly [down up]", got)
	}
	if c := fake.calls[0]; c.typ != "move-left" || c.pan != fineMoveSpeed || c.tilt != fineMoveSpeed {
		t.Fatalf("nudge move = %+v, want move-left at fine speed %d", c, fineMoveSpeed)
	}
	// The release sends nothing: the step already stopped itself.
	res = runCameraAction(cam, a, "up", &actionCtx{})
	if !res.Skipped {
		t.Fatalf("nudge release = %+v, want Skipped", res)
	}
	if got := fake.phases(); len(got) != 2 {
		t.Fatalf("driver phases after release = %v, want still [down up]", got)
	}
	// And the stored action keeps its own type and speeds.
	if a.Type != "nudge-left" || *a.PanSpeed != 22 || *a.TiltSpeed != 20 {
		t.Fatalf("stored nudge action mutated: %+v", a)
	}
}

// The spec's hard case: the stop goes out even when the move
// itself errors — a timed-out move may still have reached the
// camera.
func TestNudgeStopSentWhenMoveErrors(t *testing.T) {
	resetMoveSpeed(t)
	shortenNudge(t)
	fake := withCaptureDriver(t, "ptzoptics-http")
	fake.failOn = "down"
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	res := runCameraAction(cam, &models.Action{Type: "nudge-up"}, "down", &actionCtx{})
	if res.OK {
		t.Fatalf("nudge with failing move = %+v, want the failure reported", res)
	}
	if got := fake.phases(); len(got) != 2 || got[0] != "down" || got[1] != "up" {
		t.Fatalf("driver phases = %v, want [down up] — the stop must follow a failed move", got)
	}
}

// A held move ends with a stop with the new state in play —
// including when fine mode is toggled BETWEEN the press and the
// release (the stop must not be swallowed by a state change).
func TestHeldMoveAlwaysEndsWithStop(t *testing.T) {
	resetMoveSpeed(t)
	fake := withCaptureDriver(t, "ptzoptics-http")
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	a := &models.Action{Type: "move-down", PanSpeed: ip(12), TiltSpeed: ip(12)}
	runCameraAction(cam, a, "down", &actionCtx{})
	speedPress(t, "fine-mode") // lands mid-hold
	runCameraAction(cam, a, "up", &actionCtx{})
	if got := fake.phases(); len(got) != 2 || got[0] != "down" || got[1] != "up" {
		t.Fatalf("driver phases = %v, want [down up]", got)
	}
}

// The speed state is runtime-only: it must never appear in a
// marshalled settings file.
func TestMoveSpeedStateIsNotPersisted(t *testing.T) {
	resetMoveSpeed(t)
	speedPress(t, "speed-up")
	speedPress(t, "fine-mode")
	blob, err := json.Marshal(models.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"moveSpeed", "fineMode", "deckSpeed"} {
		if strings.Contains(string(blob), key) {
			t.Fatalf("settings JSON contains %q — the speed state must stay runtime-only", key)
		}
	}
}

// Concurrency smoke test: speed buttons and held moves racing
// (deck goroutine vs web handlers) must not corrupt the state or
// the phase sequence. Meaningful under -race; harmless without.
func TestMoveSpeedConcurrentUse(t *testing.T) {
	resetMoveSpeed(t)
	fake := withCaptureDriver(t, "ptzoptics-http")
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				switch i % 4 {
				case 0:
					speedPress(t, "speed-up")
				case 1:
					speedPress(t, "fine-mode")
				case 2:
					a := &models.Action{Type: "move-up", PanSpeed: ip(8), TiltSpeed: ip(8)}
					runCameraAction(cam, a, "down", &actionCtx{})
					runCameraAction(cam, a, "up", &actionCtx{})
				case 3:
					_ = moveSpeedSnapshot()
				}
			}
		}(i)
	}
	wg.Wait()
	snap := moveSpeedSnapshot()
	if p := snap["pan"].(int); p < minPanSpeed || p > maxPanSpeed {
		t.Fatalf("pan speed escaped its clamp under concurrency: %d", p)
	}
	// Every move press was paired with its release.
	downs, ups := 0, 0
	for _, c := range fake.calls {
		if c.typ != "move-up" {
			continue
		}
		if c.phase == "down" {
			downs++
		} else {
			ups++
		}
	}
	if downs == 0 || downs != ups {
		t.Fatalf("move phases unbalanced: %d downs, %d ups", downs, ups)
	}
}
