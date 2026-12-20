// serial.go — the shared serial-port manager.
// Two rules learned from the real hardware (and the Node edition):
//  1. Keep ports OPEN. Opening a serial port reboots an Arduino (~2 s),
//     so we open lazily, cache the handle, and never close between presses.
//  2. The first write after opening waits ~1.7 s for that reboot, or the
//     command is lost. (Only the mic-stand path waits — VISCA cameras
//     don't reboot.)
//
// Each port has its own lock. A boom's boot delay must never hold up a
// camera on a different port.
package services

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
	"ptzdecklite/internal/models"
)

// Shared serial-port manager, mirroring the Node drivers' behaviour: a port
// is opened lazily and KEPT open (opening a port reboots an Arduino), one
// cached handle per physical port. Used by the VISCA driver and the generic
// serial-device (mic stand) driver.

type serialManagerT struct {
	mu    sync.Mutex
	ports map[string]*serialPortState
	open  func(string, int) (io.Writer, error)
	wait  func(time.Duration)
}

type serialPortState struct {
	mu        sync.Mutex
	port      io.Writer
	baud      int
	openedAt  time.Time
	firstWait bool
}

var serialManager = &serialManagerT{ports: make(map[string]*serialPortState)}

// Normalize Windows COM names, including the device-path spelling. Unix
// device paths retain their case on case-sensitive systems.
func serialPortKey(path string) string {
	path = strings.TrimSpace(path)
	name := strings.TrimPrefix(path, `\\.\`)
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "COM") {
		if n, err := strconv.Atoi(upper[3:]); err == nil && n > 0 {
			return fmt.Sprintf("COM%d", n)
		}
	}
	if runtime.GOOS == "windows" {
		return strings.ToUpper(path)
	}
	return path
}

func openSerialPort(path string, baud int) (io.Writer, error) {
	return serial.Open(path, &serial.Mode{BaudRate: baud, DataBits: 8, Parity: serial.NoParity, StopBits: serial.OneStopBit})
}

// serialWrite is indirected for tests.
var serialWrite = func(path string, baud int, data []byte, waitForBoot bool) error {
	return serialManager.write(path, baud, data, waitForBoot)
}

// write sends bytes on a cached port, opening it first if needed.
// waitForBoot=true applies the Arduino reboot wait (mic-stand path).
func (m *serialManagerT) write(path string, baud int, data []byte, waitForBoot bool) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("no COM port selected")
	}
	if baud == 0 {
		baud = 9600
	}
	key := serialPortKey(path)
	m.mu.Lock()
	if m.ports == nil {
		m.ports = make(map[string]*serialPortState)
	}
	state := m.ports[key]
	if state == nil {
		state = &serialPortState{}
		m.ports[key] = state
	}
	m.mu.Unlock()

	state.mu.Lock()
	defer state.mu.Unlock()
	if state.port == nil {
		open := m.open
		if open == nil {
			open = openSerialPort
		}
		p, err := open(path, baud)
		if err != nil {
			return fmt.Errorf("could not open %s: %v", path, err)
		}
		state.port, state.baud, state.openedAt = p, baud, time.Now()
	} else if state.baud != baud {
		return fmt.Errorf("%s is already open at %d baud; requested %d", path, state.baud, baud)
	}
	if waitForBoot && !state.firstWait {
		// An Arduino reboots when its port opens (~2 s); the first command
		// waits for it, like the reference serial bridge does.
		if elapsed := time.Since(state.openedAt); elapsed < 1700*time.Millisecond {
			wait := m.wait
			if wait == nil {
				wait = time.Sleep
			}
			wait(1700*time.Millisecond - elapsed)
		}
		state.firstWait = true
	}
	_, err := state.port.Write(data)
	return err
}

// The boom and a VISCA serial camera speak different protocols and need
// separate adapters. Keep an accidental shared port from receiving both.
func serialDevicePortConflict(cam models.Camera, dev models.SerialDevice) error {
	if cameraTypeOf(cam) == "visca-serial" && strings.TrimSpace(cam.ComPort) != "" &&
		serialPortKey(cam.ComPort) == serialPortKey(dev.ComPort) {
		return fmt.Errorf("the camera and boom use the same COM port; choose separate ports")
	}
	return nil
}

type portInfo struct {
	Path         string `json:"path"`
	Label        string `json:"label"`
	Manufacturer string `json:"manufacturer,omitempty"`
}

func listSerialPorts() []portInfo {
	names, err := serial.GetPortsList()
	if err != nil {
		return []portInfo{}
	}
	detailed, _ := enumerator.GetDetailedPortsList()
	labels := map[string]string{}
	manuf := map[string]string{}
	for _, d := range detailed {
		if d.Product != "" {
			labels[d.Name] = d.Name + " — " + d.Product
		}
		manuf[d.Name] = ""
	}
	out := []portInfo{}
	for _, n := range names {
		lbl := labels[n]
		if lbl == "" {
			lbl = n
		}
		out = append(out, portInfo{Path: n, Label: lbl, Manufacturer: manuf[n]})
	}
	return out
}
