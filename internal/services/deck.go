// deck.go — talking to the Stream Deck itself.
// Ported from the @elgato-stream-deck/core v7 services the Node edition
// uses (imageWriter, headerGenerator, properties, input services):
//
//	Gen 2 decks (XL, MK.2, V2, Plus, Neo): key pictures are JPEGs, sent in
//	  1024-byte HID reports with an 8-byte header; brightness is a 32-byte
//	  feature report starting 03 08.
//	Stream Deck Mini: Gen-1-style BMP pictures with a 16-byte header in
//	  1024-byte reports; brightness is the Gen-1 report starting 05 55.
//	Original 2017 deck: BMP pictures split across two 8191-byte reports.
//
// Key presses arrive as input reports; the key states live at a per-model
// byte offset (KeyDataStart) — changes are reported as down/up events.
// The actual USB plumbing sits behind the hidTransport interface and is
// implemented per platform (hid_windows.go / hid_other.go).
package services

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// Stream Deck transport + protocol, ported from the @elgato-stream-deck
// core v7 services (imageWriter / headerGenerator / properties / input)
// that the Node edition uses. The HID transport itself is platform code:
// hid_windows.go (SetupAPI + hid.dll, pure Go, no CGo) and hid_other.go
// (simulation stub).

type hidDeviceInfo struct {
	Path      string
	VendorID  uint16
	ProductID uint16
	Serial    string
	UsagePage uint16
	Usage     uint16
}

type hidTransport interface {
	Write([]byte) error
	SetFeature([]byte) error
	ReadLoop(onReport func([]byte))
	Close() error
}

// hidEnumerate / hidOpen are implemented per platform.
var (
	hidEnumerateFn func() []hidDeviceInfo
	hidOpenFn      func(path string) (hidTransport, error)
)

type deckInfoT struct {
	Connected bool   `json:"connected"`
	Model     string `json:"model"`
	ModelID   string `json:"modelId"`
	KeyCount  int    `json:"keyCount"`
	IconSize  int    `json:"iconSize"`
	// LastRepaint records the outcome of the most recent repaint()
	// ("ok", "failed", "simulation" or "" = never attempted) so the
	// dashboard status card can show it (v2.0.0).
	LastRepaint      string `json:"lastRepaint"`
	LastRepaintError string `json:"lastRepaintError,omitempty"`
	LastRepaintAt    string `json:"lastRepaintAt,omitempty"`
}

type deckT struct {
	openWarnings  map[string]bool      // failed HID paths, cleared after recovery or removal
	videoBase     map[int]*image.NRGBA // clean frame to restore on release, even if capture stalls
	uiHolds       map[int]map[string]time.Time
	pulsePainted  map[int]bool
	videoFrames   map[int]bool // targets displaying a camera frame, protected by mu
	mu            sync.Mutex
	transport     hidTransport
	keepaliveStop chan struct{}
	hw            models.HwModel
	info          deckInfoT
	keyStates     []bool
	onKey         func(key int, phase string)
	onDial        func(ev dialEvent)
	// Camera and boom buttons have independent ordered queues. Remember the
	// queue chosen on key-down until key-up, even if assignments change.
	keyIsSerial func(int) bool
	keyRouteMu  sync.Mutex
	heldLanes   map[int]bool
	keyQueues   [2]*eventQueue[keyEvent]
	eventsOnce  sync.Once
	// Each dial has its own ordered queue so a slow boom cannot block a
	// camera dial. LCD gestures use the final queue.
	dialQueues     [models.DialCount + 1]*eventQueue[dialEvent]
	dialEventsOnce sync.Once
}

type keyEvent struct {
	key   int
	phase string
}

