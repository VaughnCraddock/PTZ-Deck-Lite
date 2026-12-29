// relay.go — PTZ Deck Touch relay mode (v3.11.0).
//
// When relay mode is on (Settings → Relay), Lite takes control
// instructions from a PTZ Deck Touch and executes them against the
// configured camera and button actions: the Touch is the control
// surface, Lite owns the camera profiles and command generation —
// the split Vaughn approved in TOUCH-LITE-RELAY-PROPOSAL.md.
//
// The wire format is the Touch event stream, specified in
// BENCH-DEVKIT.md (stage 6) and the Touch firmware's DESIGN.md:
//
//	EVT v=1 src=link state=<on|off> orient=<bench|touch>
//	EVT v=1 src=stick x=<-1000..1000> y=<-1000..1000>
//	EVT v=1 src=dpad btn=<up|right|down|left> state=<down|up>
//	EVT v=1 src=center btn=<left|right> state=<down|up>
//	EVT v=1 src=key state=<down|up>
//	EVT v=1 src=dial dir=<left|right>
//	EVT v=1 src=psh state=<down|up>
//	EVT v=1 src=key0 state=<down|up>
//	EVT v=1 src=deck key=<1A..3C> state=<down|up>
//	EVT v=1 src=deck knob=<K1|K2|K3> state=<down|up>
//	EVT v=1 src=deck knob=<K1|K2|K3> dir=<left|right>
//	EVT v=1 src=deck code=0xXX state=<0|1>
//	EVT v=2 src=action name=<action> state=<down|up>
//
// The stream rides the Touch's consoles, so anything that can put
// those lines in front of Lite works. Three inputs feed ONE line
// handler: a TCP listener (a Touch or a bridge for one connects to
// Lite), an outbound TCP connection to a Touch console (the
// shipping Touch firmware serves its consoles on TCP 2323 — it
// does not dial out — so Lite connects to it, exactly like the
// v3.7.0 Touch driver did), and a serial port (e.g. an Arduino on
// a podium PC forwarding the same lines). Non-EVT lines on a
// stream are console chatter and are ignored, per the spec.
//
// Execution rules:
//   - The stick always drives the configured camera, proportional
//     to its deflection, with a dead-man stop: the drive stops
//     when the stick centres, when the goodbye line arrives, when
//     a stream drops, or when lines stop arriving mid-drive.
//   - v=2 action names carry their own meaning (the assignment
//     was made ON THE TOUCH; it ships all-unassigned) and map to
//     Lite actions in evtActionFor below.
//   - Raw v=1 controls fire only what the user assigned them in
//     the relay section of the settings file (Relay.Actions).
//     Unassigned controls are logged and do nothing — the
//     standing no-auto-assign rule.
package services

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
	"ptzdecklite/internal/models"
)

// relayDeadMan is how long the stick may stay deflected with no
// new event line from its source before Lite stops the camera on
// its own. The Touch re-emits a deflected stick every 100 ms, so
// 750 ms of silence means the stream (or the Touch) is gone.
const relayDeadMan = 750 * time.Millisecond

type relayStatus struct {
	Enabled   bool     `json:"enabled"`
	Listening bool     `json:"listening"`
	Connected bool     `json:"connected"`
	Sources   []string `json:"sources"`
	Orient    string   `json:"orient"`
	LastEvent string   `json:"lastEvent"`
	LastError string   `json:"lastError,omitempty"`
}

type relayEngine struct {
	mu        sync.Mutex
	cfg       models.RelaySettings
	cancel    context.CancelFunc
	sources   map[string]bool // live input names: "network", "touch", "serial"
	orient    string
	lastEvent string
	lastError string
	lastLine  time.Time

	lineMu sync.Mutex // serialises line handling across transports
	drive  *relayDrive
}

type relayDrive struct {
	action *models.Action // the move action that started the drive
	source string         // transport the stick lines came in on
}

var relayProd = &relayEngine{sources: map[string]bool{}}

func (e *relayEngine) Status() relayStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := relayStatus{
		Enabled:   e.cfg.Enabled,
		Orient:    e.orient,
		LastEvent: e.lastEvent,
		LastError: e.lastError,
	}
	for name, live := range e.sources {
		if live {
			st.Sources = append(st.Sources, name)
		}
	}
	st.Listening = e.sources["network"]
	st.Connected = len(st.Sources) > 0
	return st
}

func relayStatusObj() relayStatus { return relayProd.Status() }

