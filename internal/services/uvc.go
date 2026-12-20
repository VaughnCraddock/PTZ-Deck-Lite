// uvc.go — the UVC driver: cameras controlled down their USB video cable
// (HuddleCamHD USB models and other UVC PTZ cameras). There are no presets
// inside a plain UVC camera, so positions live on the buttons.
//
//	Linux: full support by shelling out to v4l2-ctl (v4l-utils), whose
//	       pan/tilt units are hundredths of a degree (hence the ×360 from
//	       our -100..100 abstract scale — the range is ±360.00° in
//	       0.01° units mapped over our ±100 abstract range).
//	Windows/macOS: no stock command-line UVC PTZ tool exists, so only a
//	       user-supplied uvcCommand template runs; the editor steers
//	       motorised cameras to the VISCA driver there instead.
package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// UVC driver — identical behaviour to the Node edition's drivers/uvc.js:
// full support on Linux via v4l2-ctl; on Windows/macOS only via a custom
// uvcCommand template (the app steers motorised cameras to VISCA there).

var uvcState = struct {
	sync.Mutex
	pan, tilt, zoom, focus int
	timers                 []*time.Ticker
	done                   chan struct{}
}{}

var uvcExec = func(name string, args ...string) (string, error) {
	// Same 3-second cap the Node driver used (execFile timeout).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func uvcStopTimers() {
	uvcState.Lock()
	defer uvcState.Unlock()
	for _, t := range uvcState.timers {
		t.Stop()
	}
	uvcState.timers = nil
	if uvcState.done != nil {
		close(uvcState.done)
		uvcState.done = nil
	}
}

func uvcToV4l2() map[string]int {
	uvcState.Lock()
	defer uvcState.Unlock()
	return map[string]int{
		"pan_absolute":   uvcState.pan * 360,
		"tilt_absolute":  uvcState.tilt * 360,
		"zoom_absolute":  uvcState.zoom,
		"focus_absolute": uvcState.focus,
	}
}

// uvcApply pushes the listed absolute controls to the camera from the
// tracked position (v4l2-ctl on Linux, the command template elsewhere).
func uvcApply(cam models.Camera, which []string) ActionResult {
	device := strings.TrimSpace(cam.Device)
	if runtime.GOOS == "linux" {
		if device == "" {
			return ActionResult{OK: false, Error: "No UVC device chosen — pick the /dev/video device in the editor."}
		}
		vals := uvcToV4l2()
		var ctrls []string
		for _, k := range which {
			ctrls = append(ctrls, fmt.Sprintf("%s=%d", k, vals[k]))
		}
		_, err := uvcExec("v4l2-ctl", "-d", device, "--set-ctrl", strings.Join(ctrls, ","))
		if err != nil {
			if strings.Contains(err.Error(), "executable file not found") || strings.Contains(err.Error(), "no such file") {
				return ActionResult{OK: false, Error: "v4l2-ctl not found — install v4l-utils (sudo apt install v4l-utils), or use the VISCA serial driver."}
			}
			return ActionResult{OK: false, Error: err.Error()}
		}
		return ActionResult{OK: true}
	}
	if cam.UvcCommand != "" {
		uvcState.Lock()
		pan, tilt, zoom := uvcState.pan, uvcState.tilt, uvcState.zoom
		uvcState.Unlock()
		cmdStr := strings.NewReplacer(
			"{device}", device,
			"{pan}", fmt.Sprint(pan),
			"{tilt}", fmt.Sprint(tilt),
			"{zoom}", fmt.Sprint(zoom),
		).Replace(cam.UvcCommand)
		parts := strings.Fields(cmdStr)
		if len(parts) == 0 {
			return ActionResult{OK: false, Error: "Empty uvcCommand."}
		}
		if _, err := uvcExec(parts[0], parts[1:]...); err != nil {
			return ActionResult{OK: false, Error: err.Error()}
		}
		return ActionResult{OK: true}
	}
	return ActionResult{OK: false, Error: fmt.Sprintf("UVC PTZ control is not built in on %s — on Windows use the VISCA serial driver for HuddleCamHD/PTZOptics cameras, or set a custom uvcCommand tool in settings.", runtime.GOOS)}
}

var v4l2GetRe = map[string]*regexp.Regexp{}

func uvcGetPosition(cam models.Camera) map[string]int {
	if runtime.GOOS == "linux" && strings.TrimSpace(cam.Device) != "" {
		out, err := uvcExec("v4l2-ctl", "-d", strings.TrimSpace(cam.Device), "--get-ctrl", "pan_absolute,tilt_absolute,zoom_absolute,focus_absolute")
		if err == nil && out != "" {
			get := func(name string) (int, bool) {
				re, ok := v4l2GetRe[name]
				if !ok {
					re = regexp.MustCompile(name + `:\s*(-?\d+)`)
					v4l2GetRe[name] = re
				}
				m := re.FindStringSubmatch(out)
				if m == nil {
					return 0, false
				}
				var v int
				fmt.Sscanf(m[1], "%d", &v)
				return v, true
			}
			uvcState.Lock()
			if v, ok := get("pan_absolute"); ok {
				uvcState.pan = int(float64(v)/360.0 + signF(v)*0.5)
			}
			if v, ok := get("tilt_absolute"); ok {
				uvcState.tilt = int(float64(v)/360.0 + signF(v)*0.5)
			}
			if v, ok := get("zoom_absolute"); ok {
				uvcState.zoom = v
			}
			if v, ok := get("focus_absolute"); ok {
				uvcState.focus = v
			}
			uvcState.Unlock()
		}
	}
	uvcState.Lock()
	defer uvcState.Unlock()
	return map[string]int{"pan": uvcState.pan, "tilt": uvcState.tilt, "zoom": uvcState.zoom, "focus": uvcState.focus}
}

