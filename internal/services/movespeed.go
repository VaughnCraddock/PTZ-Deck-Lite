// movespeed.go — deck-level move speed control (v3.2.0, Fine
// Control Spec, PTZ-Deck-Lite-Fine-Control-Spec.md).
//
// Until now a move button's speed lived in that button's own
// settings, so fine framing meant editing buttons one at a time —
// and over the PTZOptics HTTP connection a press at the default
// speed overshoots easily. This file adds the deck-level layer
// the Bitfocus Companion VISCA modules use: speed as a live,
// app-wide control.
//
//   - "speed-up" / "speed-down" buttons step ONE deck-level speed
//     (pan, tilt and zoom together, each clamped to its driver's
//     real range). Once stepped, the deck speed replaces every
//     move/zoom/focus button's own speeds.
//   - "speed-default" hands speed back to each button's own
//     settings (the pre-3.2.0 behaviour exactly).
//   - "fine-mode" toggles fine mode: while it is on, every move
//     button drives at fineMoveSpeed for pan and tilt, whatever
//     its own — or the deck's — speeds say. Zoom and focus are
//     NOT touched by fine mode; they follow the deck speed when
//     one is set, else their own.
//   - "nudge-<direction>" buttons move one small consistent step
//     per tap: fine speed for nudgeStepDuration, then an
//     automatic stop — the stop goes out even when the move
//     itself errors, because a timed-out move may still have
//     reached the camera.
//
// The state is RUNTIME ONLY: it lives in this package-level
// variable, is never written to the settings file, and resets to
// "buttons use their own speeds, fine off" on every launch.
//
// The speed resolution happens in runCameraAction (drivers.go),
// on a COPY of the button's action, so every camera driver sees
// the same effective speeds without knowing this state exists —
// and the stored button is never mutated. The dial engine opts
// out (actionCtx.keepSpeeds): its synthetic actions already carry
// per-detent speeds and their own fine state (dials.go).
package services

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// fineMoveSpeed is the pan/tilt speed fine mode and nudge steps
// drive at: slow enough for careful framing on every supported
// camera, fast enough that a step is visible.
const fineMoveSpeed = 2

// The deck speed's home position: the same numbers a button with
// no speeds of its own has always used (PanOr(10), TiltOr(10),
// SpeedOr(5)), so "speed-default" restores the familiar feel.
const (
	defaultDeckPanSpeed  = 10
	defaultDeckTiltSpeed = 10
	defaultDeckZoomSpeed = 5
)

// The drivers' real speed ranges (visca.go clamps to the same
// numbers): pan 1-24, tilt 1-20, zoom/focus 1-7.
const (
	minPanSpeed, maxPanSpeed   = 1, 24
	minTiltSpeed, maxTiltSpeed = 1, 20
	minZoomSpeed, maxZoomSpeed = 1, 7
)

// nudgeStepDuration is how long a nudge-<direction> press drives
// before its automatic stop. A var, not a const, so tests can
// shorten it — the same pattern as webRetryDelay in server.go.
var nudgeStepDuration = 200 * time.Millisecond

type moveSpeedState struct {
	mu       sync.Mutex
	pan      int
	tilt     int
	zoom     int
	override bool // a deck speed is set: it replaces per-button speeds
	fine     bool // fine mode: move buttons crawl at fineMoveSpeed
}

var moveSpeed = &moveSpeedState{
	pan: defaultDeckPanSpeed, tilt: defaultDeckTiltSpeed, zoom: defaultDeckZoomSpeed,
}

// applyDefault restores the full launch state: home speeds, no
// deck override, fine mode off. Production's "speed-default"
// button uses toDefault below (which deliberately leaves fine
// mode alone); applyDefault is for tests that need a known state.
func (s *moveSpeedState) applyDefault() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pan, s.tilt, s.zoom = defaultDeckPanSpeed, defaultDeckTiltSpeed, defaultDeckZoomSpeed
	s.override = false
	s.fine = false
}

// step moves the deck speed by delta (one button press = one
// step), clamping each axis to its range, and engages the
// override: from the first step on, the deck speed is what move
// commands use.
func (s *moveSpeedState) step(delta int) (pan, tilt, zoom int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pan = clampI(s.pan+delta, minPanSpeed, maxPanSpeed)
	s.tilt = clampI(s.tilt+delta, minTiltSpeed, maxTiltSpeed)
	s.zoom = clampI(s.zoom+delta, minZoomSpeed, maxZoomSpeed)
	s.override = true
	return s.pan, s.tilt, s.zoom
}

// toDefault is the "speed-default" button: home speeds, override
// off — buttons use their own speeds again. Fine mode is NOT
// touched; it has its own toggle button.
func (s *moveSpeedState) toDefault() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pan, s.tilt, s.zoom = defaultDeckPanSpeed, defaultDeckTiltSpeed, defaultDeckZoomSpeed
	s.override = false
}

func (s *moveSpeedState) toggleFine() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fine = !s.fine
	return s.fine
}

// moveSpeedSnapshot is the state's dashboard view (statusObj in
// server.go publishes it as "moveSpeed"; the editor renders it on
// the Dashboard). A plain map so the JSON shape is obvious here.
func moveSpeedSnapshot() map[string]any {
	moveSpeed.mu.Lock()
	defer moveSpeed.mu.Unlock()
	return map[string]any{
		"pan":      moveSpeed.pan,
		"tilt":     moveSpeed.tilt,
		"zoom":     moveSpeed.zoom,
		"override": moveSpeed.override,
		"fine":     moveSpeed.fine,
	}
}

