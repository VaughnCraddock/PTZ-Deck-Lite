// dials.go — Stream Deck + dial (encoder) support, v2.3.0.
//
// The protocol was extracted from the shipped Node library
// (@elgato-stream-deck/core v7) — see DIALS-DESIGN.md for the full
// citations. In short, in a RAW HID report (report ID included):
//
//	rep[0]    = 0x01 (report ID; the Node node-hid layer strips it)
//	rep[1]    = input type: 0x00 buttons, 0x02 LCD touch, 0x03 encoder
//	encoder:  rep[4] = sub-type (0 = press states, 1 = rotation),
//	          rep[5+i] = press state (sub-type 0) or SIGNED detent
//	          delta (sub-type 1) for dial i
//	LCD:      rep[4] = sub-type (1 short, 2 long, 3 swipe), positions
//	          are LE uint16s at rep[6], rep[8] (and rep[10], rep[12]
//	          for a swipe's end point)
//
// Safety model: a PTZ camera and the podium motor both keep moving
// until told to stop, so every active dial is guarded by a dead-man
// timer (dialDeadMan): no rotate event for that long and the engine
// sends the stop itself. StopAll runs on shutdown, deck disconnect,
// camera switch and settings saves.
package services

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"ptzdecklite/internal/models"
)

// ---------- report parsing (pure, never panics) ----------

type dialEventKind int

const (
	dialEvRotate dialEventKind = iota
	dialEvPress                // Pressed carries the new state; the engine edges it
	dialEvStop                 // custom N4 push stops motion without toggling fine mode
	dialEvLCDShort
	dialEvLCDLong
	dialEvLCDSwipe
)

type dialEvent struct {
	TapAction string // optional per-section N4 override
	Kind      dialEventKind
	Dial      int  // encoder index 0..3 (rotate/press only)
	Delta     int  // signed detents (rotate only)
	Pressed   bool // new press state (press only)
	X, Y      int  // LCD position (LCD events)
	X2, Y2    int  // LCD swipe end position
}

// parseDialReport decodes one raw HID report into dial/LCD events.
// It returns nil for button reports, unknown types, and anything
// malformed or truncated — parsing must never panic on garbage from
// a USB device, so every read is bounds-checked.
func parseDialReport(rep []byte) []dialEvent {
	if len(rep) < 2 || rep[0] != 0x01 {
		return nil
	}
	switch rep[1] {
	case 0x03: // encoder
		if len(rep) < 5 {
			return nil
		}
		switch rep[4] {
		case 0x00: // press/release states at rep[5+i]
			if len(rep) < 5+models.DialCount {
				return nil
			}
			var out []dialEvent
			for i := 0; i < models.DialCount; i++ {
				out = append(out, dialEvent{Kind: dialEvPress, Dial: i, Pressed: rep[5+i] != 0})
			}
			return out
		case 0x01: // rotation: signed bytes at rep[5+i]
			if len(rep) < 5+models.DialCount {
				return nil
			}
			var out []dialEvent
			for i := 0; i < models.DialCount; i++ {
				if d := int(int8(rep[5+i])); d != 0 {
					out = append(out, dialEvent{Kind: dialEvRotate, Dial: i, Delta: d})
				}
			}
			return out
		}
		return nil
	case 0x02: // LCD strip touch
		if len(rep) < 10 {
			return nil
		}
		x := int(binary.LittleEndian.Uint16(rep[6:8]))
		y := int(binary.LittleEndian.Uint16(rep[8:10]))
		switch rep[4] {
		case 1:
			return []dialEvent{{Kind: dialEvLCDShort, X: x, Y: y}}
		case 2:
			return []dialEvent{{Kind: dialEvLCDLong, X: x, Y: y}}
		case 3:
			if len(rep) < 14 {
				return nil
			}
			return []dialEvent{{Kind: dialEvLCDSwipe, X: x, Y: y,
				X2: int(binary.LittleEndian.Uint16(rep[10:12])),
				Y2: int(binary.LittleEndian.Uint16(rep[12:14]))}}
		}
		return nil
	}
	return nil
}

