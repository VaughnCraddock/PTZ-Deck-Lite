package services

// dials_test.go — tests for v2.3.0 Stream Deck + support: dial
// report parsing (fixtures built from the Node library's documented
// format — see DIALS-DESIGN.md), turn-rate -> speed mapping,
// dead-man stop timing, podium pulse emulation + speed-arg variant,
// LCD strip packets, the no-defaults rules for dials AND gestures
// (Vaughn, 2026-12-13), and hostile touch input.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

func TestLiveDialAssignment(t *testing.T) {
	start := models.DefaultSettings()
	start.Camera.Password = "keep-me"
	defer swapSettings(t, start)()
	h := routes()

	for _, edit := range []struct{ control, action string }{
		{"2", "zoom"}, {"0", "tilt"}, {"tap", "press-dial"},
	} {
		rec := postJSON(h, "/api/dials/"+edit.control, `{"action":"`+edit.action+`"}`, nil)
		if rec.Code != 200 {
			t.Fatalf("%s assignment: %d %s", edit.control, rec.Code, rec.Body.String())
		}
	}
	check := func(s *models.Settings) {
		t.Helper()
		if s.DialFunction(2) != "zoom" || s.DialFunction(0) != "tilt" || s.Strip.Tap != "press-dial" ||
			s.Camera.Password != "keep-me" || s.DeckModel != start.DeckModel {
			t.Fatal("expected dial and strip edits to persist independently of the editor model and camera")
		}
	}
	check(settings)
	for _, invalid := range []string{"4", "swipeLeft"} {
		if rec := postJSON(h, "/api/dials/"+invalid, `{"action":"press-dial"}`, nil); rec.Code != 400 {
			t.Fatalf("invalid assignment to %q returned %d", invalid, rec.Code)
		}
	}
	// A second editor saves its older form after the live dial edit.
	raw, _ := json.Marshal(start)
	var form map[string]json.RawMessage
	if err := json.Unmarshal(raw, &form); err != nil {
		t.Fatal(err)
	}
	delete(form, "dials")
	delete(form, "strip")
	raw, _ = json.Marshal(form)
	if rec := postJSON(h, "/api/settings", string(raw), nil); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	check(settings)
	check(store.LoadFile(store.Path))

	store.Path = filepath.Join(store.Path, "cannot-write-here")
	if rec := postJSON(h, "/api/dials/2", `{"action":"unused"}`, nil); rec.Code != 500 {
		t.Fatalf("expected failed persistence to return 500, got %d", rec.Code)
	}
	check(settings)
}

// ---------- parsing fixtures ----------

func rotateReport(deltas ...int8) []byte {
	rep := make([]byte, 64)
	rep[0] = 0x01
	rep[1] = 0x03
	rep[4] = 0x01
	for i, d := range deltas {
		rep[5+i] = byte(d)
	}
	return rep
}

func pressReport(states ...bool) []byte {
	rep := make([]byte, 64)
	rep[0] = 0x01
	rep[1] = 0x03
	rep[4] = 0x00
	for i, s := range states {
		if s {
			rep[5+i] = 1
		}
	}
	return rep
}

func lcdReport(sub byte, x, y, x2, y2 uint16) []byte {
	rep := make([]byte, 64)
	rep[0] = 0x01
	rep[1] = 0x02
	rep[4] = sub
	binary.LittleEndian.PutUint16(rep[6:], x)
	binary.LittleEndian.PutUint16(rep[8:], y)
	binary.LittleEndian.PutUint16(rep[10:], x2)
	binary.LittleEndian.PutUint16(rep[12:], y2)
	return rep
}

func TestParseDialRotateFixtures(t *testing.T) {
	evs := parseDialReport(rotateReport(2, -3, 0, 1))
	if len(evs) != 3 {
		t.Fatalf("expected 3 rotate events, got %d: %+v", len(evs), evs)
	}
	want := []dialEvent{
		{Kind: dialEvRotate, Dial: 0, Delta: 2},
		{Kind: dialEvRotate, Dial: 1, Delta: -3},
		{Kind: dialEvRotate, Dial: 3, Delta: 1},
	}
	for i, w := range want {
		if evs[i] != w {
			t.Errorf("event %d = %+v, want %+v", i, evs[i], w)
		}
	}
	// A full-speed negative spin is -128..127 territory: int8 must survive.
	evs = parseDialReport(rotateReport(-128, 127, 0, 0))
	if len(evs) != 2 || evs[0].Delta != -128 || evs[1].Delta != 127 {
		t.Errorf("int8 extremes mangled: %+v", evs)
	}
}

func TestParseDialPressFixtures(t *testing.T) {
	evs := parseDialReport(pressReport(true, false, true, false))
	if len(evs) != 4 {
		t.Fatalf("press report must yield one event per dial, got %d", len(evs))
	}
	for i, e := range evs {
		if e.Kind != dialEvPress || e.Dial != i {
			t.Errorf("event %d = %+v", i, e)
		}
	}
	if !evs[0].Pressed || evs[1].Pressed || !evs[2].Pressed || evs[3].Pressed {
		t.Errorf("press states wrong: %+v", evs)
	}
}

