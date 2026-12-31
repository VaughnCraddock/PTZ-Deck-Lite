// streamdock.go — the driver for the VSDinside / Mirabox
// stream-dock family, Lite's second deck family next to the
// Elgato Stream Decks (deck.go). It speaks the protocol in
// streamdock_proto.go over the same platform HID transport the
// Stream Deck uses (hid_windows.go / hid_other.go — on
// non-Windows builds there is no transport and this driver
// simply never connects).
//
// v3.6.0 drove exactly one model: the Stream Dock N3
// (5548:1001). v3.9.0 generalises the driver around a resolved
// LAYOUT (streamdock_profiles.go): a built-in profile for every
// known model in the family — only the N3 is bench-verified,
// the rest come from public data — or a user-declared
// "Universal" layout for a deck the table does not know.
// Detection order is: exact built-in match first, then the
// user's declaration; a family device matching neither is
// reported as an unknown deck (status + editor) and is NOT
// driven.
//
// Routing (the driver assigns nothing itself — it only routes
// the physical controls to the user's existing Lite
// configuration, and every routed control starts unassigned
// until the user assigns it):
//
//   - Picture (LCD) keys -> Lite buttons 1..N, row-major,
//     painted with those buttons' rendered labels at the
//     profile's key size and rotation.
//   - Plain keys (incl. side-screen keys and the XL's rockers)
//     -> the Lite buttons right after the picture keys.
//   - Knobs -> Lite dials 1..4 in order: turns feed the dial
//     engine as rotate events, pushes as press events, exactly
//     like a Stream Deck +'s dials.
//
// The deck is NOT merged into the Elgato deckT: the wire
// protocol, the input format and the model table are all
// different, and the editor model stays the user's own choice
// (connecting a family deck does not auto-switch the editor
// grid the way a Stream Deck does).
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

// streamDockVendorUsagePage is the vendor-defined HID usage
// page the family's protocol collection lives on.
const streamDockVendorUsagePage = 0xFFA0

func (dev hidDeviceInfo) isVSDN4() bool {
	return dev.VendorID == 0x5548 && dev.ProductID == 0x1004
}

// Windows counts the zero report ID separately from the N4's CRT payload.
// Frame every write here, including raw JPEG chunks and keepalives.
type n4HID struct {
	hidTransport
	readSized func(int, func([]byte))
}

func (t *n4HID) Write(payload []byte) error {
	report := make([]byte, len(payload)+1)
	copy(report[1:], payload)
	return t.hidTransport.Write(report)
}

func (t *n4HID) ReadLoop(handle func([]byte)) {
	t.readSized(513, func(rep []byte) {
		if len(rep) > 0 && rep[0] == 0 {
			rep = rep[1:]
		}
		handle(rep)
	})
}

type streamDockInfoT struct {
	Connected        bool   `json:"connected"`
	Model            string `json:"model"`
	Serial           string `json:"serial,omitempty"`
	ProfileID        string `json:"profileId,omitempty"`
	Verified         bool   `json:"verified,omitempty"`
	Universal        bool   `json:"universal,omitempty"`
	TouchStrip       bool   `json:"touchStrip,omitempty"`
	StripDisplay     bool   `json:"stripDisplay,omitempty"`
	NeedsModeSwitch  bool   `json:"needsModeSwitch,omitempty"`
	LCDKeys          int    `json:"lcdKeys,omitempty"`
	IconSize         int    `json:"iconSize,omitempty"`
	LastRepaint      string `json:"lastRepaint"`
	LastRepaintError string `json:"lastRepaintError,omitempty"`
	LastRepaintAt    string `json:"lastRepaintAt,omitempty"`
	// UnknownDecks lists family devices seen in the latest
	// scan that matched no built-in profile and no user
	// declaration — the editor offers to declare them.
	UnknownDecks []sdUnknownDeckT `json:"unknownDecks,omitempty"`
}

// sdUnknownDeckT is one detected-but-unknown family device.
type sdUnknownDeckT struct {
	VID    string `json:"vid"`
	PID    string `json:"pid"`
	Serial string `json:"serial,omitempty"`
	Path   string `json:"path"`
}

type streamDockT struct {
	mu           sync.Mutex
	writeMu      sync.Mutex // serialises recipe / keep-alive / repaint writes
	transport    hidTransport
	info         streamDockInfoT
	layout       *sdLayout // resolved profile of the connected deck (nil = the N3 default)
	unknown      []sdUnknownDeckT
	keyDown      map[byte]bool // press-type codes currently held (keys + knob pushes)
	uiHolds      uiHoldTimes
	feedback     []sdKeyFeedback
	wake         chan struct{}
	openWarnings map[string]bool
	stopKA       chan struct{}
	onKey        func(key int, phase string)
	onDial       func(ev dialEvent)
}