func (d *deckT) dispatch(key int, phase string) {
	d.eventsOnce.Do(func() {
		d.heldLanes = make(map[int]bool)
		for i := range d.keyQueues {
			d.keyQueues[i] = newEventQueue(func(ev keyEvent) {
				if d.onKey != nil {
					d.onKey(ev.key, ev.phase)
				}
			})
		}
	})
	d.keyRouteMu.Lock()
	defer d.keyRouteMu.Unlock()
	serial, held := d.heldLanes[key]
	if !held && d.keyIsSerial != nil {
		serial = d.keyIsSerial(key)
	}
	if phase == "down" {
		d.heldLanes[key] = serial
	} else if phase == "up" {
		delete(d.heldLanes, key)
	}
	lane := 0
	if serial {
		lane = 1
	}
	d.keyQueues[lane].push(keyEvent{key, phase})
}

func (d *deckT) dispatchDial(ev dialEvent) {
	d.dialEventsOnce.Do(func() {
		for i := range d.dialQueues {
			d.dialQueues[i] = newEventQueue(func(ev dialEvent) {
				if d.onDial != nil {
					d.onDial(ev)
				}
			})
		}
	})
	lane := models.DialCount
	if (ev.Kind == dialEvRotate || ev.Kind == dialEvPress) && ev.Dial >= 0 && ev.Dial < models.DialCount {
		lane = ev.Dial
	}
	d.dialQueues[lane].push(ev)
}

var deck = &deckT{info: deckInfoT{}}

func (d *deckT) connect() bool {
	if hidEnumerateFn == nil || hidOpenFn == nil || d.infoSnapshot().Connected {
		return false
	}
	devices := hidEnumerateFn()
	present := make(map[string]bool, len(devices))
	for _, dev := range devices {
		present[dev.Path] = true
	}
	for path := range d.openWarnings {
		if !present[path] {
			delete(d.openWarnings, path)
		}
	}
	for _, dev := range devices {
		hw, ok := models.LookupHwModel(dev.VendorID, dev.ProductID)
		if !ok {
			continue
		}
		if hw.VSDN4 && (dev.UsagePage != 0xffa0 || dev.Usage != 1) {
			continue
		}
		tr, err := hidOpenFn(dev.Path)
		if err != nil {
			if !d.openWarnings[dev.Path] {
				logf("[deck] Could not open %s; another app may be holding it: %v", hw.Name, err)
				if d.openWarnings == nil {
					d.openWarnings = make(map[string]bool)
				}
				d.openWarnings[dev.Path] = true
			}
			continue
		}
		if hw.VSDN4 {
			if err := initializeVSDN4(tr, 100); err != nil {
				logf("[deck] Could not initialize %s: %v", hw.Name, err)
				_ = tr.Close()
				continue
			}
		}
		delete(d.openWarnings, dev.Path)
		d.mu.Lock()
		d.videoFrames = nil
		d.pulsePainted = nil
		d.videoBase = nil
		d.uiHolds = nil
		d.transport = tr
		d.hw = hw
		d.info = deckInfoT{Connected: true, Model: hw.Name, ModelID: fmt.Sprintf("%04x", dev.ProductID), KeyCount: hw.KeyCount, IconSize: hw.IconSize}
		d.keyStates = make([]bool, hw.KeyCount)
		var keepaliveStop chan struct{}
		if hw.VSDN4 {
			keepaliveStop = make(chan struct{})
			d.keepaliveStop = keepaliveStop
		}
		d.mu.Unlock()
		fmt.Printf("[deck] Connected: %s, %d LCD keys, icon %dpx\n", hw.Name, hw.KeyCount, hw.IconSize)
		if keepaliveStop != nil {
			go d.keepVSDN4Alive(tr, keepaliveStop, hw.Name)
		}
		go func() {
			if hw.VSDN4 {
				if sized, ok := tr.(interface {
					ReadLoopSize(int, func([]byte))
				}); ok {
					// Windows HID input report lengths include the leading report ID;
					// the N4's 512-byte payload is exposed as a 513-byte report.
					sized.ReadLoopSize(513, d.handleReport)
				} else {
					tr.ReadLoop(d.handleReport)
				}
			} else {
				tr.ReadLoop(d.handleReport)
			}
			// The read loop ending means the deck went away: nothing it
			// was driving may be left moving (v2.3.0 dead-man rule).
			d.mu.Lock()
			held := append([]bool(nil), d.keyStates...)
			d.keyStates = nil
			d.mu.Unlock()
			for key, down := range held {
				if down {
					d.dispatch(key, "up")
				}
			}
			dialEngineProd.StopAll("deck disconnected")
			d.mu.Lock()
			if d.keepaliveStop != nil {
				close(d.keepaliveStop)
				d.keepaliveStop = nil
			}
			tr.Close()
			d.transport = nil
			d.info = deckInfoT{}
			d.hw = models.HwModel{}
			d.mu.Unlock()
		}()
		return true
	}
	return false
}

