package services

// v240_fixpass_test.go — regression tests for the v2.4.0 fix pass:
//
//	F1  POST /api/import must reject a backup whose known top-level
//	    sections are JSON null (null passed the probe unmarshal and
//	    parseSettings reset those sections to defaults, wiping the
//	    live settings on save). Pointer fields may be null.
//	F2  POST /api/start-on-login rollback must restore the startup
//	    entry's ACTUAL prior state (a Current() snapshot), not a
//	    state re-derived from the previous setting value.
//	F3  POST /api/internal/quit answers 503 while the quit path is
//	    not wired yet (was: 200, then the request was dropped), and
//	    the waiting copy re-sends its stop request while waiting.
//	F6  The instance file (which carries the stop token) is written
//	    0600, and a pre-existing looser file is tightened on write.

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"ptzdecklite/internal/models"
)

// --- F1: null-section imports are refused, live settings untouched ---

func TestImportNullSectionsRejected(t *testing.T) {
	rig := importRig(t)
	// Give the live settings a button whose loss would be visible.
	settings.Buttons = []*models.Button{{Key: 0, Label: "LiveBtn", Color: "#111111", TextColor: "#ffffff", Action: &models.Action{Type: "none"}}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, rig.newPath)
	h := routes()
	// Every known top-level key except the two pointer fields.
	for _, key := range []string{"port", "deckModel", "brightness", "camera", "serialDevice", "switcher", "dials", "strip", "buttons", "startOnLogin"} {
		body := `{"` + key + `":null}`
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code != 400 {
			t.Errorf("%s: import code %d, want 400 (%s)", key, rec.Code, rec.Body.String())
		}
		if settings.Camera.IP != "10.8.8.88" {
			t.Errorf("%s: rejected import changed the in-memory camera (IP %q)", key, settings.Camera.IP)
		}
		if len(settings.Buttons) != 1 || settings.Buttons[0].Label != "LiveBtn" {
			t.Errorf("%s: rejected import changed the in-memory buttons: %+v", key, settings.Buttons)
		}
		if got := readFile(t, rig.newPath); got != before {
			t.Errorf("%s: rejected import changed the settings file on disk", key)
		}
	}
}

// Null IS legitimate for the two pointer fields: a backup carrying
// startupPreset:null / allowNetworkAccess:null imports normally.
func TestImportNullPointerFieldsAccepted(t *testing.T) {
	importRig(t)
	h := routes()
	body := `{"startupPreset":null,"allowNetworkAccess":null,"camera":{"type":"ptzoptics-http","name":"Hall","ip":"10.7.7.77","port":80}}`
	rec := postJSON(h, "/api/import", body, nil)
	if rec.Code != 200 {
		t.Fatalf("import with null pointer fields: code %d (%s)", rec.Code, rec.Body.String())
	}
	if settings.Camera.IP != "10.7.7.77" {
		t.Fatalf("imported camera IP = %q, want 10.7.7.77", settings.Camera.IP)
	}
	if settings.StartupPreset != nil || settings.AllowNetworkAccess != nil {
		t.Fatalf("null pointer fields should land as nil, got preset=%v allow=%v", settings.StartupPreset, settings.AllowNetworkAccess)
	}
}

// Guard: knownSettingsKeys must name exactly the Settings struct's
// JSON keys — if a field is ever added without updating the list,
// the F1 null check silently stops covering it.
func TestKnownSettingsKeysMatchSettingsStruct(t *testing.T) {
	fromStruct := map[string]bool{}
	typ := reflect.TypeOf(models.Settings{})
	for i := 0; i < typ.NumField(); i++ {
		tag := typ.Field(i).Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name != "" && name != "-" {
			fromStruct[name] = true
		}
	}
	listed := map[string]bool{}
	for _, k := range models.KnownSettingsKeys {
		listed[k] = true
	}
	if len(listed) != len(models.KnownSettingsKeys) {
		t.Fatal("knownSettingsKeys contains a duplicate")
	}
	for k := range fromStruct {
		if !listed[k] {
			t.Errorf("Settings key %q is missing from knownSettingsKeys", k)
		}
	}
	for k := range listed {
		if !fromStruct[k] {
			t.Errorf("knownSettingsKeys names %q, which is not a Settings key", k)
		}
	}
}

// --- F2: start-on-login rollback restores the Current() snapshot ---

// breakSave points the settings file under a regular file, so every
// saveSettings call fails, and restores the working path afterwards.
func breakSave(t *testing.T, goodPath string) {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	store.Path = filepath.Join(blocker, "settings.json")
	t.Cleanup(func() { store.Path = goodPath })
}