// ---------- turn rate -> speed mapping (pure, unit-tested) ----------

const dialMaxRate = 30.0 // detents/second that maps to full speed

// dialSpeedFor maps a turn rate (detents/second) to the speed a
// dial function should run at. Camera speeds come back in the
// VISCA ranges every driver already accepts (pan 1..24, tilt
// 1..20, zoom 0..7 — drivers.go/visca.go); the PTZOptics HTTP
// driver receives the same numbers its buttons send. Podium
// returns intensity in speed (as 0..255 later) and frac.
func dialSpeedFor(fn string, rate float64, fine bool) (speed int, intensity float64) {
	if rate < 0 {
		rate = 0
	}
	norm := math.Min(rate, dialMaxRate) / dialMaxRate
	switch fn {
	case models.DialPan:
		speed = 1 + int(math.Round(23*norm))
		if fine && speed > 4 {
			speed = 4
		}
	case models.DialTilt:
		speed = 1 + int(math.Round(19*norm))
		if fine && speed > 4 {
			speed = 4
		}
	case models.DialZoom:
		speed = int(math.Round(7 * norm))
		if fine && speed > 2 {
			speed = 2
		}
	case models.DialPodium:
		intensity = norm
		if fine && intensity > 0.25 {
			intensity = 0.25
		}
		speed = int(math.Round(255 * intensity))
		if speed < 1 {
			speed = 1
		}
	}
	return speed, intensity
}

// dialRate computes detents/second for one rotate event: |delta|
// over the time since the same dial's previous event, with dt
// clamped so a first event after a pause reads as a moderate turn
// (150 ms per detent) and a burst cannot read as infinite.
func dialRate(delta int, last, now time.Time) float64 {
	if delta < 0 {
		delta = -delta
	}
	dt := 150 * time.Millisecond
	if !last.IsZero() {
		dt = now.Sub(last)
		if dt < 10*time.Millisecond {
			dt = 10 * time.Millisecond
		}
		if dt > time.Second {
			dt = time.Second
		}
	}
	return float64(delta) / dt.Seconds()
}

// ---------- the engine ----------

const (
	dialDeadMan     = 300 * time.Millisecond // no rotate event -> stop
	dialTickEvery   = 50 * time.Millisecond
	podiumPeriod    = 200 * time.Millisecond // pulse-emulation period
	podiumMinOn     = 40 * time.Millisecond  // shortest pulse that starts the motor
	dialSpeedResend = 2                      // camera speed steps before re-sending a move
	podiumArgResend = 16                     // speed-arg steps before re-sending
)

type dialState struct {
	active     bool
	fn         string
	dir        int // +1 clockwise, -1 counter-clockwise
	speed      int // last dispatched camera speed / podium speed-arg
	intensity  float64
	lastEvent  time.Time
	lastRotate time.Time
	// podium pulse machine
	motorOn    bool
	motorDir   int
	onUntil    time.Time // zero = on indefinitely (full intensity)
	offUntil   time.Time
	onDuration time.Duration
}

// stopReq is one stop dispatch collected under the engine lock and
// executed after unlocking (a camera stop can block on the network).
type stopReq struct {
	fn    string
	dir   int
	speed int
}

type dialEngine struct {
	// Finish in-flight hardware events and pulse ticks before reassigning a dial.
	assignmentMu sync.RWMutex
	// Strip presses and encoder events can reach the same dial via
	// different queues. Serialize their device calls for that dial only.
	dialMu [models.DialCount]sync.Mutex
	mu     sync.Mutex
	now    func() time.Time
	camera func(a *models.Action, phase string) ActionResult
	serial func(text string) error // one podium line, no EOL (sender adds it)
	config func() (models.SerialDevice, []models.DialConfig, models.StripGestures)
	strip  func() // repaint the LCD strip (fine-mode indicator changed)

	states [models.DialCount]dialState
	press  [models.DialCount]bool
	fine   [models.DialCount]bool
}

