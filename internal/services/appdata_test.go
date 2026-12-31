package services

// appdata_test.go — tests for the v2.4.0 settings move to AppData
// (SETTINGS-APPDATA-DESIGN.md): the four migration cases, AppData
// winning over the beside-the-exe file, the old file never being
// modified, fresh defaults written on first run, lossless migration
// of a v2.3.0 file, export fidelity, the validating /api/import
// endpoint, and $PTZ_SETTINGS still winning over everything.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ptzdecklite/internal/models"
)

// appdataRig steers settings resolution at two temp folders: a fake
// $LOCALAPPDATA (the AppData side) and a fake exe folder (where the
// pre-v2.4.0 settings.json lived), and restores every global it
// touched afterwards.
type appdataRig struct {
	appDir  string // $LOCALAPPDATA
	exe     string // fake folder beside the exe
	newPath string // <appDir>/PTZ Deck Lite/settings.json
	oldPath string // <exe>/settings.json
}

func setupAppData(t *testing.T) *appdataRig {
	t.Helper()
	base := t.TempDir()
	rig := &appdataRig{
		appDir: filepath.Join(base, "localappdata"),
		exe:    filepath.Join(base, "exe"),
	}
	if err := os.MkdirAll(rig.exe, 0o755); err != nil {
		t.Fatal(err)
	}
	rig.newPath = filepath.Join(rig.appDir, "PTZ Deck Lite", "settings.json")
	rig.oldPath = filepath.Join(rig.exe, "settings.json")
	t.Setenv("PTZ_SETTINGS", "") // present but empty = unset for loadSettings
	t.Setenv("LOCALAPPDATA", rig.appDir)
	oldExe := store.ExeDir
	store.ExeDir = func() string { return rig.exe }
	oldSettings, oldPath, oldSource := settings, store.Path, store.Source
	t.Cleanup(func() {
		store.ExeDir = oldExe
		settings, store.Path, store.Source = oldSettings, oldPath, oldSource
	})
	return rig
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// settingsJSONWithIP renders a minimal but complete settings file
// whose camera IP identifies which file it came from.
func settingsJSONWithIP(ip string) string {
	s := models.DefaultSettings()
	s.Camera.IP = ip
	s.Buttons = []*models.Button{}
	b, _ := json.MarshalIndent(s, "", "  ")
	return string(b)
}

// --- the four migration cases ---

func TestAppDataFreshInstallWritesDefaults(t *testing.T) {
	rig := setupAppData(t)
	s := store.Load()
	if store.Path != rig.newPath {
		t.Fatalf("settingsPath = %q, want AppData path %q", store.Path, rig.newPath)
	}
	if !strings.Contains(store.Source, "fresh") {
		t.Fatalf("settingsSource = %q, want the fresh-defaults note", store.Source)
	}
	// The defaults were written to the AppData file immediately...
	raw := readFile(t, rig.newPath)
	if !strings.Contains(raw, `"Camera"`) {
		t.Fatalf("fresh AppData file should carry the switcher-row buttons: %s", raw)
	}
	// ...the in-memory settings have the fresh switcher row...
	if len(s.Buttons) != 4 || s.Buttons[0].Label != "Camera" {
		t.Fatalf("fresh buttons = %+v", s.Buttons)
	}
	// ...and nothing appeared beside the exe.
	if _, err := os.Stat(rig.oldPath); !os.IsNotExist(err) {
		t.Fatalf("no settings.json should be created beside the exe, stat err = %v", err)
	}
}

func TestAppDataMigrationOnlyOld(t *testing.T) {
	rig := setupAppData(t)
	old := settingsJSONWithIP("10.1.1.11")
	writeFile(t, rig.oldPath, old)
	s := store.Load()
	if store.Path != rig.newPath {
		t.Fatalf("settingsPath = %q, want %q", store.Path, rig.newPath)
	}
	if !strings.Contains(store.Source, "migrated") {
		t.Fatalf("settingsSource = %q, want the migration note", store.Source)
	}
	if s.Camera.IP != "10.1.1.11" {
		t.Fatalf("loaded camera IP = %q, want the migrated 10.1.1.11", s.Camera.IP)
	}
	if got := readFile(t, rig.newPath); got != old {
		t.Fatalf("migration must copy the old bytes exactly:\nnew: %s\nold: %s", got, old)
	}
	if got := readFile(t, rig.oldPath); got != old {
		t.Fatal("old file changed during migration")
	}
}

func TestAppDataMigrationOnlyNew(t *testing.T) {
	rig := setupAppData(t)
	writeFile(t, rig.newPath, settingsJSONWithIP("10.2.2.22"))
	s := store.Load()
	if store.Path != rig.newPath || s.Camera.IP != "10.2.2.22" {
		t.Fatalf("path=%q ip=%q, want the AppData file loaded", store.Path, s.Camera.IP)
	}
	if _, err := os.Stat(rig.oldPath); !os.IsNotExist(err) {
		t.Fatalf("no file should appear beside the exe, stat err = %v", err)
	}
}

func TestAppDataWinsWhenBothExist(t *testing.T) {
	rig := setupAppData(t)
	old := settingsJSONWithIP("10.3.3.33")
	writeFile(t, rig.oldPath, old)
	writeFile(t, rig.newPath, settingsJSONWithIP("10.4.4.44"))
	s := store.Load()
	if s.Camera.IP != "10.4.4.44" {
		t.Fatalf("loaded camera IP = %q, want AppData's 10.4.4.44", s.Camera.IP)
	}
	if store.Source != "AppData settings file" {
		t.Fatalf("settingsSource = %q", store.Source)
	}
	if got := readFile(t, rig.oldPath); got != old {
		t.Fatal("old file changed even though AppData won")
	}
}

// The old file stays byte-unchanged not just after migration but
// after later saves too — saves go to AppData only.
func TestAppDataOldFileUntouchedByLaterSaves(t *testing.T) {
	rig := setupAppData(t)
	old := settingsJSONWithIP("10.5.5.55")
	writeFile(t, rig.oldPath, old)
	s := store.Load()
	s.Camera.IP = "10.6.6.66"
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, rig.oldPath); got != old {
		t.Fatal("old beside-the-exe file changed after a save")
	}
	if got := readFile(t, rig.newPath); !strings.Contains(got, "10.6.6.66") {
		t.Fatalf("AppData file should hold the saved content: %s", got)
	}
}

