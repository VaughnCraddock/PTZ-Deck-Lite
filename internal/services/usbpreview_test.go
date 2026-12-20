package services

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

func TestUSBPreviewSwitch(t *testing.T) {
	s := models.DefaultSettings()
	s.Camera.PreviewURL = "http://camera.invalid/video"
	s.Camera.Type = "visca-serial"
	s.Camera.Device = "fixture"
	defer swapSettings(t, s)()
	h := routes()
	setSource := func(body string) {
		t.Helper()
		if rec := postJSON(h, "/api/camera", body, nil); rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
	}
	setSource(`{"usbPreview":true}`)
	if got := previewStatusObj(); got["kind"] != "usb" || got["configured"] != true {
		t.Fatal(got)
	}
	if cam := store.LoadFile(store.Path).Camera; !cam.USBPreview || cam.PreviewURL != s.Camera.PreviewURL || cam.Type != "visca-serial" {
		t.Fatal("USB video must persist alongside the network URL and PTZ connection")
	}

	// Seed a running capture. A snapshot and a second viewer must reuse it.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := &usbSession{device: "fixture", frame: []byte("frame"), frameAt: time.Now(), seq: 1, changed: make(chan struct{}), cancel: cancel, viewers: 1}
	usbMonitor.Lock()
	usbMonitor.active = session
	usbMonitor.Unlock()
	defer syncUSBPreview(true)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/preview/snapshot.jpg", nil))
	if rec.Body.String() != "frame" || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("unexpected USB snapshot: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest("GET", "/api/preview/stream", nil)
	streamCtx, closeStream := context.WithCancel(req.Context())
	closeStream()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(streamCtx))
	if !strings.Contains(rec.Body.String(), "Content-Length: 5\r\n\r\nframe") {
		t.Fatal("multipart stream did not contain the shared frame")
	}

	setSource(`{"usbPreview":false}`)
	if ctx.Err() == nil {
		t.Fatal("switching away from USB did not cancel capture")
	}
	if got := previewStatusObj(); got["kind"] != "http" || got["url"] != s.Camera.PreviewURL {
		t.Fatal("network URL was not restored", got)
	}
}