func TestParseLCDTouchFixtures(t *testing.T) {
	evs := parseDialReport(lcdReport(1, 300, 50, 0, 0))
	if len(evs) != 1 || evs[0].Kind != dialEvLCDShort || evs[0].X != 300 || evs[0].Y != 50 {
		t.Errorf("short press parsed wrong: %+v", evs)
	}
	evs = parseDialReport(lcdReport(2, 10, 99, 0, 0))
	if len(evs) != 1 || evs[0].Kind != dialEvLCDLong || evs[0].X != 10 || evs[0].Y != 99 {
		t.Errorf("long press parsed wrong: %+v", evs)
	}
	evs = parseDialReport(lcdReport(3, 100, 40, 700, 60))
	if len(evs) != 1 || evs[0].Kind != dialEvLCDSwipe || evs[0].X != 100 || evs[0].X2 != 700 || evs[0].Y2 != 60 {
		t.Errorf("swipe parsed wrong: %+v", evs)
	}
}

func TestParseMalformedReportsNeverPanic(t *testing.T) {
	bad := [][]byte{
		nil,
		{},
		{0x01},
		{0x02, 0x03, 0x00, 0x00, 0x01},       // wrong report ID
		{0x01, 0x03},                         // encoder, truncated before sub-type
		{0x01, 0x03, 0, 0, 0x01, 0x05},       // rotate, truncated deltas
		{0x01, 0x03, 0, 0, 0x00, 0x01},       // press, truncated states
		{0x01, 0x03, 0, 0, 0x7f, 1, 1, 1, 1}, // unknown encoder sub-type
		{0x01, 0x02, 0, 0, 0x01, 0x00},       // LCD, truncated position
		lcdReport(3, 1, 2, 3, 4)[:10],        // swipe truncated before end position
		{0x01, 0x02, 0, 0, 0x09, 0, 0, 0, 0, 0, 0, 0, 0, 0}, // unknown LCD sub-type
		{0x01, 0xff, 1, 2, 3, 4, 5, 6, 7, 8},                // unknown input type
		{0x01, 0x00, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1},          // button report: not dial business
	}
	for i, rep := range bad {
		if evs := parseDialReport(rep); len(evs) != 0 {
			t.Errorf("case %d: expected no events, got %+v", i, evs)
		}
	}
	// Garbage of every length 0..20 with dial-ish headers.
	for n := 0; n <= 20; n++ {
		rep := make([]byte, n)
		for j := range rep {
			rep[j] = byte(0xa5 + j)
		}
		if n >= 2 {
			rep[0], rep[1] = 0x01, 0x03
		}
		_ = parseDialReport(rep) // must simply not panic
	}
}

// ---------- speed mapping ----------

func TestDialSpeedMappingClamps(t *testing.T) {
	cases := []struct {
		fn      string
		rate    float64
		fine    bool
		wantMin int
		wantMax int
	}{
		{models.DialPan, 0, false, 1, 1},
		{models.DialPan, 30, false, 24, 24},
		{models.DialPan, 1000, false, 24, 24}, // absurd rate clamps, never exceeds VISCA max
		{models.DialPan, -5, false, 1, 1},
		{models.DialTilt, 30, false, 20, 20},
		{models.DialTilt, 1000, false, 20, 20},
		{models.DialZoom, 30, false, 7, 7},
		{models.DialZoom, 1000, false, 7, 7},
		{models.DialZoom, 0, false, 0, 0},
		{models.DialPan, 30, true, 4, 4}, // fine caps
		{models.DialTilt, 30, true, 4, 4},
		{models.DialZoom, 30, true, 2, 2},
	}
	for _, c := range cases {
		speed, _ := dialSpeedFor(c.fn, c.rate, c.fine)
		if speed < c.wantMin || speed > c.wantMax {
			t.Errorf("dialSpeedFor(%s, %v, fine=%v) = %d, want within [%d,%d]", c.fn, c.rate, c.fine, speed, c.wantMin, c.wantMax)
		}
	}
	// Podium: intensity 0..1, speed-arg 1..255, fine caps at 25%.
	_, inten := dialSpeedFor(models.DialPodium, 1000, false)
	if inten != 1.0 {
		t.Errorf("podium full rate intensity = %v, want 1", inten)
	}
	sp, inten := dialSpeedFor(models.DialPodium, 30, true)
	if inten != 0.25 || sp != 64 {
		t.Errorf("podium fine = speed %d intensity %v, want 64 / 0.25", sp, inten)
	}
	// Monotonic: faster turn never means slower speed.
	prev := 0
	for rate := 0.0; rate <= 30; rate += 1 {
		s, _ := dialSpeedFor(models.DialPan, rate, false)
		if s < prev {
			t.Fatalf("pan mapping not monotonic at rate %v", rate)
		}
		prev = s
	}
}

// ---------- engine harness ----------

