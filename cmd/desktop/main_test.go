package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDesktopAssetsAndController(t *testing.T) {
	controller := http.NewServeMux()
	controller.HandleFunc("POST /api/key", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := desktopHandler(controller)
	for _, tc := range []struct{ path, content string }{
		{"/", `id="monitorTitle"`},
		{"/", `id="view-settings"`},
		{"/ui/desktop.css", ".rail"},
		{"/ui/desktop.js", "ptz-status"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.content) {
			t.Errorf("GET %s returned %d, missing %q", tc.path, w.Code, tc.content)
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/key", strings.NewReader(`{"index":0,"down":false}`)))
	if w.Code != http.StatusNoContent {
		t.Errorf("POST /api/key did not reach controller: %d", w.Code)
	}
}
