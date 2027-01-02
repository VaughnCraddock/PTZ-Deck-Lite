package services

import (
	"testing"

	"ptzdecklite/internal/models"
)

// v3.13.0 unified model picker: every built-in stream-dock
// profile must have an editor model whose grid matches the
// profile's LCD grid, so the picker can offer it and settings
// validation keeps it. The profiles live in this package and
// the editor models in internal/models — this test is the pin
// between the two tables.
func TestEveryStreamDockProfileHasMatchingEditorModel(t *testing.T) {
	for _, p := range sdBuiltInProfiles {
		id := editorModelIDForProfile(p.ID)
		m, ok := models.EditorModels[id]
		if !ok {
			t.Errorf("profile %s: no editor model %q", p.ID, id)
			continue
		}
		if m.Columns != p.LCDCols || m.Rows != p.LCDRows {
			t.Errorf("profile %s: editor model %q grid %dx%d, want %dx%d", p.ID, id, m.Columns, m.Rows, p.LCDCols, p.LCDRows)
		}
		if m.KeyCount != p.LCDCols*p.LCDRows {
			t.Errorf("profile %s: editor model %q keyCount %d, want %d (LCD keys)", p.ID, id, m.KeyCount, p.LCDCols*p.LCDRows)
		}
		if m.IconSize != p.KeySize {
			t.Errorf("profile %s: editor model %q iconSize %d, want %d", p.ID, id, m.IconSize, p.KeySize)
		}
		wantDials := len(p.KnobPush)
		if wantDials > 4 {
			wantDials = 4 // Lite has four dial slots
		}
		if m.Dials != wantDials {
			t.Errorf("profile %s: editor model %q dials %d, want %d", p.ID, id, m.Dials, wantDials)
		}
	}
}

// The two "xl" models must stay distinct: the editor "xl" is
// the Elgato Stream Deck XL; the profile "xl" is the Mirabox
// Stream Dock XL and maps to the namespaced "sd-xl".
func TestStreamDockXLNamespaced(t *testing.T) {
	if got := editorModelIDForProfile("xl"); got != "sd-xl" {
		t.Fatalf("profile xl maps to %q, want sd-xl", got)
	}
	if models.EditorModels["xl"].Name == models.EditorModels["sd-xl"].Name {
		t.Fatalf("editor xl and sd-xl must be different models")
	}
}
