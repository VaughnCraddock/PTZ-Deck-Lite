package services

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"ptzdecklite/internal/api"
	"ptzdecklite/internal/lutron"
	"ptzdecklite/internal/models"
)

var lighting lutron.Controller

func startLighting() {
	path := filepath.Join(filepath.Dir(store.Path), "lutron.dat")
	if err := lighting.Start(path, repaintLights); err != nil {
		logf("[lutron] Cannot load configuration: %v", err)
	}
}

func repaintLights() {
	stateMu.Lock()
	s, key := settings, lastPressed
	stateMu.Unlock()
	if deck.infoSnapshot().Connected {
		deck.repaint(s, key)
	}
	if streamDock.connected() {
		streamDock.repaint(s, key)
	}
}

func (controller) Lutron(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Operation             string
		Enabled               bool
		Address, Zone, Action string
	}
	err := json.Unmarshal(api.ReadBody(r), &req)
	var addresses []string
	if err == nil {
		switch req.Operation {
		case "enable":
			err = lighting.Enable(req.Enabled)
		case "pair":
			err = lighting.Pair(strings.TrimSpace(req.Address))
		case "find":
			if !lighting.Status().Enabled {
				err = errors.New("enable Lutron first")
			} else {
				addresses, err = lutron.Discover(r.Context())
			}
		case "test":
			err = lighting.Command(req.Zone, req.Action)
		default:
			err = errors.New("unknown Lutron operation")
		}
	}
	if err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if req.Operation == "enable" || req.Operation == "pair" {
		repaintLights()
	}
	api.WriteJSON(w, 200, map[string]any{"ok": true, "status": lighting.Status(), "addresses": addresses})
}

func runLight(a *models.Action, phase string) ActionResult {
	if phase != "down" {
		return ActionResult{OK: true, Skipped: true}
	}
	if err := lighting.Command(a.LutronZone, a.Type); err != nil {
		return ActionResult{Error: err.Error()}
	}
	return ActionResult{OK: true}
}

func lightButton(b *models.Button) *models.Button {
	if b == nil || b.Action == nil || !strings.HasPrefix(b.Action.Type, "lutron-") {
		return b
	}
	copy := *b
	// A full-size custom picture would obscure the live switch color.
	copy.ImageData = ""
	st := lighting.Status()
	copy.Color = "#992929"
	copy.TextColor = "#ffffff"
	if !st.Enabled {
		copy.Color = "#43464a"
		copy.Label = "Disabled"
	} else if st.Connected {
		for _, l := range st.Lights {
			if l.ID == b.Action.LutronZone && l.On != nil {
				copy.Color = "#15171a"
				if *l.On {
					copy.Color = "#ffd24a"
					copy.TextColor = "#171717"
				}
				if copy.Label == "" {
					copy.Label = l.Name
				}
				break
			}
		}
	}
	return &copy
}
