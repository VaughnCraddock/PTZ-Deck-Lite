// numpad_test.go — Number Pad Mode tests (v2.5.0, NUMPAD-DESIGN.md).
// Everything here runs on Linux behind fakes: no real keyboard
// hook exists in these tests. The hook callback's decision is the
// pure numPadController.Decide, so testing it tests what the real
// callback does with every event class.
package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ptzdecklite/internal/database"
	"ptzdecklite/internal/models"
)

// ---------- the scan-code table ----------

func TestPadKeyTableMapping(t *testing.T) {
	if len(padKeys) != models.NumPadKeyCount {
		t.Fatalf("padKeys has %d entries, want %d", len(padKeys), models.NumPadKeyCount)
	}
	for i, k := range padKeys {
		if got := padKeyIndex(k.Scan, k.Extended); got != i {
			t.Errorf("padKeyIndex(%#x, %v) = %d, want %d (%s)", k.Scan, k.Extended, got, i, k.Name)
		}
	}
	// The table must cover exactly the 17 required keys, in grid order.
	wantNames := []string{"NumLock", "Divide", "Multiply", "Subtract",
		"Num7", "Num8", "Num9", "Add", "Num4", "Num5", "Num6",
		"Num1", "Num2", "Num3", "Enter", "Num0", "Decimal"}
	for i, n := range wantNames {
		if padKeys[i].Name != n {
			t.Errorf("padKeys[%d] = %s, want %s", i, padKeys[i].Name, n)
		}
	}
	// Required scan codes (NUMPAD-DESIGN.md section 1).
	wantScans := []uint16{0x45, 0x35, 0x37, 0x4A, 0x47, 0x48, 0x49, 0x4E,
		0x4B, 0x4C, 0x4D, 0x4F, 0x50, 0x51, 0x1C, 0x52, 0x53}
	for i, sc := range wantScans {
		if padKeys[i].Scan != sc {
			t.Errorf("padKeys[%d] (%s) scan = %#x, want %#x", i, padKeys[i].Name, padKeys[i].Scan, sc)
		}
	}
	// Grid sanity: every cell of the 4x5 grid is covered exactly
	// once when spans are expanded.
	var grid [5][4]int
	for _, k := range padKeys {
		if k.RowSpan < 1 || k.ColSpan < 1 {
			t.Fatalf("%s has a zero span", k.Name)
		}
		for r := k.Row; r < k.Row+k.RowSpan; r++ {
			for c := k.Col; c < k.Col+k.ColSpan; c++ {
				if r < 0 || r >= 5 || c < 0 || c >= 4 {
					t.Fatalf("%s span leaves the 4x5 grid at (%d,%d)", k.Name, r, c)
				}
				grid[r][c]++
				if grid[r][c] > 1 {
					t.Fatalf("grid cell (%d,%d) covered twice (at %s)", r, c, k.Name)
				}
			}
		}
	}
	for r := 0; r < 5; r++ {
		for c := 0; c < 4; c++ {
			if grid[r][c] != 1 {
				t.Fatalf("grid cell (%d,%d) covered %d times, want 1", r, c, grid[r][c])
			}
		}
	}
}

func TestPadKeyNavClusterSeparation(t *testing.T) {
	// The navigation cluster shares scan codes with the pad; the
	// extended flag is the ONLY thing separating them. Every one of
	// these must NOT resolve to a pad key.
	nav := []struct {
		name string
		scan uint16
	}{
		{"Home", 0x47}, {"Up", 0x48}, {"PgUp", 0x49},
		{"Left", 0x4B}, {"Right", 0x4D},
		{"End", 0x4F}, {"Down", 0x50}, {"PgDn", 0x51},
		{"Insert", 0x52}, {"Delete", 0x53},
	}
	for _, n := range nav {
		if got := padKeyIndex(n.scan, true); got >= 0 {
			t.Errorf("nav key %s (%#x extended) resolved to pad key %d (%s) — must not match",
				n.name, n.scan, got, padKeys[got].Name)
		}
	}
	// The two extended pad keys vs their main-keyboard twins.
	if got := padKeyIndex(0x1C, false); got >= 0 {
		t.Errorf("main Enter (0x1C, not extended) resolved to pad key %d — must not match", got)
	}
	if got := padKeyIndex(0x35, false); got >= 0 {
		t.Errorf("main / key (0x35, not extended) resolved to pad key %d — must not match", got)
	}
	// NumLock accepts either extended-flag value (keyboards differ;
	// no nav key uses 0x45, so this is unambiguous).
	iLock := 0 // NumLock is index 0 in grid order
	if got := padKeyIndex(0x45, false); got != iLock {
		t.Errorf("NumLock (0x45, not extended) = %d, want %d", got, iLock)
	}
	if got := padKeyIndex(0x45, true); got != iLock {
		t.Errorf("NumLock (0x45, extended) = %d, want %d", got, iLock)
	}
	// A scan code that is not on the pad at all.
	if got := padKeyIndex(0x39, false); got >= 0 { // spacebar
		t.Errorf("spacebar scan resolved to pad key %d — must not match", got)
	}
}