// A v2.3.0 file (dials + strip assignments, serialDevice.speedArg)
// beside the exe migrates losslessly.
func TestAppDataMigrationV230FileLossless(t *testing.T) {
	rig := setupAppData(t)
	v230 := `{"port":8088,"deckModel":"original","brightness":80,` +
		`"camera":{"type":"visca-ip","name":"Main Camera","ip":"172.16.1.250","port":52381,"address":1},` +
		`"serialDevice":{"name":"Mic Stand (Arduino)","comPort":"COM3","baud":9600,"speedArg":true},` +
		`"switcher":{"enabled":true,"transport":"ethernet","address":"192.168.1.240","port":9910,"name":"ATEM Mini"},` +
		`"dials":[{"index":0,"function":"pan"},{"index":1,"function":"unused"},{"index":2,"function":"zoom"},{"index":3,"function":"podium"}],` +
		`"strip":{"tap":"press-dial","longPress":"stop-all","swipeLeft":"fine-all","swipeRight":"unused"},` +
		`"buttons":[]}`
	writeFile(t, rig.oldPath, v230)
	s := store.Load()
	wantDials := []models.DialConfig{
		{Index: 0, Function: models.DialPan}, {Index: 1, Function: models.DialUnused},
		{Index: 2, Function: models.DialZoom}, {Index: 3, Function: models.DialPodium},
	}
	for i, want := range wantDials {
		if s.Dials[i] != want {
			t.Errorf("dial %d = %+v, want %+v", i, s.Dials[i], want)
		}
	}
	wantStrip := models.StripGestures{Tap: models.StripPressDial, LongPress: models.StripStopAll, SwipeLeft: models.StripFineAll, SwipeRight: models.StripUnused}
	if s.Strip != wantStrip {
		t.Errorf("strip = %+v, want %+v", s.Strip, wantStrip)
	}
	if !s.SerialDevice.SpeedArg {
		t.Error("serialDevice.speedArg lost in migration")
	}
	if s.Camera.IP != "172.16.1.250" || !s.Switcher.Enabled || s.Switcher.Address != "192.168.1.240" {
		t.Errorf("camera/switcher changed in migration: %+v / %+v", s.Camera, s.Switcher)
	}
	if got := readFile(t, rig.oldPath); got != v230 {
		t.Error("v2.3.0 file beside the exe changed during migration")
	}
}

