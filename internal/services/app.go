package services

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// appVersion is the release version of this build (semver — see
// RELEASING.md). It is shown in the editor header, the tray tooltip
// and the startup log line so the running build can be identified at
// a glance.
const appVersion = "3.12.1"

// minimizedArg is passed ONLY by the start-on-login entry
// (autostart.go): the app starts exactly as usual — tray icon, web
// server, deck — with the desktop window hidden.
const minimizedArg = "--minimized"

// parseLaunchArgs reads the launch flags, in any position:
// restartWaitArg (a tray Restart relaunch — pause briefly before
// grabbing the deck and the web port) and minimizedArg (started by
// the start-on-login entry — stay in the tray).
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

// DesktopWindow owns the native event loop until the window or controller quits.
type DesktopWindow func(controller http.Handler, minimized, background bool, show, quit <-chan struct{}) error

func RunDesktop(args []string, window DesktopWindow) error {
	err := run(context.Background(), window, args)
	if err != nil {
		platNotifyInstance(err.Error())
	}
	return err
}

// RunServer runs the controller in the foreground until its context is canceled.
func RunServer(ctx context.Context) error { return run(ctx, nil, nil) }

func run(ctx context.Context, window DesktopWindow, args []string) error {
	desktop := window != nil
	restartWait, minimized := parseLaunchArgs(args)
	// Single instance FIRST (SETTINGS-APPDATA-DESIGN.md §9), before
	// settings, deck or server: two copies would fight over all
	// three. runInstanceFlow returns false when this copy must exit
	// (the user said No/Cancel, or the running copy did not stop).
	instance := prodInstanceDeps()
	conflicts := prodConflictDeps()
	if !desktop {
		instance.prompt = func() promptChoice { return promptNo }
		conflicts.promptBlocks = func(_, _ []conflictFinding) conflictChoice { return conflictExit }
		conflicts.promptWarn = func(_ []conflictFinding) bool { return false }
		conflicts.notify = func(msg string) { logf("[conflict] %s", msg) }
	}
	if !runInstanceFlow(instance, restartWait) {
		if desktop {
			return nil
		}
		return fmt.Errorf("another PTZ Deck Lite instance is running")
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
	settings = store.Load()
	logf("[app] PTZ Deck Lite v%s started — editor at http://localhost:%d", appVersion, settings.Port)
	// v2.6.0: the startup conflict check (conflicts.go,
	// CONFLICT-CHECK-SPEC.md) runs HERE — after the single
	// instance is settled and settings are loaded, but before
	// ANY device is opened (deck, camera, ATEM, serial ports,
	// the number-pad hook). If another control app holds the
	// equipment and the user chooses to exit, this copy stops
	// here and nothing was ever grabbed.
	if !runConflictGate(conflicts) {
		if desktop {
			return nil
		}
		return fmt.Errorf("startup stopped by the equipment conflict check")
	}
	// The instance file (port + this run's random token) is what
	// lets a later second copy ask THIS copy to stop — loopback
	// only, token required (see POST /api/internal/quit).
	writeInstanceFile(settings.Port)
	// Start on login self-heal (§8): if the setting is on, refresh
	// the startup entry to this exe's current path.
	background := true
	if desktop && hasPackageIdentity() {
		background = configureStoreLaunch(!minimized)
	} else if desktop {
		if exePath, err := executablePath(); err != nil {
			if settings.StartOnLogin {
				logf("[app] Start on login is on, but this app's own file path could not be found: %v", err)
			}
		} else {
			syncAutostartOnStartup(settings, autostartProd, exePath)
		}
	}
	if ready, msg := driverStatus(settings.Camera); ready {
		logf("[app] Camera: %s — %s", cameraTypeOf(settings.Camera), msg)
	} else {
		logf("[app] Camera: %s — NOT READY: %s", cameraTypeOf(settings.Camera), msg)
	}
	// v2.3.0: dial events (Stream Deck +) feed the dial engine
	// (dials.go) — rotation, presses and strip touches.
	deck.onDial = dialEngineProd.handleEvent
	dialEngineProd.strip = repaintDialStrips
	deck.onKey = func(key int, phase string) { handleKey(key, phase, "deck") }
	// v3.6.0: the VSDinside Stream Dock N3 (streamdock.go) routes
	// through the same two doorways — its keys into handleKey, its
	// knobs into the dial engine.
	streamDock.onKey = func(key int, phase string) { handleKey(key, phase, "streamdock") }
	streamDock.onDial = dialEngineProd.handleEvent
	deck.keyIsSerial = func(key int) bool {
		stateMu.Lock()
		defer stateMu.Unlock()
		b := settings.Button(key)
		return b.Action != nil && b.Action.Type == "serial-send"
	}
	discover := func() {
		if !deck.connect() {
			return
		}
		d := deck.infoSnapshot()
		if !d.Connected {
			return
		}
		stateMu.Lock()
		var match *models.EditorModel
		for _, m := range models.EditorModels {
			mm := m
			if strings.HasPrefix(mm.ID, "sd-") {
				continue // stream-dock editor layouts are never Elgato hardware
			}
			if mm.KeyCount == d.KeyCount && mm.IconSize == d.IconSize {
				match = &mm
				break
			}
		}
		if match == nil {
			for _, m := range models.EditorModels {
				mm := m
				if strings.HasPrefix(mm.ID, "sd-") {
					continue // stream-dock editor layouts are never Elgato hardware
				}
				if mm.KeyCount == d.KeyCount {
					match = &mm
					break
				}
			}
		}
		if match != nil && match.ID != settings.DeckModel {
			settings.DeckModel = match.ID
			_ = store.Save(settings)
			fmt.Printf("[deck] Editor model auto-set to %s\n", match.Name)
		}
		s := settings
		stateMu.Unlock()
		deck.repaint(s, -1)
	}
	discover()
	deckCtx, stopDiscovery := context.WithCancel(context.Background())
	var monitors sync.WaitGroup
	monitors.Add(4)
	go func() { defer monitors.Done(); deck.animateHeldKeys(deckCtx) }()
	go func() { defer monitors.Done(); streamDock.monitor(deckCtx) }()
	go func() { defer monitors.Done(); runVideoKeys(deckCtx) }()
	go func() {
		defer monitors.Done()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-deckCtx.Done():
				return
			case <-ticker.C:
				discover()
			}
		}
	}()
	defer func() { stopDiscovery(); monitors.Wait() }()
	// Startup preset (Vaughn, 2026-12-04): as soon as the app starts,
	// send the camera to the preset picked in the editor's "Startup
	// preset" dropdown (preset 1 unless changed; 0 turns this off).
	if n := settings.StartupPresetOr(); n > 0 {
		go func() {
			time.Sleep(1200 * time.Millisecond)
			p := n
			res := runCameraAction(settings.Camera, &models.Action{Type: "preset-recall", Preset: &p}, "down", &actionCtx{serialDevice: settings.SerialDevice})
			logf("[startup] Startup preset %d via %s -> %s: ok=%v skipped=%v %s %s %s", n, cameraTypeOf(settings.Camera), targetDesc(settings.Camera), res.OK, res.Skipped, presetMappingNote(settings.Camera, n), res.Query, res.Error)
		}()
	}
	url := fmt.Sprintf("http://localhost:%d", settings.Port)
	fmt.Printf("PTZ Deck Lite (Go edition) running:  %s\n", url)
	if settings.AllowNetwork() {
		fmt.Println("Network access is ON — phones/tablets on this network can open the dashboard at this PC's address on the same port.")
	} else {
		fmt.Println("Network access is OFF — the web pages answer on this PC only (127.0.0.1).")
	}
	if !desktop {
		fmt.Println("Press Ctrl+C to stop the server.")
	}

	// v2.0.0 background jobs: the dead-man watchdog for web-held
	// momentary keys, and the periodic real camera connection test
	// that feeds the dashboard status card.
	startWatchdog()
	startCameraTestLoop()
	// v3.4.0: one quiet dependency check at startup (depcheck.go)
	// — in a goroutine, after settings load, so it never gates
	// or delays any device connection. It briefly waits for the
	// first camera connection test so its camera line is the
	// tested result. Its results are runtime state, shown in
	// Settings; no popup, no nagging.
	go runStartupDependencyCheck()
	// v2.3.0: the dial engine's dead-man / podium-pulse ticker.
	startDialTicker()

	// v2.5.0: Number Pad Mode — install the keyboard hook now if
	// the saved setting says the mode is on. When it is off this
	// installs nothing and the keyboard is untouched. An install
	// failure is logged and reported in the status (never hidden).
	numPadProd.ApplySettings(settings)

	// v3.11.0: PTZ Deck Touch relay mode — starts its listeners /
	// connections only when the saved setting says the mode is on.
	relayProd.Configure(settings.Relay)

	// v2.1.0: the ATEM switcher supervisor (connects when switcher
	// control is enabled and an address is set) and its periodic
	// real connection test for the dashboard's switcher card.
	startLighting()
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
		removeInstanceFile()
		return fmt.Errorf("server error: %w", err)
	}

	var windowErr error
	if desktop {
		show := make(chan struct{}, 1)
		var restartMu sync.Mutex
		restart := func(hidden bool) error {
			restartMu.Lock()
			defer restartMu.Unlock()
			select {
			case <-quitCh:
				return nil
			default:
			}
			if err := restartExecutable(hidden); err != nil {
				return err
			}
			requestQuit()
			return nil
		}
		startDesktopTray(func() {
			select {
			case show <- struct{}{}:
			default:
			}
		}, func() {
			if err := restart(minimized); err != nil {
				logf("[tray] Restart failed: %v", err)
			}
		}, requestQuit)
		desktopMux := http.NewServeMux()
		desktopMux.Handle("/", routes())
		desktopMux.HandleFunc("POST /desktop/restart", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Content-Type") != "application/json" {
				http.Error(w, "Expected JSON", http.StatusUnsupportedMediaType)
				return
			}
			if err := restart(false); err != nil {
				logf("[desktop] Restart failed: %v", err)
				http.Error(w, "Could not relaunch PTZ Deck Lite.", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		windowErr = window(desktopMux, minimized && background, background, show, quitCh)
	} else {
		select {
		case <-ctx.Done():
		case <-quitCh:
		}
	}
	// v2.3.0: on shutdown, stop anything a dial set moving — a
	// camera or the podium motor must never be left running.
	dialEngineProd.StopAll("app shutdown")
	// v2.5.0: the same for the number pad — release any held pad
	// keys, then remove the keyboard hook and hide the assistant
	// window. The single-instance handoff arrives through this
	// same quit path, so the outgoing copy always unhooks before
	// the incoming copy installs its own hook.
	numPadProd.Shutdown()
	// v3.11.0: the same for the relay — close its inputs and stop
	// any stick drive it had running.
	relayProd.StopAll("app shutdown")
	syncUSBPreview(true)
	lighting.Close()
	shutdownWebServer()
	// Single instance: remove this run's instance file BEFORE the
	// deferred guard Release runs, so a waiting second copy never
	// reads a dead copy's file after acquiring the guard.
	removeInstanceFile()
	fmt.Println("PTZ Deck Lite stopped.")
	return windowErr
}

func startDesktopTray(openSettings, restart, requestQuit func()) {
	startTray(trayActions{
		openSettings: openSettings,
		restart:      restart,
		quit:         requestQuit,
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
			_ = store.Save(s)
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
}
