// atemusb.go — ATEM switcher control over USB (v2.2.0, EXPERIMENTAL).
//
// The ATEM Mini family also accepts control over its USB-C cable:
// the same command records ("atoms": CPgI, CPvI, DCut, DAut, _pin,
// PrgI, …) that atem.go frames into UDP packets travel over a pair
// of USB bulk endpoints inside a small tunnel protocol — the
// "8.6+" USB generation, which is how Blackmagic's own ATEM
// Software Control drives a Mini over one cable while the same
// cable carries the webcam feed.
//
// This file is the transport adapter: it implements the SAME
// atemTransport contract as the UDP transport, so the session
// layer in atem.go (handshake, ACK discipline, command sends, the
// state pump, tally) is shared unchanged — nothing about the
// protocol logic is forked. The adapter translates between the two
// framings:
//
//   - session → USB: the session's NewSession hello becomes the
//     USB init packet; its command packets are unwrapped to their
//     bare atom records and re-framed as a USB data announce plus
//     the atoms blob; its ACK/keepalive packets become zero-length
//     OUT transfers (the USB link's documented idle keepalive).
//   - USB → session: the switcher's init-ack and data chunks are
//     re-wrapped as ordinary ATEM packets (with a fixed synthetic
//     session ID — the USB link has no session IDs of its own) so
//     parseAtemPacket and the state code consume them untouched.
//
// Wire facts, with sources (checked 2026-12-05):
//
//   - Blackmagic USB vendor ID 0x1EDB, and the ATEM product IDs in
//     atemUSBProductIDs below: the open-source Rust workspace
//     embassy-bmd-atem / embassy-bmd-atem-std (docs.rs,
//     embassy_bmd_atem_std::USB_VID_BLACKMAGIC and ::KNOWN_PIDS).
//   - The control interface is vendor-specific with a bulk endpoint
//     pair — OUT 0x02 / IN 0x82 on stock ATEM Minis, otherwise
//     discovered from the interface descriptors (same source).
//   - Tunnel framing (embassy_bmd_atem::usb::protocol, whose notes
//     cite the OpenSwitcher documentation and pyatem,
//     git.sr.ht/~martijnbraam/pyatem, as ground truth): every frame
//     starts with a 4-byte header. Host → device: 00 <type> 00 01.
//     Device → host: <type> 00 01 00. Types: 0x01 init (host →
//     device, body 00 01 10 92), 0x02 init-ack (device → host, no
//     body), 0x03 flow control (RX-buffer usage in 1024-byte
//     blocks), 0x04 data announce (an atoms blob of the announced
//     length follows in subsequent bulk transfers), 0x05 a
//     host keepalive variant of unknown purpose (tolerated; the
//     device answers 0x06). Host → device flow/data headers are 12
//     bytes: header + 8-byte body with the u16 value BIG-endian at
//     the body END (pyatem's send_packet behaviour). Device → host
//     0x04/0x03 frames also use the full 12-byte header, with the
//     atoms length LITTLE-endian u16 at offset 4 for 0x04 and the
//     block count BIG-endian u16 at offset 4 for 0x03 (pyatem's
//     shipped parser; a zero LE length falls back to the BE-at-end
//     reading, mirroring the Rust parser's tolerance).
//   - Atom records may straddle USB chunk boundaries — the initial
//     state dump is one continuous atom stream — so the adapter
//     only hands the session COMPLETE records, carrying a partial
//     tail until the next chunk completes it (same rule as the
//     Rust StreamParser).
//   - Windows: the control interface must be bound to WinUSB
//     (e.g. via Zadig) before any program can claim it, and only
//     one process may claim it at a time — see atemusb_windows.go
//     for the distinct errors those cases produce.
//
// What is NOT yet proven: this transport has never run against real
// hardware from this app (Vaughn's ATEM is at the Kingdom Hall).
// The framing above follows the cited open-source implementations
// exactly, but until a hall test passes, USB stays labelled
// EXPERIMENTAL in the UI and the release notes, and Ethernet stays
// the recommended transport.
package services

