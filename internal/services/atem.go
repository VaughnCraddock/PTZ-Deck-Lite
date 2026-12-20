// atem.go — Blackmagic ATEM switcher control over Ethernet (v2.1.0).
//
// An ATEM speaks a binary protocol over UDP port 9910. The same
// command records also travel over the ATEM Mini's USB-C cable in a
// tunnel wrapper (see ATEM-DESIGN.md), so this file is built in two
// layers on purpose:
//
//   - the COMMAND layer (atemCommand values, the state they build,
//     and what Program/Preview/CUT/AUTO mean) knows nothing about
//     wires;
//   - the TRANSPORT layer (atemTransport) moves packets. Ethernet
//     (UDP) shipped in v2.1.0; the USB transport (v2.2.0,
//     experimental — atemusb.go) dropped in behind this same
//     contract without touching the command layer, the button
//     actions, or the tally code, exactly as designed.
//
// Wire format (reverse-engineered, stable across the ATEM line —
// this matches the open-source atem-connection / libatem shape):
//
//	Packet = 12-byte header + a run of command records.
//	Header: u16 flags<<11 | totalLength, u16 sessionID,
//	        u16 ackID, u16 unused, u16 localPacketID, u16 unused.
//	Flags:  0x01 AckRequest, 0x02 NewSession, 0x04 IsAck,
//	        0x08 Retry, 0x10 Resend.
//	Record: u16 totalLength (incl. 8-byte record header), u16 zero,
//	        4-byte command name, payload.
//
// Connecting: the client sends a NewSession "hello" (payload = one
// 0x01 byte followed by zeros); the switcher answers with its
// session ID; the client ACKs packet 0; the switcher then dumps its
// whole state as command records (product name "_pin", input names
// "InPr", program "PrgI", preview "PrvI", …) and keeps the client
// posted as things change. Every packet with AckRequest set must be
// answered with an IsAck packet naming the newest received packet
// ID, or the switcher drops the session.
package services

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// ---------- packet codec (pure functions — pinned by tests) ----------

const (
	atemFlagAckRequest = 0x01
	atemFlagNewSession = 0x02
	atemFlagIsAck      = 0x04
	atemFlagRetry      = 0x08
	atemFlagResend     = 0x10

	atemHeaderLen   = 12
	atemDefaultPort = 9910
)

type atemPacket struct {
	Flags     int
	SessionID uint16
	AckID     uint16
	LocalID   uint16
	Commands  []atemCommand
	Raw       []byte
}

type atemCommand struct {
	Name    string
	Payload []byte
}

func buildAtemPacket(flags int, sessionID, ackID, localID uint16, cmds []atemCommand) []byte {
	payloadLen := 0
	for _, c := range cmds {
		payloadLen += 8 + len(c.Payload)
	}
	total := atemHeaderLen + payloadLen
	out := make([]byte, total)
	binary.BigEndian.PutUint16(out[0:2], uint16(flags<<11|total))
	binary.BigEndian.PutUint16(out[2:4], sessionID)
	binary.BigEndian.PutUint16(out[4:6], ackID)
	// out[6:8] unused (remote packet ID in some docs — always 0 here)
	binary.BigEndian.PutUint16(out[8:10], localID)
	// out[10:12] unused
	off := atemHeaderLen
	for _, c := range cmds {
		recLen := 8 + len(c.Payload)
		binary.BigEndian.PutUint16(out[off:off+2], uint16(recLen))
		copy(out[off+4:off+8], c.Name)
		copy(out[off+8:], c.Payload)
		off += recLen
	}
	return out
}

