// depcheck.go — the "Check this PC" dependency check (v3.4.0,
// Vaughn's idea, from Sam Sabin's field finding that a hall PC
// needs the Arduino Uno R4 support installed before the
// motorized stand's serial port works at all).
//
// The checks are driven by THIS hall's saved settings: only
// what the hall actually uses gets checked. Every item reports
// exactly one of three states, in plain words:
//
//		depReady          "ready"
//		depNeedsAttention "needs-attention"
//		depNotUsed        "not-used"
//
//	  - Serial device (the motorized stand): not configured →
//	    not used. Configured port missing from the PC's serial
//	    ports → needs attention with the Uno R4 setup steps.
//	    Port present but cannot be opened → needs attention
//	    (busy, or the driver is missing) with the same steps.
//	    Port opens at the configured baud → ready. The check
//	    NEVER writes a byte to the port — opening it is the
//	    whole check, so the stand cannot move. A port the app
//	    already holds open reports ready without being probed
//	    again — unless it holds it at a DIFFERENT baud or for
//	    the camera: one physical port serves one device, so
//	    that is needs-attention, never a second open.
//	  - Deck software: the Elgato Stream Deck app and Bitfocus
//	    Companion both fight PTZ Deck Lite for the deck (the
//	    startup conflict gate in conflicts.go refuses to share
//	    for the same reason). Either one running → needs
//	    attention, naming which. Neither → ready. The process
//	    scan only exists on Windows; anywhere else the item
//	    reports ready with a "not checked on this platform"
//	    detail instead of pretending.
//	  - Camera: NO new test. The item surfaces the camera's
//	    existing status — the periodic connection test result
//	    (cameratest.go) when there is one for the configured
//	    type, else the driver's own status line. No camera
//	    configured → not used.
//
// Results are RUNTIME STATE ONLY: kept in memory, never
// written to the settings file, and the settings schema does
// not change. One quiet run happens at startup (app.go, in a
// goroutine after settings load — it never gates or delays
// device connections; it waits briefly for the first camera
// connection test so its camera line is the tested result,
// not the unverified configuration line), and the Settings
// page can re-run the checks on demand via
// POST /api/dependency-check.
package services

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// The three states an item can report. The strings are the
// JSON values the editor renders.
const (
	depReady          = "ready"
	depNeedsAttention = "needs-attention"
	depNotUsed        = "not-used"
)

// depCheckItem is one line of the report: a name, one state,
// a plain-words detail, and — when there is a fix the user can
// follow — the steps and the official link, one tap away in
// the editor.
type depCheckItem struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	State  string   `json:"state"`
	Detail string   `json:"detail"`
	Steps  []string `json:"steps,omitempty"`
	Link   string   `json:"link,omitempty"`
}

// depCheckReport is one full run: when it ran and its items.
type depCheckReport struct {
	RanAt string         `json:"ranAt"`
	Items []depCheckItem `json:"items"`
}

// unoR4Link is Arduino's official software page — the only
// download the check ever points at. There is no standalone
// driver file; the driver arrives with the IDE and the UNO R4
// Boards package (docs.arduino.cc, UNO R4 getting-started).
const unoR4Link = "https://www.arduino.cc/en/software"

// unoR4Steps is the spec's setup list, condensed for the UI.
// Plain ASD-STE style: one action per step, in order.
func unoR4Steps(baud int) []string {
	return []string{
		"Install the Arduino IDE from the Arduino software page (the link below). Accept the driver prompt if Windows shows one.",
		"Open the Arduino IDE. Open Boards Manager.",
		"In Boards Manager, search for Arduino UNO R4 Boards and install the package. It supports UNO R4 Minima, UNO R4 WiFi, and Nano R4.",
		"Unplug the stand controller. Plug it in again with a USB data cable.",
		"Open Windows Device Manager. Open Ports (COM & LPT). Confirm the Arduino shows a COM port number.",
		"Close the Arduino IDE and its Serial Monitor. One program can hold a COM port at a time.",
		fmt.Sprintf("In PTZ Deck Lite Settings, select that COM port for the serial device. Keep the baud rate at %d.", baud),
		"If no COM port appears: try a different USB data cable and a different USB port first. Do not download drivers from third-party driver sites.",
	}
}