// Configure applies a relay settings section: everything from the
// previous configuration stops, and the enabled inputs start.
// Called at startup and after every settings save, like the
// number pad's ApplySettings.
func (e *relayEngine) Configure(cfg models.RelaySettings) {
	e.mu.Lock()
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.cfg = cfg
	e.sources = map[string]bool{}
	e.lastError = ""
	e.mu.Unlock()

	e.stopDrive("relay reconfigured")

	if !cfg.Enabled {
		logf("[relay] Relay mode off")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	e.cancel = cancel
	e.mu.Unlock()

	if cfg.TouchHost == "" {
		// Listen mode (the default): a Touch or a bridge connects
		// to us. With a TouchHost set, Lite dials out instead and
		// no listener opens.
		go e.listenLoop(ctx, cfg.RelayListenPortOr())
	} else {
		go e.dialLoop(ctx, cfg.TouchHost)
	}
	if cfg.SerialPort != "" {
		if why := e.serialConflict(cfg.SerialPort); why != "" {
			e.setError(why)
			logf("[relay] Serial input NOT started: %s", why)
		} else {
			go e.serialLoop(ctx, cfg.SerialPort, cfg.RelaySerialBaudOr())
		}
	}
	go e.deadManLoop(ctx)
	logf("[relay] Relay mode ON — listen port %d, touch host %q, serial %q",
		cfg.RelayListenPortOr(), cfg.TouchHost, cfg.SerialPort)
}

// serialConflict reports why the relay serial input must not open
// the given port, or "" when it may: the port may already belong
// to the serial device (mic stand) or a VISCA-serial camera, and a
// serial port has exactly one owner.
func (e *relayEngine) serialConflict(port string) string {
	stateMu.Lock()
	defer stateMu.Unlock()
	key := serialPortKey(port)
	if settings.SerialDevice.ComPort != "" && serialPortKey(settings.SerialDevice.ComPort) == key {
		return fmt.Sprintf("%s is already the serial device port (mic stand) — pick a different port for the relay input", port)
	}
	if cameraTypeOf(settings.Camera) == "visca-serial" && settings.Camera.ComPort != "" &&
		serialPortKey(settings.Camera.ComPort) == key {
		return fmt.Sprintf("%s is already the camera's serial port — pick a different port for the relay input", port)
	}
	return ""
}

// StopAll shuts the relay down (app shutdown): inputs close and
// any drive in progress stops.
func (e *relayEngine) StopAll(why string) {
	e.mu.Lock()
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.mu.Unlock()
	e.stopDrive(why)
}

func (e *relayEngine) setError(msg string) {
	e.mu.Lock()
	e.lastError = msg
	e.mu.Unlock()
}

func (e *relayEngine) setSource(name string, live bool) {
	e.mu.Lock()
	if live {
		e.sources[name] = true
	} else {
		delete(e.sources, name)
	}
	e.mu.Unlock()
}

// ---- transports -------------------------------------------------

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// listenLoop accepts Touch connections on the listen port until
// the configuration is torn down.
func (e *relayEngine) listenLoop(ctx context.Context, port int) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		e.setError(fmt.Sprintf("listen on port %d failed: %v", port, err))
		logf("[relay] Listen on port %d failed: %v", port, err)
		return
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	logf("[relay] Listening for a Touch on port %d", port)
	for {
		conn, err := ln.Accept()
		if err != nil {
			return // listener closed (reconfigure / shutdown)
		}
		go e.readStream(ctx, "network", conn, conn.RemoteAddr().String())
	}
}

// dialLoop keeps an outbound connection to a Touch console open,
// reconnecting while the configuration stands. On connect it asks
// the console for the event stream ("link on") — the console
// command the Touch's own consoles accept.
func (e *relayEngine) dialLoop(ctx context.Context, host string) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		conn, err := net.DialTimeout("tcp", host, 5*time.Second)
		if err != nil {
			e.setError(fmt.Sprintf("connect to Touch at %s failed: %v", host, err))
			if !sleepCtx(ctx, 5*time.Second) {
				return
			}
			continue
		}
		_, _ = conn.Write([]byte("link on\n"))
		e.readStream(ctx, "touch", conn, host)
		if !sleepCtx(ctx, 2*time.Second) {
			return
		}
	}
}