var streamDock = &streamDockT{keyDown: map[byte]bool{}}

// sdN3Layout is the original v3.6.0 deck's layout, built once.
// A driver with no resolved profile (the zero value the tests
// construct, or any pre-connect state) routes exactly like the
// N3 always did — the regression guarantee in code form.
var sdN3Layout = sync.OnceValue(func() *sdLayout {
	for _, p := range sdBuiltInProfiles {
		if p.ID == "n3" {
			return p.layout()
		}
	}
	return nil
})

// activeLayout returns the connected deck's resolved layout, or
// the N3 layout when none has been resolved.
func (d *streamDockT) activeLayout() *sdLayout {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.layout != nil {
		return d.layout
	}
	return sdN3Layout()
}

func (d *streamDockT) infoSnapshot() streamDockInfoT {
	d.mu.Lock()
	defer d.mu.Unlock()
	info := d.info
	info.UnknownDecks = append([]sdUnknownDeckT(nil), d.unknown...)
	return info
}

func (d *streamDockT) connected() bool { return d.infoSnapshot().Connected }

// monitor polls for the deck every 2 seconds (the same cadence as
// the Stream Deck discovery loop in app.go) and repaints on each
// fresh connect. It runs until ctx is cancelled.
func (d *streamDockT) monitor(ctx context.Context) {
	d.mu.Lock()
	d.wake = make(chan struct{}, 1)
	d.mu.Unlock()
	d.tryConnect()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	frames := time.NewTicker(heldFrameInterval)
	defer frames.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.tryConnect()
			if d.hasStripDisplay() {
				d.refreshN4(false)
			}
		case <-frames.C:
			d.animateKeys()
		case <-d.wake:
			d.animateKeys()
		}
	}
}

func (d *streamDockT) tryConnect() {
	if !d.connect() {
		return
	}
	info := d.infoSnapshot()
	stateMu.Lock()
	s := settings
	// Keep the Elgato layout when both families are connected.
	if s != nil && info.Connected && info.ProfileID == "n4" && !deck.infoSnapshot().Connected && s.DeckModel != "vsd-n4" {
		s.DeckModel = "vsd-n4"
		if err := store.Save(s); err != nil {
			logf("[streamdock] Could not save N4 editor layout: %v", err)
		}
	}
	stateMu.Unlock()
	if s != nil {
		d.repaint(s, -1)
	}
}

// sdCandidate is one enumerated device that passed the family
// gate, with its resolved layout (nil layout = unknown deck).
type sdCandidate struct {
	dev    hidDeviceInfo
	layout *sdLayout
}

