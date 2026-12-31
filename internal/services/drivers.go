// drivers.go — the camera dispatcher plus the PTZOptics HTTP driver.
// Every button press flows through runCameraAction(), which routes it:
//   - "serial-send" buttons bypass the camera and talk to the serial
//     device instead (the mic stand) — serialcmd.go.
//   - everything else goes to the driver for settings.camera.type.
//
// Each driver implements the same small interface (runAction + status) —
// Go idea: an "interface" is a contract; any type with those two methods
// can be a driver, and the map below is the registry.
package services

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ptzdecklite/internal/models"
)

// Camera dispatcher — same contract as the Node edition's camera.js.
type ActionResult struct {
	OK       bool           `json:"ok"`
	Error    string         `json:"error,omitempty"`
	Query    string         `json:"query,omitempty"`
	Skipped  bool           `json:"skipped,omitempty"`
	Status   int            `json:"status,omitempty"`
	Position map[string]int `json:"position,omitempty"`
}

var cameraTypes = map[string]string{
	"ptzoptics-http": "PTZOptics — network (HTTP)",
	"visca-ip":       "VISCA over IP — network (ADKIDO / generic VISCA cameras)",
	"visca-serial":   "VISCA serial — USB-to-serial cable (PTZOptics USB / HuddleCamHD PTZ)",
	"huddlecam-uvc":  "UVC — USB video cable (HuddleCamHD USB / UVC PTZ)",
	"obsbot-osc":     "OBSBOT — OSC via OBSBOT Center / OSC app",
	"onvif":          "ONVIF — network (ONVIF PTZ cameras)",
}

var cameraCapabilities = map[string][]string{
	"ptzoptics-http": {"preset-recall", "preset-save", "home", "move", "zoom", "focus"},
	"visca-ip":       {"preset-recall", "preset-save", "home", "move", "zoom", "focus"},
	"visca-serial":   {"preset-recall", "preset-save", "home", "move", "zoom", "focus"},
	"huddlecam-uvc":  {"position-recall", "position-save", "home", "move", "zoom", "focus"},
	"obsbot-osc":     {"position-recall", "position-save", "home", "move", "zoom", "osc-custom"},
	"onvif":          {"preset-recall", "preset-save", "home", "move", "zoom", "focus"},
}

func cameraTypeOf(c models.Camera) string {
	if _, ok := cameraTypes[c.Type]; ok {
		return c.Type
	}
	return "ptzoptics-http"
}

type actionCtx struct {
	serialDevice models.SerialDevice
	switcher     models.Switcher
	savePosition func(pos map[string]int)
	// keepSpeeds (v3.2.0): the dial engine sets this — its
	// synthetic actions carry per-detent speeds and their own
	// fine state (dials.go), so the deck-level button speed
	// state (movespeed.go) must not rewrite them. Button paths
	// (deck keys, web keys, number pad, editor test) leave it
	// false and get the deck-level resolution.
	keepSpeeds bool
}

type driver interface {
	runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult
	status(cam models.Camera) (ready bool, message string)
}

var drivers = map[string]driver{
	"ptzoptics-http": httpDriver{},
	"visca-ip":       viscaIPDriver{},
	"visca-serial":   viscaDriver{},
	"huddlecam-uvc":  uvcDriver{},
	"obsbot-osc":     &oscDriverImpl{},
	"onvif":          onvifDriver{},
}