// depCheckDeps bundles every outside touch the checks make,
// so tests drive the whole report with fakes (same pattern as
// conflictDeps in conflicts.go).
type depCheckDeps struct {
	// listPorts returns the PC's serial port paths.
	listPorts func() []string
	// portHeldBaud reports the baud of any handle the app
	// already holds for this port path, at any baud.
	portHeldBaud func(path string) (int, bool)
	// probeOpenPort opens the port and writes nothing; on
	// success the handle stays open in the serial manager.
	probeOpenPort func(path string, baud int) error
	// scanProcesses lists running processes (conflicts.go).
	scanProcesses func() ([]procInfo, error)
	// processScanWorks is false where the process scan does
	// not exist (non-Windows): the deck-software item then
	// reports ready with a not-checked detail.
	processScanWorks bool
	// lastCameraTest is the camera's latest real connection
	// test result, or nil when none has run yet.
	lastCameraTest func() *cameraTestResult
	// cameraStatus is the camera driver's own status line.
	cameraStatus func(models.Camera) (bool, string)
}

// prodDepCheckDeps wires the checks to the real pieces.
func prodDepCheckDeps() depCheckDeps {
	return depCheckDeps{
		listPorts: func() []string {
			infos := listSerialPorts()
			out := make([]string, 0, len(infos))
			for _, p := range infos {
				out = append(out, p.Path)
			}
			return out
		},
		portHeldBaud:     serialManager.heldBaud,
		probeOpenPort:    serialManager.probeOpen,
		scanProcesses:    platScanProcesses,
		processScanWorks: runtime.GOOS == "windows",
		lastCameraTest:   lastCameraTest,
		cameraStatus:     driverStatus,
	}
}

// depCheckSerial is the stand check. It never writes to the
// port: presence + a successful open is the whole proof. (No
// VID/PID matching — Sam's exact board variant, Minima or
// WiFi, is unverified, and a name hint would prove nothing
// about the driver anyway.)
func depCheckSerial(d depCheckDeps, s *models.Settings) depCheckItem {
	dev := s.SerialDevice
	name := dev.Name
	if name == "" {
		name = "Serial device"
	}
	item := depCheckItem{ID: "serial", Name: name + " (motorized stand)"}
	port := strings.TrimSpace(dev.ComPort)
	if port == "" {
		item.State = depNotUsed
		item.Detail = "No serial device is set up in Settings, so there is nothing to check."
		return item
	}
	baud := dev.Baud
	if baud == 0 {
		baud = 9600
	}
	// One physical port serves ONE device. If the camera is a
	// VISCA-serial camera set to this same port, the port can
	// prove nothing about the stand — and probing it would
	// fight the camera. Say so instead of guessing.
	if cameraTypeOf(s.Camera) == "visca-serial" && serialPortKey(s.Camera.ComPort) == serialPortKey(port) {
		item.State = depNeedsAttention
		item.Detail = fmt.Sprintf("The camera and the stand are both set to %s. One serial port can only serve one device, so the stand cannot be checked on its own. Give the stand its own port in Settings.", port)
		return item
	}
	// A port the app already holds open is never probed again:
	// at the stand's own baud it is ready; at any other baud it
	// belongs to another device and a second open would fail
	// or fight the working handle.
	if heldBaud, held := d.portHeldBaud(port); held {
		if heldBaud == baud {
			item.State = depReady
			item.Detail = fmt.Sprintf("PTZ Deck Lite has %s open at %d baud.", port, baud)
		} else {
			item.State = depNeedsAttention
			item.Detail = fmt.Sprintf("PTZ Deck Lite already has %s open at %d baud for another device. The stand is set to the same port at %d baud, and one port can only serve one device at one speed. Give the stand its own port in Settings.", port, heldBaud, baud)
		}
		return item
	}
	found := false
	for _, p := range d.listPorts() {
		if serialPortKey(p) == serialPortKey(port) {
			found = true
			break
		}
	}
	if !found {
		item.State = depNeedsAttention
		item.Detail = fmt.Sprintf("The stand controller on %s was not found on this PC. Check the USB cable first. If this PC has never run the stand, Arduino UNO R4 or Nano R4 support may not be installed yet — follow the steps.", port)
		item.Steps = unoR4Steps(baud)
		item.Link = unoR4Link
		return item
	}
	if err := d.probeOpenPort(port, baud); err != nil {
		item.State = depNeedsAttention
		item.Detail = fmt.Sprintf("%s is present but PTZ Deck Lite could not open it (%v). The port may be held by another program — close the Arduino IDE and Serial Monitor — or Arduino UNO R4 or Nano R4 support may be missing. Follow the steps, then check again.", port, err)
		item.Steps = unoR4Steps(baud)
		item.Link = unoR4Link
		return item
	}
	item.State = depReady
	item.Detail = fmt.Sprintf("%s opened at %d baud. The check sent no command — the stand did not move.", port, baud)
	return item
}

