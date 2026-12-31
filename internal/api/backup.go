package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"ptzdecklite/internal/models"
)

func exportSettings(w http.ResponseWriter, body []byte) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="ptz-deck-lite-settings.json"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func importSettings(w http.ResponseWriter, r *http.Request, restore func([]byte) error) {
	// A backup bundles artwork for every page, unlike a single editor upload.
	const maxBackupBytes = 100 << 20
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBackupBytes))
	if _, tooLarge := err.(*http.MaxBytesError); tooLarge {
		WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "Backup exceeds the 100 MiB import limit. Nothing was changed."})
		return
	}
	if err != nil {
		WriteJSON(w, 400, map[string]any{"ok": false, "error": "Could not read the complete backup. Nothing was changed."})
		return
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		WriteJSON(w, 400, map[string]any{"ok": false, "error": "That doesn't look like a PTZ Deck Lite settings backup"})
		return
	}
	// Key matching here is CASE-INSENSITIVE on purpose (v2.4.0
	// fix pass round 2): Go's encoding/json matches struct
	// fields case-insensitively, so a backup key "Buttons" or
	// "BUTTONS" lands on the same Settings field as "buttons".
	// Any check that only looked for the exact-case spelling
	// could be bypassed by re-casing the key.
	known := false
	for key := range obj {
		for _, k := range models.KnownSettingsKeys {
			if strings.EqualFold(key, k) {
				known = true
				break
			}
		}
		if known {
			break
		}
	}
	if !known {
		WriteJSON(w, 400, map[string]any{"ok": false, "error": "That doesn't look like a PTZ Deck Lite settings backup"})
		return
	}
	// A known key set to JSON null must ALSO be refused (v2.4.0
	// fix pass, F1): null unmarshals silently into every Go type,
	// so the probe below cannot see it — {"buttons":null} passes
	// the probe, parseSettings then resets that section to
	// defaults, and the save overwrites the live settings file
	// with those defaults. Silent data loss. The only keys where
	// null is a legitimate value are the two pointer fields,
	// startupPreset and allowNetworkAccess. Round 2: the match
	// is case-insensitive (strings.EqualFold) for BOTH the known
	// keys and the pointer-field exemption, because the original
	// exact-match version was bypassed by {"Buttons":null} /
	// {"BUTTONS":null} / {"Dials":null} — the null still landed
	// on the struct field and wiped that section.
	for key, rawVal := range obj {
		if string(bytes.TrimSpace(rawVal)) != "null" {
			continue
		}
		if strings.EqualFold(key, "startupPreset") || strings.EqualFold(key, "allowNetworkAccess") {
			continue
		}
		for _, k := range models.KnownSettingsKeys {
			if strings.EqualFold(key, k) {
				WriteJSON(w, 400, map[string]any{"ok": false, "error": "That backup has an empty (\"null\") \"" + k + "\" section — nothing was changed"})
				return
			}
		}
	}
	// A buttons array containing a null ELEMENT must also be
	// refused (round 2): buttons is a []*Button, so a null
	// element unmarshals to a nil *Button, which used to panic
	// parseSettings (nil dereference in importLegacyImages)
	// and kill the request with no JSON answer. The key match
	// is case-insensitive for the same reason as above. (Dials
	// needs no such check: it is a []DialConfig of values, so a
	// null element becomes a zero DialConfig that migrateDials
	// normalises to "unused" — no pointer, no panic.)
	for key, rawVal := range obj {
		if !strings.EqualFold(key, "buttons") {
			continue
		}
		var elems []json.RawMessage
		if err := json.Unmarshal(rawVal, &elems); err != nil {
			continue // not an array — the probe unmarshal below refuses it
		}
		for _, el := range elems {
			if string(bytes.TrimSpace(el)) == "null" {
				WriteJSON(w, 400, map[string]any{"ok": false, "error": "That backup has an empty (\"null\") entry in its \"buttons\" section — nothing was changed"})
				return
			}
		}
	}
	// A known key with the WRONG TYPE ({"port":"abc"}) must also
	// be refused: parseSettings deliberately swallows unmarshal
	// errors and falls back to factory defaults (the right
	// behaviour for a corrupt file at load time), but here those
	// defaults would overwrite the live settings AND the file —
	// silent data loss. Probe-unmarshal into a throwaway value
	// first; loadSettings' own behaviour is unchanged.
	var probe models.Settings
	if err := json.Unmarshal(raw, &probe); err != nil || !probe.ValidPages() || !probe.Strip.N4.Valid() || !probe.ValidFavorites() {
		WriteJSON(w, 400, map[string]any{"ok": false, "error": "That backup's contents don't match the settings format — nothing was changed"})
		return
	}
	if err := restore(raw); err != nil {
		WriteJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "Imported settings could not be saved: " + err.Error()})
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
