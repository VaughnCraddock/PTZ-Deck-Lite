// numpad.go — Number Pad Mode (v2.5.0, NUMPAD-DESIGN.md): the
// number pad of a full-size keyboard becomes a control surface.
//
// This file is the platform-free half: the scan-code key table, the
// capture decision, the per-key state machine (auto-repeat
// suppression + dead-man release), the dispatch that mirrors
// handleKey, and the manager that owns the hook lifecycle and
// reports capture status honestly. The Windows half (WH_KEYBOARD_LL
// hook + the assistant window) is numpad_windows.go; other
// platforms get the stub in numpad_other.go, whose Start reports
// the mode unavailable — so nothing anywhere claims capture that
// is not happening.
//
// Safety model, same as the dials: a PTZ camera keeps moving until
// told to stop, so every path that ends capture — mode toggled
// off, hook stopped, settings saved over the assignments, app
// shutdown, single-instance handoff — first fires the "up"
// dispatch for every pad key that is logically down.
package services

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ptzdecklite/internal/models"
)

// ---------- the pad key table (NUMPAD-DESIGN.md section 1) ----------

// padKeyDef identifies one physical number-pad key by its scan
// code + extended flag — NOT by virtual-key code, so identity is
// independent of NumLock state. Row/Col/RowSpan/ColSpan describe
// the physical grid (4 columns x 5 rows) shared by the editor grid
// and the assistant window.
type padKeyDef struct {
	Name     string // stable name used in logs ("Num7", "Enter", ...)
	Short    string // short display label ("7", "Enter", "Num Lock")
	Scan     uint16
	Extended bool
	// AnyExt is true only for NumLock: some keyboards report it
	// with the extended flag set. No navigation-cluster key uses
	// scan 0x45, so accepting either flag value is unambiguous.
	AnyExt   bool
	Row, Col int
	RowSpan  int
	ColSpan  int
}

// padKeys lists the 17 pad keys in physical grid order (left to
// right, top to bottom; Add and Enter appear once, at their
// top-left cell). Index in this slice = the key's index everywhere
// (settings numPad.keys, editor grid, assistant window).
var padKeys = []padKeyDef{
	{Name: "NumLock", Short: "Num Lock", Scan: 0x45, AnyExt: true, Row: 0, Col: 0, RowSpan: 1, ColSpan: 1},
	{Name: "Divide", Short: "/", Scan: 0x35, Extended: true, Row: 0, Col: 1, RowSpan: 1, ColSpan: 1},
	{Name: "Multiply", Short: "*", Scan: 0x37, Row: 0, Col: 2, RowSpan: 1, ColSpan: 1},
	{Name: "Subtract", Short: "-", Scan: 0x4A, Row: 0, Col: 3, RowSpan: 1, ColSpan: 1},
	{Name: "Num7", Short: "7", Scan: 0x47, Row: 1, Col: 0, RowSpan: 1, ColSpan: 1},
	{Name: "Num8", Short: "8", Scan: 0x48, Row: 1, Col: 1, RowSpan: 1, ColSpan: 1},
	{Name: "Num9", Short: "9", Scan: 0x49, Row: 1, Col: 2, RowSpan: 1, ColSpan: 1},
	{Name: "Add", Short: "+", Scan: 0x4E, Row: 1, Col: 3, RowSpan: 2, ColSpan: 1},
	{Name: "Num4", Short: "4", Scan: 0x4B, Row: 2, Col: 0, RowSpan: 1, ColSpan: 1},
	{Name: "Num5", Short: "5", Scan: 0x4C, Row: 2, Col: 1, RowSpan: 1, ColSpan: 1},
	{Name: "Num6", Short: "6", Scan: 0x4D, Row: 2, Col: 2, RowSpan: 1, ColSpan: 1},
	{Name: "Num1", Short: "1", Scan: 0x4F, Row: 3, Col: 0, RowSpan: 1, ColSpan: 1},
	{Name: "Num2", Short: "2", Scan: 0x50, Row: 3, Col: 1, RowSpan: 1, ColSpan: 1},
	{Name: "Num3", Short: "3", Scan: 0x51, Row: 3, Col: 2, RowSpan: 1, ColSpan: 1},
	{Name: "Enter", Short: "Enter", Scan: 0x1C, Extended: true, Row: 3, Col: 3, RowSpan: 2, ColSpan: 1},
	{Name: "Num0", Short: "0", Scan: 0x52, Row: 4, Col: 0, RowSpan: 1, ColSpan: 2},
	{Name: "Decimal", Short: ".", Scan: 0x53, Row: 4, Col: 2, RowSpan: 1, ColSpan: 1},
}

