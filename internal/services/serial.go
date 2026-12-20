// serial.go — the shared serial-port manager.
// Two rules learned from the real hardware (and the Node edition):
//  1. Keep ports OPEN. Opening a serial port reboots an Arduino (~2 s),
//     so we open lazily, cache the handle, and never close between presses.
//  2. The first write after opening waits ~1.7 s for that reboot, or the
//     command is lost. (Only the mic-stand path waits — VISCA cameras
//     don't reboot.)
//
// A mutex guards the cache because button presses can arrive from the
// deck, the editor's Test button, and timers at the same time.
package services

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// Shared serial-port manager, mirroring the Node drivers' behaviour: a port
// is opened lazily and KEPT open (opening a port reboots an Arduino), one
// cached handle per path@baud. Used by the VISCA driver and the generic
// serial-device (mic stand) driver.

type serialManagerT struct {
	mu        sync.Mutex
	ports     map[string]serial.Port
	openedAt  map[string]time.Time
	firstWait map[string]bool
}

var serialManager = &serialManagerT{
	ports:     map[string]serial.Port{},
	openedAt:  map[string]time.Time{},
	firstWait: map[string]bool{},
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
	key := fmt.Sprintf("%s@%d", path, baud)
	m.mu.Lock()
	defer m.mu.Unlock()
	port, ok := m.ports[key]
	if !ok {
		p, err := serial.Open(path, &serial.Mode{BaudRate: baud, DataBits: 8, Parity: serial.NoParity, StopBits: serial.OneStopBit})
		if err != nil {
			return fmt.Errorf("could not open %s: %v", path, err)
		}
		port = p
		m.ports[key] = p
		m.openedAt[key] = time.Now()
	}
	if waitForBoot && !m.firstWait[key] {
		// An Arduino reboots when its port opens (~2 s); the first command
		// waits for it, like the reference serial bridge does.
		if elapsed := time.Since(m.openedAt[key]); elapsed < 1700*time.Millisecond {
			time.Sleep(1700*time.Millisecond - elapsed)
		}
		m.firstWait[key] = true
	}
	_, err := port.Write(data)
	return err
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
