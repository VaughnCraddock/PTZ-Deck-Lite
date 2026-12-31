package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"ptzdecklite/internal/api"
	"ptzdecklite/internal/models"
)

type pageRequest struct {
	Op       string `json:"op"`
	From     int    `json:"from"`
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Keys     []int  `json:"keys"`
	Model    string `json:"model"`
	Revision uint64 `json:"revision"`
}

// Serialize page changes through the final hardware repaint. Never hold
// stateMu during USB writes, so other keys can still send their releases.
var pageMu sync.Mutex

// Only backup/export needs the inactive pages' artwork and macro contents.
func editorPageSettings() *models.Settings {
	stateMu.Lock()
	defer stateMu.Unlock()
	s := *settings
	s.Favorites = nil
	s.DeckPages = s.PageList()
	return &s
}

func changePage(req pageRequest) error {
	_, err := applyPageChange(req)
	return err
}

func applyPageChange(req pageRequest) (string, error) {
	pageMu.Lock()
	defer pageMu.Unlock()
	stateMu.Lock()
	next := *settings
	next.DeckPages = append([]models.DeckPage(nil), settings.DeckPages...)
	if len(next.DeckPages) == 0 {
		next.DeckPages = next.PageList()
	}
	err := editPages(&next, req)
	if err == nil {
		err = store.Save(&next)
	}
	if err == nil {
		settings = &next
		lastPressed = -1
	}
	stateMu.Unlock()
	if err != nil {
		return "", err
	}
	logf("[pages] Active page: %d", next.ActivePage)
	elgato := deck.repaint(&next, -1)
	vsd := streamDock.repaint(&next, -1)
	for _, result := range []map[string]any{elgato, vsd} {
		if result["ok"] != true && result["simulation"] != true {
			return "Saved, but the deck did not refresh. Try Repaint deck now.", nil
		}
	}
	if elgato["simulation"] == true && vsd["simulation"] == true {
		return "Saved locally. No deck connected.", nil
	}
	return "", nil
}

func editPages(s *models.Settings, req pageRequest) error {
	i := s.PageIndex(s.ActivePage)
	if i < 0 || req.From != s.ActivePage {
		return fmt.Errorf("The page changed. Refresh and try again.")
	}
	if req.Op == "add" || req.Op == "rename" {
		name := strings.TrimSpace(req.Name)
		if name == "" || len([]rune(name)) > 40 {
			return fmt.Errorf("Enter a page name of 1 to 40 characters.")
		}
		for j, p := range s.DeckPages {
			if (req.Op == "add" || j != i) && strings.EqualFold(p.Name, name) {
				return fmt.Errorf("That page name is already in use.")
			}
		}
		if req.Op == "rename" {
			s.DeckPages[i].Name = name
			return nil
		}
		s.LastPageID++
		home := &models.Button{Key: 0, Label: s.DeckPages[0].Name, Color: "#26588b", TextColor: "#ffffff", Action: &models.Action{Type: "page-go"}}
		s.DeckPages = append(s.DeckPages, models.DeckPage{ID: s.LastPageID, Name: name, Buttons: []*models.Button{home}})
		s.SelectPage(len(s.DeckPages) - 1)
		return nil
	}
	switch req.Op {
	case "swap":
		model, ok := models.EditorModels[req.Model]
		if !ok || len(req.Keys) != 2 || req.Keys[0] == req.Keys[1] {
			return fmt.Errorf("Choose two different keys.")
		}
		if req.Revision != s.LayoutRevision {
			return fmt.Errorf("The layout changed. Please try again.")
		}
		for _, key := range req.Keys {
			if key < 0 || key >= model.KeyCount {
				return fmt.Errorf("Key outside the selected layout.")
			}
		}
		// Keep sparse layouts sparse. Copy only the affected button records
		// so a failed disk write cannot move keys in the live settings.
		a, b := req.Keys[0], req.Keys[1]
		buttons := append([]*models.Button(nil), s.Buttons...)
		for i, button := range buttons {
			if button == nil || (button.Key != a && button.Key != b) {
				continue
			}
			moved := *button
			moved.Key = b
			if button.Key == b {
				moved.Key = a
			}
			buttons[i] = &moved
		}
		s.Buttons = buttons
		s.LayoutRevision++
		return nil
	case "page-next":
		i = (i + 1) % len(s.DeckPages)
	case "page-prev":
		i = (i + len(s.DeckPages) - 1) % len(s.DeckPages)
	case "page-go":
		i = s.PageIndex(req.ID)
		if i < 0 {
			return fmt.Errorf("Page no longer exists.")
		}
	case "delete":
		if i == 0 {
			return fmt.Errorf("The first page cannot be deleted.")
		}
		for _, p := range s.DeckPages {
			for _, b := range p.Buttons {
				if b != nil && b.Action != nil && b.Action.Type == "page-go" && b.Action.PageID == s.ActivePage {
					return fmt.Errorf("Remove the link from %s, key %d, before deleting this page.", p.Name, b.Key+1)
				}
			}
		}
		s.SelectPage(0)
		s.DeckPages = append(s.DeckPages[:i], s.DeckPages[i+1:]...)
		return nil
	default:
		return fmt.Errorf("Unknown page command.")
	}
	s.SelectPage(i)
	return nil
}

func (controller) Pages(w http.ResponseWriter, r *http.Request) {
	var warning string
	if r.Method == http.MethodPost {
		var req pageRequest
		if json.Unmarshal(api.ReadBody(r), &req) != nil {
			api.WriteJSON(w, 400, map[string]any{"error": "Invalid page request."})
			return
		}
		var err error
		warning, err = applyPageChange(req)
		if err != nil {
			api.WriteJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
	}
	s := editorPageSettings()
	result := map[string]any{"ok": true, "activePage": s.ActivePage, "pages": s.DeckPages, "layoutRevision": s.LayoutRevision}
	if warning != "" {
		result["warning"] = warning
	}
	if r.URL.Query().Get("summary") != "1" {
		result["buttons"] = s.Buttons
		if r.URL.Query().Get("layout") == "1" {
			result["deckModel"], result["brightness"] = s.DeckModel, s.Brightness
			result["dials"], result["strip"] = s.Dials, s.Strip
		}
	}
	api.WriteJSON(w, 200, result)
}

// A key can still be held as another switches pages. Route its release to
// the original assignment, including serial stop commands and the watchdog.
type pressID struct {
	source string
	key    int
}

var pressedActions = map[pressID]*models.Action{} // protected by stateMu
