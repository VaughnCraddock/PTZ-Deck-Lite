// streamdock.go — the driver for the VSDinside Stream Dock N3,
// Lite's second deck family next to the Elgato Stream Decks
// (deck.go). It speaks the protocol in streamdock_proto.go over
// the same platform HID transport the Stream Deck uses
// (hid_windows.go / hid_other.go — on non-Windows builds there is
// no transport and this driver simply never connects).
//
// Routing (the driver assigns nothing itself — it only routes the
// physical controls to the user's existing Lite configuration):
//
//   - LCD keys 1A/2A/3A/1B/2B/3B -> Lite buttons 1..6, painted with
//     those buttons' rendered labels.
//   - Bottom keys 1C/2C/3C -> Lite buttons 7..9 (indices 6..8);
//     on a smaller editor grid they are unassigned buttons, like
//     any Lite button the user has not set up yet.
//   - Knobs K1/K2/K3 -> Lite dials 1..3 (indices 0..2): turns feed
//     the dial engine as rotate events, pushes as press events,
//     exactly like a Stream Deck +'s dials. Lite's dial 4 has no
//     knob on this deck.
//
// The deck is NOT merged into the Elgato deckT: the wire protocol,
// the input format and the model table are all different, and the
// editor model stays the user's own choice (connecting an N3 does
// not auto-switch the editor grid the way a Stream Deck does).
package services

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// streamDockKeepAlive is the measured CONNECT cadence (median
// 8.007s in the bench capture; 8s nominal).
const streamDockKeepAlive = 8 * time.Second

type streamDockInfoT struct {
	Connected        bool   `json:"connected"`
	Model            string `json:"model"`
	Serial           string `json:"serial,omitempty"`
	LastRepaint      string `json:"lastRepaint"`
	LastRepaintError string `json:"lastRepaintError,omitempty"`
	LastRepaintAt    string `json:"lastRepaintAt,omitempty"`
}

type streamDockT struct {
	mu           sync.Mutex
	writeMu      sync.Mutex // serialises recipe / keep-alive / repaint writes
	transport    hidTransport
	info         streamDockInfoT
	keyDown      map[byte]bool // press-type codes currently held (keys + knob pushes)
	openWarnings map[string]bool
	stopKA       chan struct{}
	onKey        func(key int, phase string)
	onDial       func(ev dialEvent)
}

var streamDock = &streamDockT{keyDown: map[byte]bool{}}

func (d *streamDockT) infoSnapshot() streamDockInfoT {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.info
}

func (d *streamDockT) connected() bool { return d.infoSnapshot().Connected }

// monitor polls for the deck every 2 seconds (the same cadence as
// the Stream Deck discovery loop in app.go) and repaints on each
// fresh connect. It runs until ctx is cancelled.
func (d *streamDockT) monitor(ctx context.Context) {
	d.tryConnect()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.tryConnect()
		}
	}
}

func (d *streamDockT) tryConnect() {
	if !d.connect() {
		return
	}
	stateMu.Lock()
	s := settings
	stateMu.Unlock()
	if s != nil {
		d.repaint(s, -1)
	}
}

// connect finds and opens the N3 and runs the init recipe. The
// deck exposes two HID interfaces; the vendor protocol lives on
// interface 0, whose device path carries "mi_00" — matches are
// tried in that order. Returns true only on a fresh connect.
func (d *streamDockT) connect() bool {
	d.mu.Lock()
	already := d.transport != nil
	d.mu.Unlock()
	if already || hidEnumerateFn == nil || hidOpenFn == nil {
		return false
	}
	devices := hidEnumerateFn()
	present := make(map[string]bool, len(devices))
	var matches []hidDeviceInfo
	for _, dev := range devices {
		present[dev.Path] = true
		if dev.VendorID == streamDockVendorID && dev.ProductID == streamDockProductID {
			matches = append(matches, dev)
		}
	}
	d.mu.Lock()
	for path := range d.openWarnings {
		if !present[path] {
			delete(d.openWarnings, path)
		}
	}
	d.mu.Unlock()
	// Interface 0 (the vendor collection) first.
	sort.SliceStable(matches, func(i, j int) bool {
		i0 := strings.Contains(strings.ToLower(matches[i].Path), "mi_00")
		j0 := strings.Contains(strings.ToLower(matches[j].Path), "mi_00")
		return i0 && !j0
	})
	for _, dev := range matches {
		tr, err := hidOpenFn(dev.Path)
		if err != nil {
			d.mu.Lock()
			if d.openWarnings == nil {
				d.openWarnings = map[string]bool{}
			}
			warned := d.openWarnings[dev.Path]
			d.openWarnings[dev.Path] = true
			d.mu.Unlock()
			if !warned {
				logf("[streamdock] Could not open %s; another app may be holding it (close VSD Craft / Companion's surface first): %v", streamDockName, err)
			}
			continue
		}
		d.mu.Lock()
		delete(d.openWarnings, dev.Path)
		d.transport = tr
		d.info = streamDockInfoT{Connected: true, Model: streamDockName, Serial: dev.Serial}
		d.keyDown = map[byte]bool{}
		d.stopKA = make(chan struct{})
		stopKA := d.stopKA
		d.mu.Unlock()
		logf("[streamdock] Connected: %s (serial %s)", streamDockName, dev.Serial)
		// The verified init recipe; the key images follow in the
		// repaint tryConnect triggers right after connect.
		if err := d.writePackets(sdInitPackets()); err != nil {
			logf("[streamdock] Init recipe failed: %v", err)
			d.mu.Lock()
			d.transport = nil
			d.info = streamDockInfoT{}
			close(stopKA)
			d.mu.Unlock()
			_ = tr.Close()
			return false
		}
		go d.keepAliveLoop(tr, stopKA)
		go func() {
			tr.ReadLoop(d.handleReport)
			d.onDisconnect(tr)
		}()
		return true
	}
	return false
}