// $PTZ_SETTINGS still wins outright: no migration, no AppData folder.
func TestPTZSettingsOverrideSkipsAppData(t *testing.T) {
	rig := setupAppData(t)
	override := filepath.Join(t.TempDir(), "elsewhere.json")
	writeFile(t, override, settingsJSONWithIP("10.7.7.77"))
	t.Setenv("PTZ_SETTINGS", override)
	s := store.Load()
	if store.Path != override {
		t.Fatalf("settingsPath = %q, want the $PTZ_SETTINGS file %q", store.Path, override)
	}
	if s.Camera.IP != "10.7.7.77" {
		t.Fatalf("loaded camera IP = %q", s.Camera.IP)
	}
	if _, err := os.Stat(filepath.Join(rig.appDir, "PTZ Deck Lite")); !os.IsNotExist(err) {
		t.Fatalf("$PTZ_SETTINGS run must not create the AppData folder, stat err = %v", err)
	}
}

// --- export / import ---

func TestExportMatchesInMemorySettings(t *testing.T) {
	restore := swapSettings(t, &models.Settings{
		Port: 8088, DeckModel: "original", Brightness: 65,
		Camera:  models.Camera{Type: "onvif", Name: "Hall", IP: "172.16.1.250", Port: 2000, Password: "pw"},
		Dials:   models.UnassignedDials(),
		Strip:   models.StripDefaults(),
		Buttons: []*models.Button{{Key: 0, Label: "Camera", Color: "#8b1a1a", TextColor: "#ffffff", Action: &models.Action{Type: "atem-program"}}},
	})
	defer restore()
	h := routes()
	rec := postJSON(h, "/api/export", `{}`, nil)
	if rec.Code != 200 {
		t.Fatalf("export code %d", rec.Code)
	}
	want, _ := json.MarshalIndent(settings, "", "  ")
	if rec.Body.String() != string(want) {
		t.Fatalf("export body differs from the in-memory settings:\ngot:  %s\nwant: %s", rec.Body.String(), want)
	}
	// The Settings view learns the file location from
	// /api/editor-settings (and only there).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/editor-settings", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"settingsPath"`) || !strings.Contains(rec.Body.String(), `"settingsDir"`) {
		t.Fatalf("editor-settings should carry settingsPath/settingsDir: %d %s", rec.Code, rec.Body.String())
	}
}

// importRig installs known in-memory settings backed by an AppData
// file on disk, ready for /api/import tests.
func importRig(t *testing.T) *appdataRig {
	t.Helper()
	rig := setupAppData(t)
	settings = &models.Settings{
		Port: 8088, DeckModel: "original", Brightness: 80,
		Camera:  models.Camera{Type: "ptzoptics-http", Name: "Main Camera", IP: "10.8.8.88", Port: 80},
		Dials:   models.UnassignedDials(),
		Strip:   models.StripDefaults(),
		Buttons: []*models.Button{},
	}
	store.Path = rig.newPath
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	return rig
}