type camCall struct {
	typ, phase string
	speed      int
}

type dialHarness struct {
	now      time.Time
	cam      []camCall
	serial   []string
	dials    []models.DialConfig
	gestures models.StripGestures
	dev      models.SerialDevice
	strips   int
	eng      *dialEngine
	// Failure injection (B1 regression tests): when non-nil and
	// returning true, the corresponding fake reports a failure.
	camFail    func(a *models.Action, phase string) bool
	serialFail func(text string) bool
}

func newDialHarness() *dialHarness {
	h := &dialHarness{
		now:      time.Unix(1_700_000_000, 0),
		dials:    models.UnassignedDials(),
		gestures: models.StripDefaults(),
		dev:      models.SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600},
	}
	h.eng = newDialEngine(
		func() time.Time { return h.now },
		func(a *models.Action, phase string) ActionResult {
			sp := a.PanOr(0)
			if a.Type == "zoom-in" || a.Type == "zoom-out" {
				sp = a.SpeedOr(0)
			}
			h.cam = append(h.cam, camCall{typ: a.Type, phase: phase, speed: sp})
			if h.camFail != nil && h.camFail(a, phase) {
				return ActionResult{OK: false, Error: "injected camera failure"}
			}
			return ActionResult{OK: true}
		},
		func(text string) error {
			h.serial = append(h.serial, text)
			if h.serialFail != nil && h.serialFail(text) {
				return errors.New("injected serial failure")
			}
			return nil
		},
		func() (models.SerialDevice, []models.DialConfig, models.StripGestures) {
			return h.dev, h.dials, h.gestures
		},
		func() { h.strips++ },
	)
	return h
}

func (h *dialHarness) assign(dial int, fn string) { h.dials[dial].Function = fn }
func (h *dialHarness) rotate(dial, delta int) {
	h.eng.handleEvent(dialEvent{Kind: dialEvRotate, Dial: dial, Delta: delta})
}
func (h *dialHarness) press(dial int, pressed bool) {
	h.eng.handleEvent(dialEvent{Kind: dialEvPress, Dial: dial, Pressed: pressed})
}
func (h *dialHarness) dialActive(dial int) bool {
	h.eng.mu.Lock()
	defer h.eng.mu.Unlock()
	return h.eng.states[dial].active
}

func (h *dialHarness) camPhases() []string {
	var out []string
	for _, c := range h.cam {
		out = append(out, c.typ+"/"+c.phase)
	}
	return out
}

// ---------- dead-man stop ----------

func TestDialDeadManStop(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan)
	t0 := h.now
	h.rotate(0, 1)
	if len(h.cam) != 1 || h.cam[0].typ != "move-right" || h.cam[0].phase != "down" {
		t.Fatalf("rotate should start a pan-right move, got %+v", h.cam)
	}
	h.eng.Tick(t0.Add(299 * time.Millisecond))
	if len(h.cam) != 1 {
		t.Fatalf("dead-man fired early: %+v", h.cam)
	}
	h.eng.Tick(t0.Add(301 * time.Millisecond))
	if len(h.cam) != 2 || h.cam[1].phase != "up" {
		t.Fatalf("dead-man should dispatch exactly one stop, got %+v", h.cam)
	}
	h.eng.Tick(t0.Add(2 * time.Second))
	if len(h.cam) != 2 {
		t.Fatalf("stop must not repeat: %+v", h.cam)
	}
}

func TestDialDirectionReverseAndPressStop(t *testing.T) {
	h := newDialHarness()
	h.assign(1, models.DialTilt)
	h.rotate(1, 2) // clockwise = up
	h.now = h.now.Add(50 * time.Millisecond)
	h.rotate(1, -2) // reverse = down, re-dispatched at once
	got := h.camPhases()
	if len(got) != 2 || got[0] != "move-up/down" || got[1] != "move-down/down" {
		t.Fatalf("reverse handling wrong: %v", got)
	}
	// Press: stop + fine toggle. Release does nothing. Second press toggles back.
	h.press(1, true)
	if len(h.cam) != 3 || h.cam[2].phase != "up" {
		t.Fatalf("press should stop the move: %+v", h.cam)
	}
	if !h.eng.fineSnapshot()[1] {
		t.Fatal("press should toggle fine mode on")
	}
	h.press(1, false)
	h.press(1, true)
	if h.eng.fineSnapshot()[1] {
		t.Fatal("second press should toggle fine mode off")
	}
}

// ---------- no-defaults: dials ----------

func TestUnassignedDialProducesNoCommands(t *testing.T) {
	h := newDialHarness() // all dials unassigned
	for d := 0; d < models.DialCount; d++ {
		h.rotate(d, 5)
		h.rotate(d, -5)
		h.press(d, true)
		h.press(d, false)
	}
	h.eng.Tick(h.now.Add(10 * time.Second))
	h.eng.StopAll("test")
	if len(h.cam) != 0 {
		t.Errorf("unassigned dials sent camera commands: %+v", h.cam)
	}
	if len(h.serial) != 0 {
		t.Errorf("unassigned dials sent serial commands: %v", h.serial)
	}
	if f := h.eng.fineSnapshot(); f != [models.DialCount]bool{} {
		t.Errorf("unassigned dial press changed fine state: %v", f)
	}
}

