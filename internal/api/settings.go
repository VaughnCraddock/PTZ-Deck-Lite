package api

import (
	"encoding/json"
	"net/url"
	"strings"

	"ptzdecklite/internal/models"
)

// StripUserinfo removes any user:password@ part of a URL so it is
// safe to display or log.
func StripUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		// Best effort: cut anything that looks like userinfo.
		if i := strings.Index(raw, "@"); i >= 0 {
			if j := strings.Index(raw, "://"); j >= 0 && j < i {
				return raw[:j+3] + raw[i+1:]
			}
		}
		return raw
	}
	u.User = nil
	return u.String()
}

// PublicCamera returns the camera settings for display: every field
// read-only, with passwords represented ONLY as set/not-set booleans.
// The password values themselves never leave the server (v2.0.0).
func PublicCamera(c models.Camera) map[string]any {
	return map[string]any{
		"type": c.Type, "name": c.Name, "ip": c.IP, "port": c.Port,
		"username": c.Username, "passwordSet": c.Password != "",
		"comPort": c.ComPort, "baud": c.Baud, "address": c.Address,
		"device": c.Device, "uvcCommand": c.UvcCommand,
		"oscHost": c.OscHost, "oscPort": c.OscPort,
		"addrPosition": c.AddrPosition, "addrXY": c.AddrXY, "addrZoom": c.AddrZoom,
		"addrCenter": c.AddrCenter, "addrPos": c.AddrPos, "addrStore": c.AddrStore,
		"previewUrl": StripUserinfo(c.PreviewURL), "usbPreview": c.USBPreview, "streamUsername": c.StreamUsername,
		"streamPasswordSet": c.StreamPassword != "",
	}
}

// RedactedSettings returns a JSON-shaped copy of the settings with
// the camera passwords BLANKED and replaced by set/not-set booleans
// (Finding 1). /api/bootstrap serves this to every page — including
// phones on the Dashboard/Buttons views — so the password values
// never leave the PC except through /api/editor-settings, which only
// the Settings view fetches when it is opened.
func RedactedSettings(s *models.Settings) map[string]any {
	raw, _ := json.Marshal(s)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return map[string]any{}
	}
	if cam, ok := m["camera"].(map[string]any); ok {
		pw, _ := cam["password"].(string)
		spw, _ := cam["streamPassword"].(string)
		cam["password"] = ""
		cam["streamPassword"] = ""
		cam["passwordSet"] = pw != ""
		cam["streamPasswordSet"] = spw != ""
	}
	return m
}
