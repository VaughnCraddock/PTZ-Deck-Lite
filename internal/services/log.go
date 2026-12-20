// log.go — the in-app activity log.
//
// The GUI build has no console window, so until now everything the
// app printed (fmt.Printf) went nowhere on Windows and a button press
// that "did nothing" left no trace. This log keeps the last ~200
// events in memory — startup, every button press (deck or editor
// Test), the camera dispatch result for each press, and any panic a
// driver caused — and the editor page shows them live (GET /api/log).
// logf writes to BOTH this buffer and stdout, so console behaviour on
// other platforms is unchanged.
package services

import (
	"fmt"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

type logEvent struct {
	Time string `json:"time"`
	Text string `json:"text"`
}

const logCap = 200

var (
	logMu     sync.Mutex
	logEvents []logEvent // oldest first; the API serves newest first
)

// logf records one event (timestamped) and echoes it to stdout.
func logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	ev := logEvent{Time: time.Now().Format("15:04:05.000"), Text: msg}
	logMu.Lock()
	logEvents = append(logEvents, ev)
	if len(logEvents) > logCap {
		logEvents = append([]logEvent{}, logEvents[len(logEvents)-logCap:]...)
	}
	logMu.Unlock()
	fmt.Println(msg)
}

// logSnapshot returns the buffered events, newest first.
func logSnapshot() []logEvent {
	logMu.Lock()
	defer logMu.Unlock()
	out := make([]logEvent, 0, len(logEvents))
	for i := len(logEvents) - 1; i >= 0; i-- {
		out = append(out, logEvents[i])
	}
	return out
}

// logClear empties the buffer.
func logClear() {
	logMu.Lock()
	logEvents = nil
	logMu.Unlock()
}

// targetDesc names where a camera command would go, for log lines:
// the UDP/HTTP address, COM port, etc. for the configured camera.
func targetDesc(cam models.Camera) string {
	switch cameraTypeOf(cam) {
	case "visca-ip":
		port := cam.Port
		if port == 0 {
			port = defaultViscaIPPort
		}
		return fmt.Sprintf("UDP %s:%d", cam.IP, port)
	case "ptzoptics-http":
		port := cam.Port
		if port == 0 {
			port = 80
		}
		return fmt.Sprintf("HTTP %s:%d", cam.IP, port)
	case "visca-serial":
		return "serial port " + cam.ComPort
	case "obsbot-osc":
		return fmt.Sprintf("OSC %s:%d", cam.OscHost, cam.OscPort)
	case "huddlecam-uvc":
		return "UVC device " + cam.Device
	}
	return cameraTypeOf(cam)
}
