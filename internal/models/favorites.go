package models

import (
	"encoding/json"
	"strings"
)

const MaxFavorites = 10

// Only deck state belongs in a favorite. Camera credentials, connected
// devices, and the favorites collection itself stay outside the snapshot.
type DeckFavorite struct {
	Name       string        `json:"name"`
	DeckModel  string        `json:"deckModel"`
	Brightness int           `json:"brightness"`
	ActivePage int           `json:"activePage"`
	LastPageID int           `json:"lastPageId"`
	DeckPages  []DeckPage    `json:"deckPages,omitempty"`
	Buttons    []*Button     `json:"buttons"`
	Dials      []DialConfig  `json:"dials"`
	Strip      StripGestures `json:"strip"`
}

func (s *Settings) DeckSnapshot(name string) DeckFavorite {
	return DeckFavorite{Name: name, DeckModel: s.DeckModel, Brightness: s.Brightness,
		ActivePage: s.ActivePage, LastPageID: s.LastPageID, DeckPages: s.DeckPages,
		Buttons: s.Buttons, Dials: s.Dials, Strip: s.Strip}
}

// Copy in both directions. Buttons, actions and page slices can be edited in place.
func (f DeckFavorite) Clone() (DeckFavorite, error) {
	var copy DeckFavorite
	data, err := json.Marshal(f)
	if err != nil {
		return copy, err
	}
	err = json.Unmarshal(data, &copy)
	return copy, err
}

func (f DeckFavorite) Apply(s *Settings) {
	s.DeckModel, s.Brightness = f.DeckModel, f.Brightness
	s.ActivePage, s.LastPageID, s.DeckPages = f.ActivePage, f.LastPageID, f.DeckPages
	s.Buttons, s.Dials, s.Strip = f.Buttons, f.Dials, f.Strip
}

func (s *Settings) ValidFavorites() bool {
	if len(s.Favorites) > MaxFavorites {
		return false
	}
	for i, f := range s.Favorites {
		if f.Name == "" || strings.TrimSpace(f.Name) != f.Name || len([]rune(f.Name)) > 40 {
			return false
		}
		for _, prev := range s.Favorites[:i] {
			if strings.EqualFold(prev.Name, f.Name) {
				return false
			}
		}
		if _, ok := EditorModels[f.DeckModel]; !ok || f.Brightness < 0 || f.Brightness > 100 || f.Buttons == nil || len(f.Dials) != DialCount || MigrateStripGestures(f.Strip) != f.Strip {
			return false
		}
		for _, dial := range f.Dials {
			if !ValidDialFunction(dial.Function) {
				return false
			}
		}
		var layout Settings
		f.Apply(&layout)
		if !layout.ValidPages() {
			return false
		}
		for _, page := range f.DeckPages {
			if page.ID > f.LastPageID {
				return false
			}
		}
		for _, b := range f.Buttons {
			if b == nil {
				return false
			}
		}
	}
	return true
}