func TestBackupAllPagesAndControls(t *testing.T) {
	importRig(t)
	s := models.DefaultSettings()
	s.DeckModel = "vsd-n4"
	s.Camera.Password = "test-only"
	s.ActivePage, s.LastPageID = 3, 5
	s.Buttons = []*models.Button{{Key: 0, Label: "Mute", Action: &models.Action{Type: "media-key", MediaKey: "mute"}}}
	s.DeckPages = []models.DeckPage{
		{ID: 0, Name: "Home", Buttons: []*models.Button{{Key: 1, Image: "key.png", ImageData: "YWJj", Action: &models.Action{Type: "key-send", Keys: "Ctrl+M"}}}},
		{ID: 3, Name: "Audio"},
	}
	s.Dials[0].Function = models.DialPan
	s.Strip.SwipeLeft, s.Strip.SwipeRight = "page-next", "page-prev"
	s.Strip.N4 = s.Strip.N4Display()
	s.Strip.N4.Mode = "full"
	s.Strip.N4.Full = models.N4Panel{Kind: "image", Image: "YWJj"}
	s.Strip.N4.Sections[0] = models.N4Panel{Kind: "page", Tap: "button:1", Push: "preset-recall:4"}
	s.Strip.N4.Sections[3] = models.N4Panel{Kind: "text", Text: "Live", Tap: "atem-program:2", Push: "page-go"}
	s.NumPad.Keys[0] = s.Buttons[0]
	s.Relay.Actions = map[string]*models.Action{"mute": s.Buttons[0].Action}
	s.DeckVendorIDs = []int{0x5548}
	s.UniversalDecks = []models.UniversalDeckProfile{{VID: 0x5548, PID: 0x4321, LCDRows: 2, LCDCols: 5, KeySize: 64}}
	settings = s
	h := routes()
	backup := postJSON(h, "/api/export", "{}", nil)
	want, err := json.MarshalIndent(s, "", "  ")
	if err != nil || backup.Code != 200 || backup.Body.String() != string(want) {
		t.Fatal("export did not capture the full configuration")
	}
	settings = models.DefaultSettings()
	bad := strings.Replace(backup.Body.String(), "preset-recall:4", "preset-recall:999", 1)
	before := settings
	if res := postJSON(h, "/api/import", bad, nil); res.Code != 400 || settings != before {
		t.Fatal("invalid N4 assignment should reject the import without changing settings")
	}
	if res := postJSON(h, "/api/import", backup.Body.String(), nil); res.Code != 200 {
		t.Fatalf("restore failed: %s", res.Body.String())
	}
	for _, restored := range []*models.Settings{settings, store.Load()} {
		got, err := json.MarshalIndent(restored, "", "  ")
		if err != nil || string(got) != string(want) {
			t.Fatal("restored configuration differs from backup")
		}
	}
}

func TestImportValidBackup(t *testing.T) {
	rig := importRig(t)
	h := routes()
	backup := settingsJSONWithIP("10.9.9.99")
	rec := postJSON(h, "/api/import", backup, nil)
	if rec.Code != 200 {
		t.Fatalf("import code %d: %s", rec.Code, rec.Body.String())
	}
	if settings.Camera.IP != "10.9.9.99" {
		t.Fatalf("in-memory camera IP = %q, want the imported 10.9.9.99", settings.Camera.IP)
	}
	if got := readFile(t, rig.newPath); !strings.Contains(got, "10.9.9.99") {
		t.Fatalf("AppData file not updated by import: %s", got)
	}
	// A fresh load returns the imported values.
	if s := store.Load(); s.Camera.IP != "10.9.9.99" {
		t.Fatalf("reload after import: camera IP = %q", s.Camera.IP)
	}
}

func TestImportRejectedLeavesEverythingUntouched(t *testing.T) {
	rig := importRig(t)
	h := routes()
	before := readFile(t, rig.newPath)
	for name, body := range map[string]string{
		"malformed JSON": `{"camera": `,
		"JSON array":     `[{"camera":{"ip":"1.2.3.4"}}]`,
		"no known keys":  `{"hello":1}`,
		"empty body":     ``,
		"JSON scalar":    `42`,
	} {
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code != 400 {
			t.Errorf("%s: import code %d, want 400 (%s)", name, rec.Code, rec.Body.String())
		}
		if settings.Camera.IP != "10.8.8.88" {
			t.Errorf("%s: rejected import changed the in-memory settings (IP %q)", name, settings.Camera.IP)
		}
		if got := readFile(t, rig.newPath); got != before {
			t.Errorf("%s: rejected import changed the AppData file", name)
		}
	}
	// GET /api/import is 405, like export.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/import", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/import = %d, want 405", rec.Code)
	}
}

// A backup whose KNOWN keys carry the wrong TYPE is refused too:
// parseSettings deliberately swallows type errors and falls back to
// factory defaults (right for a corrupt file at load), but an
// import must never let those defaults overwrite the live settings
// or the file on disk (v2.4.0 adversarial review, A1).
func TestImportWrongTypedKnownKeysRejected(t *testing.T) {
	rig := importRig(t)
	h := routes()
	before := readFile(t, rig.newPath)
	for name, body := range map[string]string{
		"port as string":       `{"port":"abc"}`,
		"buttons as string":    `{"buttons":"x"}`,
		"camera as number":     `{"camera":42}`,
		"brightness as string": `{"brightness":"high"}`,
	} {
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code == 200 {
			t.Errorf("%s: import answered 200, want a rejection (%s)", name, rec.Body.String())
		}
		if settings.Camera.IP != "10.8.8.88" || settings.Port != 8088 || settings.Brightness != 80 {
			t.Errorf("%s: rejected import changed the in-memory settings: %+v", name, settings)
		}
		if got := readFile(t, rig.newPath); got != before {
			t.Errorf("%s: rejected import changed the AppData file", name)
		}
	}
}

