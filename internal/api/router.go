// Package api defines the editor's HTTP routes and response formats.
package api

import (
	"net/http"

	"ptzdecklite/assets"
	"ptzdecklite/frontend"
	"ptzdecklite/internal/models"
)

// Controller handles requests that use the running application's state.
type Controller interface {
	Bootstrap(http.ResponseWriter, *http.Request)
	EditorSettings(http.ResponseWriter, *http.Request)
	Status(http.ResponseWriter, *http.Request)
	DependencyCheck(http.ResponseWriter, *http.Request)
	DependencyCheckRun(http.ResponseWriter, *http.Request)
	QRCode(http.ResponseWriter, *http.Request)
	SaveSettings(http.ResponseWriter, *http.Request)
	DialAssignment(http.ResponseWriter, *http.Request)
	Camera(http.ResponseWriter, *http.Request)
	SerialPorts(http.ResponseWriter, *http.Request)
	UVCDevices(http.ResponseWriter, *http.Request)
	CapturePosition(http.ResponseWriter, *http.Request)
	Subnets(http.ResponseWriter, *http.Request)
	Scan(http.ResponseWriter, *http.Request)
	Repaint(http.ResponseWriter, *http.Request)
	CameraTest(http.ResponseWriter, *http.Request)
	Switcher(http.ResponseWriter, *http.Request)
	SwitcherTest(http.ResponseWriter, *http.Request)
	NetworkAccess(http.ResponseWriter, *http.Request)
	StartOnLogin(http.ResponseWriter, *http.Request)
	Key(http.ResponseWriter, *http.Request)
	KeyHeartbeat(http.ResponseWriter, *http.Request)
	ONVIFPresets(http.ResponseWriter, *http.Request)
	Preview(http.ResponseWriter, *http.Request)
	PreviewSnapshot(http.ResponseWriter, *http.Request)
	PreviewStream(http.ResponseWriter, *http.Request)
	TestButton(http.ResponseWriter, *http.Request)
	Log(http.ResponseWriter, *http.Request)
	LogClear(http.ResponseWriter, *http.Request)
	Upload(http.ResponseWriter, *http.Request)
	Displays(http.ResponseWriter, *http.Request)
	Windows(http.ResponseWriter, *http.Request)
	ExportSettings() *models.Settings
	RestoreSettings([]byte) error
	InternalQuit(http.ResponseWriter, *http.Request)
	OpenSettingsFolder(http.ResponseWriter, *http.Request)
	NumPad(http.ResponseWriter, *http.Request)
	NumPadAssistant(http.ResponseWriter, *http.Request)
	NumPadTest(http.ResponseWriter, *http.Request)
	NumPadUpload(http.ResponseWriter, *http.Request)
	NumPadPreview(http.ResponseWriter, *http.Request)
	KeyPreview(http.ResponseWriter, *http.Request)
}

func NewRouter(h Controller) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bootstrap", h.Bootstrap)
	mux.HandleFunc("GET /api/editor-settings", h.EditorSettings)
	mux.HandleFunc("GET /api/status", h.Status)
	mux.HandleFunc("GET /api/dependency-check", h.DependencyCheck)
	mux.HandleFunc("POST /api/dependency-check", h.DependencyCheckRun)
	mux.HandleFunc("GET /api/qr.png", h.QRCode)
	mux.HandleFunc("POST /api/settings", h.SaveSettings)
	mux.HandleFunc("POST /api/dials/{control}", h.DialAssignment)
	mux.HandleFunc("POST /api/camera", h.Camera)
	mux.HandleFunc("GET /api/serial-ports", h.SerialPorts)
	mux.HandleFunc("GET /api/uvc-devices", h.UVCDevices)
	mux.HandleFunc("POST /api/capture-position", h.CapturePosition)
	mux.HandleFunc("GET /api/subnets", h.Subnets)
	mux.HandleFunc("POST /api/scan", h.Scan)
	mux.HandleFunc("POST /api/repaint", h.Repaint)
	mux.HandleFunc("POST /api/camera-test", h.CameraTest)
	mux.HandleFunc("POST /api/switcher", h.Switcher)
	mux.HandleFunc("POST /api/switcher-test", h.SwitcherTest)
	mux.HandleFunc("POST /api/network-access", h.NetworkAccess)
	mux.HandleFunc("POST /api/start-on-login", h.StartOnLogin)
	mux.HandleFunc("POST /api/key", h.Key)
	mux.HandleFunc("POST /api/key-heartbeat", h.KeyHeartbeat)
	mux.HandleFunc("GET /api/onvif/presets", h.ONVIFPresets)
	mux.HandleFunc("GET /api/preview", h.Preview)
	mux.HandleFunc("GET /api/preview/snapshot.jpg", h.PreviewSnapshot)
	mux.HandleFunc("GET /api/preview/stream", h.PreviewStream)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(assets.FaviconICO)
	})
	mux.HandleFunc("GET /icon-192.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(assets.Icon192PNG)
	})
	mux.HandleFunc("GET /icon-512.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(assets.Icon512PNG)
	})
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(pwaManifest))
	})
	mux.HandleFunc("POST /api/test-button", h.TestButton)
	mux.HandleFunc("GET /api/log", h.Log)
	mux.HandleFunc("POST /api/log-clear", h.LogClear)
	mux.HandleFunc("POST /api/upload", h.Upload)
	mux.HandleFunc("GET /api/displays", h.Displays)
	mux.HandleFunc("GET /api/windows", h.Windows)
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "Export is POST-only"})
	})
	mux.HandleFunc("POST /api/export", func(w http.ResponseWriter, r *http.Request) {
		exportSettings(w, h.ExportSettings())
	})
	mux.HandleFunc("GET /api/import", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "Import is POST-only"})
	})
	mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		importSettings(w, r, h.RestoreSettings)
	})
	mux.HandleFunc("POST /api/internal/quit", h.InternalQuit)
	mux.HandleFunc("POST /api/open-settings-folder", h.OpenSettingsFolder)
	mux.HandleFunc("POST /api/numpad", h.NumPad)
	mux.HandleFunc("POST /api/numpad-assistant", h.NumPadAssistant)
	mux.HandleFunc("POST /api/numpad-test", h.NumPadTest)
	mux.HandleFunc("POST /api/numpad-upload", h.NumPadUpload)
	mux.HandleFunc("GET /api/numpad-preview/{key}", h.NumPadPreview)
	mux.HandleFunc("GET /api/preview/{key}", h.KeyPreview)
	frontend.Register(mux)
	return apiGuard(mux)
}
