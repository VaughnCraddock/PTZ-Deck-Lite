// ============================================================================
// PTZ Deck Lite — GO EDITION (main.go)
// ----------------------------------------------------------------------------
// What this program is:
//
//	A single-file re-implementation of PTZ Deck Lite (the Node.js app in
//	~/workspace/ptz-deck-lite). It drives an Elgato Stream Deck as a camera
//	controller for a Kingdom Hall AV position: PTZOptics cameras over the
//	network, VISCA cameras over a USB-serial cable, HuddleCamHD/UVC cameras
//	over USB, OBSBOT cameras via OSC, and even a motorised mic stand on a
//	serial port — all edited from a small web page it serves itself.
//
// Why Go?
//
//	The deliverable is exactly ONE file: this compiled .exe. Settings
//	live in the user's AppData folder since v2.4.0
//	(%LOCALAPPDATA%\PTZ Deck Lite\settings.json); a settings.json
//	found beside the exe from an older version is migrated there
//	automatically on first run, and the old file is left in place.
//	No Node.js install, no npm downloads, no runtime folder.
//	Go compiles everything — web server, editor pages, fonts, image drawing —
//	into one static binary. (Vaughn's 2-file rule, 2026-10-22 — the
//	settings half moved to AppData in the v2.4.0 Store preparation.)
//
// How the code is organised (one package, several files):
//
//	main.go        startup: load settings, find the deck, serve the editor
//	server.go      the web API the editor page talks to (same API as Node)
//	settings.go    the settings.json format + loading/saving/migration
//	models.go      Stream Deck model tables (editor grids + USB hardware IDs)
//	render.go      draws each button's picture (photo, symbol, label)
//	deck.go        Stream Deck protocol: key images, brightness, key presses
//	hid_windows.go the Windows USB-HID plumbing (SetupAPI + hid.dll, no CGo)
//	hid_other.go   non-Windows stub — deck runs in "simulation mode"
//	drivers.go     camera dispatcher + the PTZOptics HTTP driver
//	visca.go       VISCA serial camera protocol
//	serial.go      shared serial-port manager (ports stay open on purpose)
//	serialcmd.go   generic serial device buttons (the mic stand: FWD/REV/STOP)
//	dials.go       Stream Deck + dials + touch strip (v2.3.0, DIALS-DESIGN.md)
//	numpad.go      Number Pad Mode: scan-code key table, capture
//	               decisions, dispatch (v2.5.0, NUMPAD-DESIGN.md)
//	numpad_windows.go  the WH_KEYBOARD_LL hook + assistant window
//	numpad_other.go    non-Windows stub (mode reports unavailable)
//	osc.go         OBSBOT driver (OSC messages over UDP)
//	atem.go         Blackmagic ATEM switcher control (UDP 9910):
//	               program/preview/CUT/AUTO button actions + tally
//	atemtest.go     the real ATEM connection test (handshake readback)
//	uvc.go         UVC driver (Linux v4l2-ctl; command template elsewhere)
//	scanner.go     "Find cameras" subnet scanner
//	tray*.go       Windows system-tray icon (Open settings/Restart/Quit);
//	               the .exe is a GUI-subsystem build — no console window
//	log.go         the in-app activity log the editor page shows live
//	               (the GUI build has no console, so this is where
//	               button presses and camera results can be seen)
//	conflicts.go   the startup conflict check (v2.6.0): before any
//	               device opens, scan for other control apps that
//	               would fight this one for the equipment
//	conflicts_windows.go  the Windows scan / prompts / app closing
//	conflicts_other.go    non-Windows stub (no scan, no findings)
//
// Build (from this folder):
//
//	go build -o PTZ-Deck-Lite.exe .          (native)
//	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o PTZ-Deck-Lite.exe .
//	(the Windows build cross-compiles from Linux — pure Go, no C compiler)
//
// ============================================================================
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// appVersion is the release version of this build (semver — see
// RELEASING.md). It is shown in the editor header, the tray tooltip
// and the startup log line so the running build can be identified at
// a glance.
const appVersion = "2.6.0"

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

// minimizedArg is passed ONLY by the start-on-login entry
// (autostart.go): the app starts exactly as usual — tray icon, web
// server, deck — but does not open the editor in the browser.
const minimizedArg = "--minimized"

// parseLaunchArgs reads the launch flags, in any position:
// restartWaitArg (a tray Restart relaunch — pause briefly before
// grabbing the deck and the web port) and minimizedArg (started by
// the start-on-login entry — stay in the tray, no browser pop-up).
func parseLaunchArgs(args []string) (restartWait bool, minimized bool) {
	for _, a := range args {
		switch a {
		case restartWaitArg:
			restartWait = true
		case minimizedArg:
			minimized = true
		}
	}
	return restartWait, minimized
}