// deckRivalExes are the two conflictTable programs this check
// is about — the ones that fight PTZ Deck Lite for the deck
// itself — matched by executable name, which is stable, rather
// than by display string, which is a label someone could
// rename (silently disabling this check). (Warn-tier apps
// like OBS are NOT rivals here — the camera they hold is the
// camera check's business, and the startup gate already warns
// about them separately.)
var deckRivalExes = map[string]bool{
	"streamdeck.exe": true,
	"companion.exe":  true,
}

func isDeckRival(r conflictRule) bool {
	for _, e := range r.ExeNames {
		if deckRivalExes[strings.ToLower(e)] {
			return true
		}
	}
	return false
}

// depCheckDeckSoftware is the conflict check.
func depCheckDeckSoftware(d depCheckDeps) depCheckItem {
	item := depCheckItem{ID: "deck-software", Name: "Deck control software"}
	if !d.processScanWorks {
		item.State = depReady
		item.Detail = "Not checked on this platform — this check runs on Windows."
		return item
	}
	procs, err := d.scanProcesses()
	if err != nil {
		// Fail open, like the startup conflict gate: a broken
		// scan must not cry wolf on every launch. The item says
		// plainly that the check could not run, and the error
		// is logged.
		logf("[depcheck] running-programs scan failed: %v", err)
		item.State = depReady
		item.Detail = fmt.Sprintf("Could not check the running programs (%v). If the Elgato Stream Deck app or Bitfocus Companion is open, close it before the meeting.", err)
		return item
	}
	var found []string
	for _, f := range findConflicts(procs) {
		if isDeckRival(f.Rule) {
			found = append(found, f.Rule.Display)
		}
	}
	if len(found) > 0 {
		item.State = depNeedsAttention
		item.Detail = fmt.Sprintf("%s is running. It and PTZ Deck Lite fight over the deck — close it before the meeting so the deck has one owner.", strings.Join(found, " and "))
		return item
	}
	item.State = depReady
	item.Detail = "PTZ Deck Lite has the deck to itself — the Elgato Stream Deck software and Bitfocus Companion are not running."
	return item
}

// cameraConfigured says whether the saved camera has a target
// to talk to at all, per connection type.
func cameraConfigured(cam models.Camera) bool {
	switch cameraTypeOf(cam) {
	case "visca-serial":
		return strings.TrimSpace(cam.ComPort) != ""
	case "huddlecam-uvc":
		return strings.TrimSpace(cam.Device) != "" || strings.TrimSpace(cam.UvcCommand) != ""
	case "obsbot-osc":
		return cam.OscPort > 0
	default: // ptzoptics-http, visca-ip, onvif — network types
		return strings.TrimSpace(cam.IP) != ""
	}
}