// The startup entry exists with a STALE command while the setting
// is off. The user turns it on (entry rewritten to the current
// exe), the save fails — the rollback must put back the stale entry
// exactly as it was, not Disable it (which is what re-deriving from
// the previous setting value, off, used to do).
func TestStartOnLoginSaveFailureRestoresSnapshotEntry(t *testing.T) {
	const staleCmd = `"C:\old\folder\PTZ-Deck-Lite.exe" --minimized`
	fake := &fakeAutostart{currentCmd: staleCmd, currentSet: true}
	swapAutostart(t, fake)
	path := autostartRig(t, false)
	breakSave(t, path)
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{"enabled":true}`, nil)
	if rec.Code != 500 {
		t.Fatalf("enable with a failing save: code %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	cmd, present := fake.Current()
	if !present || cmd != staleCmd {
		t.Fatalf("rollback restored (%q, present=%v), want the snapshot (%q, true)", cmd, present, staleCmd)
	}
	if len(fake.enableCmds) == 0 || fake.enableCmds[len(fake.enableCmds)-1] != staleCmd {
		t.Fatalf("last Enable call should restore the snapshot command, calls = %v", fake.enableCmds)
	}
	if fake.disableCnt != 0 {
		t.Fatalf("rollback disabled the entry %d times — it re-derived state from the setting instead of the snapshot", fake.disableCnt)
	}
	if settings.StartOnLogin {
		t.Fatal("in-memory setting was not rolled back after the failed save")
	}
}

// The mirror image: no startup entry exists while the setting is
// on. The user turns it off (entry removed — a no-op), the save
// fails — the rollback must restore ABSENCE (Disable), not create
// an entry by re-deriving Enable from the previous setting value.
func TestStartOnLoginSaveFailureRestoresAbsentEntry(t *testing.T) {
	fake := &fakeAutostart{} // no entry present
	swapAutostart(t, fake)
	path := autostartRig(t, true)
	breakSave(t, path)
	h := routes()
	rec := postJSON(h, "/api/start-on-login", `{"enabled":false}`, nil)
	if rec.Code != 500 {
		t.Fatalf("disable with a failing save: code %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	if _, present := fake.Current(); present {
		t.Fatal("rollback created a startup entry that never existed before the change")
	}
	if len(fake.enableCmds) != 0 {
		t.Fatalf("rollback called Enable %v — it re-derived state from the setting instead of the snapshot", fake.enableCmds)
	}
	if !settings.StartOnLogin {
		t.Fatal("in-memory setting was not rolled back after the failed save")
	}
}

// --- F3: quit handler 503 before wiring; stop signal re-sent ---

func TestInternalQuitNilFuncReturns503(t *testing.T) {
	oldToken, oldFunc := instanceToken, instanceQuitFunc
	instanceToken = "tok-123"
	instanceQuitFunc = nil // this copy is still starting up
	t.Cleanup(func() { instanceToken, instanceQuitFunc = oldToken, oldFunc })
	h := routes()
	rec := postInternalQuit(t, h, "127.0.0.1:5000", "tok-123")
	if rec.Code != 503 {
		t.Fatalf("loopback + token but no quit func wired: code %d, want 503 (%s)", rec.Code, rec.Body.String())
	}
	// And the sender side reads a non-200 as "not delivered", so
	// its re-send loop (below) will try again once startup wires
	// the handler.
}

func TestInstanceResendsStopSignalWhileWaiting(t *testing.T) {
	g, _ := heldGuard(-1) // the running copy never stops
	rec := &flowRecorder{}
	if runInstanceFlow(testInstanceDeps(g, rec, promptYes), false) {
		t.Fatal("a hung running copy: the new copy must NOT start")
	}
	if rec.signals < 3 {
		t.Fatalf("stop signals sent = %d, want at least 3 (initial + periodic re-sends during the wait)", rec.signals)
	}
}

// --- F6: instance file permissions ---

func TestWriteInstanceFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not meaningful on Windows")
	}
	dir := t.TempDir()
	t.Setenv("PTZ_SETTINGS", filepath.Join(dir, "settings.json"))
	oldToken := instanceToken
	t.Cleanup(func() { instanceToken = oldToken })

	writeInstanceFile(8088)
	perm := func() os.FileMode {
		info, err := os.Stat(instanceFilePath())
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	if got := perm(); got != 0o600 {
		t.Fatalf("fresh instance file permissions = %o, want 600", got)
	}
	// A file left at 0644 by an older build must be tightened by
	// the next write — os.WriteFile alone would leave it at 0644.
	if err := os.Chmod(instanceFilePath(), 0o644); err != nil {
		t.Fatal(err)
	}
	writeInstanceFile(8088)
	if got := perm(); got != 0o600 {
		t.Fatalf("rewritten instance file permissions = %o, want 600 (existing file not tightened)", got)
	}
}
