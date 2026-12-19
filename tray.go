// tray.go — the shared half of the system-tray mode.
//
// On Windows the app lives in the system tray (see tray_windows.go):
// an icon by the clock whose menu can reopen the settings page,
// restart the app, or quit it. The settings page is just a browser tab
// onto the built-in web server — closing the tab never stops the app;
// only the tray's Quit (or killing the process) does. Non-Windows
// builds have no tray (tray_other.go) and behave exactly as before.
package main

import (
	"fmt"
	"os"
	"os/exec"
)

// trayActions are the three things the tray menu can ask the app to
// do. main.go supplies them; the platform tray code just calls them.
type trayActions struct {
	openSettings func() // open the settings page in the default browser
	restart      func() // relaunch the app, then shut this instance down
	quit         func() // shut the whole app down
	// Network access mirror (v2.0.0): the tray menu shows the same
	// switch as the Settings view. Either may be nil on platforms
	// without a tray menu implementation of the checkbox.
	networkAccess    func() bool
	setNetworkAccess func(allow bool)
	// Number Pad Mode mirror (v2.5.0): the tray menu carries the
	// same mode checkbox as the Settings view, plus the assistant
	// window's show/hide toggle. Nil-safe like the network pair.
	numPadEnabled    func() bool
	setNumPadEnabled func(on bool)
	toggleAssistant  func()
	// numPadActive reports whether pad capture is REALLY running
	// (v2.5.0 fix pass): the tray menu is rebuilt on every
	// right-click, so it can show "enabled but not capturing"
	// honestly instead of a plain tick over a dead hook.
	numPadActive func() bool
}

// restartWaitArg is passed to a relaunched copy of the app (see
// restartExecutable): the new copy pauses briefly before touching the
// deck or the web port, giving the instance it replaces time to let
// go of both.
const restartWaitArg = "--tray-restart-wait"

// restartExecutable launches a fresh copy of this same .exe and
// returns immediately; the caller then shuts this instance down.
// The relaunch carries restartWaitArg, which is also what tells
// the new copy's single-instance check (§9) to WAIT for this copy
// to stop instead of prompting. A copy that was itself started
// minimized (start on login) passes --minimized through, so a tray
// Restart of a tray-resident copy stays tray-resident.
func restartExecutable() {
	exe, err := executablePath()
	if err != nil {
		fmt.Println("[tray] Restart failed: cannot find own path:", err)
		return
	}
	args := []string{restartWaitArg}
	if _, minimized := parseLaunchArgs(os.Args[1:]); minimized {
		args = append(args, minimizedArg)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		fmt.Println("[tray] Restart failed:", err)
	}
}