// serialLoop keeps the serial input open, reconnecting while the
// configuration stands. Opening the port can reboot an attached
// Arduino (~2 s) — it opens once per (re)connect and stays open.
func (e *relayEngine) serialLoop(ctx context.Context, path string, baud int) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		port, err := serial.Open(path, &serial.Mode{BaudRate: baud, DataBits: 8, Parity: serial.NoParity, StopBits: serial.OneStopBit})
		if err != nil {
			e.setError(fmt.Sprintf("open serial input %s failed: %v", path, err))
			if !sleepCtx(ctx, 5*time.Second) {
				return
			}
			continue
		}
		e.readStream(ctx, "serial", port, path)
		if !sleepCtx(ctx, 2*time.Second) {
			return
		}
	}
}

// readStream consumes one input stream line by line until it ends
// or the configuration is torn down. When the stream ends, a
// stick drive that came from it stops (the v3.7 link-drop STOP).
func (e *relayEngine) readStream(ctx context.Context, source string, r io.ReadCloser, who string) {
	e.setSource(source, true)
	logf("[relay] %s input connected (%s)", source, who)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = r.Close()
		case <-done:
		}
	}()
	defer func() {
		e.setSource(source, false)
		e.stopDriveFrom(source, "input disconnected")
		logf("[relay] %s input disconnected (%s)", source, who)
	}()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 65536)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !strings.HasPrefix(line, "EVT ") {
			continue // console chatter: the spec says ignore it
		}
		e.handleLine(line, source)
	}
}

// deadManLoop stops a stick drive whose source has gone quiet.
func (e *relayEngine) deadManLoop(ctx context.Context) {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.lineMu.Lock()
			if e.drive != nil {
				e.mu.Lock()
				quiet := time.Since(e.lastLine)
				e.mu.Unlock()
				if quiet > relayDeadMan {
					e.stopDriveLocked("event stream went quiet (dead-man)")
				}
			}
			e.lineMu.Unlock()
		}
	}
}

// ---- the line handler -------------------------------------------

type evtLine struct {
	version int
	src     string
	kv      map[string]string
}

// parseEVTLine parses one "EVT v=<n> src=<s> k=v ..." line.
// ok=false for anything that is not a well-formed EVT line.
func parseEVTLine(line string) (evtLine, bool) {
	parts := strings.Fields(line)
	if len(parts) < 3 || parts[0] != "EVT" {
		return evtLine{}, false
	}
	ev := evtLine{kv: map[string]string{}}
	switch parts[1] {
	case "v=1":
		ev.version = 1
	case "v=2":
		ev.version = 2
	default:
		return evtLine{}, false
	}
	for _, p := range parts[2:] {
		k, v, found := strings.Cut(p, "=")
		if !found {
			continue
		}
		if k == "src" {
			ev.src = v
		} else {
			ev.kv[k] = v
		}
	}
	if ev.src == "" {
		return evtLine{}, false
	}
	return ev, true
}

func (e *relayEngine) handleLine(line, source string) {
	ev, ok := parseEVTLine(line)
	if !ok {
		return
	}
	e.lineMu.Lock()
	defer e.lineMu.Unlock()
	e.mu.Lock()
	e.lastEvent = line
	e.lastLine = time.Now()
	e.mu.Unlock()

	switch {
	case ev.version == 2 && ev.src == "action":
		e.execActionName(ev.kv["name"], ev.kv["state"], source)
	case ev.version == 1:
		e.handleV1(ev, source)
	default:
		logf("[relay] Ignored line: %s", line)
	}
}

func (e *relayEngine) handleV1(ev evtLine, source string) {
	switch ev.src {
	case "link":
		switch ev.kv["state"] {
		case "on":
			e.mu.Lock()
			e.orient = ev.kv["orient"]
			e.mu.Unlock()
			logf("[relay] Touch link ON (orient %s) via %s", ev.kv["orient"], source)
		case "off":
			logf("[relay] Touch link OFF (goodbye) via %s", source)
			e.stopDriveLocked("link goodbye")
		}
	case "stick":
		x, _ := strconv.Atoi(ev.kv["x"])
		y, _ := strconv.Atoi(ev.kv["y"])
		e.driveStick(x, y, source)
	case "dpad":
		e.execControl("dpad-"+ev.kv["btn"], ev.kv["state"], source)
	case "center":
		e.execControl("center-"+ev.kv["btn"], ev.kv["state"], source)
	case "key", "psh", "key0":
		e.execControl(ev.src, ev.kv["state"], source)
	case "dial":
		e.pulseControl("dial-" + ev.kv["dir"])
	case "deck":
		switch {
		case ev.kv["key"] != "":
			e.execControl("deck-"+ev.kv["key"], ev.kv["state"], source)
		case ev.kv["knob"] != "" && ev.kv["dir"] != "":
			e.pulseControl("knob-" + ev.kv["knob"] + "-" + ev.kv["dir"])
		case ev.kv["knob"] != "":
			e.execControl("knob-"+ev.kv["knob"], ev.kv["state"], source)
		default:
			logf("[relay] Deck line with no key/knob (code=%s) — nothing assigned can match it", ev.kv["code"])
		}
	default:
		logf("[relay] Unknown EVT source %q — ignored", ev.src)
	}
}

