package services

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedEditor(t *testing.T) {
	router := routes()
	get := func(path string) string {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 200 || response.Body.Len() == 0 {
			t.Fatalf("GET %s returned %d (%d bytes)", path, response.Code, response.Body.Len())
		}
		return response.Body.String()
	}

	page := get("/")
	component := strings.Index(page, `src="components/number-pad.js"`)
	serial := strings.Index(page, `src="components/serial-command.js"`)
	picker := strings.Index(page, `src="components/camera-picker.js"`)
	app := strings.Index(page, `src="app.js"`)
	if picker < 0 || app < picker || !strings.Contains(page, `id="camPreviewDevice"`) {
		t.Fatal("editor must load the camera picker and independent USB preview selector")
	}
	get("/components/camera-picker.js")
	if component < 0 || app < component {
		t.Fatal("editor must load the number-pad component before app.js")
	}
	if serial < 0 || app < serial {
		t.Fatal("editor must load the serial-command component before app.js")
	}
	for _, path := range []string{"/app.js", "/components/number-pad.js", "/components/serial-command.js", "/style.css", "/manifest.webmanifest", "/favicon.ico", "/icon-192.png", "/icon-512.png"} {
		get(path)
	}
}