func newDialEngine(
	now func() time.Time,
	camera func(a *models.Action, phase string) ActionResult,
	serial func(text string) error,
	config func() (models.SerialDevice, []models.DialConfig, models.StripGestures),
	strip func(),
) *dialEngine {
	return &dialEngine{now: now, camera: camera, serial: serial, config: config, strip: strip}
}

// dialEngineProd is the live engine, wired to the real settings and
// dispatchers. Tests build their own engines with fakes.
var dialEngineProd = newDialEngine(
	time.Now,
	func(a *models.Action, phase string) ActionResult {
		stateMu.Lock()
		s := settings
		stateMu.Unlock()
		return runCameraAction(s.Camera, a, phase, &actionCtx{serialDevice: s.SerialDevice, switcher: s.Switcher, keepSpeeds: true})
	},
	func(text string) error {
		stateMu.Lock()
		dev := settings.SerialDevice
		cam := settings.Camera
		stateMu.Unlock()
		if err := serialDevicePortConflict(cam, dev); err != nil {
			return err
		}
		baud := dev.Baud
		if baud == 0 {
			baud = 9600
		}
		wire := text + "\n"
		err := serialWrite(dev.ComPort, baud, []byte(wire), true)
		if err != nil {
			logf("[serial] Podium dial command failed on %s @ %d baud: %q — %v", dev.ComPort, baud, wire, err)
			return err
		}
		logf("[serial] Podium dial command sent on %s @ %d baud: %q", dev.ComPort, baud, wire)
		return nil
	},
	func() (models.SerialDevice, []models.DialConfig, models.StripGestures) {
		stateMu.Lock()
		defer stateMu.Unlock()
		return settings.SerialDevice, settings.Dials, settings.Strip
	},
	nil, // strip refresh is wired in main() (dialEngineProd.strip =
	// deck.repaintStrip) — wiring it here would be an init cycle.
)

func (e *dialEngine) fineSnapshot() [models.DialCount]bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.fine
}

// dialActionFor builds the synthetic button action a camera dial
// function dispatches through runCameraAction. Pan/tilt speeds are
// clamped PER AXIS to the drivers' real ranges (pan 1..24, tilt
// 1..20): one dial speed is copied into both fields, and the
// PTZOptics HTTP driver sends both verbatim, so an unclamped copy
// would send e.g. tilt speed 24 from a fast pan (out of its 1..20
// range). Button actions are untouched — this clamp lives only in
// the dial mapping.
func dialActionFor(fn string, dir, speed int) *models.Action {
	a := &models.Action{}
	switch fn {
	case models.DialPan:
		a.Type = "move-right"
		if dir < 0 {
			a.Type = "move-left"
		}
		panSpeed := clampI(speed, 1, 24)
		tiltSpeed := clampI(speed, 1, 20)
		a.PanSpeed = &panSpeed
		a.TiltSpeed = &tiltSpeed
	case models.DialTilt:
		a.Type = "move-up"
		if dir < 0 {
			a.Type = "move-down"
		}
		panSpeed := clampI(speed, 1, 24)
		tiltSpeed := clampI(speed, 1, 20)
		a.PanSpeed = &panSpeed
		a.TiltSpeed = &tiltSpeed
	case models.DialZoom:
		a.Type = "zoom-in"
		if dir < 0 {
			a.Type = "zoom-out"
		}
		a.Speed = &speed
	}
	return a
}

// stripSegmentFor maps a strip touch position to a dial segment
// (0..3), or -1 when the position is outside the strip. Coordinates
// come straight from a USB report, so they are treated as hostile:
// anything out of range is a no-op, never an index into an array.
func stripSegmentFor(x, y int) int {
	if x < 0 || x >= stripWidth || y < 0 || y >= stripHeight {
		return -1
	}
	return x / stripSegW
}

