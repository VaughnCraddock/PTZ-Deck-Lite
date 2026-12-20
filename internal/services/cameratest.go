// cameratest.go — REAL connection tests per camera type (v2.0.0).
// The dashboard's "Camera connection" card must mean the camera
// actually answered, not merely that settings exist. Every test here
// is safe: inquiries and reads only — nothing here can move a camera.
package services

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

type cameraTestResult struct {
	OK         bool   `json:"ok"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	TestedAt   string `json:"testedAt"`
	Type       string `json:"type"`
}

var (
	camTestMu   sync.Mutex
	lastCamTest *cameraTestResult
)

// viscaInquiryPacket is a VISCA power-status inquiry (address 1):
// a read-only question; the camera answers with its power state.
func viscaInquiryPacket(addr int) []byte {
	if addr == 0 {
		addr = 1
	}
	return []byte{byte(0x80 | addr), 0x09, 0x04, 0x00, 0xFF}
}

// testViscaIP sends the inquiry over UDP and waits briefly for any
// reply. A reply — even an error packet — proves the camera is there.
func testViscaIP(cam models.Camera) cameraTestResult {
	port := cam.Port
	if port == 0 {
		port = defaultViscaIPPort
	}
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP(cam.IP), Port: port})
	if err != nil {
		return cameraTestResult{OK: false, Message: "Network error: " + err.Error()}
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	if _, err := conn.Write(viscaInquiryPacket(cam.Address)); err != nil {
		return cameraTestResult{OK: false, Message: "Send failed: " + err.Error()}
	}
	buf := make([]byte, 64)
	n, err := conn.Read(buf)
	if err != nil {
		return cameraTestResult{OK: false, Message: fmt.Sprintf("No reply from %s:%d to a VISCA inquiry (1.5s wait)", cam.IP, port)}
	}
	return cameraTestResult{OK: true, Message: fmt.Sprintf("VISCA-over-IP camera at %s:%d answered an inquiry (%d bytes)", cam.IP, port, n)}
}

func testCamera(cam models.Camera) cameraTestResult {
	res := cameraTestResult{Type: cameraTypeOf(cam), TestedAt: time.Now().Format(time.RFC3339)}
	finish := func(r cameraTestResult) cameraTestResult {
		r.Type, r.TestedAt = res.Type, res.TestedAt
		return r
	}
	switch cameraTypeOf(cam) {
	case "ptzoptics-http":
		if strings.TrimSpace(cam.IP) == "" {
			return finish(cameraTestResult{OK: false, Message: "No camera IP set"})
		}
		port := cam.Port
		if port == 0 {
			port = 80
		}
		req, err := http.NewRequest("GET", fmt.Sprintf("http://%s:%d/", cam.IP, port), nil)
		if err != nil {
			return finish(cameraTestResult{OK: false, Message: err.Error()})
		}
		if cam.Username != "" {
			req.SetBasicAuth(cam.Username, cam.Password)
		}
		resp, err := (&http.Client{Timeout: 2500 * time.Millisecond}).Do(req)
		if err != nil {
			return finish(cameraTestResult{OK: false, Message: "No HTTP answer: " + err.Error()})
		}
		resp.Body.Close()
		return finish(cameraTestResult{OK: true, HTTPStatus: resp.StatusCode,
			Message: fmt.Sprintf("Camera web server at %s:%d answered (HTTP %d)", cam.IP, port, resp.StatusCode)})
	case "visca-ip":
		if strings.TrimSpace(cam.IP) == "" {
			return finish(cameraTestResult{OK: false, Message: "No camera IP set"})
		}
		return finish(testViscaIP(cam))
	case "visca-serial":
		if strings.TrimSpace(cam.ComPort) == "" {
			return finish(cameraTestResult{OK: false, Message: "No COM port chosen"})
		}
		baud := cam.Baud
		if baud == 0 {
			baud = 9600
		}
		// Opening the port and writing an inquiry proves the cable +
		// adapter are alive. (serialWrite is the shared manager, so
		// the port simply stays open for real commands afterwards.)
		if err := serialWrite(cam.ComPort, baud, viscaInquiryPacket(cam.Address), false); err != nil {
			return finish(cameraTestResult{OK: false, Message: "Serial port error: " + err.Error()})
		}
		return finish(cameraTestResult{OK: true, Message: fmt.Sprintf("Serial port %s opened and accepted a VISCA inquiry", cam.ComPort)})
	case "huddlecam-uvc":
		if runtime.GOOS == "linux" {
			dev := strings.TrimSpace(cam.Device)
			if dev == "" {
				return finish(cameraTestResult{OK: false, Message: "No UVC device chosen"})
			}
			if _, err := os.Stat(dev); err != nil {
				return finish(cameraTestResult{OK: false, Message: "UVC device not present: " + dev})
			}
			return finish(cameraTestResult{OK: true, Message: "UVC device present: " + dev})
		}
		if runtime.GOOS == "windows" && strings.HasPrefix(strings.ToUpper(cam.Device), `USB\`) {
			devices, err := uvcListDevices()
			if err != nil {
				return finish(cameraTestResult{Message: "USB camera discovery failed: " + err.Error()})
			}
			for _, device := range devices {
				if strings.EqualFold(device.Path, cam.Device) {
					return finish(cameraTestResult{OK: true, Message: "USB camera detected: " + device.Label})
				}
			}
			return finish(cameraTestResult{Message: "Selected USB camera is disconnected. Reconnect it or find USB cameras again."})
		}
		if strings.TrimSpace(cam.UvcCommand) != "" {
			return finish(cameraTestResult{OK: true, Message: "UVC command template configured (device presence cannot be probed on this OS)"})
		}
		return finish(cameraTestResult{OK: false, Message: "UVC direct control needs Linux; on Windows use the VISCA serial type"})
	case "obsbot-osc":
		// OSC is one-way UDP with no reply channel: the honest result
		// is "configured", never "verified".
		if cam.OscPort > 0 {
			return finish(cameraTestResult{OK: true, Message: fmt.Sprintf("Configured only — OSC target %s:%d set, but OSC has no reply channel so the camera cannot be verified from here", defStr(cam.OscHost, "127.0.0.1"), cam.OscPort)})
		}
		return finish(cameraTestResult{OK: false, Message: "Set the OSC port from OBSBOT Center"})
	case "onvif":
		if strings.TrimSpace(cam.IP) == "" {
			return finish(cameraTestResult{OK: false, Message: "No camera IP set"})
		}
		info, err := onvifFor(cam).test()
		if err != nil {
			return finish(cameraTestResult{OK: false, Message: "ONVIF test failed: " + err.Error()})
		}
		return finish(cameraTestResult{OK: true, Message: fmt.Sprintf("ONVIF camera answered: %s %s (firmware %s)", info["manufacturer"], info["model"], info["firmware"])})
	}
	return finish(cameraTestResult{OK: false, Message: "Unknown camera type"})
}

// runCameraTestNow runs the test for the current settings and stores
// the result for the status API.
func runCameraTestNow() cameraTestResult {
	stateMu.Lock()
	cam := settings.Camera
	stateMu.Unlock()
	r := testCamera(cam)
	camTestMu.Lock()
	lastCamTest = &r
	camTestMu.Unlock()
	if r.OK {
		logf("[test] Camera test (%s): OK — %s", r.Type, r.Message)
	} else {
		logf("[test] Camera test (%s): FAILED — %s", r.Type, r.Message)
	}
	return r
}

func lastCameraTest() *cameraTestResult {
	camTestMu.Lock()
	defer camTestMu.Unlock()
	return lastCamTest
}

// startCameraTestLoop runs the test once shortly after startup and
// then periodically, so the dashboard card stays honest.
func startCameraTestLoop() {
	go func() {
		time.Sleep(800 * time.Millisecond)
		runCameraTestNow()
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for range t.C {
			runCameraTestNow()
		}
	}()
}