// connect scans for a family deck, opens the first one Lite has
// a layout for, and runs the init recipe. A device is a
// candidate when its VID is in the effective vendor set
// (Settings.DeckVIDSet — the family defaults, or the user's
// list) AND it sits on the vendor usage page 0xFFA0 (platforms
// that cannot report a usage page report 0, which is accepted —
// the same evidence the v3.6.0 driver shipped on). The deck
// exposes several HID interfaces; the vendor protocol lives on
// interface 0, whose device path carries "mi_00" — matches are
// tried in that order. Returns true only on a fresh connect.
func (d *streamDockT) connect() bool {
	d.mu.Lock()
	already := d.transport != nil
	d.mu.Unlock()
	if already || hidEnumerateFn == nil || hidOpenFn == nil {
		return false
	}
	stateMu.Lock()
	s := settings
	stateMu.Unlock()
	if s == nil {
		s = &models.Settings{}
	}
	vidSet := s.DeckVIDSet()
	devices := hidEnumerateFn()
	present := make(map[string]bool, len(devices))
	var matches []sdCandidate
	unknownByKey := map[string]int{} // "vid:pid:serial" -> index into unknown
	var unknown []sdUnknownDeckT
	for _, dev := range devices {
		present[dev.Path] = true
		if !vidSet[dev.VendorID] {
			continue
		}
		if dev.UsagePage != 0 && dev.UsagePage != streamDockVendorUsagePage {
			continue
		}
		// The VSD N4 also exposes a keyboard. Only open its vendor collection.
		if dev.isVSDN4() && (dev.UsagePage != streamDockVendorUsagePage || dev.Usage != 1) {
			continue
		}
		if layout := sdResolveLayout(s, dev.VendorID, dev.ProductID, dev.Serial); layout != nil {
			matches = append(matches, sdCandidate{dev: dev, layout: layout})
			continue
		}
		key := fmt.Sprintf("%04x:%04x:%s", dev.VendorID, dev.ProductID, dev.Serial)
		if idx, dup := unknownByKey[key]; dup {
			// Several interfaces, one deck: prefer the
			// interface-0 path for display.
			if strings.Contains(strings.ToLower(dev.Path), "mi_00") {
				unknown[idx].Path = dev.Path
			}
			continue
		}
		unknownByKey[key] = len(unknown)
		unknown = append(unknown, sdUnknownDeckT{
			VID:    fmt.Sprintf("%04X", dev.VendorID),
			PID:    fmt.Sprintf("%04X", dev.ProductID),
			Serial: dev.Serial,
			Path:   dev.Path,
		})
	}
	d.mu.Lock()
	d.unknown = unknown
	for path := range d.openWarnings {
		if !present[path] {
			delete(d.openWarnings, path)
		}
	}
	d.mu.Unlock()
	// Interface 0 (the vendor collection) first.
	sort.SliceStable(matches, func(i, j int) bool {
		i0 := strings.Contains(strings.ToLower(matches[i].dev.Path), "mi_00")
		j0 := strings.Contains(strings.ToLower(matches[j].dev.Path), "mi_00")
		return i0 && !j0
	})
	for _, cand := range matches {
		dev, layout := cand.dev, cand.layout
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
				logf("[streamdock] Could not open %s; another app may be holding it (close VSD Craft / Companion's surface first): %v", layout.Name, err)
			}
			continue
		}
		if sized, ok := tr.(interface{ ReadLoopSize(int, func([]byte)) }); ok && dev.isVSDN4() {
			tr = &n4HID{hidTransport: tr, readSized: sized.ReadLoopSize}
		}
		d.mu.Lock()
		delete(d.openWarnings, dev.Path)
		d.transport = tr
		d.layout = layout
		d.info = streamDockInfoT{
			Connected: true, Model: layout.Name, Serial: dev.Serial,
			ProfileID: layout.ProfileID, Verified: layout.Verified,
			Universal: layout.Universal, TouchStrip: layout.TouchStrip,
			StripDisplay:    dev.isVSDN4(),
			NeedsModeSwitch: layout.NeedsModeSwitch, LCDKeys: layout.LCDCount, IconSize: layout.KeySize,
		}
		d.keyDown = map[byte]bool{}
		d.uiHolds = make(uiHoldTimes)
		d.feedback = make([]sdKeyFeedback, layout.LCDCount)
		d.stopKA = make(chan struct{})
		stopKA := d.stopKA
		d.mu.Unlock()
		switch {
		case layout.Universal:
			logf("[streamdock] Connected: %s (%04X:%04X, serial %s) — user-declared Universal profile", layout.Name, dev.VendorID, dev.ProductID, dev.Serial)
		case layout.Verified:
			logf("[streamdock] Connected: %s (serial %s)", layout.Name, dev.Serial)
		default:
			logf("[streamdock] Connected: %s (%04X:%04X, serial %s) — built-in profile from public data, not bench-verified", layout.Name, dev.VendorID, dev.ProductID, dev.Serial)
		}
		if layout.NeedsModeSwitch {
			logf("[streamdock] %s boots into a built-in layer and needs a mode-switch command this driver does not send; it may stay in its own layer", layout.Name)
		}
		// The verified init recipe, at the profile's report
		// size; the key images follow in the repaint
		// tryConnect triggers right after connect.
		initPackets := sdInitPacketsSized(layout.outSize())
		if dev.isVSDN4() {
			// Wake the N4 and commit the cleared display before painting keys.
			dis, _ := sdPacket("DIS")
			stp, _ := sdPacket("STP")
			initPackets = [][]byte{dis, sdBrightnessPacket(0), sdBrightnessPacket(100), sdClearPacket(0xff), stp}
		}
		if err := d.writePackets(initPackets); err != nil {
			logf("[streamdock] Init recipe failed: %v", err)
			d.mu.Lock()
			d.transport = nil
			d.layout = nil
			d.info = streamDockInfoT{}
			close(stopKA)
			d.mu.Unlock()
			_ = tr.Close()
			return false
		}
		go d.keepAliveLoop(tr, stopKA, layout.outSize())
		go func() {
			defer d.onDisconnect(tr)
			tr.ReadLoop(d.handleReport)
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
func (d *streamDockT) keepAliveLoop(tr hidTransport, stopKA chan struct{}, size int) {
	pkt, err := sdPacketSized("CONNECT", size)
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
	layout := d.activeLayout()
	d.mu.Lock()
	if d.transport != tr {
		d.mu.Unlock()
		return
	}
	held := d.keyDown
	d.keyDown = map[byte]bool{}
	d.uiHolds = nil
	d.feedback = nil
	d.transport = nil
	d.layout = nil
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
		if idx, ok := layout.KeyByCode[code]; ok && d.onKey != nil {
			d.onKey(idx, "up")
		}
		if dial, ok := layout.PushByCode[code]; ok && d.onDial != nil {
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
// events (one report = one detent), strip swipes as strip-gesture
// events, and the synthesized-event controls (the N4 strip: soft
// keys report only a release, knob pushes only a press) as taps.
func (d *streamDockT) handleReport(rep []byte) {
	code, state, ok := sdDecodeInput(rep)
	if !ok {
		return
	}
	layout := d.activeLayout()
	if turn, isTurn := layout.TurnByCode[code]; isTurn {
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvRotate, Dial: turn.dial, Delta: turn.delta})
		}
		return
	}
	// Touch-strip swipes ride the dial engine's strip-gesture
	// path as a full-width swipe in the matching direction
	// (the strip's own segment layout is the deck's, so the
	// gesture lands on whichever segment the direction crosses
	// — the same events a Stream Deck + swipe produces).
	if layout.SwipeLeft != 0 && code == layout.SwipeLeft && state == 1 {
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvLCDSwipe, X: 600, Y: 50, X2: 100, Y2: 50})
		}
		return
	}
	if layout.SwipeRight != 0 && code == layout.SwipeRight && state == 1 {
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvLCDSwipe, X: 100, Y: 50, X2: 600, Y2: 50})
		}
		return
	}
	if layout.SynthKeys[code] || layout.SynthPush[code] {
		d.handleSynth(layout, code)
		return
	}
	down := state == 1
	d.mu.Lock()
	changed := d.keyDown[code] != down
	if changed {
		d.keyDown[code] = down
		if key, ok := layout.KeyByCode[code]; ok && key >= 0 && key < len(d.feedback) {
			d.feedback[key].down = down
			d.signalKey(key, down)
		}
	}
	d.mu.Unlock()
	if !changed {
		return
	}
	if idx, isKey := layout.KeyByCode[code]; isKey {
		if d.onKey != nil {
			phase := "up"
			if down {
				phase = "down"
			}
			d.onKey(idx, phase)
		}
		return
	}
	if dial, isPush := layout.PushByCode[code]; isPush {
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvPress, Dial: dial, Pressed: down})
		}
	}
}