// runCameraAction is the single doorway for every button press in the
// app — deck keys, editor Test buttons, all of it. "down" starts an
// action, "up" stops the hold-to-move ones.
//
// A panic anywhere in a driver is caught and turned into a FAILED
// result whose error names the panic — and the panic is written to
// the activity log. (Before 2026-12-04 the recover here silently
// swallowed panics and returned an all-zero result: OK=false with no
// error and no query, so a crashing press looked exactly like a
// button that "does nothing", with no trace anywhere.)
func runCameraAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) (result ActionResult) {
	atype := "none"
	if a != nil && a.Type != "" {
		atype = a.Type
	}
	defer func() {
		if r := recover(); r != nil {
			logf("[panic] camera action %q phase=%s driver=%s PANICKED: %v", atype, phase, cameraTypeOf(cam), r)
			result = ActionResult{OK: false, Error: fmt.Sprintf("Internal error — the %s action crashed inside the app: %v", atype, r)}
		}
	}()
	if a != nil && a.Type == "serial-send" {
		// Serial-device buttons bypass the camera entirely.
		if ctx == nil {
			return ActionResult{OK: false, Error: "No serial device configured"}
		}
		if err := serialDevicePortConflict(cam, ctx.serialDevice); err != nil {
			return ActionResult{OK: false, Error: err.Error()}
		}
		return serialRunAction(ctx.serialDevice, a, phase)
	}
	if a != nil && (a.Type == "window-show" || a.Type == "window-toggle" ||
		a.Type == "window-minimize" || a.Type == "window-maximize") {
		// Window-control buttons bypass the camera too (winmgr.go).
		return runWindowAction(a, phase)
	}
	if a != nil && (a.Type == "app-launch" || a.Type == "key-send" || a.Type == "media-key") {
		// PC macro buttons (v3.11.0, macros.go) bypass the camera:
		// they drive the PC the app runs on.
		return runMacroAction(a, phase)
	}
	if a != nil && strings.HasPrefix(a.Type, "lutron-") {
		return runLight(a, phase)
	}
	if a != nil && strings.HasPrefix(a.Type, "atem-") {
		// Switcher buttons bypass the camera as well (atem.go): any
		// button can be a camera button or a switcher button, mixed
		// freely on the same grid.
		return runSwitcherAction(ctx.switcher, a, phase)
	}
	if a != nil && isSpeedControlType(a.Type) {
		// Deck-level speed buttons (v3.2.0, movespeed.go) drive
		// app state, not the camera — like the serial/window/ATEM
		// bypasses above, they never reach a camera driver.
		return runSpeedControl(a, phase)
	}
	d := drivers[cameraTypeOf(cam)]
	if a != nil && isNudgeType(a.Type) {
		// Nudge buttons (v3.2.0, movespeed.go): one tap = one
		// small step at fine speed with an automatic stop, for
		// every driver, from this one doorway.
		return runNudgeAction(d, cam, a, phase, ctx)
	}
	if ctx == nil || !ctx.keepSpeeds {
		// Deck-level speed resolution (v3.2.0, movespeed.go):
		// swap in the effective speeds (fine mode / deck speed)
		// on a copy of the action before anything below — the
		// per-action nudge pulse included — reads them.
		a = effectiveMoveAction(a)
	}
	// Fine nudge mode (v1.1.0): a movement button with Nudge on turns
	// one tap into one tiny step — the drive command goes out, then
	// the stop command follows automatically after PulseMs, and the
	// key release sends nothing. This lives here, in the one doorway
	// every press flows through, so ALL camera drivers (VISCA over
	// IP, VISCA serial, HTTP, …) get identical nudge behaviour.
	if a != nil && a.NudgeOn() && models.IsMomentaryAction(a.Type) {
		if phase == "up" {
			// The stop already went out at the end of the pulse.
			return ActionResult{OK: true, Skipped: true}
		}
		res := d.runAction(cam, a, "down", ctx)
		if !res.OK || res.Skipped {
			return res
		}
		time.Sleep(time.Duration(a.PulseOr()) * time.Millisecond)
		stop := d.runAction(cam, a, "up", ctx)
		if !stop.OK {
			return stop
		}
		res.Query += fmt.Sprintf(" (nudge %dms, auto-stop)", a.PulseOr())
		return res
	}
	return d.runAction(cam, a, phase, ctx)
}

func driverStatus(cam models.Camera) (bool, string) {
	d := drivers[cameraTypeOf(cam)]
	return d.status(cam)
}

func getCameraPosition(cam models.Camera) map[string]int {
	switch cameraTypeOf(cam) {
	case "huddlecam-uvc":
		return uvcGetPosition(cam)
	case "obsbot-osc":
		if d, ok := drivers["obsbot-osc"].(*oscDriverImpl); ok {
			return d.position()
		}
	}
	return nil
}

// ---------------- PTZOptics HTTP driver (v1 behaviour) ----------------

