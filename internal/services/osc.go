// osc.go — the OBSBOT driver: OSC (Open Sound Control) over UDP.
// PTZ Deck Lite never touches the OBSBOT's USB cable; OBSBOT's own software
// (OBSBOT Center, or an OSC controller app) owns the camera, and we send it
// OSC messages: /POSITION pan tilt zoom, /XY for movement, /ZOOM, /CENTER,
// /STORE. Presets are positions stored on the button. Hold-to-move works
// with a 120 ms ticker that nudges a tracked position — Go idea: a
// time.Ticker in its own goroutine is Go's version of setInterval.
package services

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// OBSBOT OSC driver — OSC 1.0 over UDP, identical behaviour to the Node
// edition's drivers/osc.js (tracked position, 120 ms hold-to-move timers).

func oscPad4(b []byte) []byte {
	if rem := len(b) % 4; rem != 0 {
		return append(b, make([]byte, 4-rem)...)
	}
	return b
}

func oscString(s string) []byte {
	return oscPad4(append([]byte(s), 0))
}

type oscArg struct {
	T string
	I int32
	F float32
	S string
}

// oscEncode builds one OSC 1.0 message: NUL-terminated, 4-byte-aligned
// address + type-tag string, then big-endian arguments.
func oscEncode(address string, args []oscArg) []byte {
	tags := ","
	for _, a := range args {
		tags += a.T
	}
	parts := [][]byte{oscString(address), oscString(tags)}
	for _, a := range args {
		switch a.T {
		case "i":
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], uint32(a.I))
			parts = append(parts, b[:])
		case "f":
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], math.Float32bits(a.F))
			parts = append(parts, b[:])
		default:
			parts = append(parts, oscString(a.S))
		}
	}
	return bytes.Join(parts, nil)
}

type oscDriverImpl struct {
	mu       sync.Mutex
	pan      int
	tilt     int
	zoom     int
	timers   []*time.Ticker
	done     chan struct{}
	sendFunc func(cam models.Camera, address string, args []oscArg) ActionResult // tests
}

func (d *oscDriverImpl) position() map[string]int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return map[string]int{"pan": d.pan, "tilt": d.tilt, "zoom": d.zoom}
}

func oscAddrs(cam models.Camera) map[string]string {
	return map[string]string{
		"position": defStr(cam.AddrPosition, "/POSITION"),
		"xy":       defStr(cam.AddrXY, "/XY"),
		"zoom":     defStr(cam.AddrZoom, "/ZOOM"),
		"center":   defStr(cam.AddrCenter, "/CENTER"),
		"pos":      defStr(cam.AddrPos, "/POS"),
		"store":    defStr(cam.AddrStore, "/STORE"),
	}
}

func defStr(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

func (d *oscDriverImpl) send(cam models.Camera, address string, args []oscArg) ActionResult {
	if d.sendFunc != nil {
		return d.sendFunc(cam, address, args)
	}
	host := strings.TrimSpace(cam.OscHost)
	if host == "" {
		host = "127.0.0.1"
	}
	if cam.OscPort == 0 {
		return ActionResult{OK: false, Error: "Set the OSC port (the one shown in OBSBOT Center / your OSC controller) in the camera settings."}
	}
	packet := oscEncode(address, args)
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP(host), Port: cam.OscPort})
	if err != nil {
		return ActionResult{OK: false, Error: "OSC send failed: " + err.Error()}
	}
	defer conn.Close()
	if _, err := conn.Write(packet); err != nil {
		return ActionResult{OK: false, Error: "OSC send failed: " + err.Error()}
	}
	return ActionResult{OK: true}
}

func (d *oscDriverImpl) stopTimers() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.timers {
		t.Stop()
	}
	d.timers = nil
	if d.done != nil {
		close(d.done)
		d.done = nil
	}
}

func (d *oscDriverImpl) every(fn func()) {
	d.stopTimers()
	fn()
	done := make(chan struct{})
	ticker := time.NewTicker(120 * time.Millisecond)
	d.mu.Lock()
	d.timers = append(d.timers, ticker)
	d.done = done
	d.mu.Unlock()
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				fn()
			}
		}
	}()
}