// handleSynth routes one report from a control that has no
// discrete press/release pair (Companion's HELP.md on the N4:
// the strip soft keys fire only on release, the encoder pushes
// only on press). The family's reports are event-style — one
// report per actuation, as the bench-verified N3 sends one per
// edge — so each report is exactly one tap: press + release,
// synthesized back to back, like Companion synthesizes them.
func (d *streamDockT) handleSynth(layout *sdLayout, code byte) {
	if idx, isKey := layout.KeyByCode[code]; isKey {
		if d.runN4Control(idx-layout.LCDCount, false) {
			return
		}
		if d.onKey != nil {
			d.onKey(idx, "down")
			d.onKey(idx, "up")
		}
		return
	}
	if dial, isPush := layout.PushByCode[code]; isPush && d.onDial != nil {
		if d.runN4Control(dial, true) {
			return
		}
		d.onDial(dialEvent{Kind: dialEvPress, Dial: dial, Pressed: true})
		d.onDial(dialEvent{Kind: dialEvPress, Dial: dial, Pressed: false})
	}
}

// Return false for the original soft key or dial press path. A custom
// push still stops the dial's motion, even if its only action is "unused".
func (d *streamDockT) runN4Control(zone int, push bool) bool {
	if zone < 0 || zone >= models.DialCount || !d.hasStripDisplay() {
		return false
	}
	stateMu.Lock()
	s := settings
	panel := s.Strip.N4.Sections[zone]
	page, cam := s.ActivePage, s.Camera
	ctx := actionCtx{serialDevice: s.SerialDevice, switcher: s.Switcher}
	stateMu.Unlock()

	raw := panel.Tap
	if push {
		raw = panel.Push
		if raw == "" || raw == models.StripPressDial {
			return false
		}
		d.onDial(dialEvent{Kind: dialEvStop, Dial: zone})
	} else if raw == "" || raw == "key" {
		return false
	}
	kind, n, valid := models.ParseN4Action(raw)
	if !valid {
		return true
	}
	switch kind {
	case models.StripUnused:
		return true
	case models.StripStopAll, models.StripPressDial:
		if d.onDial != nil {
			d.onDial(dialEvent{Kind: dialEvLCDShort, X: zone*stripSegW + stripSegW/2, Y: 50, TapAction: kind})
		}
	case "button":
		source := fmt.Sprintf("n4 section %d push=%t", zone+1, push)
		handlePageKey(n-1, "down", source, &page)
		handleKey(n-1, "up", source)
	case "page-next", "page-prev", "page-go":
		if err := changePage(pageRequest{Op: kind, From: page}); err != nil {
			logf("[n4] %v", err)
		}
	default:
		a := &models.Action{Type: kind}
		switch kind {
		case "preset-recall":
			a.Preset = &n
		case "atem-program", "atem-preview":
			a.AtemInput = &n
		}
		if result := runCameraAction(cam, a, "down", &ctx); !result.OK {
			logf("[n4] %s failed: %s", raw, result.Error)
		}
	}
	return true
}