// padKeyIndex maps a (scan code, extended flag) pair to a pad key
// index, or -1 when the pair is not a pad key. The extended flag is
// what separates the pad from the navigation cluster that shares
// its scan codes: Home is (0x47, extended) and must NOT match
// NumPad7 (0x47, not extended); the main Enter is (0x1C, not
// extended) and must NOT match pad Enter (0x1C, extended). Pure;
// unit-tested over the whole table and the collisions.
func padKeyIndex(scan uint16, extended bool) int {
	for i, k := range padKeys {
		if k.Scan != scan {
			continue
		}
		if k.AnyExt || k.Extended == extended {
			return i
		}
	}
	return -1
}

// padKeyName is the log/display name for a pad index ("?" when out
// of range — indices come from the table, but never trust one).
func padKeyName(idx int) string {
	if idx < 0 || idx >= len(padKeys) {
		return "?"
	}
	return padKeys[idx].Name
}

// ---------- raw key events + the capture decision ----------

// rawKeyEvent is one key event as the platform hook reports it,
// already reduced to the fields the decision needs. There is
// deliberately NO virtual-key code here: identity comes from the
// scan code + extended flag only, so NumLock state cannot change
// which key an event names.
type rawKeyEvent struct {
	Scan     uint16
	Extended bool
	Down     bool
	Injected bool // LLKHF_INJECTED: synthetic input — never captured
}

// numPadController is the capture state machine. The platform hook
// calls Decide (fast, no I/O) for every key event and, when Decide
// says swallow, EnqueueKey. EnqueueKey gates on the key's
// effective state synchronously (auto-repeat and stray releases
// consume no queue space), presses queue on the press queue, and
// releases travel on a priority queue the single dispatch
// goroutine drains first. Per-key sequence numbers keep a release
// from ever being processed before its own press (it is deferred
// until the press lands) and let a releaseAll void anything still
// queued — so a release can never be lost behind a press backlog,
// which is the failure the v2.5.0 fix pass exists to close.
type numPadController struct {
	assigned func(idx int) bool
	dispatch func(idx int, phase string)
	// onState, when set, is told about every logical press/release
	// (the assistant window's highlight). Called from the dispatch
	// goroutine, after the dispatch.
	onState func(idx int, down bool)

	enabled atomic.Bool

	// mu guards the whole key-state block below. down is the
	// DISPATCHED state (what the camera has been told); effDown is
	// the EFFECTIVE state including transitions still queued. The
	// enqueue path gates on effDown synchronously, so auto-repeat
	// presses and stray releases never consume queue space at all
	// (fix pass, reviewer Probe A: repeat suppression used to live
	// only in processKey, behind a 128-deep queue a held key could
	// flood at ~30 repeats/sec; a slow dispatch then stalled the
	// queue and the physical release was dropped, leaving a camera
	// moving forever).
	mu        sync.Mutex
	down      [models.NumPadKeyCount]bool
	effDown   [models.NumPadKeyCount]bool
	effSeq    [models.NumPadKeyCount]int // last enqueued per-key sequence
	procSeq   [models.NumPadKeyCount]int // last processed per-key sequence
	voidSeq   [models.NumPadKeyCount]int // sequences <= this were voided (releaseAll / dropped press)
	pendingUp [models.NumPadKeyCount]*numPadOp

	queue     chan numPadOp // presses (and any transition that may wait)
	prioQueue chan numPadOp // releases + releaseAll ops — undroppable, drained first
	loopMu    sync.Mutex
	loopRun   bool
	loopStop  chan struct{}
	loopDone  chan struct{}

	droppedEv   atomic.Int64
	dropLogMu   sync.Mutex
	lastDropLog time.Time
}