// Out-of-range ports and brightness are repaired by parseSettings
// on every load/import path (A2): a port of 99999 or -1 left
// through would persist and brick the next launch.
func TestParseSettingsRepairsPortAndBrightness(t *testing.T) {
	for body, want := range map[string]int{`{"port":99999}`: 8088, `{"port":-1}`: 8088, `{"port":0}`: 8088, `{"port":9090}`: 9090} {
		if got := store.Parse([]byte(body)).Port; got != want {
			t.Errorf("parseSettings(%s).Port = %d, want %d", body, got, want)
		}
	}
	if got := store.Parse([]byte(`{"brightness":-5}`)).Brightness; got != 0 {
		t.Errorf("brightness -5 clamped to %d, want 0", got)
	}
	if got := store.Parse([]byte(`{"brightness":250}`)).Brightness; got != 100 {
		t.Errorf("brightness 250 clamped to %d, want 100", got)
	}
	// The same repair lands through the import endpoint.
	rig := importRig(t)
	_ = rig
	h := routes()
	rec := postJSON(h, "/api/import", `{"port":99999}`, nil)
	if rec.Code != 200 {
		t.Fatalf("import of port 99999: code %d (%s)", rec.Code, rec.Body.String())
	}
	if settings.Port != 8088 {
		t.Fatalf("imported port = %d, want the repaired 8088", settings.Port)
	}
}

// When the save after an import fails, the import must roll back:
// the in-memory settings stay the old ones and the answer is a 500,
// not a cheerful 200 (A3). Pointing settingsPath at a directory
// makes every save fail.
func TestImportSaveFailureRollsBack(t *testing.T) {
	rig := importRig(t)
	h := routes()
	store.Path = rig.appDir // a directory: the atomic rename over it fails
	defer func() { store.Path = rig.newPath }()
	rec := postJSON(h, "/api/import", settingsJSONWithIP("10.10.10.10"), nil)
	if rec.Code != 500 {
		t.Fatalf("import with a failing save: code %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	if settings.Camera.IP != "10.8.8.88" {
		t.Fatalf("failed import changed the in-memory settings: IP %q, want the rolled-back 10.8.8.88", settings.Camera.IP)
	}
}

// startOnLogin survives a save/load round trip through BOTH the
// $PTZ_SETTINGS path and the AppData migration path (B7), and a
// fresh default file does not contain the key at all (omitempty —
// absent means off).
func TestStartOnLoginPersistenceRoundTrips(t *testing.T) {
	if raw, _ := json.Marshal(models.DefaultSettings()); strings.Contains(string(raw), "startOnLogin") {
		t.Fatalf("fresh defaults must not contain startOnLogin: %s", raw)
	}
	// $PTZ_SETTINGS path.
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	writeFile(t, p, `{"port":8088,"startOnLogin":true,"buttons":[]}`)
	t.Setenv("PTZ_SETTINGS", p)
	oldSettings, oldPath := settings, store.Path
	defer func() { settings, store.Path = oldSettings, oldPath }()
	s := store.Load()
	if !s.StartOnLogin {
		t.Fatal("$PTZ_SETTINGS load lost startOnLogin:true")
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, p); !strings.Contains(got, `"startOnLogin": true`) {
		t.Fatalf("saved $PTZ_SETTINGS file lost startOnLogin: %s", got)
	}
	if s2 := store.Load(); !s2.StartOnLogin {
		t.Fatal("reload through $PTZ_SETTINGS lost startOnLogin:true")
	}
	// AppData migration path: the key rides the beside-the-exe file
	// across the migration and loads from AppData.
	rig := setupAppData(t)
	writeFile(t, rig.oldPath, `{"port":8088,"startOnLogin":true,"buttons":[]}`)
	s = store.Load()
	if store.Path != rig.newPath {
		t.Fatalf("settingsPath = %q, want the migrated AppData path", store.Path)
	}
	if !s.StartOnLogin {
		t.Fatal("AppData migration lost startOnLogin:true")
	}
	if got := readFile(t, rig.newPath); !strings.Contains(got, `"startOnLogin"`) {
		t.Fatalf("migrated AppData file lost startOnLogin: %s", got)
	}
}