func signF(v int) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

type uvcDriver struct{}

func (uvcDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	if a == nil || a.Type == "" || a.Type == "none" {
		return ActionResult{OK: true, Skipped: true}
	}
	t := a.Type
	if phase == "up" {
		if strings.HasPrefix(t, "move-") || strings.HasPrefix(t, "zoom-") || strings.HasPrefix(t, "focus-") {
			uvcStopTimers()
			pos := uvcPos()
			return ActionResult{OK: true, Query: "UVC stop (position hold)", Position: pos}
		}
		return ActionResult{OK: true, Skipped: true}
	}
	stepPan := max(1, int(float64(a.PanOr(10))/2.0+0.5))
	stepTilt := max(1, int(float64(a.TiltOr(10))/2.0+0.5))
	stepZoom := max(1, a.SpeedOr(5))
	switch t {
	case "position-recall":
		uvcState.Lock()
		uvcState.pan, uvcState.tilt, uvcState.zoom = a.PosPanOr(0), a.PosTiltOr(0), a.PosZoomOr(0)
		uvcState.Unlock()
		r := uvcApply(cam, []string{"pan_absolute", "tilt_absolute", "zoom_absolute"})
		pos := uvcPos()
		r.Query = fmt.Sprintf("UVC position %d,%d,%d", pos["pan"], pos["tilt"], pos["zoom"])
		r.Position = pos
		return r
	case "position-save":
		pos := uvcGetPosition(cam)
		if ctx != nil && ctx.savePosition != nil {
			ctx.savePosition(pos)
		}
		delete(pos, "focus")
		return ActionResult{OK: true, Query: fmt.Sprintf("UVC captured position %d,%d,%d", pos["pan"], pos["tilt"], pos["zoom"]), Position: pos}
	case "home":
		uvcState.Lock()
		uvcState.pan, uvcState.tilt = 0, 0
		uvcState.Unlock()
		r := uvcApply(cam, []string{"pan_absolute", "tilt_absolute"})
		r.Query = "UVC home (center)"
		r.Position = uvcPos()
		return r
	case "zoom-in", "zoom-out", "focus-in", "focus-out":
		isZoom := strings.HasPrefix(t, "zoom")
		dir := 1
		if strings.HasSuffix(t, "out") {
			dir = -1
		}
		uvcEvery(func() {
			uvcState.Lock()
			if isZoom {
				uvcState.zoom = clampI(uvcState.zoom+dir*stepZoom, 0, 100)
			} else {
				uvcState.focus = clampI(uvcState.focus+dir*stepZoom, 0, 100)
			}
			uvcState.Unlock()
			ctrl := "zoom_absolute"
			if !isZoom {
				ctrl = "focus_absolute"
			}
			uvcApply(cam, []string{ctrl})
		})
		return ActionResult{OK: true, Query: fmt.Sprintf("UVC %s (hold)", t)}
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
		uvcEvery(func() {
			uvcState.Lock()
			uvcState.pan = clampI(uvcState.pan+dx*stepPan, -100, 100)
			uvcState.tilt = clampI(uvcState.tilt+dy*stepTilt, -100, 100)
			uvcState.Unlock()
			uvcApply(cam, []string{"pan_absolute", "tilt_absolute"})
		})
		return ActionResult{OK: true, Query: "UVC move (hold)"}
	}
}

func uvcPos() map[string]int {
	uvcState.Lock()
	defer uvcState.Unlock()
	return map[string]int{"pan": uvcState.pan, "tilt": uvcState.tilt, "zoom": uvcState.zoom, "focus": uvcState.focus}
}

func uvcEvery(fn func()) {
	uvcStopTimers()
	fn()
	done := make(chan struct{})
	ticker := time.NewTicker(120 * time.Millisecond)
	uvcState.Lock()
	uvcState.timers = append(uvcState.timers, ticker)
	uvcState.done = done
	uvcState.Unlock()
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

type uvcDevice struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

func uvcListDevices() []uvcDevice {
	if runtime.GOOS != "linux" {
		return []uvcDevice{}
	}
	ents, err := os.ReadDir("/dev")
	if err != nil {
		return []uvcDevice{}
	}
	var out []uvcDevice
	re := regexp.MustCompile(`^video\d+$`)
	for _, e := range ents {
		if re.MatchString(e.Name()) {
			out = append(out, uvcDevice{Path: "/dev/" + e.Name(), Label: "/dev/" + e.Name()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	if out == nil {
		out = []uvcDevice{}
	}
	return out
}

func (uvcDriver) status(cam models.Camera) (bool, string) {
	if runtime.GOOS == "linux" {
		if strings.TrimSpace(cam.Device) != "" {
			return true, fmt.Sprintf("UVC device %s via v4l2-ctl", cam.Device)
		}
		return false, "Pick the camera /dev/video device."
	}
	return false, "UVC direct control needs Linux (v4l2-ctl). On Windows, HuddleCamHD/PTZOptics cameras are best driven with the VISCA serial driver."
}