type numPadOp struct {
	idx        int
	down       bool
	seq        int // per-key sequence, assigned at enqueue time
	releaseAll bool
	reason     string
	ack        chan struct{} // closed when a releaseAll op has been processed
}

func newNumPadController(assigned func(idx int) bool, dispatch func(idx int, phase string)) *numPadController {
	return &numPadController{
		assigned:  assigned,
		dispatch:  dispatch,
		queue:     make(chan numPadOp, 128),
		prioQueue: make(chan numPadOp, 64),
	}
}

// SetEnabled arms/disarms capture decisions. The manager arms the
// controller only while the platform hook is actually installed,
// so Decide can never claim capture that is not happening.
func (c *numPadController) SetEnabled(on bool) { c.enabled.Store(on) }

// Decide is the pure capture decision the hook callback uses
// (NUMPAD-DESIGN.md section 2): it returns the pad index and
// whether the event must be swallowed. Pass-through (swallow =
// false) for: mode off, injected (synthetic) events, non-pad keys,
// and unassigned pad keys. Assigned pad keys swallow BOTH their
// press and their release, so no digit/nav keystroke leaks into
// the focused application.
func (c *numPadController) Decide(ev rawKeyEvent) (idx int, swallow bool) {
	if !c.enabled.Load() || ev.Injected {
		return -1, false
	}
	idx = padKeyIndex(ev.Scan, ev.Extended)
	if idx < 0 {
		return -1, false
	}
	if c.assigned == nil || !c.assigned(idx) {
		return idx, false
	}
	return idx, true
}

// numPadEnqueueResult is what happened to one swallowed event at
// enqueue time.
type numPadEnqueueResult int

const (
	enqQueued numPadEnqueueResult = iota
	// enqSuppressed: the event was not a state transition (an
	// auto-repeat press of a key already down, or a release of a
	// key not down). It is swallowed by the hook exactly the same,
	// but consumes NO queue space — this is what keeps a held key
	// from flooding the queue and starving its own release.
	enqSuppressed
	// enqDropped: a genuine press transition found the press queue
	// full. Only presses can drop; releases never do (below).
	enqDropped
)

// EnqueueKey hands one swallowed event to the dispatch goroutine.
// It never blocks (the hook callback must return fast).
//
// The transition gate is the effDown check under c.mu: an event
// that does not change the key's effective state is suppressed on
// the spot. A genuine PRESS goes to the press queue; if that is
// full (a pathological flood of genuine transitions across many
// keys while a dispatch is stalled), the press is dropped, the
// effective state is reverted (so the next repeat retries, and the
// eventual release is suppressed as stray), and the drop is
// counted and logged — see noteDrop.
//
// A genuine RELEASE is UNDROPPABLE: it travels on the priority
// queue, which the dispatch loop always drains before the press
// queue. Pending releases are bounded (at most one per key — the
// effDown gate sees to that — plus releaseAll ops), so the
// priority send cannot fill in practice; if it ever did, a
// goroutine completes the send in the background rather than the
// hook callback blocking or the release being lost.
func (c *numPadController) EnqueueKey(idx int, down bool) numPadEnqueueResult {
	if idx < 0 || idx >= models.NumPadKeyCount {
		return enqSuppressed
	}
	c.mu.Lock()
	if c.effDown[idx] == down {
		c.mu.Unlock()
		return enqSuppressed
	}
	c.effDown[idx] = down
	c.effSeq[idx]++
	op := numPadOp{idx: idx, down: down, seq: c.effSeq[idx]}
	c.mu.Unlock()
	if down {
		select {
		case c.queue <- op:
			return enqQueued
		default:
			c.mu.Lock()
			c.effDown[idx] = false
			if op.seq > c.voidSeq[idx] {
				c.voidSeq[idx] = op.seq
			}
			c.mu.Unlock()
			c.noteDrop(idx, down)
			return enqDropped
		}
	}
	select {
	case c.prioQueue <- op:
	default:
		go func() { c.prioQueue <- op }()
	}
	return enqQueued
}