func TestFreshSettingsHaveAllDialsAndGesturesUnassigned(t *testing.T) {
	s := models.DefaultSettings()
	for _, d := range s.Dials {
		if d.Function != models.DialUnused {
			t.Errorf("fresh dial %d = %q, want unused (no defaults — Vaughn 2026-12-13)", d.Index, d.Function)
		}
	}
	if s.Strip != models.StripDefaults() {
		t.Errorf("fresh strip gestures = %+v, want all unused", s.Strip)
	}
	// A v2.2.0-shaped file: no dials key, no strip key at all.
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	v22 := `{"port":8088,"deckModel":"original","brightness":80,` +
		`"camera":{"type":"visca-ip","name":"Main Camera","ip":"172.16.1.250","port":52381,"address":1},` +
		`"serialDevice":{"name":"Mic Stand (Arduino)","comPort":"COM3","baud":9600},` +
		`"switcher":{"enabled":false,"transport":"ethernet","address":"","port":9910,"name":""},"buttons":[]}`
	if err := os.WriteFile(path, []byte(v22), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PTZ_SETTINGS", path)
	s2 := store.Load()
	if len(s2.Dials) != models.DialCount {
		t.Fatalf("v2.2.0 file loaded %d dials, want %d", len(s2.Dials), models.DialCount)
	}
	for _, d := range s2.Dials {
		if d.Function != models.DialUnused {
			t.Errorf("v2.2.0 migration assigned dial %d = %q — must stay unassigned", d.Index, d.Function)
		}
	}
	if s2.Strip != models.StripDefaults() {
		t.Errorf("v2.2.0 migration assigned gestures: %+v", s2.Strip)
	}
	if s2.SerialDevice.SpeedArg {
		t.Error("v2.2.0 file without speedArg must load as plain FWD/REV/STOP firmware")
	}
}

func TestDialAndGestureAssignmentsPersistRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	t.Setenv("PTZ_SETTINGS", path)
	s := models.DefaultSettings()
	s.Dials = []models.DialConfig{
		{Index: 0, Function: models.DialPan},
		{Index: 1, Function: models.DialUnused},
		{Index: 2, Function: models.DialZoom},
		{Index: 3, Function: models.DialPodium},
	}
	s.Strip = models.StripGestures{Tap: models.StripPressDial, LongPress: models.StripStopAll, SwipeLeft: models.StripFineAll, SwipeRight: models.StripUnused}
	s.SerialDevice.SpeedArg = true
	store.Path = path
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	s2 := store.Load()
	for i, want := range s.Dials {
		if s2.Dials[i] != want {
			t.Errorf("dial %d round-trip = %+v, want %+v", i, s2.Dials[i], want)
		}
	}
	if s2.Strip != s.Strip {
		t.Errorf("strip gestures round-trip = %+v, want %+v", s2.Strip, s.Strip)
	}
	if !s2.SerialDevice.SpeedArg {
		t.Error("speedArg did not persist")
	}
}

func TestMigrateDialsAndGesturesCoerceBadValues(t *testing.T) {
	out := models.MigrateDials([]models.DialConfig{
		{Index: 0, Function: "pan"}, {Index: 1, Function: "explode"},
		{Index: 2, Function: ""}, {Index: 3, Function: "podium"},
		{Index: 4, Function: "zoom"}, // extra entry dropped
	})
	if len(out) != 4 || out[0].Function != models.DialPan || out[1].Function != models.DialUnused ||
		out[2].Function != models.DialUnused || out[3].Function != models.DialPodium {
		t.Errorf("migrateDials = %+v", out)
	}
	g := models.MigrateStripGestures(models.StripGestures{
		Tap: models.StripFineAll, LongPress: "launch-missiles",
		SwipeLeft: models.StripPressDial, SwipeRight: models.StripStopAll,
	})
	if g.Tap != models.StripUnused || g.LongPress != models.StripUnused || g.SwipeLeft != models.StripUnused || g.SwipeRight != models.StripStopAll {
		t.Errorf("migrateStripGestures = %+v", g)
	}
}

// ---------- podium ----------

