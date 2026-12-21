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
	"context"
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

// stateFor returns the cached state for a physical port (keyed by
// the normalized port name), creating it when create is true.
func (m *serialManagerT) stateFor(path string, create bool) *serialPortState {
	key := serialPortKey(path)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ports == nil {
		if !create {
			return nil
		}
		m.ports = make(map[string]*serialPortState)
	}
	state := m.ports[key]
	if state == nil && create {
		state = &serialPortState{}
		m.ports[key] = state
	}
	return state
}

// write sends bytes on a cached port, opening it first if needed.
// waitForBoot=true applies the Arduino reboot wait (mic-stand path).
func (m *serialManagerT) write(path string, baud int, data []byte, waitForBoot bool) error {
	return m.writeContext(context.Background(), path, baud, data, waitForBoot)
}

// writeContext is write with cancellation support for tests that have a
// meaningful delay before sending. A serial open itself may still briefly
// reset a USB Arduino, but cancellation prevents the command being written.
func (m *serialManagerT) writeContext(ctx context.Context, path string, baud int, data []byte, waitForBoot bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("no COM port selected")
	}
	if baud == 0 {
		baud = 9600
	}
	state := m.stateFor(path, true)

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
			delay := 1700*time.Millisecond - elapsed
			if m.wait != nil {
				m.wait(delay)
			} else {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-timer.C:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		state.firstWait = true
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := state.port.Write(data)
	if err != nil {
		// The handle is dead (device unplugged, USB adapter gone).
		// Evict it: keeping it would make every later press fail on
		// the same dead handle until restart, and the dependency
		// check (depcheck.go) would keep reporting the port as held
		// and working. The next press re-opens fresh — and waits
		// for the Arduino reboot again, like a first press.
		if closer, ok := state.port.(io.Closer); ok {
			_ = closer.Close()
		}
		state.port = nil
		state.baud = 0
		state.openedAt = time.Time{}
		state.firstWait = false
	}
	return err
}

// heldBaud reports the baud of the handle the manager already
// holds for this port, if any. Used by the dependency check
// (depcheck.go): a port the app holds open for another device
// (for example a VISCA-serial camera) must not be probed for
// the stand — a second open of the same physical port would
// fail on Windows or fight the working handle.
func (m *serialManagerT) heldBaud(path string) (int, bool) {
	state := m.stateFor(path, false)
	if state == nil {
		return 0, false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.port == nil {
		return 0, false
	}
	return state.baud, true
}

// heldOpen reports whether the manager holds an open handle
// for path at baud. A cached handle means "opened and not
// since failed": write() evicts handles whose writes fail.
func (m *serialManagerT) heldOpen(path string, baud int) bool {
	if baud == 0 {
		baud = 9600
	}
	b, ok := m.heldBaud(path)
	return ok && b == baud
}

// probeOpen opens path@baud and writes NOTHING — opening the
// port is the whole test (depcheck.go). On success the handle
// is ADOPTED as the port's cached handle instead of closed:
// the manager's rule is keep ports open, and closing would just
// make the first real command pay a second Arduino reboot.
// openedAt is stamped now and firstWait stays false, so the
// first real write still gets its boot wait, measured from
// this open (write() handles that via firstWait).
//
// One honest side effect: opening a serial port resets an
// Arduino (DTR), so the stand controller reboots when probed.
// It does not move — no bytes are ever written here — and the
// same reboot already happens on the first real button press.
func (m *serialManagerT) probeOpen(path string, baud int) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("no COM port selected")
	}
	if baud == 0 {
		baud = 9600
	}
	state := m.stateFor(path, true)
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.port != nil {
		if state.baud != baud {
			return fmt.Errorf("%s is already open at %d baud; requested %d", path, state.baud, baud)
		}
		return nil
	}
	open := m.open
	if open == nil {
		open = openSerialPort
	}
	p, err := open(path, baud)
	if err != nil {
		return fmt.Errorf("could not open %s: %v", path, err)
	}
	state.port, state.baud, state.openedAt = p, baud, time.Now()
	return nil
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