func (d *streamDockT) writePackets(pkts [][]byte) error {
	d.mu.Lock()
	tr := d.transport
	d.mu.Unlock()
	if tr == nil {
		return fmt.Errorf("streamdock: not connected")
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	for _, p := range pkts {
		if err := tr.Write(p); err != nil {
			return err
		}
	}
	return nil
}

// keepAliveLoop sends CONNECT every 8 seconds until the connection
// drops (stopKA closes in onDisconnect).
func (d *streamDockT) keepAliveLoop(tr hidTransport, stopKA chan struct{}) {
	pkt, err := sdPacket("CONNECT")
	if err != nil {
		return
	}
	ticker := time.NewTicker(streamDockKeepAlive)
	defer ticker.Stop()
	for {
		select {
		case <-stopKA:
			return
		case <-ticker.C:
			d.writeMu.Lock()
			err := tr.Write(pkt)
			d.writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// onDisconnect runs when the read loop ends (deck unplugged or the
// handle died): nothing the deck was holding may be left running —
// the same dead-man rule deck.go applies to the Stream Deck.
func (d *streamDockT) onDisconnect(tr hidTransport) {
	d.mu.Lock()
	if d.transport != tr {
		d.mu.Unlock()
		return
	}
	held := d.keyDown
	d.keyDown = map[byte]bool{}
	d.transport = nil
	d.info = streamDockInfoT{}
	stopKA := d.stopKA
	d.stopKA = nil
	d.mu.Unlock()
	if stopKA != nil {
		close(stopKA)
	}
	for code, down := range held {
		if !down {
			continue
		}
		if idx, ok := sdKeyIndexByCode[code]; ok && d.onKey != nil {
			d.onKey(idx, "up")
		}
		if dial, ok := sdKnobPushDial[code]; ok && d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvPress, Dial: dial, Pressed: false})
		}
	}
	dialEngineProd.StopAll("stream dock disconnected")
	_ = tr.Close()
	logf("[streamdock] Disconnected")
}

// handleReport decodes one input report and routes it: keys to the
// button system (edge-triggered on the reported state), knob
// pushes to the dial engine as press events, knob turns as rotate
// events (one report = one detent).
func (d *streamDockT) handleReport(rep []byte) {
	code, state, ok := sdDecodeInput(rep)
	if !ok {
		return
	}
	if turn, isTurn := sdKnobTurn[code]; isTurn {
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvRotate, Dial: turn.dial, Delta: turn.delta})
		}
		return
	}
	down := state == 1
	d.mu.Lock()
	changed := d.keyDown[code] != down
	if changed {
		d.keyDown[code] = down
	}
	d.mu.Unlock()
	if !changed {
		return
	}
	if idx, isKey := sdKeyIndexByCode[code]; isKey {
		if d.onKey != nil {
			phase := "up"
			if down {
				phase = "down"
			}
			d.onKey(idx, phase)
		}
		return
	}
	if dial, isPush := sdKnobPushDial[code]; isPush {
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvPress, Dial: dial, Pressed: down})
		}
	}
}

// repaint pushes the brightness plus the six LCD key images —
// Lite buttons 1..6 rendered at 64x64 — called at connect, after
// any settings save, and by the Repaint endpoint, mirroring
// deckT.repaint's outcome recording for the status views.
func (d *streamDockT) repaint(s *models.Settings, activeKey int) (res map[string]any) {
	defer func() {
		d.mu.Lock()
		d.info.LastRepaintAt = time.Now().Format(time.RFC3339)
		switch {
		case res["ok"] == true:
			d.info.LastRepaint, d.info.LastRepaintError = "ok", ""
		case res["simulation"] == true:
			d.info.LastRepaint, d.info.LastRepaintError = "simulation", ""
		default:
			d.info.LastRepaint = "failed"
			d.info.LastRepaintError, _ = res["error"].(string)
		}
		d.mu.Unlock()
	}()
	d.mu.Lock()
	tr := d.transport
	d.mu.Unlock()
	if tr == nil {
		return map[string]any{"ok": false, "simulation": true}
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if err := tr.Write(sdBrightnessPacket(s.Brightness)); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	for k := 0; k < streamDockKeyCount; k++ {
		img := renderKeyImage(s.Button(k), streamDockKeySize, false)
		pkts, err := sdImagePackets(k+1, sdPrepareKeyImage(img))
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		for _, p := range pkts {
			if err := tr.Write(p); err != nil {
				return map[string]any{"ok": false, "error": err.Error()}
			}
		}
	}
	return map[string]any{"ok": true}
}