func TestPodiumPulseEmulationSequence(t *testing.T) {
	h := newDialHarness()
	h.assign(3, models.DialPodium) // SpeedArg=false: pulse emulation
	t0 := h.now
	h.rotate(3, 1) // first event: rate 1/150ms -> intensity ~0.22
	h.eng.Tick(t0)
	if len(h.serial) != 1 || h.serial[0] != "FWD" {
		t.Fatalf("first tick should start the motor with FWD, got %v", h.serial)
	}
	// On-time = 0.222*200ms ~= 44ms; by +50ms the tick must STOP it.
	h.eng.Tick(t0.Add(50 * time.Millisecond))
	if len(h.serial) != 2 || h.serial[1] != "STOP" {
		t.Fatalf("pulse off should send STOP, got %v", h.serial)
	}
	// Keep turning (keeps the dead-man away); period ends at +200ms.
	h.now = t0.Add(100 * time.Millisecond)
	h.rotate(3, 1) // rate 10/s -> intensity 1/3, on-time 66ms
	h.eng.Tick(t0.Add(150 * time.Millisecond))
	if len(h.serial) != 2 {
		t.Fatalf("motor restarted before its off-period ended: %v", h.serial)
	}
	h.eng.Tick(t0.Add(201 * time.Millisecond))
	if len(h.serial) != 3 || h.serial[2] != "FWD" {
		t.Fatalf("next pulse should send FWD, got %v", h.serial)
	}
	h.eng.Tick(t0.Add(280 * time.Millisecond)) // past 201+66ms on-time
	if len(h.serial) != 4 || h.serial[3] != "STOP" {
		t.Fatalf("second pulse should end with STOP, got %v", h.serial)
	}
	// Turning stops: dead-man after last rotate (+100ms) + 300ms.
	// Motor is already off, so NO further serial traffic at all.
	h.eng.Tick(t0.Add(2 * time.Second))
	if len(h.serial) != 4 {
		t.Fatalf("serial traffic after stop: %v", h.serial)
	}
}

func TestPodiumSpeedArgVariantAndDeadMan(t *testing.T) {
	h := newDialHarness()
	h.assign(3, models.DialPodium)
	h.dev.SpeedArg = true
	t0 := h.now
	h.rotate(3, 3) // rate 3/150ms = 20/s -> speed round(255*20/30) = 170
	if len(h.serial) != 1 || h.serial[0] != "FWD 170" {
		t.Fatalf("speed-arg firmware should get 'FWD 170', got %v", h.serial)
	}
	h.now = t0.Add(50 * time.Millisecond)
	h.rotate(3, -1) // reverse: STOP first, then REV at its speed
	if len(h.serial) != 3 || h.serial[1] != "STOP" || h.serial[2] != "REV 170" {
		t.Fatalf("reversal should STOP then REV, got %v", h.serial)
	}
	// Dead-man: no rotate for 300ms -> STOP, motor never left running.
	h.eng.Tick(t0.Add(400 * time.Millisecond))
	if len(h.serial) != 4 || h.serial[3] != "STOP" {
		t.Fatalf("dead-man should STOP the stand, got %v", h.serial)
	}
}

func TestPodiumStopAllWhileRunning(t *testing.T) {
	h := newDialHarness()
	h.assign(3, models.DialPodium)
	h.dev.SpeedArg = true
	h.rotate(3, 2)
	h.eng.StopAll("test shutdown")
	if len(h.serial) != 2 || h.serial[1] != "STOP" {
		t.Fatalf("StopAll must STOP a running stand, got %v", h.serial)
	}
}

// ---------- strip rendering + packets ----------

func TestStripPacketsCarryDecodableJPEG(t *testing.T) {
	s := models.DefaultSettings()
	s.Dials[0].Function = models.DialPan
	img := renderStripImage(s, [models.DialCount]bool{true, false, false, false})
	if img.Bounds().Dx() != 800 || img.Bounds().Dy() != 100 {
		t.Fatalf("strip image is %v, want 800x100", img.Bounds())
	}
	pkts := lcdStripPackets(img)
	if len(pkts) == 0 {
		t.Fatal("no strip packets")
	}
	var payload []byte
	for i, pkt := range pkts {
		if len(pkt) != 1024 {
			t.Fatalf("packet %d is %d bytes, want 1024", i, len(pkt))
		}
		if pkt[0] != 0x02 || pkt[1] != 0x0c {
			t.Fatalf("packet %d header bytes = %02x %02x, want 02 0c", i, pkt[0], pkt[1])
		}
		if x := binary.LittleEndian.Uint16(pkt[2:]); x != 0 {
			t.Errorf("packet %d x = %d, want 0", i, x)
		}
		if w := binary.LittleEndian.Uint16(pkt[6:]); w != 800 {
			t.Errorf("packet %d width = %d, want 800", i, w)
		}
		if hh := binary.LittleEndian.Uint16(pkt[8:]); hh != 100 {
			t.Errorf("packet %d height = %d, want 100", i, hh)
		}
		if part := binary.LittleEndian.Uint16(pkt[11:]); int(part) != i {
			t.Errorf("packet %d part field = %d", i, part)
		}
		isLast := pkt[10] == 1
		if isLast != (i == len(pkts)-1) {
			t.Errorf("packet %d isLast = %v", i, isLast)
		}
		bodyLen := int(binary.LittleEndian.Uint16(pkt[13:]))
		payload = append(payload, pkt[16:16+bodyLen]...)
	}
	dec, err := jpeg.Decode(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("reassembled strip payload is not a decodable JPEG: %v", err)
	}
	if dec.Bounds().Dx() != 800 || dec.Bounds().Dy() != 100 {
		t.Fatalf("decoded strip is %v, want 800x100", dec.Bounds())
	}
}