// ---------- the capture decision ----------

type dispatchLog struct {
	mu     sync.Mutex
	events []string
}

func (d *dispatchLog) dispatch(idx int, phase string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, padKeyName(idx)+":"+phase)
}
func (d *dispatchLog) snapshot() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.events...)
}

func assignedOnly(idxs ...int) func(int) bool {
	set := map[int]bool{}
	for _, i := range idxs {
		set[i] = true
	}
	return func(i int) bool { return set[i] }
}

func TestNumPadDecide(t *testing.T) {
	num7 := padKeys[4] // Num7
	ctl := newNumPadController(assignedOnly(4), func(int, string) {})
	ctl.SetEnabled(true)

	// Assigned pad key: press AND release are swallowed.
	for _, down := range []bool{true, false} {
		idx, swallow := ctl.Decide(rawKeyEvent{Scan: num7.Scan, Extended: num7.Extended, Down: down})
		if idx != 4 || !swallow {
			t.Errorf("assigned Num7 down=%v: Decide = (%d, %v), want (4, true)", down, idx, swallow)
		}
	}
	// Unassigned pad key: passes through completely.
	if idx, swallow := ctl.Decide(rawKeyEvent{Scan: 0x48, Down: true}); idx != 5 || swallow {
		t.Errorf("unassigned Num8: Decide = (%d, %v), want (5, false)", idx, swallow)
	}
	// Injected (synthetic) events are never captured, even for an
	// assigned key — no loops with macro software.
	if _, swallow := ctl.Decide(rawKeyEvent{Scan: num7.Scan, Down: true, Injected: true}); swallow {
		t.Error("injected Num7 event was swallowed — injected keys must pass through")
	}
	// Nav-cluster twin of an assigned key (Home = Num7's scan code
	// WITH the extended flag) is a different key: passes through.
	if idx, swallow := ctl.Decide(rawKeyEvent{Scan: 0x47, Extended: true, Down: true}); idx != -1 || swallow {
		t.Errorf("Home (0x47 extended): Decide = (%d, %v), want (-1, false)", idx, swallow)
	}
	// A non-pad key passes through.
	if idx, swallow := ctl.Decide(rawKeyEvent{Scan: 0x1E, Down: true}); idx != -1 || swallow {
		t.Errorf("letter A: Decide = (%d, %v), want (-1, false)", idx, swallow)
	}
	// NumLock state cannot change identity: Decide takes no VK at
	// all, so the same (scan, ext) decides the same way whether
	// Windows would have called the key NUMPAD7 or HOME. The
	// extended-flag cases above pin the nav side of that split.
}

func TestNumPadDecideModeOffCapturesNothing(t *testing.T) {
	ctl := newNumPadController(func(int) bool { return true }, func(int, string) {})
	// Never enabled: every event passes through, even an assigned
	// pad key's. Mode off must produce zero capture decisions.
	for _, ev := range []rawKeyEvent{
		{Scan: 0x47, Down: true},
		{Scan: 0x47, Down: false},
		{Scan: 0x1C, Extended: true, Down: true},
		{Scan: 0x45, Down: true},
	} {
		if _, swallow := ctl.Decide(ev); swallow {
			t.Errorf("mode off: Decide(%+v) swallowed — want pass-through", ev)
		}
	}
	// And after an on/off cycle it is off again.
	ctl.SetEnabled(true)
	ctl.SetEnabled(false)
	if _, swallow := ctl.Decide(rawKeyEvent{Scan: 0x47, Down: true}); swallow {
		t.Error("after disable: Decide swallowed — want pass-through")
	}
}

// ---------- the state machine ----------

