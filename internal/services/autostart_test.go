package services

// autostart_test.go — tests for start on login (v2.4.0,
// SETTINGS-APPDATA-DESIGN.md §8): the /api/start-on-login endpoint
// driving a FAKE autostartManager (no real registry is ever
// touched), the startup self-heal, and launch-arg parsing.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ptzdecklite/internal/models"
)

// fakeAutostart records Enable/Disable calls and can be told to
// fail, like the reviewer's fake-manager trick.
type fakeAutostart struct {
	enableCmds []string
	disableCnt int
	err        error
	currentCmd string
	currentSet bool
}

func (f *fakeAutostart) Enable(cmd string) error {
	if f.err != nil {
		return f.err
	}
	f.enableCmds = append(f.enableCmds, cmd)
	f.currentCmd, f.currentSet = cmd, true
	return nil
}

func (f *fakeAutostart) Disable() error {
	if f.err != nil {
		return f.err
	}
	f.disableCnt++
	f.currentCmd, f.currentSet = "", false
	return nil
}

func (f *fakeAutostart) Current() (string, bool) { return f.currentCmd, f.currentSet }

func (f *fakeAutostart) calls() int { return len(f.enableCmds) + f.disableCnt }

// swapAutostart installs the fake manager and a fixed exe path,
// and restores both afterwards.
func swapAutostart(t *testing.T, fake *fakeAutostart) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "PTZ Deck Lite", "PTZ-Deck-Lite.exe")
	oldMgr, oldExe := autostartProd, executablePath
	autostartProd = fake
	executablePath = func() (string, error) { return exe, nil }
	t.Cleanup(func() { autostartProd, executablePath = oldMgr, oldExe })
	return exe
}

// autostartRig installs in-memory settings backed by a real
// settings file on disk, ready for endpoint tests.
func autostartRig(t *testing.T, startOnLogin bool) string {
	t.Helper()
	s := models.DefaultSettings()
	s.Buttons = []*models.Button{}
	s.StartOnLogin = startOnLogin
	restore := swapSettings(t, s)
	t.Cleanup(restore)
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	return store.Path
}

func TestStartOnLoginEndpointEnable(t *testing.T) {
	fake := &fakeAutostart{}
	exe := swapAutostart(t, fake)
	path := autostartRig(t, false)
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{"enabled":true}`, nil)
	if rec.Code != 200 {
		t.Fatalf("enable code %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.enableCmds) != 1 {
		t.Fatalf("Enable calls = %d, want 1", len(fake.enableCmds))
	}
	cmd := fake.enableCmds[0]
	if !strings.Contains(cmd, exe) || !strings.Contains(cmd, "--minimized") {
		t.Fatalf("Enable command %q must contain the exe path and --minimized", cmd)
	}
	if !settings.StartOnLogin {
		t.Fatal("settings.StartOnLogin still false after enable")
	}
	if got := readFile(t, path); !strings.Contains(got, `"startOnLogin": true`) {
		t.Fatalf("settings file on disk does not contain startOnLogin:true: %s", got)
	}
}

func TestStartOnLoginEndpointDisable(t *testing.T) {
	fake := &fakeAutostart{currentCmd: `"C:\old\PTZ-Deck-Lite.exe" --minimized`, currentSet: true}
	swapAutostart(t, fake)
	autostartRig(t, true)
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{"enabled":false}`, nil)
	if rec.Code != 200 {
		t.Fatalf("disable code %d: %s", rec.Code, rec.Body.String())
	}
	if fake.disableCnt != 1 {
		t.Fatalf("Disable calls = %d, want 1", fake.disableCnt)
	}
	if settings.StartOnLogin {
		t.Fatal("settings.StartOnLogin still true after disable")
	}
}