import (
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// ---------- documented USB identity (sources in the file header) ----------

const atemUSBVendorID = 0x1EDB // Blackmagic Design

// atemUSBProductIDs are the known ATEM switcher USB product IDs:
// 0xBE49 ATEM Mini, 0xBE55 Mini Pro, 0xBE56 Mini Pro ISO,
// 0xBE7C Mini Extreme, 0xBE83 Mini Extreme ISO, 0xBE9E Television
// Studio HD8 ISO (embassy_bmd_atem_std::KNOWN_PIDS).
var atemUSBProductIDs = map[uint16]string{
	0xBE49: "ATEM Mini",
	0xBE55: "ATEM Mini Pro",
	0xBE56: "ATEM Mini Pro ISO",
	0xBE7C: "ATEM Mini Extreme",
	0xBE83: "ATEM Mini Extreme ISO",
	0xBE9E: "ATEM Television Studio HD8 ISO",
}

// atemUSBNameForPID names a product ID, for messages and logs.
func atemUSBNameForPID(pid uint16) string {
	if name, ok := atemUSBProductIDs[pid]; ok {
		return name
	}
	return fmt.Sprintf("ATEM (USB product 0x%04X)", pid)
}

// ---------- tunnel framing (pure functions — pinned by tests) ----------

const (
	atemUSBPktInit     = 0x01
	atemUSBPktInitAck  = 0x02
	atemUSBPktFlow     = 0x03
	atemUSBPktData     = 0x04
	atemUSBPktHostMisc = 0x05 // keepalive variant, purpose unknown (tolerated)

	atemUSBHeaderLen     = 4
	atemUSBHostPacketLen = 12 // header + 8-byte body (flow/data, host → device)

	// atemUSBMaxAtomsLen caps one announced atoms chunk. The full
	// initial state dump of a big switcher is a few tens of KB;
	// 1 MiB is generous headroom, and anything larger means the
	// stream has desynchronised — the parser resyncs rather than
	// buffering without bound.
	atemUSBMaxAtomsLen = 1 << 20
)

// atemUSBInitPayload is the init packet's body. Its meaning is
// undocumented (OpenSwitcher notes it as unknown); the value is
// what pyatem and embassy-bmd-atem both send.
var atemUSBInitPayload = []byte{0x00, 0x01, 0x10, 0x92}

// buildAtemUSBInit returns the complete init packet, sent as one
// bulk OUT transfer: header 00 01 00 01 + the 4-byte init payload.
func buildAtemUSBInit() []byte {
	out := make([]byte, atemUSBHeaderLen+len(atemUSBInitPayload))
	out[1] = atemUSBPktInit
	out[3] = 0x01
	copy(out[atemUSBHeaderLen:], atemUSBInitPayload)
	return out
}

// buildAtemUSBDataAnnounce returns the host → device 0x04 packet:
// header 00 04 00 01 + an 8-byte body whose LAST two bytes are the
// atoms length, big-endian (pyatem send_packet behaviour). The
// atoms blob itself follows as the next bulk OUT transfer. The
// length field is a uint16: a longer blob is an error, never a
// silent truncation into a wrong announced length.
func buildAtemUSBDataAnnounce(atomsLen int) ([]byte, error) {
	if atomsLen < 0 || atomsLen > 0xFFFF {
		return nil, fmt.Errorf("atem usb: atoms length %d does not fit the announce field (max %d)", atomsLen, 0xFFFF)
	}
	out := make([]byte, atemUSBHostPacketLen)
	out[1] = atemUSBPktData
	out[3] = 0x01
	binary.BigEndian.PutUint16(out[atemUSBHostPacketLen-2:], uint16(atomsLen))
	return out, nil
}

// buildAtemUSBFlow returns the host → device 0x03 packet announcing
// our receive-buffer usage in 1024-byte blocks, big-endian at the
// body end (pyatem: write(0x03, struct.pack('>6xH', blocks))).
func buildAtemUSBFlow(blocks uint16) []byte {
	out := make([]byte, atemUSBHostPacketLen)
	out[1] = atemUSBPktFlow
	out[3] = 0x01
	binary.BigEndian.PutUint16(out[atemUSBHostPacketLen-2:], blocks)
	return out
}

// ---------- device → host stream parser ----------

// atemUSBFrame is one parsed device → host tunnel frame. For Data
// frames, Atoms holds the complete chunk the announce promised.
type atemUSBFrame struct {
	Type   byte
	Blocks uint16 // Flow frames only
	Atoms  []byte // Data frames only
}

// atemUSBStreamParser reassembles the device → host bulk stream:
// frames and announced atoms blobs may be split across transfers
// at any byte boundary, and several frames may share one transfer.
// Feed every transfer to push(); it returns the frames completed
// by those bytes. Malformed headers are skipped one byte at a time
// (resync) — the reference parsers do the same, because real
// captures contain the odd corrupt frame.
type atemUSBStreamParser struct {
	buf        []byte // unconsumed stream bytes
	dataRemain int    // atoms bytes still owed by an announced chunk
	data       []byte // atoms collected for the in-flight chunk
}

func (p *atemUSBStreamParser) push(b []byte) []atemUSBFrame {
	var frames []atemUSBFrame
	for len(b) > 0 {
		if p.dataRemain > 0 {
			take := len(b)
			if take > p.dataRemain {
				take = p.dataRemain
			}
			p.data = append(p.data, b[:take]...)
			p.dataRemain -= take
			b = b[take:]
			if p.dataRemain == 0 {
				frames = append(frames, atemUSBFrame{Type: atemUSBPktData, Atoms: p.data})
				p.data = nil
			}
			continue
		}
		p.buf = append(p.buf, b...)
		b = nil
		for {
			f, consumed, ok := p.parseOne()
			if !ok {
				break
			}
			p.buf = p.buf[consumed:]
			if f != nil {
				if f.Type == atemUSBPktData {
					// The announce itself carries no atoms; the
					// blob follows in the stream. parseOne set
					// dataRemain — loop back to the transfer-fed
					// path by re-entering with the leftover bytes.
					leftover := p.buf
					p.buf = nil
					if len(leftover) > 0 {
						frames = append(frames, p.push(leftover)...)
					}
					break
				}
				frames = append(frames, *f)
			}
		}
	}
	return frames
}

// parseOne tries to read one frame header from p.buf. ok=false
// means "need more bytes". A returned frame with Type Data means
// an announce was read and dataRemain now counts the owed atoms.
func (p *atemUSBStreamParser) parseOne() (*atemUSBFrame, int, bool) {
	if len(p.buf) < atemUSBHeaderLen {
		return nil, 0, false
	}
	// Device → host header is <type> 00 01 00. Anything else is a
	// desynchronised stream: drop one byte and retry (resync).
	if p.buf[1] != 0x00 || p.buf[2] != 0x01 || p.buf[3] != 0x00 {
		return nil, 1, true
	}
	switch p.buf[0] {
	case atemUSBPktInitAck:
		return &atemUSBFrame{Type: atemUSBPktInitAck}, atemUSBHeaderLen, true
	case atemUSBPktFlow:
		if len(p.buf) < atemUSBHostPacketLen {
			return nil, 0, false
		}
		return &atemUSBFrame{Type: atemUSBPktFlow, Blocks: binary.BigEndian.Uint16(p.buf[4:6])}, atemUSBHostPacketLen, true
	case atemUSBPktData:
		if len(p.buf) < atemUSBHostPacketLen {
			return nil, 0, false
		}
		// Atoms length: little-endian u16 at offset 4 (pyatem's
		// parser). A zero there falls back to the big-endian
		// at-end reading, mirroring the Rust parser's tolerance.
		n := int(binary.LittleEndian.Uint16(p.buf[4:6]))
		if n == 0 {
			n = int(binary.BigEndian.Uint16(p.buf[atemUSBHostPacketLen-2:]))
		}
		if n == 0 || n > atemUSBMaxAtomsLen {
			// A corrupt announce: drop the header and resync
			// rather than waiting for atoms that will not come.
			return nil, atemUSBHostPacketLen, true
		}
		p.dataRemain = n
		p.data = nil
		return &atemUSBFrame{Type: atemUSBPktData}, atemUSBHostPacketLen, true
	default:
		// 0x05/0x06 and anything else observed on the wire:
		// tolerated, header only, no body we know of.
		if p.buf[0] > 0x06 {
			return nil, 1, true // implausible type byte — resync
		}
		return &atemUSBFrame{Type: p.buf[0]}, atemUSBHeaderLen, true
	}
}

// extractCompleteAtoms splits b at the last COMPLETE atom record
// boundary: records are u16 length (≥ 8, including the 8-byte
// record header) + name + payload, the same shape atem.go's codec
// reads. Returns (complete, rest). A corrupt record length drops
// the whole buffer (complete=nil, rest=nil) — resync, mirroring
// the Rust parser dropping its stream buffer on corruption.
func extractCompleteAtoms(b []byte) (complete, rest []byte) {
	off := 0
	for off+8 <= len(b) {
		recLen := int(binary.BigEndian.Uint16(b[off : off+2]))
		if recLen < 8 {
			return nil, nil
		}
		if off+recLen > len(b) {
			break
		}
		off += recLen
	}
	return b[:off], b[off:]
}

// ---------- the bulk link (platform layer) ----------

// atemUSBBulkLink is the raw endpoint pair. One implementation per
// platform: atemusb_windows.go (SetupAPI + WinUSB) and
// atemusb_other.go (a stub that always reports the platform error,
// so non-Windows builds exercise the selection/error paths without
// pretending to speak USB).
type atemUSBBulkLink interface {
	// WriteTransfer sends one bulk OUT transfer. An empty slice is
	// a zero-length packet — the tunnel's idle keepalive.
	WriteTransfer([]byte) error
	// ReadTransfer returns the bytes of one bulk IN transfer,
	// blocking until one arrives or the link fails/closes.
	ReadTransfer() ([]byte, error)
	Close() error
}

// atemUSBDeviceInfo is what enumeration found, for messages/logs.
type atemUSBDeviceInfo struct {
	ProductID uint16
	Name      string
}

// ---------- the transport adapter ----------

// atemUSBSyntheticSessionID is stamped into every packet the
// adapter synthesizes for the session layer. The USB link has no
// session IDs; the session code only needs a value that stays
// constant for the life of one connection (it watches for the
// switcher changing it, which on USB cannot happen).
const atemUSBSyntheticSessionID = 0x0001

type usbAtemTransport struct {
	link atemUSBBulkLink
	info atemUSBDeviceInfo

	writeMu sync.Mutex // bulk OUT is one transfer at a time
	packets chan []byte
	done    chan struct{}
	once    sync.Once

	// Read-pump-only state (single goroutine — no lock needed).
	parser   atemUSBStreamParser
	atomBuf  []byte // atoms carried across chunks (partial records)
	localSeq uint16 // synthesized packets' outgoing ID counter
}

// dialAtemUSB opens the ATEM's USB control interface and returns it
// dressed as an atemTransport. All the platform work (finding the
// device, the WinUSB driver checks, claiming the interface) lives
// in dialAtemUSBBulkLink; its errors are already the plain-language
// ones the Dashboard and the connection test should show.
func dialAtemUSB() (atemTransport, error) {
	link, info, err := dialAtemUSBBulkLink()
	if err != nil {
		return nil, err
	}
	t := &usbAtemTransport{
		link:    link,
		info:    info,
		packets: make(chan []byte, 16),
		done:    make(chan struct{}),
	}
	go t.readPump()
	return t, nil
}

// synthPacket wraps atoms in the 12-byte ATEM packet header the
// session layer parses, stamped with the synthetic session ID.
func (t *usbAtemTransport) synthPacket(atoms []byte, ackRequest bool) []byte {
	t.localSeq++
	flags := 0
	if ackRequest {
		flags = atemFlagAckRequest
	}
	total := atemHeaderLen + len(atoms)
	out := make([]byte, total)
	binary.BigEndian.PutUint16(out[0:2], uint16(flags<<11|total))
	binary.BigEndian.PutUint16(out[2:4], atemUSBSyntheticSessionID)
	binary.BigEndian.PutUint16(out[8:10], t.localSeq)
	copy(out[atemHeaderLen:], atoms)
	return out
}

// readPump moves bulk IN transfers through the stream parser and
// republishes what the session layer understands: the init-ack
// becomes the session-answer packet, and each completed run of
// whole atom records becomes one data packet.
func (t *usbAtemTransport) readPump() {
	defer close(t.packets)
	for {
		transfer, err := t.link.ReadTransfer()
		if err != nil {
			return // link closed or failed — Receive reports it
		}
		for _, f := range t.parser.push(transfer) {
			switch f.Type {
			case atemUSBPktInitAck:
				t.deliver(t.synthPacket(nil, false))
			case atemUSBPktFlow:
				// The switcher reports its receive-buffer usage;
				// answer with ours (idle: zero blocks used) so its
				// flow-control window stays open. Best effort —
				// a failed write surfaces on the next Send anyway.
				_ = t.writeRaw(buildAtemUSBFlow(0))
			case atemUSBPktData:
				if complete := t.absorbAtoms(f.Atoms); len(complete) > 0 {
					t.deliver(t.synthPacket(complete, true))
				}
			default:
				// 0x05/0x06 and other tolerated frames: no action.
			}
		}
	}
}

// absorbAtoms folds one data chunk's atoms into the carried
// partial-record buffer and returns the records now complete.
// The pending buffer is capped at atemUSBMaxAtomsLen: a
// desynchronised stream whose record headers keep claiming more
// bytes than ever arrive would otherwise grow it forever, so when
// appending would exceed the cap the buffer is DROPPED (resync) —
// the same remedy extractCompleteAtoms applies to a corrupt
// record length (recLen < 8 drops the whole buffer).
func (t *usbAtemTransport) absorbAtoms(atoms []byte) []byte {
	if len(t.atomBuf)+len(atoms) > atemUSBMaxAtomsLen {
		t.atomBuf = nil
		return nil
	}
	t.atomBuf = append(t.atomBuf, atoms...)
	complete, rest := extractCompleteAtoms(t.atomBuf)
	t.atomBuf = append([]byte(nil), rest...)
	return complete
}

func (t *usbAtemTransport) deliver(pkt []byte) {
	select {
	case t.packets <- pkt:
	case <-t.done:
	}
}

func (t *usbAtemTransport) writeRaw(b []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	return t.link.WriteTransfer(b)
}

// Send translates one session packet into USB transfers (see the
// file header for the mapping). The session's 12-byte header never
// reaches the wire: USB carries bare atoms.
func (t *usbAtemTransport) Send(pkt []byte) error {
	if len(pkt) < atemHeaderLen {
		return fmt.Errorf("atem usb: packet too short (%d bytes)", len(pkt))
	}
	flags := int(binary.BigEndian.Uint16(pkt[0:2]) >> 11)
	switch {
	case flags&atemFlagNewSession != 0:
		// The session hello → the USB init packet.
		if err := t.writeRaw(buildAtemUSBInit()); err != nil {
			return fmt.Errorf("atem usb: sending init: %w", err)
		}
		return nil
	case flags&atemFlagIsAck != 0:
		// USB has no packet ACKs. The session's ACK/keepalive
		// rhythm becomes the documented idle keepalive instead:
		// a zero-length OUT transfer.
		if err := t.writeRaw(nil); err != nil {
			return fmt.Errorf("atem usb: sending keepalive: %w", err)
		}
		return nil
	default:
		atoms := pkt[atemHeaderLen:]
		if len(atoms) == 0 {
			return nil
		}
		ann, err := buildAtemUSBDataAnnounce(len(atoms))
		if err != nil {
			return err
		}
		if err := t.writeRaw(ann); err != nil {
			return fmt.Errorf("atem usb: sending data announce: %w", err)
		}
		if err := t.writeRaw(atoms); err != nil {
			return fmt.Errorf("atem usb: sending atoms: %w", err)
		}
		return nil
	}
}

// Receive returns the next synthesized packet, honouring the same
// errAtemTimeout contract as the UDP transport (the session code
// polls with short deadlines and treats a timeout as "nothing yet").
func (t *usbAtemTransport) Receive() ([]byte, error) {
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case pkt, ok := <-t.packets:
		if !ok {
			return nil, fmt.Errorf("atem usb: the USB link closed (was the ATEM unplugged or turned off?)")
		}
		return pkt, nil
	case <-timer.C:
		return nil, errAtemTimeout
	}
}