// isSpeedControlType reports whether an action type drives this
// deck-level state instead of the camera.
func isSpeedControlType(t string) bool {
	switch t {
	case "speed-up", "speed-down", "speed-default", "fine-mode":
		return true
	}
	return false
}

// runSpeedControl handles the speed-control buttons. They act on
// the press ("down") only; the release is a no-op so a held speed
// button cannot machine-gun the state.
func runSpeedControl(a *models.Action, phase string) ActionResult {
	if phase != "down" {
		return ActionResult{OK: true, Skipped: true}
	}
	switch a.Type {
	case "speed-up":
		p, t, z := moveSpeed.step(+1)
		return ActionResult{OK: true, Query: fmt.Sprintf("move speed up — deck speed now pan %d, tilt %d, zoom %d; applies to all move buttons", p, t, z)}
	case "speed-down":
		p, t, z := moveSpeed.step(-1)
		return ActionResult{OK: true, Query: fmt.Sprintf("move speed down — deck speed now pan %d, tilt %d, zoom %d; applies to all move buttons", p, t, z)}
	case "speed-default":
		moveSpeed.toDefault()
		return ActionResult{OK: true, Query: "move speed default — buttons use their own speeds again"}
	case "fine-mode":
		if moveSpeed.toggleFine() {
			return ActionResult{OK: true, Query: fmt.Sprintf("fine mode ON — move buttons crawl at speed %d", fineMoveSpeed)}
		}
		return ActionResult{OK: true, Query: "fine mode OFF — move buttons use their normal speeds"}
	}
	return ActionResult{OK: true, Skipped: true}
}

// isNudgeType reports whether an action type is one of the
// nudge-<direction> one-step moves.
func isNudgeType(t string) bool {
	if !strings.HasPrefix(t, "nudge-") {
		return false
	}
	switch strings.TrimPrefix(t, "nudge-") {
	case "up", "down", "left", "right", "up-left", "up-right", "down-left", "down-right":
		return true
	}
	return false
}

// runNudgeAction runs one nudge step through driver d: the move
// goes out at fine speed, then — after nudgeStepDuration — the
// stop goes out. The stop is sent even when the move reports an
// error (a move that timed out on the wire may still have reached
// the camera; an unneeded stop is harmless, a missing one is a
// camera driving on its own). The release sends nothing: the
// step already completed on the press.
//
// Two known tradeoffs (adversarial review, 2026-12-20,
// accepted): the step sleep runs on the caller's serial
// dispatch goroutine, so a nudge delays the next queued event
// by the step length plus two command round trips — the same
// tradeoff the v1.1.0 per-action pulse already makes in this
// doorway, bounded here at a fixed 200 ms. And overlapping
// nudges from two sources at once (deck tap + web tap) are
// not serialized: the first stop ends both steps early. No
// stop is ever skipped either way.
func runNudgeAction(d driver, cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	if phase != "down" {
		return ActionResult{OK: true, Skipped: true}
	}
	move := *a
	move.Type = "move-" + strings.TrimPrefix(a.Type, "nudge-")
	pan, tilt := fineMoveSpeed, fineMoveSpeed
	move.PanSpeed, move.TiltSpeed = &pan, &tilt
	move.Nudge, move.PulseMs = nil, nil // the pulse is ours; the per-action nudge fields do not apply
	res := d.runAction(cam, &move, "down", ctx)
	if res.Skipped {
		return res // the driver has no move command at all — nothing started, nothing to stop
	}
	time.Sleep(nudgeStepDuration)
	stop := d.runAction(cam, &move, "up", ctx)
	if !res.OK {
		return res // the stop still went out; report the move's failure
	}
	if !stop.OK {
		return stop
	}
	res.Query += fmt.Sprintf(" (nudge step %dms at speed %d, auto-stop)", nudgeStepDuration.Milliseconds(), fineMoveSpeed)
	return res
}

// effectiveMoveAction resolves a momentary action's speeds
// against the deck-level state and returns the action to hand the
// driver — a COPY when any override applies, so the stored button
// is never mutated; the original pointer when nothing applies
// (the pre-3.2.0 behaviour, bit for bit). Only momentary types
// (move-*/zoom-*/focus-*) are touched: presets, home and position
// actions never pass through here changed, and fine mode never
// reaches zoom or focus speeds.
func effectiveMoveAction(a *models.Action) *models.Action {
	if a == nil || !models.IsMomentaryAction(a.Type) {
		return a
	}
	moveSpeed.mu.Lock()
	fine, override := moveSpeed.fine, moveSpeed.override
	pan, tilt, zoom := moveSpeed.pan, moveSpeed.tilt, moveSpeed.zoom
	moveSpeed.mu.Unlock()
	if !fine && !override {
		return a
	}
	isMove := strings.HasPrefix(a.Type, "move-")
	if !isMove && !override {
		return a // zoom/focus with only fine mode on: fine is pan/tilt only
	}
	eff := *a
	ip := func(v int) *int { return &v }
	if isMove {
		if fine {
			eff.PanSpeed, eff.TiltSpeed = ip(fineMoveSpeed), ip(fineMoveSpeed)
		} else {
			eff.PanSpeed, eff.TiltSpeed = ip(pan), ip(tilt)
		}
	} else { // zoom-* / focus-* under a deck speed
		eff.Speed = ip(zoom)
	}
	return &eff
}