// handleEvent routes one parsed dial/LCD event. Unassigned dials
// and unassigned gestures are checked first and are fully inert
// (Vaughn, 2026-12-13: no defaults for dials OR gestures).
func (e *dialEngine) handleEvent(ev dialEvent) {
	e.assignmentMu.RLock()
	defer e.assignmentMu.RUnlock()
	switch ev.Kind {
	case dialEvLCDShort, dialEvLCDLong, dialEvLCDSwipe:
		e.handleGesture(ev)
		return
	}
	if ev.Dial < 0 || ev.Dial >= models.DialCount {
		return
	}
	e.dialMu[ev.Dial].Lock()
	defer e.dialMu[ev.Dial].Unlock()
	if ev.Kind == dialEvStop {
		e.mu.Lock()
		stops, podium := e.collectStopLocked(ev.Dial)
		e.mu.Unlock()
		e.dispatchStops(stops, podium)
		return
	}
	_, dials, _ := e.config()
	fn := models.DialUnused
	if ev.Dial < len(dials) {
		fn = dials[ev.Dial].Function
	}
	if !models.ValidDialFunction(fn) {
		fn = models.DialUnused
	}
	if fn == models.DialUnused {
		return // unassigned: no commands, no state change
	}
	switch ev.Kind {
	case dialEvRotate:
		e.onRotate(ev.Dial, fn, ev.Delta)
	case dialEvPress:
		e.onPress(ev.Dial, fn, ev.Pressed)
	}
}

func (e *dialEngine) onPress(dial int, fn string, pressed bool) {
	e.mu.Lock()
	was := e.press[dial]
	e.press[dial] = pressed
	e.mu.Unlock()
	if pressed && !was {
		e.dialPressed(dial, fn)
	}
}

// dialPressed is what a dial press DOES: stop that dial's motion
// now, and toggle its fine mode. A strip tap assigned "press-dial"
// runs exactly this for the tapped segment's dial.
func (e *dialEngine) dialPressed(dial int, fn string) {
	e.mu.Lock()
	var stops []stopReq
	var podiumStop bool
	if e.states[dial].active {
		stops, podiumStop = e.collectStopLocked(dial)
	}
	e.fine[dial] = !e.fine[dial]
	fineNow := e.fine[dial]
	strip := e.strip
	e.mu.Unlock()
	e.dispatchStops(stops, podiumStop)
	logf("[dial] Dial %d (%s) pressed — stop + fine mode %v", dial+1, fn, fineNow)
	if strip != nil {
		strip()
	}
}

// handleGesture routes one strip touch through the USER's gesture
// assignments (settings.Strip). An unassigned gesture does nothing
// at all — no commands, no state change. Coordinates are validated
// before anything else; a swipe must travel at least 40 px
// horizontally before it counts as a swipe in a direction.
func (e *dialEngine) handleGesture(ev dialEvent) {
	_, dials, gestures := e.config()
	switch ev.Kind {
	case dialEvLCDShort, dialEvLCDLong:
		action := gestures.Tap
		if ev.TapAction != "" {
			action = ev.TapAction
		}
		kindName := "tap"
		if ev.Kind == dialEvLCDLong {
			action = gestures.LongPress
			kindName = "long press"
		}
		if !models.ValidStripAction(action) {
			action = models.StripUnused
		}
		if action == models.StripUnused {
			return
		}
		seg := stripSegmentFor(ev.X, ev.Y)
		if seg < 0 {
			logf("[dial] Strip %s at (%d,%d) is outside the strip — ignored", kindName, ev.X, ev.Y)
			return
		}
		switch action {
		case models.StripStopAll:
			logf("[dial] Strip %s (segment %d) — assigned action: stop all", kindName, seg+1)
			e.StopAll("strip " + kindName)
		case models.StripPressDial:
			fn := models.DialUnused
			if seg < len(dials) {
				fn = dials[seg].Function
			}
			if !models.ValidDialFunction(fn) || fn == models.DialUnused {
				return // that dial is unassigned: the gesture is a no-op too
			}
			logf("[dial] Strip %s (segment %d) — assigned action: press dial %d", kindName, seg+1, seg+1)
			e.dialMu[seg].Lock()
			e.dialPressed(seg, fn)
			e.dialMu[seg].Unlock()
		}
	case dialEvLCDSwipe:
		if stripSegmentFor(ev.X, ev.Y) < 0 || ev.X2 < 0 || ev.X2 >= stripWidth {
			logf("[dial] Strip swipe (%d,%d)->(%d,%d) has out-of-range coordinates — ignored", ev.X, ev.Y, ev.X2, ev.Y2)
			return
		}
		dx := ev.X2 - ev.X
		if dx >= -40 && dx <= 40 {
			logf("[dial] Strip swipe (%d,%d)->(%d,%d) is too short to call a direction — ignored", ev.X, ev.Y, ev.X2, ev.Y2)
			return
		}
		action := gestures.SwipeRight
		dirName := "right"
		if dx < 0 {
			action = gestures.SwipeLeft
			dirName = "left"
		}
		if !models.ValidSwipeAction(action) {
			return
		}
		switch action {
		case "page-next", "page-prev", "page-go":
			stateMu.Lock()
			page := settings.ActivePage
			stateMu.Unlock()
			if err := changePage(pageRequest{Op: action, From: page}); err != nil {
				logf("[dial] Strip swipe %s failed: %v", dirName, err)
			}
		case models.StripStopAll:
			logf("[dial] Strip swipe %s — assigned action: stop all", dirName)
			e.StopAll("strip swipe " + dirName)
		case models.StripFineAll:
			e.mu.Lock()
			for i := 0; i < models.DialCount; i++ {
				e.fine[i] = !e.fine[i]
			}
			strip := e.strip
			e.mu.Unlock()
			logf("[dial] Strip swipe %s — assigned action: toggle fine on all dials", dirName)
			if strip != nil {
				strip()
			}
		}
	}
}