// noteDrop counts a dropped press and surfaces it: a line in the
// activity log (throttled to one per 5 s, carrying the running
// total) and the DroppedEvents counter, which the status API
// reports (numPadStatus.DroppedEvents). A drop must never be
// silent — the v2.5.0 first build counted drops into a counter
// nothing read.
func (c *numPadController) noteDrop(idx int, down bool) {
	total := c.droppedEv.Add(1)
	c.dropLogMu.Lock()
	quiet := time.Since(c.lastDropLog) < 5*time.Second
	if !quiet {
		c.lastDropLog = time.Now()
	}
	c.dropLogMu.Unlock()
	if !quiet {
		phase := "down"
		if !down {
			phase = "up"
		}
		logf("[numpad] WARNING: dropped a %s press for %s — the dispatch queue was full (%d drop(s) so far)", phase, padKeyName(idx), total)
	}
}

// DroppedEvents reports how many genuine press transitions were
// dropped on a full press queue. Surfaced in /api/status (the
// numPad block) and the activity log — see noteDrop.
func (c *numPadController) DroppedEvents() int64 { return c.droppedEv.Load() }

// StartLoop launches the dispatch goroutine. Idempotent.
func (c *numPadController) StartLoop() {
	c.loopMu.Lock()
	defer c.loopMu.Unlock()
	if c.loopRun {
		return
	}
	c.loopRun = true
	c.loopStop = make(chan struct{})
	c.loopDone = make(chan struct{})
	stop, done := c.loopStop, c.loopDone
	go func() {
		defer close(done)
		for {
			// The priority queue (releases + releaseAll ops) is
			// always drained before the press queue: a release
			// must never wait behind a backlog of presses.
			select {
			case op := <-c.prioQueue:
				c.processOp(op)
				continue
			default:
			}
			select {
			case op := <-c.prioQueue:
				c.processOp(op)
			case op := <-c.queue:
				c.processOp(op)
			case <-stop:
				return
			}
		}
	}()
}

// StopLoop stops the dispatch goroutine. The queue channel is
// never closed (a late send must never panic); the loop exits via
// its stop channel. Callers ReleaseAll first if keys may be down
// (Shutdown and the mode-off path do).
func (c *numPadController) StopLoop() {
	c.loopMu.Lock()
	if !c.loopRun {
		c.loopMu.Unlock()
		return
	}
	c.loopRun = false
	stop, done := c.loopStop, c.loopDone
	c.loopMu.Unlock()
	close(stop)
	<-done
}

func (c *numPadController) loopRunning() bool {
	c.loopMu.Lock()
	defer c.loopMu.Unlock()
	return c.loopRun
}