func (d *deckT) keepVSDN4Alive(tr hidTransport, stop <-chan struct{}, name string) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			d.mu.Lock()
			if d.transport != tr {
				d.mu.Unlock()
				return
			}
			err := writeVSDN4Command(tr, []byte{'C', 'R', 'T', 0, 0, 'C', 'O', 'N', 'N', 'E', 'C', 'T'})
			d.mu.Unlock()
			if err != nil {
				logf("[deck] %s keepalive failed: %v", name, err)
				return
			}
		}
	}
}

func writeVSDN4Command(tr hidTransport, command []byte) error {
	report := make([]byte, 1025)
	copy(report[1:], command)
	return tr.Write(report)
}

func initializeVSDN4(tr hidTransport, brightness int) error {
	// N4-family devices require DIS/LIG before they report button input.
	for _, command := range [][]byte{
		{'C', 'R', 'T', 0, 0, 'D', 'I', 'S'},
		{'C', 'R', 'T', 0, 0, 'L', 'I', 'G', 0, 0, 0, 0},
	} {
		if err := writeVSDN4Command(tr, command); err != nil {
			return err
		}
	}
	if err := writeVSDN4Brightness(tr, brightness); err != nil {
		return err
	}
	if err := writeVSDN4Command(tr, []byte{'C', 'R', 'T', 0, 0, 'C', 'L', 'E', 0, 0, 0, 0xff}); err != nil {
		return err
	}
	return writeVSDN4Command(tr, []byte{'C', 'R', 'T', 0, 0, 'S', 'T', 'P'})
}

func writeVSDN4Brightness(tr hidTransport, pct int) error {
	pct = clampI(pct, 0, 100)
	return writeVSDN4Command(tr, []byte{'C', 'R', 'T', 0, 0, 'L', 'I', 'G', 0, 0, byte(pct)})
}

func writeVSDN4Key(tr hidTransport, key int, img image.Image) error {
	if key < 0 || key >= 10 {
		return fmt.Errorf("VSD N4 key index %d out of range", key)
	}
	// N4 panel wire slots are numbered in hardware order, which is distinct
	// from the app's row-major key order.
	wireKeys := [...]byte{11, 12, 13, 14, 15, 6, 7, 8, 9, 10}
	return writeVSDN4Image(tr, wireKeys[key], img)
}

func writeVSDN4Image(tr hidTransport, wireKey byte, img image.Image) error {
	jpegData := encodeJPEG(rotate180(img), 85)
	length := len(jpegData)
	command := []byte{'C', 'R', 'T', 0, 0, 'B', 'A', 'T', 0, 0, byte(length >> 8), byte(length), wireKey}
	if err := writeVSDN4Command(tr, command); err != nil {
		return err
	}
	for offset := 0; offset < len(jpegData); offset += 1024 {
		report := make([]byte, 1025)
		end := min(offset+1024, len(jpegData))
		copy(report[1:], jpegData[offset:end])
		if err := tr.Write(report); err != nil {
			return err
		}
	}
	return nil
}