func (e *dialEngine) onRotate(dial int, fn string, delta int) {
	if delta == 0 {
		return
	}
	now := e.now()
	dir := 1
	if delta < 0 {
		dir = -1
	}
	e.mu.Lock()
	st := &e.states[dial]
	// Snapshot the previously dispatched move BEFORE overwriting
	// the state: if this event re-dispatches (direction reversal or
	// speed change) and that dispatch FAILS, the old move is still
	// running on the hardware and a stop for IT is owed (B1).
	wasActive := st.active
	prevFn, prevDir, prevSpeed := st.fn, st.dir, st.speed
	prevIntensity := st.intensity
	prevMotorDir := st.motorDir
	rate := dialRate(delta, st.lastRotate, now)
	st.lastRotate = now
	st.lastEvent = now
	speed, intensity := dialSpeedFor(fn, rate, e.fine[dial])
	dev, _, _ := e.config()
	var camStart *models.Action
	var serialSend string
	var podiumStopFirst bool
	if fn == models.DialPodium {
		st.fn, st.dir, st.intensity = fn, dir, intensity
		if dev.SpeedArg {
			speedArg := speed // dialSpeedFor podium returns 1..255
			if !st.active || st.motorDir != dir || absI(speedArg-st.speed) >= podiumArgResend {
				if st.active && st.motorDir != dir && st.motorOn {
					podiumStopFirst = true
				}
				verb := "FWD"
				if dir < 0 {
					verb = "REV"
				}
				serialSend = fmt.Sprintf("%s %d", verb, speedArg)
				st.speed = speedArg
				st.motorOn = true
				st.motorDir = dir
			}
			st.active = true
		} else {
			// Pulse mode: the tick drives the motor; just record the
			// demand. A direction reversal stops the motor now and
			// lets the tick restart it the other way.
			if st.active && st.motorOn && st.motorDir != dir {
				podiumStopFirst = true
				st.motorOn = false
				st.offUntil = now
			}
			st.active = true
		}
	} else {
		if !st.active || st.fn != fn || st.dir != dir || absI(speed-st.speed) >= dialSpeedResend {
			camStart = dialActionFor(fn, dir, speed)
			st.speed = speed
		}
		st.fn, st.dir, st.active = fn, dir, true
	}
	e.mu.Unlock()
	if podiumStopFirst {
		_ = e.serial("STOP")
	}
	if serialSend != "" {
		if err := e.serial(serialSend); err != nil {
			logf("[dial] Podium command %q failed: %v", serialSend, err)
			if !wasActive {
				// First-ever move never started: nothing is moving.
				e.mu.Lock()
				e.states[dial].active = false
				e.states[dial].motorOn = false
				e.mu.Unlock()
			} else {
				// B1: a move was already running and the
				// re-dispatch failed, so the stand is still
				// moving under the PREVIOUS command. Attempt
				// its stop now. If the stop also fails, keep
				// the dial marked active with the previous
				// move's state restored, so the dead-man
				// tick / StopAll / dial press can still
				// reach it — never strand a running motor.
				stopErr := e.serial("STOP")
				e.mu.Lock()
				st := &e.states[dial]
				if stopErr == nil {
					logf("[dial] Podium re-dispatch failed; previous move stopped — dial %d cleared", dial+1)
					st.active = false
					st.motorOn = false
				} else {
					logf("[dial] Podium STOP after failed re-dispatch also failed: %v — dial %d kept active for dead-man/StopAll", stopErr, dial+1)
					st.active = true
					st.fn = prevFn
					st.dir = prevDir
					st.speed = prevSpeed
					st.intensity = prevIntensity
					st.motorOn = true
					st.motorDir = prevMotorDir
					if st.motorDir == 0 {
						st.motorDir = prevDir
					}
				}
				e.mu.Unlock()
			}
		}
	}
	if camStart != nil {
		if res := e.camera(camStart, "down"); !res.OK && !res.Skipped {
			logf("[dial] Camera move %s failed: %s", camStart.Type, res.Error)
			if !wasActive {
				// First-ever move never started: nothing is moving.
				e.mu.Lock()
				e.states[dial].active = false
				e.mu.Unlock()
			} else {
				// B1: the previous move is still running.
				// Attempt its stop now (previous function /
				// direction / speed). If that stop also
				// fails, restore the previous move's state
				// and keep the dial active so the dead-man
				// tick / StopAll / dial press can still
				// stop it later.
				stopFn := prevFn
				if stopFn == "" {
					stopFn = fn
				}
				stopDir := prevDir
				if stopDir == 0 {
					stopDir = dir
				}
				stopRes := e.camera(dialActionFor(stopFn, stopDir, prevSpeed), "up")
				e.mu.Lock()
				st := &e.states[dial]
				if stopRes.OK || stopRes.Skipped {
					logf("[dial] Previous move stopped after failed re-dispatch — dial %d cleared", dial+1)
					st.active = false
				} else {
					logf("[dial] Stop after failed re-dispatch also failed: %s — dial %d kept active for dead-man/StopAll", stopRes.Error, dial+1)
					st.active = true
					st.fn = stopFn
					st.dir = stopDir
					st.speed = prevSpeed
				}
				e.mu.Unlock()
			}
		}
	}
}