// atemHelloPacket is the NewSession opener. Its 8-byte payload
// (0x01 then zeros) is the session-initiation body every ATEM
// expects; the packet is 20 bytes and starts 0x10 0x14.
func atemHelloPacket() []byte {
	pkt := buildAtemPacket(atemFlagNewSession, 0, 0, 0, nil)
	// Rebuild with the 8-byte initiation payload appended: the codec
	// above only frames command records, and the hello body is not
	// one, so extend the packet and fix the length field.
	out := make([]byte, 20)
	copy(out, pkt)
	out[12] = 0x01
	binary.BigEndian.PutUint16(out[0:2], uint16(atemFlagNewSession<<11|20))
	return out
}

func parseAtemPacket(raw []byte) (atemPacket, error) {
	var p atemPacket
	if len(raw) < atemHeaderLen {
		return p, fmt.Errorf("packet too short (%d bytes)", len(raw))
	}
	word := binary.BigEndian.Uint16(raw[0:2])
	p.Flags = int(word >> 11)
	total := int(word & 0x07FF)
	if total < atemHeaderLen || total > len(raw) {
		total = len(raw)
	}
	p.SessionID = binary.BigEndian.Uint16(raw[2:4])
	p.AckID = binary.BigEndian.Uint16(raw[4:6])
	p.LocalID = binary.BigEndian.Uint16(raw[8:10])
	p.Raw = raw[:total]
	off := atemHeaderLen
	for off+8 <= total {
		recLen := int(binary.BigEndian.Uint16(raw[off : off+2]))
		if recLen < 8 || off+recLen > total {
			break
		}
		name := string(raw[off+4 : off+8])
		payload := make([]byte, recLen-8)
		copy(payload, raw[off+8:off+recLen])
		p.Commands = append(p.Commands, atemCommand{Name: name, Payload: payload})
		off += recLen
	}
	return p, nil
}

// ---------- command builders (pure — pinned by tests) ----------

func atemCmdSetProgram(input int) atemCommand {
	return atemCommand{Name: "CPgI", Payload: []byte{0, 0, byte(input >> 8), byte(input)}}
}
func atemCmdSetPreview(input int) atemCommand {
	return atemCommand{Name: "CPvI", Payload: []byte{0, 0, byte(input >> 8), byte(input)}}
}
func atemCmdCut() atemCommand  { return atemCommand{Name: "DCut", Payload: []byte{0, 0, 0, 0}} }
func atemCmdAuto() atemCommand { return atemCommand{Name: "DAut", Payload: []byte{0, 0, 0, 0}} }

// ---------- switcher state (built from received commands) ----------

type atemInputInfo struct {
	Source    int    `json:"source"`
	LongName  string `json:"longName"`
	ShortName string `json:"shortName"`
}

type atemState struct {
	Connected   bool
	ProductName string // "_pin" — e.g. "ATEM Mini"
	Version     string // "_ver"
	Program     int    // source on air, 0 = not known yet
	Preview     int
	Inputs      map[int]atemInputInfo
	LastChange  time.Time
}

func newAtemState() atemState {
	return atemState{Inputs: map[int]atemInputInfo{}}
}