// depCheckCamera surfaces the camera's EXISTING status — the
// periodic connection test when there is one for the
// configured type, else the driver's status line. It runs no
// test of its own.
func depCheckCamera(d depCheckDeps, s *models.Settings) depCheckItem {
	cam := s.Camera
	name := cam.Name
	if name == "" {
		name = "Camera"
	}
	item := depCheckItem{ID: "camera", Name: "Camera — " + name}
	if !cameraConfigured(cam) {
		item.State = depNotUsed
		item.Detail = "No camera is set up in Settings, so there is nothing to check."
		return item
	}
	if t := d.lastCameraTest(); t != nil && t.Type == cameraTypeOf(cam) {
		item.Detail = "Last connection test: " + t.Message
		if t.OK {
			item.State = depReady
		} else {
			item.State = depNeedsAttention
		}
		return item
	}
	ready, msg := d.cameraStatus(cam)
	// Label the fallback for what it is: the driver's status
	// line reflects the SAVED SETTINGS, not a live test — a
	// configured-but-unplugged camera reads ready here. The
	// startup run waits for the first real test (below) so
	// this path is the exception, not the norm.
	item.Detail = "Saved-settings status: " + msg
	if ready {
		item.State = depReady
	} else {
		item.State = depNeedsAttention
	}
	return item
}

// The last report, in memory only. depRunMu serializes runs
// (a startup run and a button run must never probe the same
// port at the same time); depMu guards the stored report.
var (
	depRunMu sync.Mutex
	depMu    sync.Mutex
	depLast  *depCheckReport
)

// runDependencyCheck runs every check against the current
// settings and stores the report as runtime state.
func runDependencyCheck() depCheckReport {
	return runDependencyCheckWith(prodDepCheckDeps())
}

// runStartupDependencyCheck is the one quiet run at app start
// (app.go starts it in a goroutine, after the camera test loop
// starts). It first waits — briefly — for the camera test's
// first result, so the stored report's camera line is the
// TESTED result rather than the driver's unverified
// configuration line. Bounded: if no test result lands within
// the deadline, the run proceeds with what exists. It never
// gates or delays any device connection.
func runStartupDependencyCheck() {
	deadline := time.Now().Add(10 * time.Second)
	for lastCameraTest() == nil && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	runDependencyCheck()
}

func runDependencyCheckWith(d depCheckDeps) depCheckReport {
	depRunMu.Lock()
	defer depRunMu.Unlock()
	// Snapshot the settings STRUCT under the lock (the pattern
	// dials.go uses): several handlers mutate the live struct
	// in place under stateMu (e.g. the camera save writes
	// settings.Camera), so reading fields from the shared
	// pointer after unlocking would race them and could mix
	// two configurations in one report.
	stateMu.Lock()
	snap := *settings
	stateMu.Unlock()
	rep := depCheckReport{
		RanAt: time.Now().Format(time.RFC3339),
		Items: []depCheckItem{
			depCheckSerial(d, &snap),
			depCheckDeckSoftware(d),
			depCheckCamera(d, &snap),
		},
	}
	stored := rep
	depMu.Lock()
	depLast = &stored
	depMu.Unlock()
	for _, it := range rep.Items {
		logf("[depcheck] %s: %s — %s", it.Name, it.State, it.Detail)
	}
	return rep
}

// lastDependencyCheck returns the stored report, if any run
// has completed in this launch.
func lastDependencyCheck() (depCheckReport, bool) {
	depMu.Lock()
	defer depMu.Unlock()
	if depLast == nil {
		return depCheckReport{}, false
	}
	return *depLast, true
}