// collectStopLocked clears dial's active state and reports what
// stop dispatches are owed. Caller must hold e.mu.
func (e *dialEngine) collectStopLocked(dial int) (stops []stopReq, podiumStop bool) {
	st := &e.states[dial]
	if !st.active {
		return nil, false
	}
	if st.fn == models.DialPodium {
		podiumStop = st.motorOn
	} else {
		stops = append(stops, stopReq{fn: st.fn, dir: st.dir, speed: st.speed})
	}
	lr := st.lastRotate
	e.states[dial] = dialState{lastRotate: lr}
	return stops, podiumStop
}

func (e *dialEngine) dispatchStops(stops []stopReq, podiumStop bool) {
	for _, s := range stops {
		e.camera(dialActionFor(s.fn, s.dir, s.speed), "up")
	}
	if podiumStop {
		_ = e.serial("STOP")
	}
}

// StopAll stops every active dial — camera moves and the podium
// motor. Called on shutdown, deck disconnect, camera switch and
// settings saves: nothing is ever left moving.
func (e *dialEngine) StopAll(reason string) {
	// Stop the two device groups independently. Each dial's lock keeps a
	// stop behind any in-flight start for that dial.
	var wg sync.WaitGroup
	for _, podium := range []bool{false, true} {
		wg.Add(1)
		go func(podium bool) {
			defer wg.Done()
			for i := 0; i < models.DialCount; i++ {
				e.mu.Lock()
				matches := e.states[i].active && (e.states[i].fn == models.DialPodium) == podium
				e.mu.Unlock()
				if !matches {
					continue
				}
				e.dialMu[i].Lock()
				e.mu.Lock()
				var stops []stopReq
				var stopBoom bool
				if (e.states[i].fn == models.DialPodium) == podium {
					stops, stopBoom = e.collectStopLocked(i)
				}
				e.mu.Unlock()
				if len(stops) > 0 || stopBoom {
					logf("[dial] StopAll (%s): dial %d, boom=%v", reason, i+1, stopBoom)
					e.dispatchStops(stops, stopBoom)
				}
				e.dialMu[i].Unlock()
			}
		}(podium)
	}
	wg.Wait()
}