// main wires it all together: settings → deck → editor web server.
// If a connected deck's size differs from the editor's chosen model,
// the editor adopts the real deck (same behaviour as the Node app).
func main() {
	restartWait, minimized := parseLaunchArgs(os.Args[1:])
	// Single instance FIRST (SETTINGS-APPDATA-DESIGN.md §9), before
	// settings, deck or server: two copies would fight over all
	// three. runInstanceFlow returns false when this copy must exit
	// (the user said No/Cancel, or the running copy did not stop).
	if !runInstanceFlow(prodInstanceDeps(), restartWait) {
		return
	}
	defer instanceProd.Release()
	// A tray Restart relaunch passes --tray-restart-wait: pause
	// briefly so the instance being replaced has fully let go of the
	// deck and the web port before this one grabs them. (The
	// instance flow above has already waited for the predecessor's
	// guard to free; this is the original settle pause, kept.)
	if restartWait {
		time.Sleep(1500 * time.Millisecond)
	}
	settings = loadSettings()
	logf("[app] PTZ Deck Lite v%s started — editor at http://localhost:%d", appVersion, settings.Port)
	// v2.6.0: the startup conflict check (conflicts.go,
	// CONFLICT-CHECK-SPEC.md) runs HERE — after the single
	// instance is settled and settings are loaded, but before
	// ANY device is opened (deck, camera, ATEM, serial ports,
	// the number-pad hook). If another control app holds the
	// equipment and the user chooses to exit, this copy stops
	// here and nothing was ever grabbed.
	if !runConflictGate(prodConflictDeps()) {
		return
	}
	// The instance file (port + this run's random token) is what
	// lets a later second copy ask THIS copy to stop — loopback
	// only, token required (see POST /api/internal/quit).
	writeInstanceFile(settings.Port)
	// Start on login self-heal (§8): if the setting is on, refresh
	// the startup entry to this exe's current path.
	if exePath, err := executablePath(); err != nil {
		if settings.StartOnLogin {
			logf("[app] Start on login is on, but this app's own file path could not be found: %v", err)
		}
	} else {
		syncAutostartOnStartup(settings, autostartProd, exePath)
	}
	if ready, msg := driverStatus(settings.Camera); ready {
		logf("[app] Camera: %s — %s", cameraTypeOf(settings.Camera), msg)
	} else {
		logf("[app] Camera: %s — NOT READY: %s", cameraTypeOf(settings.Camera), msg)
	}
	// v2.3.0: dial events (Stream Deck +) feed the dial engine
	// (dials.go) — rotation, presses and strip touches.
	deck.onDial = dialEngineProd.handleEvent
	dialEngineProd.strip = deck.repaintStrip
	deck.connect(func(key int, phase string) { handleKey(key, phase, "deck") })
	if d := deck.infoSnapshot(); d.Connected {
		logf("[app] Deck connected: %s (%d keys)", d.Model, d.KeyCount)
	} else {
		logf("[app] Deck: simulation mode — no Stream Deck detected (editor + camera test still work)")
	}
	// If a real deck with a different grid size is attached, adopt it in the editor.
	if d := deck.infoSnapshot(); d.Connected {
		var match *EditorModel
		for _, m := range editorModels {
			mm := m
			if mm.KeyCount == d.KeyCount && mm.IconSize == d.IconSize {
				match = &mm
				break
			}
		}
		if match == nil {
			for _, m := range editorModels {
				mm := m
				if mm.KeyCount == d.KeyCount {
					match = &mm
					break
				}
			}
		}
		if match != nil && match.ID != settings.DeckModel {
			settings.DeckModel = match.ID
			_ = saveSettings(settings)
			fmt.Printf("[deck] Editor model auto-set to %s\n", match.Name)
		}
		deck.repaint(settings, -1)
	}
	// Startup preset (Vaughn, 2026-12-04): as soon as the app starts,
	// send the camera to the preset picked in the editor's "Startup
	// preset" dropdown (preset 1 unless changed; 0 turns this off).
	if n := settings.StartupPresetOr(); n > 0 {
		go func() {
			time.Sleep(1200 * time.Millisecond)
			p := n
			res := runCameraAction(settings.Camera, &Action{Type: "preset-recall", Preset: &p}, "down", &actionCtx{serialDevice: settings.SerialDevice})
			logf("[startup] Startup preset %d via %s -> %s: ok=%v skipped=%v %s %s %s", n, cameraTypeOf(settings.Camera), targetDesc(settings.Camera), res.OK, res.Skipped, presetMappingNote(settings.Camera, n), res.Query, res.Error)
		}()
	}
	url := fmt.Sprintf("http://localhost:%d", settings.Port)
	// A start-on-login launch (--minimized) lives in the tray only:
	// everything else runs, but the editor is NOT opened in the
	// browser. A normal launch opens it as before.
	if !minimized {
		go func() {
			time.Sleep(600 * time.Millisecond)
			openBrowser(url)
		}()
	}
	fmt.Printf("PTZ Deck Lite (Go edition) running:  %s\n", url)
	if settings.AllowNetwork() {
		fmt.Println("Network access is ON — phones/tablets on this network can open the dashboard at this PC's address on the same port.")
	} else {
		fmt.Println("Network access is OFF — the web pages answer on this PC only (127.0.0.1).")
	}
	fmt.Println("Edit your buttons in the browser page above. Closing the browser tab does NOT stop the app — on Windows, use the tray icon by the clock (Open settings / Restart / Quit).")

	// v2.0.0 background jobs: the dead-man watchdog for web-held
	// momentary keys, and the periodic real camera connection test
	// that feeds the dashboard status card.
	startWatchdog()
	startCameraTestLoop()
	// v2.3.0: the dial engine's dead-man / podium-pulse ticker.
	startDialTicker()

	// v2.5.0: Number Pad Mode — install the keyboard hook now if
	// the saved setting says the mode is on. When it is off this
	// installs nothing and the keyboard is untouched. An install
	// failure is logged and reported in the status (never hidden).
	numPadProd.ApplySettings(settings)

	// v2.1.0: the ATEM switcher supervisor (connects when switcher
	// control is enabled and an address is set) and its periodic
	// real connection test for the dashboard's switcher card.
	configureAtem()
	if switcherConfigured(settings.Switcher) {
		logf("[app] Switcher: ATEM control enabled — target %s", atemTargetAddress(settings.Switcher))
	}
	startSwitcherTestLoop()

	// The quit path is created and wired BEFORE the web server
	// starts (v2.4.0 fix pass, F3): the single-instance stop
	// endpoint (POST /api/internal/quit) can be hit the moment the
	// server is listening, and it must never find instanceQuitFunc
	// still nil — a stop request arriving during startup would be
	// acknowledged but silently dropped.
	quitCh := make(chan struct{})
	var quitOnce sync.Once
	requestQuit := func() { quitOnce.Do(func() { close(quitCh) }) }
	// The single-instance stop endpoint triggers exactly this same
	// quit path as the tray's Quit.
	instanceQuitFunc = requestQuit

	if err := startWebServer(); err != nil {
		fmt.Println("Server error:", err)
		removeInstanceFile()
		return
	}

	// The tray icon (Windows) owns the app's lifetime from here: its
	// Quit — or a Restart, which relaunches first — is what shuts the
	// server down. On other platforms nothing closes quitCh and the
	// app serves until the process is killed, exactly as before.
	startTray(trayActions{
		openSettings: func() { openBrowser(url) },
		restart: func() {
			restartExecutable()
			requestQuit()
		},
		quit: requestQuit,
		networkAccess: func() bool {
			stateMu.Lock()
			defer stateMu.Unlock()
			return settings.AllowNetwork()
		},
		setNetworkAccess: func(allow bool) {
			stateMu.Lock()
			prevAllow := settings.AllowNetworkAccess
			settings.AllowNetworkAccess = &allow
			s := settings
			stateMu.Unlock()
			_ = saveSettings(s)
			if err := restartWebServer(prevAllow); err != nil {
				logf("[app] Network access toggle from tray failed: %v", err)
				return
			}
			logf("[app] Network access %s (tray) — web server now binds %s", map[bool]string{true: "ON", false: "OFF"}[allow], bindAddrFor(s))
		},
		numPadEnabled: func() bool {
			stateMu.Lock()
			defer stateMu.Unlock()
			return settings.NumPad.Enabled
		},
		setNumPadEnabled: func(on bool) { applyNumPadEnabled(on) },
		toggleAssistant:  func() { toggleNumPadAssistant() },
		numPadActive:     func() bool { return numPadProd.Status().Active },
	})

	<-quitCh
	// v2.3.0: on shutdown, stop anything a dial set moving — a
	// camera or the podium motor must never be left running.
	dialEngineProd.StopAll("app shutdown")
	// v2.5.0: the same for the number pad — release any held pad
	// keys, then remove the keyboard hook and hide the assistant
	// window. The single-instance handoff arrives through this
	// same quit path, so the outgoing copy always unhooks before
	// the incoming copy installs its own hook.
	numPadProd.Shutdown()
	shutdownWebServer()
	// Single instance: remove this run's instance file BEFORE the
	// deferred guard Release runs, so a waiting second copy never
	// reads a dead copy's file after acquiring the guard.
	removeInstanceFile()
	fmt.Println("PTZ Deck Lite stopped.")
}