// execControl runs the button Action the user assigned to a raw
// v=1 control. Unassigned controls are logged and do nothing.
func (e *relayEngine) execControl(id, phase, source string) {
	if phase != "down" && phase != "up" {
		return
	}
	a := e.assignment(id)
	if a == nil {
		if phase == "down" {
			logf("[relay] Touch control %s pressed — not assigned in relay settings, nothing sent", id)
		}
		return
	}
	res := e.runAction(a, phase)
	logf("[relay] Touch control %s %s -> action %s via %s: ok=%v skipped=%v %s", id, phase, a.Type, source, res.OK, res.Skipped, res.Error)
}

// pulseControl fires an assignment as a down+up pulse (knob turns
// and dial detents have no hold — one line per step).
func (e *relayEngine) pulseControl(id string) {
	a := e.assignment(id)
	if a == nil {
		logf("[relay] Touch control %s turned — not assigned in relay settings, nothing sent", id)
		return
	}
	res := e.runAction(a, "down")
	_ = e.runAction(a, "up")
	logf("[relay] Touch control %s pulse -> action %s: ok=%v %s", id, a.Type, res.OK, res.Error)
}

func (e *relayEngine) assignment(id string) *models.Action {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.Actions == nil {
		return nil
	}
	a := e.cfg.Actions[id]
	if a == nil || a.Type == "" || a.Type == "none" {
		return nil
	}
	cp := *a
	return &cp
}

// runAction executes one action against the current settings,
// through the same doorway every button press uses.
func (e *relayEngine) runAction(a *models.Action, phase string) ActionResult {
	stateMu.Lock()
	cam, device, switcher := settings.Camera, settings.SerialDevice, settings.Switcher
	stateMu.Unlock()
	return runCameraAction(cam, a, phase, &actionCtx{serialDevice: device, switcher: switcher})
}

// ---- the stick --------------------------------------------------

// stickDriveFor maps a stick position to a move: the direction
// type the camera drivers speak, per-axis speeds in the drivers'
// real ranges (pan 1..24, tilt 1..20), and whether the stick is
// deflected at all. The Touch already applied its dead zone, so
// any non-zero axis is a real deflection.
func stickDriveFor(x, y int) (typ string, panSpeed, tiltSpeed int, active bool) {
	if x == 0 && y == 0 {
		return "", 0, 0, false
	}
	vert := ""
	if y > 0 {
		vert = "up"
	} else if y < 0 {
		vert = "down"
	}
	horz := ""
	if x > 0 {
		horz = "right"
	} else if x < 0 {
		horz = "left"
	}
	switch {
	case vert != "" && horz != "":
		typ = "move-" + vert + "-" + horz
	case vert != "":
		typ = "move-" + vert
	default:
		typ = "move-" + horz
	}
	panSpeed = 1
	if x != 0 {
		panSpeed = clampI(int(math.Round(math.Abs(float64(x))/1000*24)), 1, 24)
	}
	tiltSpeed = 1
	if y != 0 {
		tiltSpeed = clampI(int(math.Round(math.Abs(float64(y))/1000*20)), 1, 20)
	}
	return typ, panSpeed, tiltSpeed, true
}

func (e *relayEngine) driveStick(x, y int, source string) {
	typ, pan, tilt, active := stickDriveFor(x, y)
	if !active {
		e.stopDriveLocked("stick centred")
		return
	}
	a := &models.Action{Type: typ, PanSpeed: &pan, TiltSpeed: &tilt}
	if e.drive != nil && e.drive.action.Type == typ &&
		e.drive.action.PanSpeed != nil && *e.drive.action.PanSpeed == pan &&
		e.drive.action.TiltSpeed != nil && *e.drive.action.TiltSpeed == tilt {
		return // same drive already running at the same speeds
	}
	if e.drive != nil && e.drive.action.Type != typ {
		e.stopDriveLocked("direction changed")
	}
	stateMu.Lock()
	cam, device, switcher := settings.Camera, settings.SerialDevice, settings.Switcher
	stateMu.Unlock()
	res := runCameraAction(cam, a, "down", &actionCtx{serialDevice: device, switcher: switcher, keepSpeeds: true})
	if !res.OK {
		logf("[relay] Stick drive %s failed: %s", typ, res.Error)
		return
	}
	e.drive = &relayDrive{action: a, source: source}
}