// Tick advances the dead-man timers and the podium pulse machine.
// Called every dialTickEvery by the production ticker; tests call
// it directly with fake times.
func (e *dialEngine) Tick(now time.Time) {
	e.tick(now, false)
	e.tick(now, true)
}

// Camera and boom timers run independently so a slow serial open cannot
// delay the camera dead-man, and a slow camera cannot delay boom pulses.
func (e *dialEngine) tick(now time.Time, podium bool) {
	e.assignmentMu.RLock()
	defer e.assignmentMu.RUnlock()
	for i := 0; i < models.DialCount; i++ {
		e.tickDial(i, now, podium)
	}
}

func (e *dialEngine) tickDial(i int, now time.Time, podium bool) {
	// Never wait on a different device's in-flight command.
	e.mu.Lock()
	matches := e.states[i].active && (e.states[i].fn == models.DialPodium) == podium
	e.mu.Unlock()
	if !matches {
		return
	}
	e.dialMu[i].Lock()
	defer e.dialMu[i].Unlock()
	e.mu.Lock()
	st := &e.states[i]
	if !st.active || (st.fn == models.DialPodium) != podium {
		e.mu.Unlock()
		return
	}
	if now.Sub(st.lastEvent) > dialDeadMan {
		stops, stopBoom := e.collectStopLocked(i)
		e.mu.Unlock()
		e.dispatchStops(stops, stopBoom)
		return
	}
	if !podium {
		e.mu.Unlock()
		return
	}
	dev, _, _ := e.config()
	if dev.SpeedArg {
		e.mu.Unlock()
		return
	}
	// Pulse/duty-cycle emulation for the plain FWD/REV/STOP sketch.
	command := ""
	if st.motorOn {
		if !st.onUntil.IsZero() && !now.Before(st.onUntil) {
			command = "STOP"
			st.motorOn = false
			st.offUntil = st.onUntil.Add(podiumPeriod - st.onDuration)
		}
	} else if !now.Before(st.offUntil) {
		command = "FWD"
		if st.dir < 0 {
			command = "REV"
		}
		st.motorOn = true
		st.motorDir = st.dir
		if st.intensity >= 0.98 {
			st.onUntil = time.Time{}
			st.onDuration = podiumPeriod
		} else {
			on := time.Duration(st.intensity * float64(podiumPeriod))
			if on < podiumMinOn {
				on = podiumMinOn
			}
			st.onDuration = on
			st.onUntil = now.Add(on)
		}
	}
	e.mu.Unlock()
	if command != "" {
		_ = e.serial(command)
	}
}

// startDialTicker runs the engine's dead-man/pulse tick for the
// production engine.
func startDialTicker() {
	for _, podium := range []bool{false, true} {
		go func(podium bool) {
			t := time.NewTicker(dialTickEvery)
			defer t.Stop()
			for now := range t.C {
				dialEngineProd.tick(now, podium)
			}
		}(podium)
	}
}