func TestNumPadRepeatSuppressionAndHoldToMove(t *testing.T) {
	log := &dispatchLog{}
	ctl := newNumPadController(assignedOnly(7), log.dispatch) // Add key

	// A physical hold arrives as down + auto-repeat downs + up.
	// Exactly one down and one up may be dispatched: the down
	// starts the (momentary) move, the up stops it.
	ctl.processKey(7, true)
	ctl.processKey(7, true) // auto-repeat
	ctl.processKey(7, true) // auto-repeat
	if ctl.IsDown(7) != true {
		t.Fatal("key should be logically down during the hold")
	}
	ctl.processKey(7, false)
	ctl.processKey(7, false) // stray extra release: ignored
	got := log.snapshot()
	want := []string{"Add:down", "Add:up"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("dispatches = %v, want %v", got, want)
	}
	if ctl.AnyDown() {
		t.Error("no key should be down after the release")
	}
}

func TestNumPadDeadManReleaseAll(t *testing.T) {
	log := &dispatchLog{}
	ctl := newNumPadController(assignedOnly(4, 7), log.dispatch)
	ctl.processKey(4, true) // Num7 held (camera moving)
	ctl.processKey(7, true) // Add held too
	// Mode toggled off / shutdown with keys down: the ups MUST
	// fire, or the camera is left moving.
	ctl.ReleaseAll("test shutdown")
	got := log.snapshot()
	want := []string{"Num7:down", "Add:down", "Num7:up", "Add:up"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("dispatches = %v, want %v", got, want)
	}
	if ctl.AnyDown() {
		t.Error("keys still down after ReleaseAll")
	}
	// ReleaseAll with nothing down dispatches nothing.
	ctl.ReleaseAll("again")
	if n := len(log.snapshot()); n != len(want) {
		t.Errorf("second ReleaseAll dispatched more events: %d total, want %d", n, len(want))
	}
}

// ---------- the manager + fake platform ----------

type fakeNumPadPlatform struct {
	mu       sync.Mutex
	startErr error
	starts   int
	stops    int
	visible  bool
}

func (f *fakeNumPadPlatform) Start(ctl *numPadController) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts++
	return f.startErr
}
func (f *fakeNumPadPlatform) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	f.visible = false
}
func (f *fakeNumPadPlatform) SetAssistantVisible(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.visible = v
}
func (f *fakeNumPadPlatform) AssistantVisible() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.visible
}
func (f *fakeNumPadPlatform) RefreshAssistant() {}

func numPadSettingsWith(enabled bool, assignedIdx ...int) *models.Settings {
	s := models.DefaultSettings()
	s.NumPad.Enabled = enabled
	for _, i := range assignedIdx {
		s.NumPad.Keys[i] = &models.Button{Key: i, Label: "K", Action: &models.Action{Type: "move-right"}}
	}
	return s
}