type httpDriver struct{}

func httpQueries(a *models.Action) map[string]string {
	if a == nil || a.Type == "" || a.Type == "none" {
		return nil
	}
	pan, tilt := a.PanOr(10), a.TiltOr(10)
	spd := a.SpeedOr(5)
	switch a.Type {
	case "preset-recall":
		return map[string]string{"down": fmt.Sprintf("poscall&%d", a.PresetOr(1))}
	case "preset-save":
		return map[string]string{"down": fmt.Sprintf("posset&%d", a.PresetOr(1))}
	case "home":
		return map[string]string{"down": "home"}
	case "move-up":
		return map[string]string{"down": fmt.Sprintf("up&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-down":
		return map[string]string{"down": fmt.Sprintf("down&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-left":
		return map[string]string{"down": fmt.Sprintf("left&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-right":
		return map[string]string{"down": fmt.Sprintf("right&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-up-left":
		return map[string]string{"down": fmt.Sprintf("leftup&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-up-right":
		return map[string]string{"down": fmt.Sprintf("rightup&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-down-left":
		return map[string]string{"down": fmt.Sprintf("leftdown&%d&%d", pan, tilt), "up": "ptzstop"}
	case "move-down-right":
		return map[string]string{"down": fmt.Sprintf("rightdown&%d&%d", pan, tilt), "up": "ptzstop"}
	case "zoom-in":
		return map[string]string{"down": fmt.Sprintf("zoomin&%d", spd), "up": "zoomstop"}
	case "zoom-out":
		return map[string]string{"down": fmt.Sprintf("zoomout&%d", spd), "up": "zoomstop"}
	case "focus-in":
		return map[string]string{"down": fmt.Sprintf("focusin&%d", spd), "up": "focusstop"}
	case "focus-out":
		return map[string]string{"down": fmt.Sprintf("focusout&%d", spd), "up": "focusstop"}
	}
	return nil
}

// cameraHTTPClient is the ONE client every PTZOptics HTTP
// command goes through (v3.2.0, Fine Control Spec change 3).
// Honest note from the adversarial review (2026-12-20): the
// previous per-command clients had a nil Transport, which
// means they already shared Go's DefaultTransport — connections
// were already pooled and reused between a move and its stop,
// so this change does NOT measurably cut command latency. It
// makes the reuse explicit (one named client, one pool) and
// keeps it true if a custom transport is ever configured.
// httpSend drains every response body, which is what lets the
// transport reuse the connection. The per-command timeout is
// unchanged.
var cameraHTTPClient = &http.Client{Timeout: 2500 * time.Millisecond}

func httpSend(cam models.Camera, query string) ActionResult {
	if strings.TrimSpace(cam.IP) == "" {
		return ActionResult{OK: false, Error: "No camera IP set in settings.json", Query: query}
	}
	port := cam.Port
	if port == 0 {
		port = 80
	}
	url := fmt.Sprintf("http://%s:%d/cgi-bin/ptzctrl.cgi?ptzcmd&%s", cam.IP, port, query)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return ActionResult{OK: false, Error: err.Error(), Query: query}
	}
	if cam.Username != "" {
		req.SetBasicAuth(cam.Username, cam.Password)
	}
	resp, err := cameraHTTPClient.Do(req)
	if err != nil {
		return ActionResult{OK: false, Error: err.Error(), Query: query}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return ActionResult{OK: true, Status: resp.StatusCode, Query: query}
}

func (httpDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	q := httpQueries(a)[phase]
	if q == "" {
		return ActionResult{OK: true, Skipped: true}
	}
	return httpSend(cam, q)
}

func (httpDriver) status(cam models.Camera) (bool, string) {
	if strings.TrimSpace(cam.IP) == "" {
		return false, "Set the camera IP (or scan for it below)."
	}
	port := cam.Port
	if port == 0 {
		port = 80
	}
	return true, fmt.Sprintf("HTTP commands to %s:%d", cam.IP, port)
}

// jsonNumber is a tiny helper for API writers elsewhere.
func jsonNumber(v int) json.Number { return json.Number(fmt.Sprint(v)) }