func (t *usbAtemTransport) Close() error {
	var err error
	t.once.Do(func() {
		close(t.done)
		err = t.link.Close()
	})
	return err
}

// ---------- transport factory ----------

// dialAtemTransport is THE way to open a switcher connection: the
// session manager and the connection test both come through here,
// so the transport choice lives in exactly one place. Ethernet
// goes through atemDial (unchanged — tests still override it);
// USB goes to the platform USB dial.
// atemUSBDial is the USB dial seam (tests count/override it to
// prove who does — and does not — claim the device).
var atemUSBDial = dialAtemUSB

func dialAtemTransport(sw models.Switcher) (atemTransport, error) {
	if strings.TrimSpace(strings.ToLower(sw.Transport)) == "usb" {
		return atemUSBDial()
	}
	return atemDial(atemTargetAddress(sw))
}

// atemProbeSwitcher is atemProbeState's transport-aware twin: a
// one-shot handshake against the configured switcher, whichever
// wire it uses. (atemProbeState stays for the network scanner,
// which by definition only probes Ethernet addresses.)
func atemProbeSwitcher(sw models.Switcher, collectFor time.Duration) (atemState, error) {
	tr, err := dialAtemTransport(sw)
	if err != nil {
		return atemState{}, err
	}
	sess := newAtemSession(tr)
	defer sess.close()
	// Hello budget: Ethernet probes keep the scanner-chosen
	// 450 ms, but a USB device can be slower to answer than a
	// network one — give the USB probe the same 2 s the live
	// session handshake allows, so the Test cannot fail a device
	// the manager would connect to fine.
	helloWait := 450 * time.Millisecond
	if models.SwitcherTransportIsUSB(sw) {
		helloWait = 2 * time.Second
	}
	if err := sess.handshakeTimed(helloWait, collectFor); err != nil {
		return atemState{}, err
	}
	return sess.snapshot(), nil
}
