// visca.go — the VISCA protocol driver: PTZ cameras with an RS-232/RS-485
// port, reached through a USB-to-serial cable. VISCA is Sony's camera
// protocol: every command is a short byte packet ending in 0xFF. The packet
// layouts here are byte-identical to the Node edition (which was verified
// against the PTZOptics/VISCA references) — see the table in the KB
// Build Notes. Presets live IN the camera, like the HTTP driver.
package services

import (
	"encoding/hex"
	"fmt"
	"strings"

	"ptzdecklite/internal/models"
)

// VISCA-over-serial driver — byte-identical packets to the Node edition
// (see the packet table in the Node drivers/visca.js and the KB Build Notes).

type viscaDriver struct{}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// viscaWirePreset translates an app preset number into the number a
// VISCA camera expects on the wire. The app counts presets from 1
// (what the buttons show and what Vaughn asked for, 2026-12-04);
// VISCA cameras like the hall's ADKIDO count their first preset as 0,
// so the wire number is one less: app 1 -> camera 0, app 2 -> 1, ...
// This is the ONLY place the offset is applied — both VISCA drivers
// (serial and over-IP) build their packets through viscaPacket, which
// calls this once. The result is clamped to 0..255, so no preset value
// (0, unset, or an over-large number in a hand-edited settings file)
// can produce an out-of-range byte or a nil packet: a preset-recall
// on the "down" phase always sends.
func viscaWirePreset(appPreset int) int {
	w := appPreset - 1
	if w < 0 {
		w = 0
	}
	if w > 255 {
		w = 255
	}
	return w
}

// presetMappingNote describes, for the activity log, how an app
// preset number lands on the connected camera, so the 1 -> 0 mapping
// can be seen live when a preset button is pressed. VISCA cameras get
// the offset above; PTZOptics cameras count from 1 like the app does,
// so their driver sends the number unchanged. Other camera types
// store positions instead of camera presets and get no note.
func presetMappingNote(cam models.Camera, appPreset int) string {
	switch cameraTypeOf(cam) {
	case "visca-ip", "visca-serial":
		return fmt.Sprintf("preset: app %d -> camera %d", appPreset, viscaWirePreset(appPreset))
	case "ptzoptics-http":
		return fmt.Sprintf("preset: %d (this camera counts from 1 — no offset)", appPreset)
	}
	return ""
}

// viscaPacket builds the exact bytes for one action+phase. On release
// ("up"), movement actions send their stop packet; one-shot actions
// (presets, home) send nothing.
func viscaPacket(cam models.Camera, a *models.Action, phase string) []byte {
	if a == nil || a.Type == "" || a.Type == "none" {
		return nil
	}
	addr := cam.Address
	if addr == 0 {
		addr = 1
	}
	h := byte(0x80 | addr)
	pan := clampI(a.PanOr(10), 1, 24)
	tilt := clampI(a.TiltOr(10), 1, 20)
	spd := clampI(a.SpeedOr(5), 0, 7)
	t := a.Type
	if phase == "up" {
		switch {
		case strings.HasPrefix(t, "move-"):
			return []byte{h, 0x01, 0x06, 0x01, 0x00, 0x00, 0x03, 0x03, 0xFF}
		case strings.HasPrefix(t, "zoom-"):
			return []byte{h, 0x01, 0x04, 0x07, 0x00, 0xFF}
		case strings.HasPrefix(t, "focus-"):
			return []byte{h, 0x01, 0x04, 0x08, 0x00, 0xFF}
		}
		return nil
	}
	wirePreset := viscaWirePreset(a.PresetOr(1))
	switch t {
	case "preset-recall":
		return []byte{h, 0x01, 0x04, 0x3F, 0x02, byte(wirePreset), 0xFF}
	case "preset-save":
		return []byte{h, 0x01, 0x04, 0x3F, 0x01, byte(wirePreset), 0xFF}
	case "home":
		return []byte{h, 0x01, 0x06, 0x04, 0xFF}
	case "zoom-in":
		return []byte{h, 0x01, 0x04, 0x07, byte(0x20 | spd), 0xFF}
	case "zoom-out":
		return []byte{h, 0x01, 0x04, 0x07, byte(0x30 | spd), 0xFF}
	case "focus-in":
		return []byte{h, 0x01, 0x04, 0x08, byte(0x20 | spd), 0xFF}
	case "focus-out":
		return []byte{h, 0x01, 0x04, 0x08, byte(0x30 | spd), 0xFF}
	default:
		if !strings.HasPrefix(t, "move-") {
			return nil
		}
		pd, td := byte(0x03), byte(0x03)
		if strings.Contains(t, "left") {
			pd = 0x01
		} else if strings.Contains(t, "right") {
			pd = 0x02
		}
		if strings.Contains(t, "up") {
			td = 0x01
		} else if strings.Contains(t, "down") {
			td = 0x02
		}
		return []byte{h, 0x01, 0x06, 0x01, byte(pan), byte(tilt), pd, td, 0xFF}
	}
}

func (viscaDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	pkt := viscaPacket(cam, a, phase)
	if pkt == nil {
		return ActionResult{OK: true, Skipped: true}
	}
	q := "VISCA " + strings.ToUpper(hex.EncodeToString(pkt))
	if strings.TrimSpace(cam.ComPort) == "" {
		return ActionResult{OK: false, Error: "No COM port chosen for the VISCA camera — pick one in the editor.", Query: q}
	}
	baud := cam.Baud
	if baud == 0 {
		baud = 9600
	}
	if err := serialWrite(cam.ComPort, baud, pkt, false); err != nil {
		return ActionResult{OK: false, Error: "Serial port error: " + err.Error(), Query: q}
	}
	return ActionResult{OK: true, Query: q}
}

func (viscaDriver) status(cam models.Camera) (bool, string) {
	if strings.TrimSpace(cam.ComPort) == "" {
		return false, "Pick the COM port of your USB-to-serial cable."
	}
	baud := cam.Baud
	if baud == 0 {
		baud = 9600
	}
	return true, fmt.Sprintf("VISCA serial on %s @ %d baud", cam.ComPort, baud)
}