func trimAtemString(b []byte) string {
	if i := indexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// apply folds one received command into the state. Returns true when
// something the tally cares about changed (program/preview/product).
func (st *atemState) apply(cmd atemCommand) bool {
	switch cmd.Name {
	case "_pin":
		name := trimAtemString(cmd.Payload)
		if name != "" && name != st.ProductName {
			st.ProductName = name
			return true
		}
	case "_ver":
		if len(cmd.Payload) >= 4 {
			st.Version = fmt.Sprintf("%d.%d", binary.BigEndian.Uint16(cmd.Payload[0:2]), binary.BigEndian.Uint16(cmd.Payload[2:4]))
		}
	case "InPr":
		if len(cmd.Payload) >= 26 {
			src := int(binary.BigEndian.Uint16(cmd.Payload[0:2]))
			st.Inputs[src] = atemInputInfo{
				Source:    src,
				LongName:  trimAtemString(cmd.Payload[2:22]),
				ShortName: trimAtemString(cmd.Payload[22:26]),
			}
		}
	case "PrgI":
		if len(cmd.Payload) >= 4 {
			v := int(binary.BigEndian.Uint16(cmd.Payload[2:4]))
			if v != st.Program {
				st.Program = v
				return true
			}
		}
	case "PrvI":
		if len(cmd.Payload) >= 4 {
			v := int(binary.BigEndian.Uint16(cmd.Payload[2:4]))
			if v != st.Preview {
				st.Preview = v
				return true
			}
		}
	}
	return false
}

// inputName resolves the friendliest name for a source: the name the
// ATEM itself reports, else the standard hall label, else "Input N".
func (st *atemState) inputName(source int) string {
	if info, ok := st.Inputs[source]; ok {
		if info.LongName != "" {
			return info.LongName
		}
		if info.ShortName != "" {
			return info.ShortName
		}
	}
	switch source {
	case 1:
		return "Camera"
	case 2:
		return "Media"
	}
	return fmt.Sprintf("Input %d", source)
}

// ---------- transport layer ----------

// atemTransport moves whole packets. UDP for Ethernet; the USB
// tunnel transport (atemusb.go) implements this same contract by
// translating between ATEM packets and USB tunnel frames.
type atemTransport interface {
	Send([]byte) error
	// Receive returns the next packet, or an error wrapping
	// errAtemTimeout when the deadline passes with nothing read.
	Receive() ([]byte, error)
	Close() error
}

var errAtemTimeout = fmt.Errorf("atem: receive timeout")

type udpAtemTransport struct {
	conn *net.UDPConn
}

func dialAtemUDP(address string) (*udpAtemTransport, error) {
	raddr, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}
	return &udpAtemTransport{conn: conn}, nil
}

func (t *udpAtemTransport) Send(b []byte) error {
	_ = t.conn.SetWriteDeadline(time.Now().Add(1500 * time.Millisecond))
	_, err := t.conn.Write(b)
	return err
}

func (t *udpAtemTransport) Receive() ([]byte, error) {
	_ = t.conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	buf := make([]byte, 4096)
	n, err := t.conn.Read(buf)
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return nil, errAtemTimeout
		}
		return nil, err
	}
	return buf[:n], nil
}

func (t *udpAtemTransport) Close() error { return t.conn.Close() }

// atemDialFunc opens a transport to an address. A variable so tests
// can point the client at a fake switcher on a loopback port.
var atemDial = func(address string) (atemTransport, error) {
	return dialAtemUDP(address)
}

// ---------- one session with a switcher ----------

// atemSession is a single live connection: handshake, the read pump
// that keeps state current, and command sends. The manager below
// owns one session at a time and replaces it when it drops.
type atemSession struct {
	tr atemTransport
	// Every field below is guarded by mu — the pump goroutine, the
	// handshake, and any button-press goroutine touch them
	// concurrently. (Adversarial review finding #1: unlocked access
	// raced under go test -race -count=3.)
	mu        sync.Mutex
	sessionID uint16
	localID   uint16 // our outgoing packet counter
	remoteID  uint16 // newest packet ID received from the switcher
	state     atemState
	lastRecv  time.Time
	lastSent  time.Time
	onChange  func()
}

func newAtemSession(tr atemTransport) *atemSession {
	return &atemSession{tr: tr, state: newAtemState()}
}

// handshake performs hello → session answer → ACK, then waits
// briefly for the opening state dump so callers can read the
// product name and current program input right away.
func (s *atemSession) handshake(collectFor time.Duration) error {
	return s.handshakeTimed(2*time.Second, collectFor)
}