// processOp runs one queued op on the dispatch goroutine. The
// per-key sequence bookkeeping lives here (processKey itself stays
// the simple state machine):
//
//   - An op whose sequence was voided (by a releaseAll, or by its
//     own press having been dropped at enqueue) is skipped.
//   - A RELEASE that arrives before its own press has been
//     processed — possible because releases travel on the priority
//     queue and can overtake a press still waiting in the press
//     queue — is DEFERRED, never dispatched early and never lost:
//     it runs immediately after its press is processed. Per-key
//     order is therefore always press-then-release, however the
//     two queues interleave.
//   - A deferred release left over from an older press cycle
//     (its press was voided) is discarded when a newer press for
//     the same key is processed — firing it would stop the new
//     press's move with a stale release.
func (c *numPadController) processOp(op numPadOp) {
	if op.releaseAll {
		c.processReleaseAll(op.reason)
		if op.ack != nil {
			close(op.ack)
		}
		return
	}
	idx := op.idx
	c.mu.Lock()
	if op.seq <= c.voidSeq[idx] {
		if op.seq > c.procSeq[idx] {
			c.procSeq[idx] = op.seq
		}
		c.mu.Unlock()
		return
	}
	if !op.down && c.procSeq[idx] != op.seq-1 {
		// Release ahead of its press: defer it.
		opCopy := op
		c.pendingUp[idx] = &opCopy
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	c.processKey(idx, op.down)

	c.mu.Lock()
	c.procSeq[idx] = op.seq
	var deferred *numPadOp
	if op.down {
		if pu := c.pendingUp[idx]; pu != nil {
			c.pendingUp[idx] = nil
			if pu.seq == op.seq+1 {
				deferred = pu
			}
			// else: stale deferred release from a voided cycle —
			// discarded, as documented above.
		}
	}
	c.mu.Unlock()
	if deferred != nil {
		c.processOp(*deferred)
	}
}

// processKey is the press/release state machine: a press of a key
// that is not logically down dispatches "down"; a press of a key
// already down is keyboard auto-repeat and is ignored (the hook
// still swallowed it); a release of a down key dispatches "up"; a
// release of a key that is not down is ignored.
func (c *numPadController) processKey(idx int, down bool) {
	if idx < 0 || idx >= models.NumPadKeyCount {
		return
	}
	c.mu.Lock()
	if down {
		if c.down[idx] {
			c.mu.Unlock()
			return // auto-repeat
		}
		c.down[idx] = true
	} else {
		if !c.down[idx] {
			c.mu.Unlock()
			return // release without a tracked press
		}
		c.down[idx] = false
	}
	disp, notify := c.dispatch, c.onState
	c.mu.Unlock()
	phase := "up"
	if down {
		phase = "down"
	}
	if disp != nil {
		disp(idx, phase)
	}
	if notify != nil {
		notify(idx, down)
	}
}

// processReleaseAll fires the "up" dispatch for every logically
// down key and clears the state — the dead-man release. It runs on
// the dispatch goroutine (via ReleaseAll, on the priority queue),
// and it also VOIDS every still-queued transition: a press that
// was enqueued before the rescue but not yet dispatched is
// cancelled (its op is skipped when the loop reaches it), deferred
// releases are discarded, and the effective state resets — so
// after a releaseAll, nothing queued earlier can start a camera
// moving again. (A genuinely new press after the rescue carries a
// higher sequence and dispatches normally.)
func (c *numPadController) processReleaseAll(reason string) []int {
	c.mu.Lock()
	var released []int
	for i := 0; i < models.NumPadKeyCount; i++ {
		if c.down[i] {
			c.down[i] = false
			released = append(released, i)
		}
		c.voidSeq[i] = c.effSeq[i]
		if c.effSeq[i] > c.procSeq[i] {
			c.procSeq[i] = c.effSeq[i]
		}
		c.effDown[i] = false
		c.pendingUp[i] = nil
	}
	disp, notify := c.dispatch, c.onState
	c.mu.Unlock()
	if len(released) > 0 {
		logf("[numpad] Releasing %d held pad key(s) — %s", len(released), reason)
	}
	for _, i := range released {
		if disp != nil {
			disp(i, "up")
		}
		if notify != nil {
			notify(i, false)
		}
	}
	return released
}

// ReleaseAll fires the dead-man "up" dispatches for every held pad
// key. When the dispatch loop is running, the release op travels
// on the PRIORITY queue (fix pass, reviewer Probe B: it used to
// queue behind a press queue that could be full of auto-repeat
// junk, on a blocking send) and ReleaseAll waits until it has been
// processed, so on return nothing is left logically down and every
// owed "up" has been dispatched. The wait is bounded by the one
// dispatch that may be in flight when the op lands — the priority
// queue is drained before any further press is dispatched. When
// the loop is not running (mode never started, or tests driving
// processKey directly), it processes inline.
func (c *numPadController) ReleaseAll(reason string) {
	// Hold loopMu across the check + send so StopLoop cannot stop
	// the loop between them (which would strand the op in the
	// queue and its ack would never close). The loop keeps
	// draining while we send, so the send cannot deadlock:
	// pending priority ops are bounded (one release per key, plus
	// releaseAll ops whose callers are themselves waiting).
	c.loopMu.Lock()
	if c.loopRun {
		ack := make(chan struct{})
		c.prioQueue <- numPadOp{releaseAll: true, reason: reason, ack: ack}
		c.loopMu.Unlock()
		<-ack
		return
	}
	c.loopMu.Unlock()
	c.processReleaseAll(reason)
}

// IsDown reports the logical state of one pad key (the assistant
// window's highlight and the editor preview use it).
func (c *numPadController) IsDown(idx int) bool {
	if idx < 0 || idx >= models.NumPadKeyCount {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.down[idx]
}

// AnyDown reports whether any pad key is logically down.
func (c *numPadController) AnyDown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.down {
		if d {
			return true
		}
	}
	return false
}

// ---------- dispatch: the same doorway as deck buttons ----------

// handleNumPadKey dispatches one pad key press/release end-to-end,
// mirroring handleKey (server.go): it builds the same actionCtx and
// calls runCameraAction with the pad key's stored action, so every
// driver, nudge pulses, ATEM/window/serial actions all behave for
// a pad key exactly as for a deck button. Source is "numpad".
func handleNumPadKey(idx int, phase string) ActionResult {
	stateMu.Lock()
	s := settings
	cam, device, switcher := s.Camera, s.SerialDevice, s.Switcher
	b := *s.NumPadButton(idx)
	if b.Action != nil {
		action := *b.Action
		b.Action = &action
	}
	stateMu.Unlock()
	atype := "none"
	if b.Action != nil && b.Action.Type != "" {
		atype = b.Action.Type
	}
	logf("[numpad] %s %s (numpad) — label=%q action=%s", padKeyName(idx), strings.ToUpper(phase), b.Label, atype)
	ctx := &actionCtx{
		serialDevice: device,
		switcher:     switcher,
		savePosition: func(pos map[string]int) {
			stateMu.Lock()
			defer stateMu.Unlock()
			bb := s.EnsureNumPadButton(idx)
			if bb.Action == nil {
				bb.Action = &models.Action{}
			}
			bb.Action.Type = "position-recall"
			p, t, z := pos["pan"], pos["tilt"], pos["zoom"]
			bb.Action.PosPan, bb.Action.PosTilt, bb.Action.PosZoom = &p, &t, &z
			_ = store.Save(s)
			logf("[camera] Position saved onto number-pad key %s: pan=%d tilt=%d zoom=%d", padKeyName(idx), p, t, z)
		},
	}
	result := runCameraAction(cam, b.Action, phase, ctx)
	outcome := "OK"
	if result.Skipped {
		outcome = "SKIPPED (nothing sent)"
	} else if !result.OK {
		outcome = "FAIL"
	}
	line := fmt.Sprintf("[camera] numpad %s %s via %s -> %s: %s", padKeyName(idx), phase, cameraTypeOf(cam), targetDesc(cam), outcome)
	if strings.HasPrefix(atype, "atem-") {
		line = fmt.Sprintf("[switcher] numpad %s %s -> ATEM at %s: %s", padKeyName(idx), phase, atemTargetAddress(switcher), outcome)
	}
	if result.Query != "" {
		line += " — " + result.Query
	}
	if result.Error != "" {
		line += " — error: " + result.Error
	}
	logf("%s", line)
	return result
}

// ---------- the platform layer ----------

// errNumPadUnsupported is the platform stub's Start error on
// builds with no keyboard hook. It lives in this shared file (not
// numpad_other.go) so tests can reference it on every platform —
// on Windows builds the test file failed to compile when it was
// defined only in the !windows file (fix pass, finding 7).
var errNumPadUnsupported = errors.New("number pad mode needs Windows — this build has no keyboard hook")

// numPadPlatform is the OS half of Number Pad Mode: installing the
// keyboard hook and owning the assistant window. Windows:
// numpad_windows.go. Other platforms: the stub in numpad_other.go,
// whose Start returns an error so the mode reports itself
// not-capturing instead of pretending.
type numPadPlatform interface {
	// Start installs the hook (and prepares the assistant window).
	// A non-nil error means NOTHING is capturing.
	Start(ctl *numPadController) error
	// Stop uninstalls the hook and hides the assistant window.
	Stop()
	SetAssistantVisible(v bool)
	AssistantVisible() bool
	// RefreshAssistant repaints the assistant window (assignments
	// changed). Safe to call when the window does not exist.
	RefreshAssistant()
}

// numPadStatus is the honest capture state the editor and tray
// read: Enabled is what the setting says, Active is whether the
// hook is really installed, Error is the last install failure
// (empty when active or off).
type numPadStatus struct {
	Enabled          bool   `json:"enabled"`
	Active           bool   `json:"active"`
	AssistantVisible bool   `json:"assistantVisible"`
	Error            string `json:"error,omitempty"`
	// DroppedEvents counts genuine press transitions dropped on a
	// full press queue (fix pass, finding 4): a drop is surfaced
	// here and in the activity log, never silent.
	DroppedEvents int64 `json:"droppedEvents"`
}

// ---------- the manager ----------

// numPadManager owns the hook lifecycle: it applies the saved
// setting (install/uninstall), keeps the honest status, and runs
// the dead-man release on every stop path.
type numPadManager struct {
	ctl  *numPadController
	plat numPadPlatform

	// applyMu serializes the whole check→act→record sequence of
	// ApplySettings (and Shutdown) — fix pass, reviewer Probe C:
	// concurrent ApplySettings(on) calls used to race the settled
	// check and enter platform Start several times (on Windows,
	// several hook threads, of which Stop would only ever quit
	// the last — a leaked hook). It is a DEDICATED mutex, not
	// m.mu: ApplySettings calls ReleaseAll, whose ack wait must
	// never hold the short status lock, and no path takes applyMu
	// while holding m.mu, so the order applyMu → m.mu is safe.
	applyMu sync.Mutex
	mu      sync.Mutex
	enabled bool // desired state, from settings
	active  bool // hook really installed
	lastErr string
}

func newNumPadManager(plat numPadPlatform, dispatch func(idx int, phase string)) *numPadManager {
	ctl := newNumPadController(numPadAssignedNow, dispatch)
	return &numPadManager{ctl: ctl, plat: plat}
}

// numPadAssignedNow is the production assignment lookup: it reads
// the live settings (the hook callback calls it for every pad key
// event, so it stays a cheap mutex + slice read).
func numPadAssignedNow(idx int) bool {
	stateMu.Lock()
	defer stateMu.Unlock()
	return settings != nil && settings.NumPadAssigned(idx)
}

// numPadProd is the live manager, wired like dialEngineProd.
var numPadProd = newNumPadManager(newPlatformNumPad(), func(idx int, phase string) {
	handleNumPadKey(idx, phase)
})

// ApplySettings brings the hook in line with the settings: install
// when the mode is on (and not already capturing), uninstall when
// it is off. Turning off first fires the dead-man release for any
// held keys. An install failure is recorded in the status and
// logged — the mode then honestly reports enabled-but-not-active.
func (m *numPadManager) ApplySettings(s *models.Settings) {
	if s == nil {
		return
	}
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	want := s.NumPad.Enabled
	m.mu.Lock()
	// Settled states need no work: on+capturing (just repaint the
	// assistant), and off+never-started. On-but-failed (enabled,
	// not active) falls through and RETRIES the install.
	settled := (want && m.enabled && m.active) || (!want && !m.enabled && !m.active)
	m.mu.Unlock()
	if settled {
		if want {
			m.plat.RefreshAssistant()
		}
		return
	}
	if !want {
		m.ctl.ReleaseAll("number pad mode turned off")
		m.plat.Stop()
		m.ctl.SetEnabled(false)
		m.ctl.StopLoop()
		m.mu.Lock()
		m.enabled = false
		m.active = false
		m.lastErr = ""
		m.mu.Unlock()
		logf("[numpad] Number Pad Mode OFF — keyboard hook removed")
		return
	}
	// Turn on: dispatch loop first (so swallowed events have
	// somewhere to go), then arm decisions, then install.
	m.ctl.StartLoop()
	m.ctl.SetEnabled(true)
	if err := m.plat.Start(m.ctl); err != nil {
		m.ctl.SetEnabled(false)
		m.ctl.StopLoop()
		m.mu.Lock()
		m.enabled = true
		m.active = false
		m.lastErr = err.Error()
		m.mu.Unlock()
		logf("[numpad] Number Pad Mode is ON in settings but capture could NOT start: %v", err)
		return
	}
	m.mu.Lock()
	m.enabled = true
	m.active = true
	m.lastErr = ""
	m.mu.Unlock()
	m.plat.SetAssistantVisible(s.NumPad.ShowAssistant)
	logf("[numpad] Number Pad Mode ON — pad keys with assignments now fire their actions; unassigned keys behave as usual")
}

// Shutdown is the app-quit path: dead-man release first (nothing is
// left moving), then the hook comes out and the window hides. The
// single-instance handoff runs through this same quit path, so the
// outgoing copy releases the hook before the incoming copy installs
// its own.
func (m *numPadManager) Shutdown() {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.ctl.ReleaseAll("app shutdown")
	m.plat.Stop()
	m.ctl.SetEnabled(false)
	m.ctl.StopLoop()
	m.mu.Lock()
	m.enabled = false
	m.active = false
	m.mu.Unlock()
}

// ReleaseAll exposes the dead-man release for the settings-save
// paths (a save can reassign a key mid-hold; the release must be
// dispatched against the OLD assignments, before the swap).
func (m *numPadManager) ReleaseAll(reason string) { m.ctl.ReleaseAll(reason) }

// RefreshAssistant asks the platform to repaint the assistant
// window after assignment changes.
func (m *numPadManager) RefreshAssistant() { m.plat.RefreshAssistant() }

// SetAssistantVisible shows/hides the assistant window through the
// platform and records the preference in the status.
func (m *numPadManager) SetAssistantVisible(v bool) { m.plat.SetAssistantVisible(v) }

// AssistantVisible reports the window's actual visibility.
func (m *numPadManager) AssistantVisible() bool { return m.plat.AssistantVisible() }

// IsDown exposes the state machine for previews/highlighting.
func (m *numPadManager) IsDown(idx int) bool { return m.ctl.IsDown(idx) }

// Status is the honest capture state for the status API.
func (m *numPadManager) Status() numPadStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return numPadStatus{
		Enabled:          m.enabled,
		Active:           m.active,
		AssistantVisible: m.plat.AssistantVisible(),
		Error:            m.lastErr,
		DroppedEvents:    m.ctl.DroppedEvents(),
	}
}