func TestStripSegmentLabels(t *testing.T) {
	if got := stripSegmentLabel(models.DialUnused); got != "Not set" {
		t.Errorf("unassigned label = %q, want 'Not set'", got)
	}
	for fn, want := range map[string]string{models.DialPan: "PAN", models.DialTilt: "TILT", models.DialZoom: "ZOOM", models.DialPodium: "PODIUM", "bogus": "Not set"} {
		if got := stripSegmentLabel(fn); got != want {
			t.Errorf("label(%q) = %q, want %q", fn, got, want)
		}
	}
	if seg := stripSegmentFor(0, 0); seg != 0 {
		t.Errorf("segment(0,0) = %d", seg)
	}
	if seg := stripSegmentFor(799, 99); seg != 3 {
		t.Errorf("segment(799,99) = %d", seg)
	}
	for _, p := range [][2]int{{-1, 50}, {800, 50}, {400, -1}, {400, 100}, {65535, 65535}} {
		if seg := stripSegmentFor(p[0], p[1]); seg != -1 {
			t.Errorf("segment(%d,%d) = %d, want -1 (no-op)", p[0], p[1], seg)
		}
	}
}

// ---------- gestures ----------

func TestUnassignedGestureProducesNoCommands(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan) // dial assigned; gestures are NOT
	h.rotate(0, 2)              // camera moving — even so, unassigned gestures must not fire
	before := len(h.cam)
	for _, ev := range []dialEvent{
		{Kind: dialEvLCDShort, X: 100, Y: 50},
		{Kind: dialEvLCDLong, X: 100, Y: 50},
		{Kind: dialEvLCDSwipe, X: 100, Y: 50, X2: 700, Y2: 50},
		{Kind: dialEvLCDSwipe, X: 700, Y: 50, X2: 100, Y2: 50},
	} {
		h.eng.handleEvent(ev)
	}
	if len(h.cam) != before || len(h.serial) != 0 {
		t.Errorf("unassigned gestures sent commands: cam=%+v serial=%v", h.cam, h.serial)
	}
	if f := h.eng.fineSnapshot(); f != [models.DialCount]bool{} {
		t.Errorf("unassigned gestures changed fine state: %v", f)
	}
}

func TestAssignedGestureTapStopAllFires(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan)
	h.gestures.Tap = models.StripStopAll
	h.rotate(0, 2)
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDShort, X: 650, Y: 10})
	if len(h.cam) != 2 || h.cam[1].phase != "up" {
		t.Fatalf("assigned tap (stop-all) should stop the move, cam=%+v", h.cam)
	}
}

func TestAssignedGesturePressDialAndUnassignedSegment(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan)
	h.gestures.Tap = models.StripPressDial
	h.rotate(0, 2)
	// Tap over segment 4 (dial 4, unassigned): a no-op — dial 1 keeps moving.
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDShort, X: 700, Y: 50})
	if len(h.cam) != 1 {
		t.Fatalf("tap on unassigned segment fired something: %+v", h.cam)
	}
	// Tap over segment 1: acts like pressing dial 1 (stop + fine).
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDShort, X: 100, Y: 50})
	if len(h.cam) != 2 || h.cam[1].phase != "up" {
		t.Fatalf("press-dial tap should stop dial 1: %+v", h.cam)
	}
	if !h.eng.fineSnapshot()[0] {
		t.Fatal("press-dial tap should toggle dial 1 fine mode")
	}
}

func TestAssignedGestureSwipeFineAllAndGuards(t *testing.T) {
	h := newDialHarness()
	h.gestures.SwipeRight = models.StripFineAll
	h.gestures.Tap = models.StripStopAll
	h.assign(0, models.DialPan)
	h.rotate(0, 2)
	// Out-of-range tap coordinates: no stop, despite the assignment.
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDShort, X: 5000, Y: 50})
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDShort, X: -1, Y: 50})
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDShort, X: 100, Y: 100})
	if len(h.cam) != 1 {
		t.Fatalf("out-of-range tap fired a stop: %+v", h.cam)
	}
	// Too-short swipe: no direction, no action.
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDSwipe, X: 100, Y: 50, X2: 130, Y2: 50})
	if f := h.eng.fineSnapshot(); f != [models.DialCount]bool{} {
		t.Fatalf("short swipe toggled fine: %v", f)
	}
	// Real swipe right: fine toggles on all dials + strip refresh.
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDSwipe, X: 100, Y: 50, X2: 600, Y2: 50})
	f := h.eng.fineSnapshot()
	for i, v := range f {
		if !v {
			t.Errorf("swipe fine-all: dial %d fine still off", i+1)
		}
	}
	if h.strips != 1 {
		t.Errorf("fine-all should refresh the strip once, got %d", h.strips)
	}
	// Swipe with an out-of-range end point: no-op.
	h.eng.handleEvent(dialEvent{Kind: dialEvLCDSwipe, X: 100, Y: 50, X2: 9000, Y2: 50})
	if h.strips != 1 {
		t.Errorf("out-of-range swipe fired: strips=%d", h.strips)
	}
}

