package services

import (
	"testing"

	"ptzdecklite/internal/models"
)

func TestRearrangeDeckKeys(t *testing.T) {
	importRig(t)
	settings = models.DefaultSettings()
	settings.DeckModel = "vsd-n4"
	settings.Buttons = []*models.Button{
		{Key: 0, Label: "Mute", Image: "logo.png", ImageData: "YWJj", ImageRotation: 90, Action: &models.Action{Type: "key-send", Keys: "Ctrl+M"}},
		{Key: 4, Label: "More", Action: &models.Action{Type: "page-go", PageID: 1}},
	}
	settings.DeckPages = []models.DeckPage{{Name: "Home"}, {ID: 1, Name: "More", Buttons: []*models.Button{{Key: 0, Label: "Other"}}}}
	settings.LastPageID = 1
	if err := editFavorite(settings, favoriteRequest{Op: "add", Name: "Original"}); err != nil {
		t.Fatal(err)
	}
	oldDeck, oldDock, oldLast := deck, streamDock, lastPressed
	t.Cleanup(func() { deck, streamDock, lastPressed = oldDeck, oldDock, oldLast })
	elgato, vsd := &fakeTransport{}, &fakeSDTransport{}
	deck = &deckT{transport: elgato, hw: models.HwModels[0x006c]}
	streamDock = &streamDockT{transport: vsd, layout: sdResolveLayout(settings, 0x5548, 0x1004, "")}
	h := routes()
	swap := func(body string, code int) {
		t.Helper()
		if res := postJSON(h, "/api/pages", body, nil); res.Code != code {
			t.Fatalf("status %d: %s", res.Code, res.Body.String())
		}
	}
	swap(`{"op":"swap","model":"vsd-n4","keys":[0,4]}`, 200)
	if len(elgato.writes) == 0 || len(vsd.writes) == 0 || deck.info.LastRepaint != "ok" || streamDock.info.LastRepaint != "ok" {
		t.Fatal("both decks should repaint")
	}
	swap(`{"op":"swap","model":"vsd-n4","keys":[4,9],"revision":1}`, 200)
	swap(`{"op":"swap","model":"vsd-n4","keys":[0,9],"revision":1}`, 400)
	swap(`{"op":"swap","from":1,"model":"vsd-n4","keys":[0,9],"revision":2}`, 400)
	swap(`{"op":"swap","model":"vsd-n4","keys":[0,10],"revision":2}`, 400)
	s := store.Load()
	b := s.Button(9)
	if b.Label != "Mute" || b.ImageData != "YWJj" || b.ImageRotation != 90 || b.Action.Keys != "Ctrl+M" ||
		s.Button(0).Action.PageID != 1 || s.Button(4).Action.Type != "none" || len(s.Buttons) != 2 ||
		s.DeckPages[1].Buttons[0].Label != "Other" || s.Favorites[0].Buttons[0].Key != 0 {
		t.Fatal("key assignments, artwork, inactive pages or favorites changed unexpectedly")
	}
}
