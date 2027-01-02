package database

import (
	"encoding/json"
	"testing"

	"ptzdecklite/internal/models"
)

// v3.13.0: a settings file naming any editor model — including
// the stream-dock models the unified picker added — must
// survive the load pipeline unchanged (no silent reset to
// "original"), so a picker selection actually sticks.
func TestParseKeepsEveryEditorModel(t *testing.T) {
	store := NewStore(t.Logf)
	for id := range models.EditorModels {
		data, err := json.Marshal(map[string]string{"deckModel": id})
		if err != nil {
			t.Fatal(err)
		}
		if got := store.Parse(data).DeckModel; got != id {
			t.Errorf("deckModel %q parsed back as %q", id, got)
		}
	}
}

// An unknown model still falls back to "original".
func TestParseUnknownDeckModelFallsBack(t *testing.T) {
	store := NewStore(t.Logf)
	data, _ := json.Marshal(map[string]string{"deckModel": "no-such-deck"})
	if got := store.Parse(data).DeckModel; got != "original" {
		t.Errorf("unknown deckModel parsed as %q, want original", got)
	}
}