// ---------- deck report routing ----------

func TestDeckRoutesDialReportsAndIgnoresThemAsKeys(t *testing.T) {
	d := &deckT{hw: models.HwModels[0x0084], keyStates: make([]bool, 8)}
	rep := rotateReport(3, 0, 0, 0)
	rep[4+3] = 1 // would look like key 3 held if misread as a button report
	d.handleReport(rep)
	for k, held := range d.keyStates {
		if held {
			t.Fatalf("encoder report was misread as key %d held", k)
		}
	}
	// A genuine button report still registers.
	btn := make([]byte, 64)
	btn[0] = 0x01
	btn[1] = 0x00
	btn[4+2] = 1
	d.handleReport(btn)
	if !d.keyStates[2] {
		t.Fatal("button report no longer registers key 2")
	}
}

// ---------- B2 regression: Gen 1 key 0 ----------

// Gen 1-protocol models (Original 0x0060, Mini 0x0063/0x0090/0x00b3)
// have NO input-type byte: rep[1] IS key 0's state (KeyDataStart 1).
// The v2.3.0 input-type branch must not run for them.
func TestDeckGen1Key0RegistersAndHeldKey0DoesNotBlockOthers(t *testing.T) {
	for _, pid := range []uint16{0x0060, 0x0063, 0x0090, 0x00b3} {
		hw := models.HwModels[pid]
		d := &deckT{hw: hw, keyStates: make([]bool, hw.KeyCount)}
		// Press key 0 only: rep[1] = 1 is key 0's state, not a type.
		rep := make([]byte, 64)
		rep[0] = 0x01
		rep[1] = 1
		d.handleReport(rep)
		if !d.keyStates[0] {
			t.Fatalf("pid %#04x (%s): key 0 press did not register", pid, hw.Name)
		}
		// Key 0 held while key 1 changes: the other key must process.
		rep[2] = 1
		d.handleReport(rep)
		if !d.keyStates[0] || !d.keyStates[1] {
			t.Fatalf("pid %#04x (%s): held key 0 blocked key 1, states=%v", pid, hw.Name, d.keyStates)
		}
		// Release key 0, key 1 still held.
		rep[1] = 0
		d.handleReport(rep)
		if d.keyStates[0] || !d.keyStates[1] {
			t.Fatalf("pid %#04x (%s): key 0 release wrong, states=%v", pid, hw.Name, d.keyStates)
		}
	}
}

// ---------- B1 regression: dead-man stop on failed re-dispatch ----------

func TestDialFailedRedispatchAttemptsStopForPreviousMove(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan)
	h.rotate(0, 1) // move-right starts
	if len(h.cam) != 1 || h.cam[0].typ != "move-right" || h.cam[0].phase != "down" {
		t.Fatalf("initial move wrong: %+v", h.cam)
	}
	// Re-dispatch (direction reversal) starts failing; stops work.
	h.camFail = func(a *models.Action, phase string) bool {
		return phase == "down" && a.Type == "move-left"
	}
	h.now = h.now.Add(50 * time.Millisecond)
	h.rotate(0, -1)
	got := h.camPhases()
	want := []string{"move-right/down", "move-left/down", "move-right/up"}
	if len(got) != len(want) {
		t.Fatalf("failed re-dispatch must attempt a stop for the previous move, got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call %d = %s, want %s (all: %v)", i, got[i], want[i], got)
		}
	}
	// The stop succeeded, so the dial is cleared: no further stops
	// from the dead-man tick or StopAll.
	if h.dialActive(0) {
		t.Fatal("dial should be inactive after the recovery stop succeeded")
	}
	h.eng.Tick(h.now.Add(2 * time.Second))
	h.eng.StopAll("test")
	if len(h.cam) != 3 {
		t.Fatalf("extra stop dispatched after recovery: %+v", h.cam)
	}
}

func TestDialFailedRedispatchAndFailedStopKeepsDialStoppable(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan)
	h.rotate(0, 1)
	stopFails := true
	h.camFail = func(a *models.Action, phase string) bool {
		if phase == "down" {
			return a.Type == "move-left"
		}
		return stopFails // phase "up": stops fail while the flag is set
	}
	h.now = h.now.Add(50 * time.Millisecond)
	h.rotate(0, -1) // reversal re-dispatch fails; recovery stop fails too
	ups := 0
	for _, c := range h.cam {
		if c.phase == "up" {
			ups++
		}
	}
	if ups != 1 {
		t.Fatalf("expected exactly one recovery stop attempt, cam=%+v", h.cam)
	}
	// The dial must NOT be stranded: it stays active so a later
	// dead-man tick can still stop the still-running move.
	if !h.dialActive(0) {
		t.Fatal("dial was cleared even though its stop failed — the camera would run forever")
	}
	stopFails = false
	h.eng.Tick(h.now.Add(301 * time.Millisecond)) // dead-man retry
	ups = 0
	for _, c := range h.cam {
		if c.phase == "up" {
			ups++
		}
	}
	if ups != 2 {
		t.Fatalf("dead-man tick should retry the stop, cam=%+v", h.cam)
	}
	if h.dialActive(0) {
		t.Fatal("dial should be inactive after the dead-man stop")
	}
}