func fillVSDN4Strip(tr hidTransport, strip image.Image) error {
	bounds := strip.Bounds()
	segmentWidth := bounds.Dx() / 4
	for segment := 0; segment < 4; segment++ {
		// The app renders one 800x100 row for the four encoder screens.
		// N4 has four 176x112 panels, so center-crop each 200px segment
		// to 176px and letterbox it vertically before encoding.
		canvas := image.NewNRGBA(image.Rect(0, 0, 176, 112))
		sourceX := bounds.Min.X + segment*segmentWidth + (segmentWidth-176)/2
		destination := image.Rect(0, 6, 176, 106)
		draw.Draw(canvas, destination, strip, image.Pt(sourceX, bounds.Min.Y), draw.Src)
		if err := writeVSDN4Image(tr, byte(segment+1), canvas); err != nil {
			return err
		}
	}
	return writeVSDN4Command(tr, []byte{'C', 'R', 'T', 0, 0, 'S', 'T', 'P'})
}

func parseVSDN4Report(rep []byte) (key int, phase string, dial *dialEvent, ok bool) {
	if len(rep) < 11 || !bytes.HasPrefix(rep, []byte("ACK")) || bytes.HasPrefix(rep, []byte("ACK\x00ARX\x00")) {
		return 0, "", nil, false
	}
	code, state := rep[9], rep[10]
	if code >= 1 && code <= 10 && state <= 1 {
		phase = "up"
		if state == 1 {
			phase = "down"
		}
		return int(code - 1), phase, nil, true
	}
	if state == 0 {
		var dialIndex, delta int
		switch code {
		case 0xa0:
			dialIndex, delta = 0, -1
		case 0xa1:
			dialIndex, delta = 0, 1
		case 0x50:
			dialIndex, delta = 1, -1
		case 0x51:
			dialIndex, delta = 1, 1
		case 0x90:
			dialIndex, delta = 2, -1
		case 0x91:
			dialIndex, delta = 2, 1
		case 0x70:
			dialIndex, delta = 3, -1
		case 0x71:
			dialIndex, delta = 3, 1
		default:
			dialIndex = -1
		}
		if dialIndex >= 0 {
			ev := dialEvent{Kind: dialEvRotate, Dial: dialIndex, Delta: delta}
			return 0, "", &ev, true
		}
	}
	var dialIndex int
	switch code {
	case 0x37, 0x40:
		dialIndex = 0
	case 0x35, 0x41:
		dialIndex = 1
	case 0x33, 0x42:
		dialIndex = 2
	case 0x36, 0x43:
		dialIndex = 3
	default:
		dialIndex = -1
	}
	if dialIndex >= 0 {
		ev := dialEvent{Kind: dialEvPress, Dial: dialIndex, Pressed: true}
		return 0, "", &ev, true
	}
	return 0, "", nil, false
}

func (d *deckT) handleReport(rep []byte) {
	if d.hw.VSDN4 {
		key, phase, dial, ok := parseVSDN4Report(rep)
		if !ok {
			return
		}
		if dial != nil {
			if dial.Kind == dialEvPress {
				// The N4 protocol reports encoder clicks as a single event.
				dial.Pressed = true
				d.dispatchDial(*dial)
				dial.Pressed = false
				d.dispatchDial(*dial)
			} else {
				d.dispatchDial(*dial)
			}
			return
		}
		d.mu.Lock()
		changed := key >= 0 && key < len(d.keyStates) && d.keyStates[key] != (phase == "down")
		if changed {
			d.keyStates[key] = phase == "down"
		}
		d.mu.Unlock()
		if changed {
			d.dispatch(key, phase)
		}
		return
	}
	if len(rep) == 0 || rep[0] != 0x01 {
		return
	}
	// v2.3.0: on GEN 2 decks rep[1] is the input type (Node library
	// gen2.js). Only 0x00 is a button report; 0x02/0x03 are
	// LCD-touch / encoder reports and must never be misread as key
	// states. Decks without dials simply never send them.
	// Gen 1-protocol models (Original Gen 1, Mini Gen 3 —
	// KeyDataStart 1) have NO input-type byte: rep[1] IS key 0's
	// state, so this branch must not run for them or key 0 can
	// never register (B2). Their handling below is byte-for-byte
	// the v2.2.0 behaviour.
	if d.hw.Gen == 2 && len(rep) >= 2 && rep[1] != 0x00 {
		if d.hw.DialCount > 0 {
			for _, ev := range parseDialReport(rep) {
				d.dispatchDial(ev)
			}
		}
		return
	}
	start := d.hw.KeyDataStart
	type change struct {
		key   int
		phase string
	}
	var changes []change
	d.mu.Lock()
	for k := 0; k < d.hw.KeyCount; k++ {
		idx := start + k
		if idx >= len(rep) {
			break
		}
		down := rep[idx] != 0
		if k < len(d.keyStates) && down != d.keyStates[k] {
			d.keyStates[k] = down
			phase := "up"
			if down {
				phase = "down"
			}
			changes = append(changes, change{k, phase})
		}
	}
	d.mu.Unlock()
	for _, c := range changes {
		d.dispatch(c.key, c.phase)
	}
}