func TestNumPadManagerLifecycleAndDeadMan(t *testing.T) {
	plat := &fakeNumPadPlatform{}
	log := &dispatchLog{}
	mgr := newNumPadManager(plat, log.dispatch)

	// Off: nothing starts.
	mgr.ApplySettings(numPadSettingsWith(false))
	if plat.starts != 0 {
		t.Fatalf("mode off started the platform %d times, want 0", plat.starts)
	}
	if st := mgr.Status(); st.Enabled || st.Active {
		t.Fatalf("status = %+v, want off/inactive", st)
	}

	// On: hook installs, status is honestly active.
	mgr.ApplySettings(numPadSettingsWith(true, 4))
	if plat.starts != 1 {
		t.Fatalf("mode on: platform starts = %d, want 1", plat.starts)
	}
	if st := mgr.Status(); !st.Enabled || !st.Active || st.Error != "" {
		t.Fatalf("status = %+v, want enabled+active, no error", st)
	}
	// Applying the same settings again must not reinstall.
	mgr.ApplySettings(numPadSettingsWith(true, 4))
	if plat.starts != 1 {
		t.Fatalf("re-applying on-settings reinstalled the hook (starts = %d)", plat.starts)
	}

	// Hold a key through the real queue, then toggle off: the
	// dead-man up must be dispatched before ApplySettings returns.
	mgr.ctl.EnqueueKey(4, true)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if got := log.snapshot(); len(got) == 1 && got[0] == "Num7:down" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("queued press was never dispatched; log = %v", log.snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
	mgr.ApplySettings(numPadSettingsWith(false))
	got := log.snapshot()
	if len(got) != 2 || got[1] != "Num7:up" {
		t.Fatalf("after toggle-off, dispatches = %v, want [Num7:down Num7:up]", got)
	}
	if plat.stops != 1 {
		t.Fatalf("toggle-off stopped the platform %d times, want 1", plat.stops)
	}
	if st := mgr.Status(); st.Enabled || st.Active {
		t.Fatalf("status after off = %+v, want off/inactive", st)
	}

	// Shutdown with a key down also fires the up.
	mgr.ApplySettings(numPadSettingsWith(true, 4))
	mgr.ctl.processKey(4, true)
	mgr.Shutdown()
	got = log.snapshot()
	if len(got) == 0 || got[len(got)-1] != "Num7:up" {
		t.Fatalf("after Shutdown, dispatches = %v, want last = Num7:up", got)
	}
}

func TestNumPadManagerHookFailureIsHonest(t *testing.T) {
	plat := &fakeNumPadPlatform{startErr: errNumPadUnsupported}
	mgr := newNumPadManager(plat, func(int, string) {})
	mgr.ApplySettings(numPadSettingsWith(true, 4))
	st := mgr.Status()
	if !st.Enabled {
		t.Error("status should still show the setting as enabled")
	}
	if st.Active {
		t.Error("status claims capture is active after a failed hook install — must be false")
	}
	if st.Error == "" {
		t.Error("status must carry the install failure text")
	}
	// And decisions are disarmed: nothing may be swallowed.
	if _, swallow := mgr.ctl.Decide(rawKeyEvent{Scan: 0x47, Down: true}); swallow {
		t.Error("controller still swallows after a failed install")
	}
}

// ---------- fix-pass regression probes (adversarial review) ----------

// gatedDispatch blocks inside its FIRST dispatch until the gate
// opens, simulating a slow camera command (the PTZOptics HTTP
// timeout is 2.5 s) stalling the dispatch goroutine.
type gatedDispatch struct {
	log     *dispatchLog
	gate    chan struct{}
	entered chan struct{}
	once    sync.Once
}

func newGatedDispatch() *gatedDispatch {
	return &gatedDispatch{log: &dispatchLog{}, gate: make(chan struct{}), entered: make(chan struct{})}
}

func (g *gatedDispatch) dispatch(idx int, phase string) {
	g.once.Do(func() { close(g.entered) })
	<-g.gate
	g.log.dispatch(idx, phase)
}

func waitForCond(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Probe A (reviewer): dispatcher stalled on the first dispatch, a
// held key floods auto-repeat presses, then the physical release
// arrives. In the first v2.5.0 build the repeats flooded the
// queue, the release was dropped, and the camera moved forever.
// Now: repeats are suppressed at enqueue, the release travels on
// the priority queue, and after the stall clears exactly
// [down, up] has been dispatched.
func TestNumPadProbeAReleaseSurvivesRepeatFlood(t *testing.T) {
	g := newGatedDispatch()
	ctl := newNumPadController(assignedOnly(7), g.dispatch) // Add
	ctl.StartLoop()
	defer ctl.StopLoop()

	if r := ctl.EnqueueKey(7, true); r != enqQueued {
		t.Fatalf("first press: enqueue = %v, want enqQueued", r)
	}
	<-g.entered // dispatcher is now stalled inside the first dispatch

	for i := 0; i < 300; i++ {
		if r := ctl.EnqueueKey(7, true); r != enqSuppressed {
			t.Fatalf("auto-repeat %d: enqueue = %v, want enqSuppressed (repeats must not consume queue space)", i, r)
		}
	}
	if n := len(ctl.queue) + len(ctl.prioQueue); n != 0 {
		t.Fatalf("queues hold %d ops after the repeat flood, want 0", n)
	}
	if r := ctl.EnqueueKey(7, false); r != enqQueued {
		t.Fatalf("physical release: enqueue = %v, want enqQueued (releases are undroppable)", r)
	}
	close(g.gate)
	waitForCond(t, "down+up dispatches", func() bool { return len(g.log.snapshot()) == 2 })
	got := g.log.snapshot()
	if got[0] != "Add:down" || got[1] != "Add:up" {
		t.Fatalf("dispatches = %v, want [Add:down Add:up]", got)
	}
	if ctl.IsDown(7) || ctl.AnyDown() {
		t.Error("key stuck logically down after its release was processed")
	}
	if d := ctl.DroppedEvents(); d != 0 {
		t.Errorf("DroppedEvents = %d, want 0 (nothing genuine was dropped)", d)
	}
}

// Probe B (reviewer): ReleaseAll while the dispatcher is stalled
// and presses are queued. The rescue op must not queue behind the
// press backlog: once the stall clears it runs BEFORE the queued
// presses, fires the owed ups, and voids the queued presses so
// they never dispatch. It still cannot return before its ups have
// actually been dispatched (ack semantics unchanged).
func TestNumPadProbeBReleaseAllPriority(t *testing.T) {
	g := newGatedDispatch()
	ctl := newNumPadController(assignedOnly(4, 5, 6), g.dispatch)
	ctl.StartLoop()
	defer ctl.StopLoop()

	ctl.EnqueueKey(4, true) // Num7: dispatched, stalls inside
	<-g.entered
	ctl.EnqueueKey(5, true) // Num8: queued behind the stall
	ctl.EnqueueKey(6, true) // Num9: queued behind the stall

	done := make(chan struct{})
	go func() { ctl.ReleaseAll("probe B"); close(done) }()
	select {
	case <-done:
		t.Fatal("ReleaseAll returned while the dispatcher was still stalled — its ups cannot have been dispatched")
	case <-time.After(150 * time.Millisecond):
	}
	close(g.gate)
	waitForCond(t, "ReleaseAll completion", func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	waitForCond(t, "queues drained", func() bool { return len(ctl.queue) == 0 && len(ctl.prioQueue) == 0 })
	got := g.log.snapshot()
	want := []string{"Num7:down", "Num7:up"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("dispatches = %v, want %v (queued presses voided by the rescue, never dispatched)", got, want)
	}
	if ctl.AnyDown() {
		t.Error("keys still down after ReleaseAll")
	}
}

// Drop visibility (finding 4): genuine press transitions that DO
// overflow the press queue are counted — and the count reaches
// the manager status the API serves.
func TestNumPadDroppedPressesAreCounted(t *testing.T) {
	g := newGatedDispatch()
	ctl := newNumPadController(func(int) bool { return true }, g.dispatch)
	ctl.StartLoop()
	defer ctl.StopLoop()

	ctl.EnqueueKey(4, true)
	<-g.entered // stalled: the press queue can now only grow
	// Cycle the key: each release goes to the priority queue and
	// each press to the press queue. 200 presses >> 128 capacity,
	// so genuine presses must drop — and every drop must count.
	for i := 0; i < 200; i++ {
		ctl.EnqueueKey(4, false)
		ctl.EnqueueKey(4, true)
	}
	if ctl.DroppedEvents() == 0 {
		t.Fatal("press queue overflowed but DroppedEvents is 0 — drops are silent")
	}
	close(g.gate)
	waitForCond(t, "queues drain after the stall", func() bool {
		return len(ctl.queue) == 0 && len(ctl.prioQueue) == 0
	})
	ctl.ReleaseAll("drop test cleanup")
	if ctl.AnyDown() {
		t.Error("key left down after cleanup ReleaseAll")
	}

	mgr := newNumPadManager(&fakeNumPadPlatform{}, func(int, string) {})
	mgr.ctl.noteDrop(4, true)
	if got := mgr.Status().DroppedEvents; got != 1 {
		t.Errorf("status DroppedEvents = %d, want 1", got)
	}
}

// Probe C (reviewer): concurrent ApplySettings must enter the
// platform Start exactly once, and a concurrent on/off mix must
// settle consistently with the final settings applied.
func TestNumPadProbeCConcurrentApplySettings(t *testing.T) {
	plat := &fakeNumPadPlatform{}
	mgr := newNumPadManager(plat, func(int, string) {})
	on := numPadSettingsWith(true, 4)
	off := numPadSettingsWith(false)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); mgr.ApplySettings(on) }()
	}
	wg.Wait()
	plat.mu.Lock()
	starts := plat.starts
	plat.mu.Unlock()
	if starts != 1 {
		t.Fatalf("8 concurrent ApplySettings(on): platform Start called %d times, want exactly 1", starts)
	}

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				mgr.ApplySettings(on)
			} else {
				mgr.ApplySettings(off)
			}
		}(i)
	}
	wg.Wait()
	mgr.ApplySettings(on) // settle ON
	if st := mgr.Status(); !st.Enabled || !st.Active {
		t.Fatalf("after settling on: status = %+v, want enabled+active", st)
	}
	mgr.ApplySettings(off) // settle OFF
	if st := mgr.Status(); st.Enabled || st.Active {
		t.Fatalf("after settling off: status = %+v, want off/inactive", st)
	}
}