func TestStartOnLoginEndpointEnableRegistryError(t *testing.T) {
	fake := &fakeAutostart{err: errTestAutostart}
	swapAutostart(t, fake)
	path := autostartRig(t, false)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{"enabled":true}`, nil)
	if rec.Code == 200 {
		t.Fatalf("enable with a failing registry answered 200: %s", rec.Body.String())
	}
	if settings.StartOnLogin {
		t.Fatal("setting turned on even though the registry write failed")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("settings file changed even though the registry write failed")
	}
}

func TestStartOnLoginEndpointDisableRegistryError(t *testing.T) {
	fake := &fakeAutostart{err: errTestAutostart}
	swapAutostart(t, fake)
	autostartRig(t, true)
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{"enabled":false}`, nil)
	if rec.Code == 200 {
		t.Fatalf("disable with a failing registry answered 200: %s", rec.Body.String())
	}
	if !settings.StartOnLogin {
		t.Fatal("setting turned off even though the registry delete failed")
	}
}

func TestStartOnLoginEndpointMissingField(t *testing.T) {
	fake := &fakeAutostart{}
	swapAutostart(t, fake)
	autostartRig(t, false)
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{}`, nil)
	if rec.Code != 400 {
		t.Fatalf("missing enabled field: code %d, want 400", rec.Code)
	}
	if fake.calls() != 0 {
		t.Fatal("registry touched for a request with no enabled field")
	}
}

var errTestAutostart = errors.New("test registry failure")

// --- the startup self-heal ---

func TestSyncAutostartOnStartupRefreshesStalePath(t *testing.T) {
	fake := &fakeAutostart{currentCmd: `"C:\old\folder\PTZ-Deck-Lite.exe" --minimized`, currentSet: true}
	s := models.DefaultSettings()
	s.StartOnLogin = true
	syncAutostartOnStartup(s, fake, `C:\new\folder\PTZ-Deck-Lite.exe`)
	if len(fake.enableCmds) != 1 {
		t.Fatalf("Enable calls = %d, want 1 (refresh to the current path)", len(fake.enableCmds))
	}
	if !strings.Contains(fake.enableCmds[0], `C:\new\folder\PTZ-Deck-Lite.exe`) {
		t.Fatalf("refreshed command %q does not point at the current exe path", fake.enableCmds[0])
	}
	if !s.StartOnLogin {
		t.Fatal("the saved setting changed during a startup refresh")
	}
}

func TestSyncAutostartOffDoesNothing(t *testing.T) {
	fake := &fakeAutostart{}
	s := models.DefaultSettings() // StartOnLogin false
	syncAutostartOnStartup(s, fake, `C:\any\PTZ-Deck-Lite.exe`)
	if fake.calls() != 0 {
		t.Fatalf("manager calls = %d, want 0 when the setting is off", fake.calls())
	}
}

func TestSyncAutostartErrorKeepsSetting(t *testing.T) {
	fake := &fakeAutostart{err: errTestAutostart}
	s := models.DefaultSettings()
	s.StartOnLogin = true
	syncAutostartOnStartup(s, fake, `C:\any\PTZ-Deck-Lite.exe`) // must not panic
	if !s.StartOnLogin {
		t.Fatal("a refresh failure changed the saved setting")
	}
}

// --- launch args ---

func TestParseLaunchArgs(t *testing.T) {
	if rw, min := parseLaunchArgs([]string{"--minimized"}); rw || !min {
		t.Errorf(`["--minimized"] = (%v, %v), want (false, true)`, rw, min)
	}
	if rw, min := parseLaunchArgs(nil); rw || min {
		t.Errorf("[] = (%v, %v), want (false, false)", rw, min)
	}
	if rw, min := parseLaunchArgs([]string{restartWaitArg}); !rw || min {
		t.Errorf("[restartWaitArg] = (%v, %v), want (true, false)", rw, min)
	}
	if rw, min := parseLaunchArgs([]string{"--minimized", restartWaitArg}); !rw || !min {
		t.Errorf("both flags = (%v, %v), want (true, true)", rw, min)
	}
	if rw, min := parseLaunchArgs([]string{"--something-else"}); rw || min {
		t.Errorf("unknown flag = (%v, %v), want (false, false)", rw, min)
	}
}

func TestAutostartCommandShape(t *testing.T) {
	cmd := autostartCommand(`C:\Program Files\PTZ\PTZ-Deck-Lite.exe`)
	want := `"C:\Program Files\PTZ\PTZ-Deck-Lite.exe" --minimized`
	if cmd != want {
		t.Fatalf("autostartCommand = %q, want %q", cmd, want)
	}
}