// stopDriveLocked stops any stick drive in progress. The caller
// holds lineMu (or is a lifecycle path that takes it).
func (e *relayEngine) stopDriveLocked(why string) {
	if e.drive == nil {
		return
	}
	a := e.drive.action
	e.drive = nil
	stateMu.Lock()
	cam, device, switcher := settings.Camera, settings.SerialDevice, settings.Switcher
	stateMu.Unlock()
	res := runCameraAction(cam, a, "up", &actionCtx{serialDevice: device, switcher: switcher, keepSpeeds: true})
	logf("[relay] Stick drive stopped (%s): ok=%v %s", why, res.OK, res.Error)
}

func (e *relayEngine) stopDrive(why string) {
	e.lineMu.Lock()
	defer e.lineMu.Unlock()
	e.stopDriveLocked(why)
}

func (e *relayEngine) stopDriveFrom(source, why string) {
	e.lineMu.Lock()
	defer e.lineMu.Unlock()
	if e.drive != nil && e.drive.source == source {
		e.stopDriveLocked(why)
	}
}

// ---- EVT v=2 action names ---------------------------------------

// evtActionFor maps one EVT v=2 action name (the Touch's
// assignment vocabulary) to the Lite action it executes.
// handled=false means the name is not part of the vocabulary.
// A nil action with handled=true is a name Lite deliberately
// treats as a no-op: camera-next / camera-prev (Lite drives ONE
// configured camera — there is nothing to cycle) and link-toggle
// (the Touch flips its own link; Lite just watches it happen).
func evtActionFor(name string) (a *models.Action, hold bool, handled bool) {
	if strings.HasPrefix(name, "preset-recall-") {
		if n, err := strconv.Atoi(strings.TrimPrefix(name, "preset-recall-")); err == nil && n >= 1 && n <= 8 {
			return &models.Action{Type: "preset-recall", Preset: &n}, false, true
		}
		return nil, false, false
	}
	if strings.HasPrefix(name, "preset-save-") {
		if n, err := strconv.Atoi(strings.TrimPrefix(name, "preset-save-")); err == nil && n >= 1 && n <= 8 {
			return &models.Action{Type: "preset-save", Preset: &n}, false, true
		}
		return nil, false, false
	}
	switch name {
	case "pan-left":
		return &models.Action{Type: "move-left"}, true, true
	case "pan-right":
		return &models.Action{Type: "move-right"}, true, true
	case "tilt-up":
		return &models.Action{Type: "move-up"}, true, true
	case "tilt-down":
		return &models.Action{Type: "move-down"}, true, true
	case "zoom-in":
		return &models.Action{Type: "zoom-in"}, true, true
	case "zoom-out":
		return &models.Action{Type: "zoom-out"}, true, true
	case "boom-up": // the podium / mic stand, on the serial device
		return &models.Action{Type: "serial-send", SerialDown: "FWD", SerialUp: "STOP", SerialEncoding: "text", SerialEol: "lf"}, true, true
	case "boom-down":
		return &models.Action{Type: "serial-send", SerialDown: "REV", SerialUp: "STOP", SerialEncoding: "text", SerialEol: "lf"}, true, true
	case "boom-stop":
		return &models.Action{Type: "serial-send", SerialDown: "STOP", SerialEncoding: "text", SerialEol: "lf"}, false, true
	case "camera-next", "camera-prev", "link-toggle", "none":
		return nil, false, true
	}
	return nil, false, false
}

// execActionName executes one EVT v=2 line. Hold actions follow
// the line's own edges (down starts, up stops); one-shot actions
// fire on the down edge only.
func (e *relayEngine) execActionName(name, phase, source string) {
	a, hold, handled := evtActionFor(name)
	if !handled {
		logf("[relay] Unknown EVT v=2 action %q via %s — ignored", name, source)
		return
	}
	if a == nil {
		if phase == "down" {
			logf("[relay] EVT v=2 action %s via %s — no Lite equivalent (single configured camera / Touch-local), nothing sent", name, source)
		}
		return
	}
	if !hold && phase != "down" {
		return
	}
	if hold && phase != "down" && phase != "up" {
		return
	}
	res := e.runAction(a, phase)
	logf("[relay] EVT v=2 action %s %s -> %s: ok=%v skipped=%v %s", name, phase, a.Type, res.OK, res.Skipped, res.Error)
}
