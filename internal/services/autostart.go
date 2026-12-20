// autostart.go — "start on login" (v2.4.0, SETTINGS-APPDATA-DESIGN.md
// §8): when the user turns it on in the Settings view, the app
// registers itself to launch — minimized to the tray — when they
// sign in to Windows.
//
// The platform work (on Windows: the per-user Run key in the
// registry) sits behind the autostartManager interface so the
// endpoint logic and the startup self-heal can be tested with a
// fake, and so no test ever touches a real registry. The Windows
// implementation is in autostart_windows.go; other platforms get a
// plain "not supported" error (autostart_other.go).
package services

import (
	"os"

	"ptzdecklite/internal/models"
)

// autostartManager is the platform startup-entry store: Enable
// writes the entry pointing at command, Disable removes it, and
// Current reports what is stored now (present=false when there is
// no entry).
type autostartManager interface {
	Enable(command string) error
	Disable() error
	Current() (cmd string, present bool)
}

// autostartProd is the live platform implementation, wired like the
// other prod singletons (dialEngineProd). Tests swap in a fake.
var autostartProd autostartManager = newPlatformAutostart()

// executablePath resolves this process's own .exe path. It is a
// package-level func var (like exeDir in settings.go) so tests can
// point it at a fixed path; production behaviour is os.Executable.
var executablePath = os.Executable

// autostartCommand is the command line the startup entry stores:
// the exe path in double quotes (it may contain spaces) plus the
// --minimized flag, which only the startup entry uses — the app
// then lives in the tray without opening the editor in the browser.
func autostartCommand(exePath string) string {
	return "\"" + exePath + "\" --minimized"
}

// syncAutostartOnStartup is the self-heal from §8, run once at
// startup: when start-on-login is on, the entry is re-written with
// the exe's CURRENT path, so moving or replacing the exe never
// leaves a stale entry pointing at a file that is gone. When the
// setting is off it does nothing at all. A refresh failure is
// logged plainly and the app continues normally either way — the
// saved setting is NOT changed by a refresh failure.
func syncAutostartOnStartup(s *models.Settings, mgr autostartManager, exePath string) {
	if s == nil || !s.StartOnLogin {
		return
	}
	if err := mgr.Enable(autostartCommand(exePath)); err != nil {
		logf("[app] Start on login is on, but the startup entry could not be refreshed: %v — the app will run as normal", err)
		return
	}
	logf("[app] Start on login is on — the startup entry points at %s", exePath)
}