// ---------- shared enable / assistant helpers (editor + tray) ----------

// applyNumPadEnabled is the one path the Settings-view toggle and
// the tray checkbox both take: update the setting, save it, then
// apply it (install or uninstall the hook). Turning the mode on
// also shows the assistant window (and records that preference).
func applyNumPadEnabled(on bool) {
	stateMu.Lock()
	settings.NumPad.Enabled = on
	if on {
		settings.NumPad.ShowAssistant = true
	}
	s := settings
	stateMu.Unlock()
	_ = store.Save(s)
	numPadProd.ApplySettings(s)
}

// toggleNumPadAssistant flips the assistant window's visibility and
// saves the preference. It is a no-op (beyond the preference) when
// the mode is off and no window exists.
func toggleNumPadAssistant() {
	v := !numPadProd.AssistantVisible()
	setNumPadAssistantVisible(v)
}

// setNumPadAssistantVisible shows/hides the assistant window and
// saves the preference in settings.
func setNumPadAssistantVisible(v bool) {
	numPadProd.SetAssistantVisible(v)
	stateMu.Lock()
	settings.NumPad.ShowAssistant = v
	s := settings
	stateMu.Unlock()
	_ = store.Save(s)
}

// saveAssistantPos persists the assistant window's position
// (called from the Windows window thread on move). Writes are
// throttled: the in-memory setting updates on every move, the file
// at most once every 2 seconds, plus once more when the hook stops
// (numPadFlushAssistantPos, called by the Windows Stop path).
var assistantPosMu sync.Mutex
var assistantPosLastSave time.Time

func saveAssistantPos(x, y int) {
	assistantPosMu.Lock()
	flush := time.Since(assistantPosLastSave) > 2*time.Second
	if flush {
		assistantPosLastSave = time.Now()
	}
	assistantPosMu.Unlock()
	stateMu.Lock()
	if settings == nil {
		stateMu.Unlock()
		return
	}
	xx, yy := x, y
	settings.NumPad.AssistantX = &xx
	settings.NumPad.AssistantY = &yy
	s := settings
	stateMu.Unlock()
	if flush {
		_ = store.Save(s)
	}
}

// numPadFlushAssistantPos writes any not-yet-saved assistant
// position to disk (hook stop / app shutdown).
func numPadFlushAssistantPos() {
	stateMu.Lock()
	s := settings
	stateMu.Unlock()
	if s != nil {
		_ = store.Save(s)
	}
}

// assistantHiddenByUser records a manual hide done at the window
// itself (its close box): the saved preference follows, so the
// window does not reappear on the next start against the user's
// action.
func assistantHiddenByUser() {
	stateMu.Lock()
	if settings != nil {
		settings.NumPad.ShowAssistant = false
	}
	stateMu.Unlock()
}
