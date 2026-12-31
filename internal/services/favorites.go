package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"ptzdecklite/internal/api"
	"ptzdecklite/internal/models"
)

type favoriteRequest struct {
	Op         string `json:"op"`
	Name       string `json:"name"`
	From       int    `json:"from"`
	Revision   uint64 `json:"revision"`
	Model      string `json:"model"`
	Brightness *int   `json:"brightness"`
}

func editFavorite(s *models.Settings, req favoriteRequest) error {
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 40 {
		return fmt.Errorf("Enter a name of 1 to 40 characters.")
	}
	if s.LayoutRevision != req.Revision || s.ActivePage != req.From {
		return fmt.Errorf("The active layout changed. Please try again.")
	}
	index := -1
	for i, f := range s.Favorites {
		if strings.EqualFold(f.Name, name) {
			index = i
			break
		}
	}
	if req.Op != "add" && index < 0 {
		return fmt.Errorf("That favorite no longer exists.")
	}
	s.Favorites = append([]models.DeckFavorite(nil), s.Favorites...)
	switch req.Op {
	case "add", "update":
		if req.Op == "add" {
			if index >= 0 {
				return fmt.Errorf("That favorite name is already in use.")
			}
			if len(s.Favorites) >= models.MaxFavorites {
				return fmt.Errorf("All %d slots are full. Update or delete a favorite first.", models.MaxFavorites)
			}
		}
		f, err := s.DeckSnapshot(name).Clone()
		if err != nil {
			return err
		}
		// The editor can select an offline grid without changing the live deck.
		if req.Model != "" {
			f.DeckModel = req.Model
		}
		if req.Brightness != nil {
			f.Brightness = *req.Brightness
		}
		if index < 0 {
			s.Favorites = append(s.Favorites, f)
		} else {
			s.Favorites[index] = f
		}
	case "delete":
		s.Favorites = append(s.Favorites[:index], s.Favorites[index+1:]...)
	case "load":
		if !s.ValidFavorites() {
			return fmt.Errorf("Saved layout data is invalid.")
		}
		f, err := s.Favorites[index].Clone()
		if err != nil {
			return err
		}
		f.Apply(s)
		s.LayoutRevision++
	default:
		return fmt.Errorf("Unknown favorite command.")
	}
	if !s.ValidFavorites() {
		return fmt.Errorf("Could not validate the saved layouts.")
	}
	return nil
}

func changeFavorite(req favoriteRequest) error {
	if req.Op == "load" {
		dialEngineProd.assignmentMu.Lock()
		defer dialEngineProd.assignmentMu.Unlock()
		dialEngineProd.StopAll("loading favorite")
	}
	pageMu.Lock()
	defer pageMu.Unlock()
	stateMu.Lock()
	next := *settings
	err := editFavorite(&next, req)
	if err == nil {
		err = store.Save(&next)
	}
	if err == nil {
		settings = &next
		if req.Op == "load" {
			lastPressed = -1
		}
	}
	stateMu.Unlock()
	if err == nil && req.Op == "load" {
		deck.repaint(&next, -1)
		streamDock.repaint(&next, -1)
	}
	return err
}

func (controller) Favorites(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req favoriteRequest
		if json.Unmarshal(api.ReadBody(r), &req) != nil {
			api.WriteJSON(w, 400, map[string]any{"error": "Invalid favorite request."})
			return
		}
		if err := changeFavorite(req); err != nil {
			api.WriteJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
	}
	stateMu.Lock()
	items := make([]map[string]any, 0, len(settings.Favorites))
	for _, f := range settings.Favorites {
		items = append(items, map[string]any{"name": f.Name, "model": f.DeckModel, "pages": max(1, len(f.DeckPages))})
	}
	stateMu.Unlock()
	api.WriteJSON(w, 200, map[string]any{"ok": true, "favorites": items, "limit": models.MaxFavorites})
}