type sdKeyFeedback struct {
	down, pending, painted bool
	showUntil              time.Time
}

// Called with mu held. Never delay input dispatch on an image upload.
func (d *streamDockT) signalKey(key int, down bool) {
	if down {
		d.feedback[key].pending = true
	}
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *streamDockT) uiHold(key int, source, phase string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.transport == nil || key < 0 || key >= len(d.feedback) {
		return
	}
	d.uiHolds.update(key, source, phase, time.Now())
	if phase != "heartbeat" {
		d.signalKey(key, phase == "down")
	}
}

func (d *streamDockT) animateKeys() {
	d.mu.Lock()
	tr, layout := d.transport, d.layout
	active := false
	for _, f := range d.feedback {
		if f.pending || f.painted || f.down {
			active = true
			break
		}
	}
	d.mu.Unlock()
	if !active || tr == nil || layout == nil {
		return
	}
	stateMu.Lock()
	s := settings
	stateMu.Unlock()
	if s == nil {
		return
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	for key := 0; key < layout.LCDCount && key < len(layout.UploadIDs); key++ {
		if err := d.paintKey(tr, layout, s, key, false); err != nil {
			logf("[streamdock] Key %d feedback failed: %v", key+1, err)
			return
		}
	}
}

// writeMu keeps the BAT header, JPEG chunks and STP together. Both full
// repaints and animation frames use the same device-specific key mapping.
func (d *streamDockT) paintKey(tr hidTransport, layout *sdLayout, s *models.Settings, key int, full bool) error {
	now := time.Now()
	d.mu.Lock()
	if tr != d.transport {
		d.mu.Unlock()
		return nil
	}
	held, painted := false, false
	if key < len(d.feedback) {
		f := &d.feedback[key]
		if f.pending {
			// A quick tap can finish before the first frame is sent.
			f.showUntil = now.Add(heldFrameInterval)
			f.pending = false
		}
		held = f.down || now.Before(f.showUntil) || d.uiHolds.active(key, now)
		painted = f.painted
	}
	d.mu.Unlock()
	if !full && !held && !painted {
		return nil
	}
	img := renderKeyImage(s.Button(key), layout.KeySize, held)
	if held {
		paintHeldPulse(img, now)
	}
	data := sdPrepareKeyImageFor(img, layout.KeySize, layout.PreRotateCW)
	if err := writeDockImage(tr, layout, int(layout.UploadIDs[key]), data); err != nil {
		return err
	}
	d.mu.Lock()
	if tr == d.transport && key < len(d.feedback) {
		d.feedback[key].painted = held
	}
	d.mu.Unlock()
	return nil
}

// repaint pushes the brightness plus the connected deck's LCD
// key images — Lite buttons 1..N rendered at the profile's key
// size and rotation, uploaded under the profile's own key
// numbers — called at connect, after any settings save, and by
// the Repaint endpoint, mirroring deckT.repaint's outcome
// recording for the status views.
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
	tr, layout := d.transport, d.layout
	strip := d.info.StripDisplay
	d.mu.Unlock()
	if tr == nil {
		return map[string]any{"ok": false, "simulation": true}
	}
	if layout == nil {
		layout = sdN3Layout()
	}
	size := layout.outSize()
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if err := tr.Write(sdBrightnessPacketSized(s.Brightness, size)); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	for k := 0; k < layout.LCDCount && k < len(layout.UploadIDs); k++ {
		if err := d.paintKey(tr, layout, s, k, true); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
	}
	if strip {
		if err := writeN4Strip(tr, layout, s, nil, true); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
	}
	return map[string]any{"ok": true}
}