func absI(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ---------- LCD strip rendering + writing ----------

const (
	stripWidth  = 800
	stripHeight = 100
	stripSegW   = 200 // 800 / 4 dials
)

// stripSegmentLabel is the plain-language label a strip segment
// shows for a function ("Not set" for unassigned — Vaughn,
// 2026-12-13).
func stripSegmentLabel(fn string) string {
	switch fn {
	case models.DialPan:
		return "PAN"
	case models.DialTilt:
		return "TILT"
	case models.DialZoom:
		return "ZOOM"
	case models.DialPodium:
		return "PODIUM"
	}
	return "Not set"
}

// renderStripImage draws the full 800x100 strip: one segment per
// dial with its assignment, reusing render.go's embedded fonts.
func renderStripImage(s *models.Settings, fine [models.DialCount]bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, stripWidth, stripHeight))
	bg := color.NRGBA{0x14, 0x18, 0x24, 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	divider := color.NRGBA{0x3a, 0x44, 0x5c, 255}
	for i := 1; i < models.DialCount; i++ {
		for y := 8; y < stripHeight-8; y++ {
			img.SetNRGBA(i*stripSegW, y, divider)
		}
	}
	for i := 0; i < models.DialCount; i++ {
		fn := s.DialFunction(i)
		label := stripSegmentLabel(fn)
		col := color.NRGBA{0xe8, 0xec, 0xf2, 255}
		if fn == models.DialUnused {
			col = color.NRGBA{0x8a, 0x93, 0xa5, 255}
		}
		cx := i*stripSegW + stripSegW/2
		if f := faceFor(true, 30); f != nil {
			drawCenteredAt(img, f, label, cx, 52, col)
		}
		sub := fmt.Sprintf("DIAL %d", i+1)
		if fine[i] && fn != models.DialUnused {
			sub += " · FINE"
		}
		if f := faceFor(false, 15); f != nil {
			drawCenteredAt(img, f, sub, cx, 82, color.NRGBA{0x9a, 0xa3, 0xb5, 255})
		}
	}
	return img
}

// lcdStripPackets builds the HID packets for one strip image,
// following StreamdeckDefaultLcdImageHeaderGenerator from the Node
// library: 1024-byte packets, 16-byte header (0x02 0x0c, x/y/w/h LE,
// isLast @10, part LE @11, bodyLen LE @13), JPEG payload, NO
// rotation for the Plus. Pure and unit-tested; deck.fillLcd sends
// exactly these packets.
func lcdStripPackets(img image.Image) [][]byte {
	jpegData := encodeJPEG(img, 85)
	const packetSize, headerLen = 1024, 16
	maxPayload := packetSize - headerLen
	var packets [][]byte
	remaining := len(jpegData)
	for part := 0; remaining > 0; part++ {
		bodyLen := min(remaining, maxPayload)
		pkt := make([]byte, packetSize)
		pkt[0] = 0x02
		pkt[1] = 0x0c
		binary.LittleEndian.PutUint16(pkt[2:], 0) // x
		binary.LittleEndian.PutUint16(pkt[4:], 0) // y
		binary.LittleEndian.PutUint16(pkt[6:], stripWidth)
		binary.LittleEndian.PutUint16(pkt[8:], stripHeight)
		if remaining <= maxPayload {
			pkt[10] = 1
		}
		binary.LittleEndian.PutUint16(pkt[11:], uint16(part))
		binary.LittleEndian.PutUint16(pkt[13:], uint16(bodyLen))
		copy(pkt[headerLen:], jpegData[part*maxPayload:part*maxPayload+bodyLen])
		packets = append(packets, pkt)
		remaining -= bodyLen
	}
	return packets
}

// drawCenteredAt is drawCentered (render.go) pinned to an explicit
// centre x, for strip segments.
func drawCenteredAt(dst *image.NRGBA, f font.Face, text string, cx, y int, col color.Color) {
	defer func() { _ = recover() }()
	d := &font.Drawer{Dst: dst, Src: &image.Uniform{col}, Face: f}
	w := d.MeasureString(text)
	d.Dot = fixed.Point26_6{X: fixed.I(cx) - w/2, Y: fixed.I(y)}
	d.DrawString(text)
}