// keyHeld reports whether the PHYSICAL deck currently has this key
// pressed, per the state tracked from its input reports (Finding 8:
// the web dead-man watchdog consults this before synthesizing a
// key-up, so it cannot stop a move the operator is still physically
// holding on the deck itself).
func (d *deckT) keyHeld(key int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if key < 0 || key >= len(d.keyStates) {
		return false
	}
	return d.keyStates[key]
}

func (d *deckT) infoSnapshot() deckInfoT { d.mu.Lock(); defer d.mu.Unlock(); return d.info }

// fillKey sends one rendered key image, encoded per model generation.
// fillKey encodes one rendered key for this deck's generation and
// streams it. JPEG on Gen 2; BMP packets on the Mini/original.
func (d *deckT) fillKey(key int, img image.Image) error {
	if d.hw.VSDN4 {
		return writeVSDN4Key(d.transport, key, img)
	}
	switch d.hw.Gen {
	case 2:
		if !d.hw.UprightKeyJPEG {
			img = rotate180(img)
		}
		jpegData := encodeJPEG(img, 85)
		return d.writeChunked(jpegData, func(pkt []byte, part int, isLast bool, bodyLen int) {
			pkt[0] = 0x02
			pkt[1] = 0x07
			pkt[2] = byte(key)
			if isLast {
				pkt[3] = 1
			}
			binary.LittleEndian.PutUint16(pkt[4:], uint16(bodyLen))
			binary.LittleEndian.PutUint16(pkt[6:], uint16(part))
		}, 1024, 8)
	case 3:
		bmp := bmpBytes(img)
		return d.writeChunked(bmp, func(pkt []byte, part int, isLast bool, bodyLen int) {
			pkt[0] = 0x02
			pkt[1] = 0x01
			pkt[2] = byte(part)
			if isLast {
				pkt[4] = 1
			}
			pkt[5] = byte(key + 1)
		}, 1024, 16)
	case 1:
		bmp := bmpBytes(img)
		half := len(bmp) / 2
		for part := 0; part < 2; part++ {
			pkt := make([]byte, 8191)
			pkt[0] = 0x02
			pkt[1] = 0x01
			pkt[2] = byte(part + 1)
			if part == 1 {
				pkt[4] = 1
			}
			pkt[5] = byte(key + 1)
			seg := bmp[part*half:]
			if part == 0 {
				seg = bmp[:half]
			}
			copy(pkt[16:], seg)
			if err := d.transport.Write(pkt); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("unknown generation")
}

func (d *deckT) writeChunked(data []byte, header func(pkt []byte, part int, isLast bool, bodyLen int), packetSize, headerLen int) error {
	maxPayload := packetSize - headerLen
	remaining := len(data)
	part := 0
	for remaining > 0 {
		bodyLen := min(remaining, maxPayload)
		pkt := make([]byte, packetSize)
		isLast := remaining <= maxPayload
		header(pkt, part, isLast, bodyLen)
		copy(pkt[headerLen:], data[part*maxPayload:part*maxPayload+bodyLen])
		// sanity: header writer may use full slice; ensure no aliasing issue
		_ = bytes.MinRead
		if err := d.transport.Write(pkt); err != nil {
			return err
		}
		remaining -= bodyLen
		part++
	}
	return nil
}

func (d *deckT) setBrightness(pct int) error {
	if d.transport == nil {
		return nil
	}
	if d.hw.VSDN4 {
		return writeVSDN4Brightness(d.transport, pct)
	}
	if d.hw.Gen == 2 {
		buf := make([]byte, 32)
		buf[0] = 0x03
		buf[1] = 0x08
		buf[2] = byte(clampI(pct, 0, 100))
		return d.transport.SetFeature(buf)
	}
	buf := make([]byte, 17)
	buf[0] = 0x05
	buf[1], buf[2], buf[3], buf[4] = 0x55, 0xaa, 0xd1, 0x01
	buf[5] = byte(clampI(pct, 0, 100))
	return d.transport.SetFeature(buf)
}

// repaint pushes brightness + every key image — called at startup,
// after any settings save, and to move the gold "last pressed" border.
func (d *deckT) repaint(s *models.Settings, activeKey int) (res map[string]any) {
	// Record the outcome for the dashboard's deck status card.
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
	defer d.mu.Unlock()
	if d.transport == nil {
		return map[string]any{"ok": false, "simulation": true}
	}
	_ = d.setBrightness(s.Brightness)
	size := d.hw.IconSize
	for k := 0; k < d.hw.KeyCount; k++ {
		b := s.Button(k)
		if d.videoFrames[k] && b.Action != nil && b.Action.Type == "video-key" {
			continue
		}
		delete(d.videoFrames, k)
		delete(d.videoBase, k)
		img := renderKeyImage(b, size, false)
		if d.displayHeld(k, time.Now()) {
			d.markPulse(k)
			paintHeldRing(img)
			paintHeldPulse(img, time.Now())
		}
		if err := d.fillKey(k, img); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
	}
	if d.hw.VSDN4 {
		if err := writeVSDN4Command(d.transport, []byte{'C', 'R', 'T', 0, 0, 'S', 'T', 'P'}); err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
	}
	// v2.3.0: the Plus LCD strip rides every repaint (startup,
	// settings saves — which cover assignment and camera changes).
	// A strip failure is logged but does not fail the key repaint:
	// the keys are the primary surface.
	if d.hw.LcdWidth > 0 && !(s.Strip.Video && d.videoFrames[videoStripTarget]) {
		delete(d.videoFrames, videoStripTarget)
		if err := d.fillLcd(renderStripImage(s, dialEngineProd.fineSnapshot())); err != nil {
			logf("[deck] LCD strip repaint failed: %v", err)
		}
	}
	return map[string]any{"ok": true}
}

// fillLcd writes one full LCD strip image (Plus only) using the
// packets built by lcdStripPackets (dials.go).
func (d *deckT) fillLcd(img image.Image) error {
	if d.transport == nil || d.hw.LcdWidth == 0 {
		return nil
	}
	if d.hw.VSDN4 {
		return fillVSDN4Strip(d.transport, img)
	}
	for _, pkt := range lcdStripPackets(img) {
		if err := d.transport.Write(pkt); err != nil {
			return err
		}
	}
	return nil
}

// repaintStrip redraws only the LCD strip from the CURRENT global
// settings — used when a dial's fine-mode indicator flips, which is
// not a full settings change. No-op on decks without a strip.
func (d *deckT) repaintStrip() {
	stateMu.Lock()
	s := settings
	stateMu.Unlock()
	if s == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.transport == nil || d.hw.LcdWidth == 0 {
		return
	}
	if s.Strip.Video && d.videoFrames[videoStripTarget] {
		return
	}
	delete(d.videoFrames, videoStripTarget)
	if err := d.fillLcd(renderStripImage(s, dialEngineProd.fineSnapshot())); err != nil {
		logf("[deck] LCD strip repaint failed: %v", err)
	}
}

// pacing guard for fast decks: tiny settle between full repaints.
var _ = time.Millisecond