// handshakeTimed is handshake with a caller-chosen hello wait — the
// network scanner probes 254 addresses and cannot wait 2 s on each.
func (s *atemSession) handshakeTimed(helloWait, collectFor time.Duration) error {
	if err := s.tr.Send(atemHelloPacket()); err != nil {
		return fmt.Errorf("sending ATEM hello: %w", err)
	}
	s.mu.Lock()
	s.lastSent = time.Now()
	s.mu.Unlock()
	deadline := time.Now().Add(helloWait)
	gotSession := false
	for time.Now().Before(deadline) {
		raw, err := s.tr.Receive()
		if err == errAtemTimeout {
			continue
		}
		if err != nil {
			return fmt.Errorf("waiting for the ATEM to answer: %w", err)
		}
		pkt, perr := parseAtemPacket(raw)
		if perr != nil {
			continue
		}
		s.mu.Lock()
		s.sessionID = pkt.SessionID
		s.remoteID = pkt.LocalID
		s.lastRecv = time.Now()
		s.mu.Unlock()
		s.ingest(pkt)
		gotSession = true
		break
	}
	if !gotSession {
		return fmt.Errorf("no answer to the ATEM connection hello (is the address right and the switcher on?)")
	}
	// ACK the switcher's opening packet; the state dump follows.
	if err := s.sendAck(); err != nil {
		return err
	}
	// Collect the opening dump until the deadline the caller set.
	end := time.Now().Add(collectFor)
	for time.Now().Before(end) {
		raw, err := s.tr.Receive()
		if err == errAtemTimeout {
			continue
		}
		if err != nil {
			return err
		}
		if pkt, perr := parseAtemPacket(raw); perr == nil {
			s.mu.Lock()
			s.lastRecv = time.Now()
			s.remoteID = pkt.LocalID
			s.mu.Unlock()
			s.ingest(pkt)
			if pkt.Flags&atemFlagAckRequest != 0 {
				_ = s.sendAck()
			}
		}
	}
	s.mu.Lock()
	s.state.Connected = true
	s.mu.Unlock()
	return nil
}

func (s *atemSession) ingest(pkt atemPacket) {
	changed := false
	s.mu.Lock()
	for _, cmd := range pkt.Commands {
		if s.state.apply(cmd) {
			changed = true
		}
	}
	if changed {
		s.state.LastChange = time.Now()
	}
	cb := s.onChange
	s.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
}

func (s *atemSession) sendAck() error {
	s.mu.Lock()
	sid, rid := s.sessionID, s.remoteID
	s.mu.Unlock()
	pkt := buildAtemPacket(atemFlagIsAck, sid, rid, 0, nil)
	if err := s.tr.Send(pkt); err != nil {
		return err
	}
	s.mu.Lock()
	s.lastSent = time.Now()
	s.mu.Unlock()
	return nil
}

// sendCommands ships one packet carrying the given commands and
// asking for an ACK. Success means the packet left this PC; the
// state readback that follows is what proves the switcher obeyed.
func (s *atemSession) sendCommands(cmds ...atemCommand) error {
	s.mu.Lock()
	s.localID++
	localID := s.localID
	ackID := s.remoteID
	sid := s.sessionID
	s.mu.Unlock()
	pkt := buildAtemPacket(atemFlagAckRequest, sid, ackID, localID, cmds)
	if err := s.tr.Send(pkt); err != nil {
		return err
	}
	s.mu.Lock()
	s.lastSent = time.Now()
	s.mu.Unlock()
	return nil
}