func TestPodiumSpeedArgFailedRedispatchAttemptsStop(t *testing.T) {
	h := newDialHarness()
	h.assign(3, models.DialPodium)
	h.dev.SpeedArg = true
	h.rotate(3, 3) // FWD 170
	if len(h.serial) != 1 || h.serial[0] != "FWD 170" {
		t.Fatalf("initial speed-arg move wrong: %v", h.serial)
	}
	// Same direction, big speed change: re-dispatch fails.
	h.serialFail = func(text string) bool { return text == "FWD 255" }
	h.now = h.now.Add(50 * time.Millisecond)
	h.rotate(3, 3) // rate caps at full -> FWD 255, which fails
	want := []string{"FWD 170", "FWD 255", "STOP"}
	if len(h.serial) != len(want) {
		t.Fatalf("failed podium re-dispatch must attempt STOP, got %v want %v", h.serial, want)
	}
	for i := range want {
		if h.serial[i] != want[i] {
			t.Fatalf("serial %d = %q, want %q (all: %v)", i, h.serial[i], want[i], h.serial)
		}
	}
	if h.dialActive(3) {
		t.Fatal("dial should be inactive after the recovery STOP succeeded")
	}
	h.eng.StopAll("test")
	if len(h.serial) != 3 {
		t.Fatalf("extra serial traffic after recovery: %v", h.serial)
	}
}

func TestPodiumSpeedArgFailedStopKeepsDialStoppable(t *testing.T) {
	h := newDialHarness()
	h.assign(3, models.DialPodium)
	h.dev.SpeedArg = true
	h.rotate(3, 3) // FWD 170
	stopFails := true
	h.serialFail = func(text string) bool {
		return text == "FWD 255" || (text == "STOP" && stopFails)
	}
	h.now = h.now.Add(50 * time.Millisecond)
	h.rotate(3, 3) // FWD 255 fails; recovery STOP fails too
	if len(h.serial) != 3 || h.serial[2] != "STOP" {
		t.Fatalf("expected a STOP attempt after the failed re-dispatch, got %v", h.serial)
	}
	if !h.dialActive(3) {
		t.Fatal("dial was cleared even though STOP failed — the stand would run forever")
	}
	stopFails = false
	h.eng.StopAll("test") // must still be able to stop it
	if len(h.serial) != 4 || h.serial[3] != "STOP" {
		t.Fatalf("StopAll should retry STOP for the stranded dial, got %v", h.serial)
	}
}

func TestDialFirstMoveFailureStaysInactive(t *testing.T) {
	h := newDialHarness()
	h.assign(0, models.DialPan)
	h.camFail = func(a *models.Action, phase string) bool { return phase == "down" }
	h.rotate(0, 1) // never starts: no stop is owed, dial stays inactive
	if h.dialActive(0) {
		t.Fatal("first-ever failed move should leave the dial inactive")
	}
	for _, c := range h.cam {
		if c.phase == "up" {
			t.Fatalf("no stop should be sent for a move that never started: %+v", h.cam)
		}
	}
}

// ---------- N2 regression: per-axis clamps in the dial mapping ----------

func TestDialActionHTTPPerAxisClamps(t *testing.T) {
	// Pan at full VISCA speed 24: the HTTP query carries pan AND
	// tilt speeds; tilt must clamp to its own 1..20 range.
	a := dialActionFor(models.DialPan, 1, 24)
	if got := a.PanOr(0); got != 24 {
		t.Errorf("pan action PanSpeed = %d, want 24", got)
	}
	if got := a.TiltOr(0); got != 20 {
		t.Errorf("pan action TiltSpeed = %d, want 20 (tilt range 1..20)", got)
	}
	if q := httpQueries(a)["down"]; q != "right&24&20" {
		t.Errorf("HTTP pan query = %q, want right&24&20", q)
	}
	// A tilt action built with an over-range speed clamps tilt to
	// 20 while pan keeps its own 1..24 range.
	a = dialActionFor(models.DialTilt, 1, 24)
	if q := httpQueries(a)["down"]; q != "up&24&20" {
		t.Errorf("HTTP tilt query = %q, want up&24&20", q)
	}
	// In-range speeds pass through unchanged on both axes.
	a = dialActionFor(models.DialPan, -1, 7)
	if q := httpQueries(a)["down"]; q != "left&7&7" {
		t.Errorf("HTTP pan query = %q, want left&7&7", q)
	}
	a = dialActionFor(models.DialTilt, -1, 20)
	if q := httpQueries(a)["down"]; q != "down&20&20" {
		t.Errorf("HTTP tilt query = %q, want down&20&20", q)
	}
}