func (d *oscDriverImpl) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	if a == nil || a.Type == "" || a.Type == "none" {
		return ActionResult{OK: true, Skipped: true}
	}
	A := oscAddrs(cam)
	t := a.Type
	if phase == "up" {
		if strings.HasPrefix(t, "move-") || strings.HasPrefix(t, "zoom-") || strings.HasPrefix(t, "focus-") {
			d.stopTimers()
			return ActionResult{OK: true, Query: "OSC stop (position hold)", Position: d.position()}
		}
		return ActionResult{OK: true, Skipped: true}
	}
	stepPan := max(1, int(float64(a.PanOr(10))/2.0+0.5))
	stepTilt := max(1, int(float64(a.TiltOr(10))/2.0+0.5))
	stepZoom := max(1, a.SpeedOr(5))
	switch t {
	case "position-recall":
		d.mu.Lock()
		d.pan, d.tilt, d.zoom = a.PosPanOr(0), a.PosTiltOr(0), a.PosZoomOr(0)
		p, ti, z := d.pan, d.tilt, d.zoom
		d.mu.Unlock()
		r := d.send(cam, A["position"], []oscArg{{T: "i", I: int32(p)}, {T: "i", I: int32(ti)}, {T: "i", I: int32(z)}})
		r.Query = fmt.Sprintf("OSC %s %d %d %d", A["position"], p, ti, z)
		r.Position = d.position()
		return r
	case "position-save":
		if ctx != nil && ctx.savePosition != nil {
			ctx.savePosition(d.position())
		}
		r := d.send(cam, A["store"], nil)
		pos := d.position()
		r.Query = fmt.Sprintf("OSC %s (tracked position %d,%d,%d)", A["store"], pos["pan"], pos["tilt"], pos["zoom"])
		r.Position = pos
		return r
	case "home":
		d.mu.Lock()
		d.pan, d.tilt = 0, 0
		d.mu.Unlock()
		r := d.send(cam, A["center"], nil)
		r.Query = "OSC " + A["center"]
		r.Position = d.position()
		return r
	case "zoom-in", "zoom-out":
		dir := 1
		if t == "zoom-out" {
			dir = -1
		}
		d.every(func() {
			d.mu.Lock()
			d.zoom = clampI(d.zoom+dir*stepZoom, 0, 100)
			z := d.zoom
			d.mu.Unlock()
			d.send(cam, A["zoom"], []oscArg{{T: "i", I: int32(z)}})
		})
		return ActionResult{OK: true, Query: fmt.Sprintf("OSC %s (hold to zoom)", A["zoom"])}
	case "osc-custom":
		addr := strings.TrimSpace(a.OscAddress)
		if !strings.HasPrefix(addr, "/") {
			return ActionResult{OK: false, Error: "Custom OSC address must start with /"}
		}
		var args []oscArg
		var vals []string
		for _, p := range strings.Split(a.OscArgs, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			vals = append(vals, p)
			if iv, err := strconv.ParseInt(p, 10, 32); err == nil {
				args = append(args, oscArg{T: "i", I: int32(iv)})
			} else if fv, err := strconv.ParseFloat(p, 32); err == nil && strings.ContainsAny(p, ".e") {
				args = append(args, oscArg{T: "f", F: float32(fv)})
			} else {
				args = append(args, oscArg{T: "s", S: p})
			}
		}
		r := d.send(cam, addr, args)
		r.Query = fmt.Sprintf("OSC %s %s", addr, strings.Join(vals, " "))
		return r
	default:
		if !strings.HasPrefix(t, "move-") {
			return ActionResult{OK: true, Skipped: true}
		}
		dx, dy := 0, 0
		if strings.Contains(t, "left") {
			dx = -1
		} else if strings.Contains(t, "right") {
			dx = 1
		}
		if strings.Contains(t, "up") {
			dy = 1
		} else if strings.Contains(t, "down") {
			dy = -1
		}
		d.every(func() {
			d.mu.Lock()
			d.pan += dx * stepPan
			d.tilt += dy * stepTilt
			d.mu.Unlock()
			d.send(cam, A["xy"], []oscArg{{T: "i", I: int32(dx * stepPan * 4)}, {T: "i", I: int32(dy * stepTilt * 4)}})
		})
		return ActionResult{OK: true, Query: fmt.Sprintf("OSC %s (hold to move)", A["xy"])}
	}
}

func (d *oscDriverImpl) status(cam models.Camera) (bool, string) {
	host := defStr(strings.TrimSpace(cam.OscHost), "127.0.0.1")
	if cam.OscPort > 0 {
		return true, fmt.Sprintf("OSC target %s:%d — OBSBOT software must be running with OSC enabled.", host, cam.OscPort)
	}
	return false, "Set the OSC port from OBSBOT Center / your OSC controller."
}