// ---------- settings ----------

func TestNumPadV240SettingsLoadOffAndUnassigned(t *testing.T) {
	// A v2.4.0-shaped settings file: no "numPad" key at all.
	data := []byte(`{"port": 8088, "deckModel": "original", "brightness": 80,
		"camera": {"type": "ptzoptics-http"}, "buttons": []}`)
	s := store.Parse(data)
	if s.NumPad.Enabled {
		t.Error("v2.4.0 settings loaded with Number Pad Mode ON — absent must mean off")
	}
	if len(s.NumPad.Keys) != models.NumPadKeyCount {
		t.Fatalf("numPad.keys has %d entries, want %d", len(s.NumPad.Keys), models.NumPadKeyCount)
	}
	for i := 0; i < models.NumPadKeyCount; i++ {
		if s.NumPadAssigned(i) {
			t.Errorf("pad key %d (%s) is assigned on a v2.4.0 file — want all unassigned", i, padKeyName(i))
		}
	}
}

func TestNumPadAssignmentsRoundTrip(t *testing.T) {
	s := models.DefaultSettings()
	s.NumPad.Enabled = true
	preset := 3
	s.NumPad.Keys[4] = &models.Button{Key: 4, Label: "Lectern", Symbol: "7", Color: "#1f6feb",
		TextColor: "#ffffff", Image: "numpad-4.png", ImageData: "aGVsbG8=",
		Action: &models.Action{Type: "preset-recall", Preset: &preset}}
	s.NumPad.Keys[14] = &models.Button{Key: 14, Label: "Go", Action: &models.Action{Type: "move-right"}}

	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	back := store.Parse(raw)
	if !back.NumPad.Enabled {
		t.Error("enabled did not round-trip")
	}
	b := back.NumPad.Keys[4]
	if b == nil || b.Label != "Lectern" || b.Action == nil || b.Action.Type != "preset-recall" ||
		b.Action.PresetOr(0) != 3 || b.ImageData != "aGVsbG8=" {
		t.Errorf("Num7 assignment did not round-trip: %+v", b)
	}
	if !back.NumPadAssigned(4) || !back.NumPadAssigned(14) {
		t.Error("assigned keys lost in the round-trip")
	}
	if back.NumPadAssigned(0) || back.NumPadAssigned(16) {
		t.Error("unassigned keys became assigned in the round-trip")
	}

	// File-level round-trip through the real save/load helpers.
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := database.WriteAtomic(path, raw); err != nil {
		t.Fatal(err)
	}
	fromFile := store.LoadFile(path)
	if !fromFile.NumPad.Enabled || !fromFile.NumPadAssigned(4) {
		t.Error("file round-trip lost the pad assignments")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestNumPadMigrateNormalises(t *testing.T) {
	// Short array padded, entries' Key forced to the grid index,
	// a label-only button (action "none") stays unassigned.
	np := models.MigrateNumPad(models.NumPadSettings{Enabled: true, Keys: []*models.Button{
		{Key: 99, Label: "X", Action: &models.Action{Type: "none"}},
		nil,
		{Key: -3, Label: "Y", Action: &models.Action{Type: "home"}},
	}})
	if len(np.Keys) != models.NumPadKeyCount {
		t.Fatalf("migrated keys = %d, want %d", len(np.Keys), models.NumPadKeyCount)
	}
	if np.Keys[0].Key != 0 || np.Keys[2].Key != 2 {
		t.Errorf("entry Key fields not normalised: %d, %d", np.Keys[0].Key, np.Keys[2].Key)
	}
	s := models.DefaultSettings()
	s.NumPad = np
	if s.NumPadAssigned(0) {
		t.Error("a \"none\" action must count as unassigned")
	}
	if !s.NumPadAssigned(2) {
		t.Error("a real action must count as assigned")
	}
	// Long arrays truncate.
	long := make([]*models.Button, 25)
	np2 := models.MigrateNumPad(models.NumPadSettings{Keys: long})
	if len(np2.Keys) != models.NumPadKeyCount {
		t.Errorf("long array migrated to %d keys, want %d", len(np2.Keys), models.NumPadKeyCount)
	}
}