// pump runs the read loop for a live session until the link goes
// quiet for too long or a read fails. It ACKs everything that asks,
// sends a keepalive ACK when the wire has been idle a second, and
// reports state changes through onChange.
func (s *atemSession) pump() error {
	for {
		raw, err := s.tr.Receive()
		if err == errAtemTimeout {
			s.mu.Lock()
			lastRecv, lastSent := s.lastRecv, s.lastSent
			s.mu.Unlock()
			if time.Since(lastRecv) > 6*time.Second {
				return fmt.Errorf("ATEM went quiet for over 6 seconds")
			}
			if time.Since(lastSent) > time.Second {
				if err := s.sendAck(); err != nil {
					return err
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		pkt, perr := parseAtemPacket(raw)
		if perr != nil {
			continue
		}
		s.mu.Lock()
		// Session rollover: a rebooted ATEM starts a NEW session
		// and ignores packets carrying the dead session's ID —
		// presses would report OK and silently do nothing until
		// the quiet timer noticed. Bail out and let the manager
		// re-handshake instead. (Adversarial review finding #3.)
		if pkt.SessionID != s.sessionID {
			sid := s.sessionID
			s.mu.Unlock()
			return fmt.Errorf("ATEM started a new session (%d, was %d — it may have rebooted)", pkt.SessionID, sid)
		}
		s.lastRecv = time.Now()
		s.remoteID = pkt.LocalID
		s.mu.Unlock()
		s.ingest(pkt)
		if pkt.Flags&atemFlagAckRequest != 0 {
			if err := s.sendAck(); err != nil {
				return err
			}
		}
	}
}

func (s *atemSession) snapshot() atemState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	inputs := make(map[int]atemInputInfo, len(s.state.Inputs))
	for k, v := range s.state.Inputs {
		inputs[k] = v
	}
	st.Inputs = inputs
	return st
}

func (s *atemSession) close() {
	s.mu.Lock()
	s.state.Connected = false
	s.mu.Unlock()
	_ = s.tr.Close()
}

// ---------- the manager: one supervised connection ----------

// atemManager keeps a session open to the configured switcher
// (reconnecting when it drops) so button presses are instant and
// tally state is always current. Configuration comes from settings
// via configure(); the supervisor goroutine does the rest.
type atemManager struct {
	mu       sync.Mutex
	cfg      models.Switcher
	session  *atemSession
	addr     string // address the live session is bound to
	started  bool
	onChange func()
	// downLogged/downTarget make connect-failure logging
	// transition-only: with the ATEM simply off (the normal state
	// before the rack is powered), a log line per ~5 s retry would
	// evict the whole 200-entry activity log in minutes.
	// (Adversarial review finding #2.)
	downLogged bool
	downTarget string
	// lastErr/lastErrTarget remember the most recent connect or
	// session failure, so status surfaces (the connection test on
	// USB, which must not dial independently) can quote the
	// manager's own words instead of probing again.
	lastErr       string
	lastErrTarget string
}

var switcherClient = &atemManager{}

// atemTargetAddress is the human- and log-facing name of the
// configured switcher's target: "192.168.1.240:9910" on Ethernet,
// simply "USB" on the USB transport (there is no address to dial —
// the cable goes to the ATEM plugged into this PC). The manager
// also uses it as the identity of the live session's target, so a
// transport flip reads as a target change and drops the session.
func atemTargetAddress(sw models.Switcher) string {
	if strings.TrimSpace(strings.ToLower(sw.Transport)) == "usb" {
		return "USB"
	}
	port := sw.Port
	if port == 0 {
		port = atemDefaultPort
	}
	return fmt.Sprintf("%s:%d", strings.TrimSpace(sw.Address), port)
}

// switcherConfigured reports whether the switcher section is
// complete enough to connect to: enabled, and — on Ethernet — an
// address typed. USB needs no address.
func switcherConfigured(sw models.Switcher) bool {
	if !sw.Enabled {
		return false
	}
	if strings.TrimSpace(strings.ToLower(sw.Transport)) == "usb" {
		return true
	}
	return strings.TrimSpace(sw.Address) != ""
}

// configure adopts new switcher settings: a changed target or a
// disable drops the live session; the supervisor (re)connects as
// needed on its next pass.
func (m *atemManager) configure(sw models.Switcher) {
	m.mu.Lock()
	m.cfg = sw
	target := ""
	if switcherConfigured(sw) {
		target = atemTargetAddress(sw)
	}
	drop := m.session != nil && (target == "" || target != m.addr)
	var old *atemSession
	if drop {
		old, m.session, m.addr = m.session, nil, ""
	}
	needStart := !m.started
	m.started = true
	m.mu.Unlock()
	if old != nil {
		old.close()
	}
	if needStart {
		go m.supervise()
	}
}

func (m *atemManager) supervise() {
	for {
		m.mu.Lock()
		sw := m.cfg
		have := m.session != nil
		m.mu.Unlock()
		if switcherConfigured(sw) && !have {
			m.connectOnce(sw)
		}
		time.Sleep(time.Second)
	}
}

// noteConnectFailure logs a connect/handshake failure only on the
// transition into the down state for this target; repeats while the
// switcher stays unreachable are silent (the Dashboard status card
// still shows the failure, and the log keeps room for real events).
func (m *atemManager) noteConnectFailure(target string, err error, stage string) {
	m.mu.Lock()
	already := m.downLogged && m.downTarget == target
	m.downLogged, m.downTarget = true, target
	m.lastErr, m.lastErrTarget = err.Error(), target
	m.mu.Unlock()
	if !already {
		logf("[switcher] ATEM %s %s failed: %v (will keep retrying quietly)", stage, target, err)
	}
}

func (m *atemManager) connectOnce(sw models.Switcher) {
	target := atemTargetAddress(sw)
	tr, err := dialAtemTransport(sw)
	if err != nil {
		m.noteConnectFailure(target, err, "connect to")
		time.Sleep(2 * time.Second)
		return
	}
	sess := newAtemSession(tr)
	sess.onChange = func() {
		m.mu.Lock()
		cb := m.onChange
		m.mu.Unlock()
		if cb != nil {
			cb()
		}
	}
	if err := sess.handshake(1200 * time.Millisecond); err != nil {
		m.noteConnectFailure(target, err, "handshake with")
		_ = tr.Close()
		time.Sleep(2 * time.Second)
		return
	}
	m.mu.Lock()
	// Another configure may have landed while we handshook; only
	// adopt the session if the target is still the wanted one.
	if !m.cfg.Enabled || atemTargetAddress(m.cfg) != target {
		m.mu.Unlock()
		sess.close()
		return
	}
	m.session, m.addr = sess, target
	wasDown := m.downLogged
	m.downLogged, m.downTarget = false, ""
	m.lastErr, m.lastErrTarget = "", ""
	m.mu.Unlock()
	st := sess.snapshot()
	if wasDown {
		logf("[switcher] ATEM is back — connected at %s — %s, program input %d (%s)", target, st.ProductName, st.Program, st.inputName(st.Program))
	} else {
		logf("[switcher] ATEM connected at %s — %s, program input %d (%s)", target, st.ProductName, st.Program, st.inputName(st.Program))
	}
	if sess.onChange != nil {
		sess.onChange()
	}
	err = sess.pump()
	logf("[switcher] ATEM session to %s ended: %v — will reconnect", target, err)
	m.mu.Lock()
	m.lastErr, m.lastErrTarget = err.Error(), target
	if m.session == sess {
		m.session = nil
		m.addr = ""
	}
	m.mu.Unlock()
	sess.close()
}

// lastFailure returns the manager's most recent failure message
// for target, or "" when it has none recorded for that target.
func (m *atemManager) lastFailure(target string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastErrTarget != target {
		return ""
	}
	return m.lastErr
}

// connectedTo reports whether a live session is bound to target.
func (m *atemManager) connectedTo(target string) (atemState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == nil || m.addr != target {
		return atemState{}, false
	}
	return m.session.snapshot(), true
}

func (m *atemManager) currentState() (atemState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == nil {
		return atemState{}, false
	}
	return m.session.snapshot(), true
}

// send routes one switcher command through the live session.
func (m *atemManager) send(cmds ...atemCommand) error {
	m.mu.Lock()
	sess := m.session
	m.mu.Unlock()
	if sess == nil {
		return fmt.Errorf("the ATEM switcher is not connected — check Settings → Video switcher (is it enabled, addressed, and on the network?)")
	}
	return sess.sendCommands(cmds...)
}

// configureAtem pushes the current settings into the manager. Called
// at startup and after every settings change.
func configureAtem() {
	stateMu.Lock()
	sw := settings.Switcher
	stateMu.Unlock()
	switcherClient.mu.Lock()
	switcherClient.onChange = repaintDeckForTally
	switcherClient.mu.Unlock()
	switcherClient.configure(sw)
}

// repaintDeckForTally repaints the physical deck when the switcher's
// program/preview state changes, so the tally frame follows whoever
// switched — this app, the ATEM's own panel, or another controller.
func repaintDeckForTally() {
	if !deck.infoSnapshot().Connected {
		return
	}
	stateMu.Lock()
	s := settings
	lp := lastPressed
	stateMu.Unlock()
	deck.repaint(s, lp)
}

// buttonTally reports a button's tally frame: 1 = its input is on
// air (program), 2 = its input is in preview, 0 = neither. Only
// switcher buttons tally, and only while a switcher session is live.
func buttonTally(b *models.Button) int {
	if b == nil || b.Action == nil {
		return 0
	}
	t := b.Action.Type
	if t != "atem-program" && t != "atem-preview" {
		return 0
	}
	st, ok := switcherClient.currentState()
	if !ok || !st.Connected {
		return 0
	}
	in := b.Action.AtemInputOr(1)
	if st.Program != 0 && in == st.Program {
		return 1
	}
	if st.Preview != 0 && in == st.Preview {
		return 2
	}
	return 0
}

// runSwitcherAction executes one atem-* button action (called from
// runCameraAction, which routes these types here). phase "up" is a
// no-op: switcher takes are one-shot, nothing is held.
func runSwitcherAction(sw models.Switcher, a *models.Action, phase string) ActionResult {
	if phase == "up" {
		return ActionResult{OK: true, Skipped: true}
	}
	if !sw.Enabled {
		return ActionResult{OK: false, Error: "Switcher control is off — enable it in Settings → Video switcher (ATEM)"}
	}
	if strings.TrimSpace(strings.ToLower(sw.Transport)) != "usb" && strings.TrimSpace(sw.Address) == "" {
		return ActionResult{OK: false, Error: "No ATEM address set — Settings → Video switcher, or scan for it"}
	}
	// Make sure the manager is aimed at the configured switcher
	// (it normally already is; configure is cheap and idempotent).
	switcherClient.configure(sw)
	var cmd atemCommand
	var what string
	switch a.Type {
	case "atem-program":
		in := clampI(a.AtemInputOr(1), 1, 8)
		cmd, what = atemCmdSetProgram(in), fmt.Sprintf("ATEM program ← input %d", in)
	case "atem-preview":
		in := clampI(a.AtemInputOr(1), 1, 8)
		cmd, what = atemCmdSetPreview(in), fmt.Sprintf("ATEM preview ← input %d", in)
	case "atem-cut":
		cmd, what = atemCmdCut(), "ATEM CUT"
	case "atem-auto":
		cmd, what = atemCmdAuto(), "ATEM AUTO transition"
	default:
		return ActionResult{OK: true, Skipped: true}
	}
	if err := switcherClient.send(cmd); err != nil {
		return ActionResult{OK: false, Error: err.Error(), Query: what}
	}
	return ActionResult{OK: true, Query: what}
}

// atemProbeState performs a one-shot handshake against address and
// returns whatever state the switcher reported. Used by the
// connection test and by the network scanner's ATEM probe.
func atemProbeState(address string, collectFor time.Duration) (atemState, error) {
	tr, err := atemDial(address)
	if err != nil {
		return atemState{}, err
	}
	sess := newAtemSession(tr)
	defer sess.close()
	if err := sess.handshakeTimed(450*time.Millisecond, collectFor); err != nil {
		return atemState{}, err
	}
	return sess.snapshot(), nil
}
