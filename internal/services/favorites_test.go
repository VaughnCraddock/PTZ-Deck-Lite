package services

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ptzdecklite/internal/models"
)

func TestFavoritesLocalAndBackup(t *testing.T) {
	importRig(t)
	settings = models.DefaultSettings()
	settings.Dials[2].Function = models.DialPan
	settings.Strip.N4 = settings.Strip.N4Display()
	settings.Strip.N4.Sections[2].Push = "button:1"
	settings.Strip.SwipeLeft = "page-next"
	settings.Buttons = []*models.Button{{Action: &models.Action{Type: "key-send", Keys: "Ctrl+K"}}}
	settings.LastPageID = 4
	settings.DeckPages = []models.DeckPage{{Name: "Home"}, {ID: 4, Name: "Video", Buttons: []*models.Button{{Image: "logo.png", ImageData: "YWJj"}}}}
	h := routes()
	send := func(body string) {
		t.Helper()
		r := postJSON(h, "/api/favorites", body, nil)
		if r.Code != 200 {
			t.Fatal(r.Body.String())
		}
		if strings.Contains(r.Body.String(), "Ctrl+K") {
			t.Fatal("summary leaked macro contents")
		}
	}
	send(`{"op":"add","name":"Live","model":"vsd-n4","brightness":37}`)
	settings.Buttons[0].Action.Keys = "F2"
	settings.DeckPages[1].Buttons[0].ImageData = ""
	settings.Dials[2].Function = models.DialUnused
	settings.Camera.Name = "Other camera"
	if editorPageSettings().Favorites != nil {
		t.Fatal("editor sent full favorites")
	}
	saved, _ := json.Marshal(editorPageSettings())
	if res := postJSON(h, "/api/settings", string(saved), nil); res.Code != 200 {
		t.Fatal(res.Body.String())
	}
	settings = store.Load()
	if len(settings.Favorites) != 1 {
		t.Fatal("favorite missing after restart")
	}
	backup := postJSON(h, "/api/export", "{}", nil)
	send(`{"op":"delete","name":"Live"}`)
	if len(settings.Favorites) != 0 {
		t.Fatal("delete failed")
	}
	if res := postJSON(h, "/api/import", backup.Body.String(), nil); res.Code != 200 {
		t.Fatal(res.Body.String())
	}
	send(`{"op":"load","name":"Live"}`)
	if settings.Camera.Name != "Other camera" || settings.DeckModel != "vsd-n4" || settings.Brightness != 37 ||
		settings.Buttons[0].Action.Keys != "Ctrl+K" || settings.DeckPages[1].Buttons[0].ImageData != "YWJj" ||
		settings.Dials[2].Function != models.DialPan || settings.Strip.N4.Sections[2].Push != "button:1" || settings.Strip.SwipeLeft != "page-next" {
		t.Fatal("favorite recall did not isolate deck state")
	}
	settings.Buttons[0].Action.Keys = "F3"
	if settings.Favorites[0].Buttons[0].Action.Keys != "Ctrl+K" {
		t.Fatal("loaded layout shares mutable buttons")
	}
	if res := postJSON(h, "/api/settings", string(saved), nil); res.Code != 409 {
		t.Fatal("stale editor overwrote recalled layout")
	}
}

func TestFavoriteSlots(t *testing.T) {
	s := models.DefaultSettings()
	for i := 0; i < 10; i++ {
		if err := editFavorite(s, favoriteRequest{Op: "add", Name: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if editFavorite(s, favoriteRequest{Op: "add", Name: "extra"}) == nil {
		t.Fatal("accepted 11th favorite")
	}
	if err := editFavorite(s, favoriteRequest{Op: "update", Name: "1", Model: "plus"}); err != nil || s.Favorites[1].DeckModel != "plus" {
		t.Fatal("update at capacity failed")
	}
	if err := editFavorite(s, favoriteRequest{Op: "delete", Name: "1"}); err != nil {
		t.Fatal(err)
	}
	if editFavorite(s, favoriteRequest{Op: "add", Name: " 2 "}) == nil {
		t.Fatal("accepted duplicate")
	}
	if err := editFavorite(s, favoriteRequest{Op: "add", Name: "New"}); err != nil {
		t.Fatal(err)
	}
}
