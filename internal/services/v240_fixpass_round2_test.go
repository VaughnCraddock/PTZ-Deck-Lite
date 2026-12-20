package services

// v240_fixpass_round2_test.go — regression tests for the v2.4.0 fix
// pass, round 2 (adversarial review of b2483bf):
//
//	R2-1  The F1 null-section rejection matched keys EXACTLY, but
//	      Go's encoding/json matches struct fields CASE-INSENSITIVELY,
//	      so {"Buttons":null} / {"BUTTONS":null} / {"Dials":null}
//	      appended to a complete valid backup wiped buttons / dials
//	      in memory AND on disk (HTTP 200). The rejection must be
//	      case-insensitive; the two pointer fields stay exempt
//	      under any casing.
//	R2-2  {"buttons":[null]} PANICKED parseSettings (nil *Button
//	      dereferenced in importLegacyImages) — and the same input
//	      on the settings-FILE load path was a startup-crash risk.
//	      The import must refuse it (400, nothing touched) and the
//	      load path must never panic on a nil button element.

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ptzdecklite/internal/models"
)

// sentinelRig installs live settings whose loss would be visible:
// one sentinel button and four assigned dials, saved to disk.
func sentinelRig(t *testing.T) *appdataRig {
	t.Helper()
	rig := importRig(t)
	settings.Buttons = []*models.Button{{Key: 0, Label: "SentinelBtn", Color: "#111111", TextColor: "#ffffff", Action: &models.Action{Type: "none"}}}
	settings.Dials = []models.DialConfig{
		{Index: 0, Function: models.DialPan},
		{Index: 1, Function: models.DialTilt},
		{Index: 2, Function: models.DialZoom},
		{Index: 3, Function: models.DialPodium},
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	return rig
}

func assertSentinelIntact(t *testing.T, rig *appdataRig, before, what string) {
	t.Helper()
	if len(settings.Buttons) != 1 || settings.Buttons[0] == nil || settings.Buttons[0].Label != "SentinelBtn" {
		t.Errorf("%s: in-memory buttons changed: %+v", what, settings.Buttons)
	}
	wantFns := []string{models.DialPan, models.DialTilt, models.DialZoom, models.DialPodium}
	if len(settings.Dials) != len(wantFns) {
		t.Errorf("%s: in-memory dials changed: %+v", what, settings.Dials)
	} else {
		for i, fn := range wantFns {
			if settings.Dials[i].Function != fn {
				t.Errorf("%s: dial %d function = %q, want %q (all dials: %+v)", what, i, settings.Dials[i].Function, fn, settings.Dials)
			}
		}
	}
	if settings.Camera.IP != "10.8.8.88" {
		t.Errorf("%s: in-memory camera IP = %q, want the untouched 10.8.8.88", what, settings.Camera.IP)
	}
	if got := readFile(t, rig.newPath); got != before {
		t.Errorf("%s: settings file on disk changed", what)
	}
}

// fullBackup renders the current live settings as a complete valid
// backup body, exactly what Export produces.
func fullBackup(t *testing.T) string {
	t.Helper()
	b, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// appendKey splices one extra `"key":value` pair in as the LAST key
// of a JSON object body — the reviewer's exact proof shape (a
// duplicate, re-cased key at the end wins the struct unmarshal).
func appendKey(t *testing.T, body, key, value string) string {
	t.Helper()
	trimmed := strings.TrimSpace(body)
	if !strings.HasSuffix(trimmed, "}") {
		t.Fatalf("body is not a JSON object: %s", body)
	}
	return trimmed[:len(trimmed)-1] + `,"` + key + `":` + value + `}`
}

// --- R2-1: case-variant nulls appended to a full valid backup ---

func TestImportCaseVariantNullAppendedRejected(t *testing.T) {
	rig := sentinelRig(t)
	before := readFile(t, rig.newPath)
	h := routes()
	for _, key := range []string{"Buttons", "BUTTONS", "buttons", "Dials", "DIALS"} {
		body := appendKey(t, fullBackup(t), key, "null")
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code != 400 {
			t.Errorf("%s null appended to a full backup: import code %d, want 400 (%s)", key, rec.Code, rec.Body.String())
		}
		assertSentinelIntact(t, rig, before, key+" null appended")
	}
}

// --- R2-1: case-variant null in sparse form ---

func TestImportCaseVariantNullSparseRejected(t *testing.T) {
	rig := sentinelRig(t)
	before := readFile(t, rig.newPath)
	h := routes()
	for name, body := range map[string]string{
		"sparse Buttons null": `{"camera":{"ip":"10.1.1.1"},"Buttons":null}`,
		"sparse DIALS null":   `{"camera":{"ip":"10.1.1.1"},"DIALS":null}`,
	} {
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code != 400 {
			t.Errorf("%s: import code %d, want 400 (%s)", name, rec.Code, rec.Body.String())
		}
		assertSentinelIntact(t, rig, before, name)
	}
}

// --- R2-1: case-variant null for a struct (non-slice) key ---

func TestImportCaseVariantNullStructKeyRejected(t *testing.T) {
	rig := sentinelRig(t)
	before := readFile(t, rig.newPath)
	h := routes()
	for _, key := range []string{"Camera", "CAMERA", "SerialDevice", "SWITCHER", "Strip", "PORT", "StartOnLogin"} {
		body := appendKey(t, fullBackup(t), key, "null")
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code != 400 {
			t.Errorf("%s null appended: import code %d, want 400 (%s)", key, rec.Code, rec.Body.String())
		}
		assertSentinelIntact(t, rig, before, key+" null appended")
	}
	// Sparse struct form too.
	rec := postJSON(h, "/api/import", `{"Camera":null}`, nil)
	if rec.Code != 400 {
		t.Errorf("sparse Camera null: import code %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	assertSentinelIntact(t, rig, before, "sparse Camera null")
}

// --- R2-1: null pointer fields stay accepted under any casing ---

func TestImportNullPointerFieldsCaseVariantAccepted(t *testing.T) {
	importRig(t)
	h := routes()
	body := `{"StartupPreset":null,"ALLOWNETWORKACCESS":null,"camera":{"type":"ptzoptics-http","name":"Hall","ip":"10.7.7.77","port":80}}`
	rec := postJSON(h, "/api/import", body, nil)
	if rec.Code != 200 {
		t.Fatalf("import with re-cased null pointer fields: code %d (%s)", rec.Code, rec.Body.String())
	}
	if settings.Camera.IP != "10.7.7.77" {
		t.Fatalf("imported camera IP = %q, want 10.7.7.77", settings.Camera.IP)
	}
	if settings.StartupPreset != nil || settings.AllowNetworkAccess != nil {
		t.Fatalf("null pointer fields should land as nil, got preset=%v allow=%v", settings.StartupPreset, settings.AllowNetworkAccess)
	}
}

// --- R2-2: a buttons array containing null elements is refused ---

func TestImportButtonsNullElementRejected(t *testing.T) {
	rig := sentinelRig(t)
	before := readFile(t, rig.newPath)
	h := routes()
	for name, body := range map[string]string{
		"lone null element":        `{"buttons":[null]}`,
		"re-cased lone null":       `{"Buttons":[null]}`,
		"null after a real button": `{"buttons":[{"key":1,"label":"X","color":"#111111","textColor":"#ffffff","action":{"type":"none"}},null]}`,
	} {
		rec := postJSON(h, "/api/import", body, nil)
		if rec.Code != 400 {
			t.Errorf("%s: import code %d, want 400 (%s)", name, rec.Code, rec.Body.String())
		}
		assertSentinelIntact(t, rig, before, name)
	}
}

// --- R2-2: the load path never panics on a nil button element ---

func TestParseSettingsNullButtonElementNoPanic(t *testing.T) {
	// parseSettings level (shared by import and file load).
	s := store.Parse([]byte(`{"buttons":[null,{"key":1,"label":"Kept","color":"#111111","textColor":"#ffffff","action":{"type":"none"}},null]}`))
	if len(s.Buttons) != 1 || s.Buttons[0] == nil || s.Buttons[0].Label != "Kept" {
		t.Fatalf("parseSettings with [null] buttons: got %+v, want just the one real button (nil elements dropped)", s.Buttons)
	}
	// The settings-FILE load path itself: a hand-corrupted
	// settings.json carrying [null] must load, not crash startup.
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	writeFile(t, p, `{"buttons":[null]}`)
	s = store.LoadFile(p)
	if len(s.Buttons) != 0 {
		t.Fatalf("loadSettingsFile with [null] buttons: got %+v, want no buttons", s.Buttons)
	}
	// importLegacyImages on its own must also survive a nil element
	// (defence in depth — it was the original panic site).
	direct := &models.Settings{Buttons: []*models.Button{nil, {Key: 2, Label: "B", Action: &models.Action{Type: "none"}}}}
	store.ImportLegacyImages(direct) // must not panic
	// And the button lookups must skip nil elements too.
	if got := direct.Button(2); got.Label != "B" {
		t.Fatalf("button(2) past a nil element: got %+v", got)
	}
	if got := direct.EnsureButton(2); got.Label != "B" {
		t.Fatalf("ensureButton(2) past a nil element: got %+v", got)
	}
}

// Null elements in the dials array are the value-slice analogue:
// they must land as unassigned dials, never a panic.
func TestParseSettingsNullDialElementsNoPanic(t *testing.T) {
	s := store.Parse([]byte(`{"dials":[null,null]}`))
	if len(s.Dials) != models.DialCount {
		t.Fatalf("parseSettings with [null] dials: got %d dials, want %d", len(s.Dials), models.DialCount)
	}
	for i, d := range s.Dials {
		if d.Function != models.DialUnused {
			t.Fatalf("dial %d function = %q, want %q", i, d.Function, models.DialUnused)
		}
	}
}
