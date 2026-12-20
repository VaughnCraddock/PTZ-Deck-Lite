// atem_test.go — tests for the ATEM switcher support (v2.1.0).
// The packet-encoding tests pin the wire format byte for byte; the
// end-to-end tests run against a fake ATEM (a small UDP server in
// this file that speaks just enough of the protocol: hello, state
// dump, command ACKs, and state broadcasts when inputs change).
package services

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

// ---------- packet codec ----------

func TestAtemHelloPacketBytes(t *testing.T) {
	want := []byte{
		0x10, 0x14, // flags NewSession(0x02)<<11 | length 20
		0, 0, // session
		0, 0, // ack
		0, 0, // unused
		0, 0, // local packet id
		0, 0, // unused
		0x01, 0, 0, 0, 0, 0, 0, 0, // session initiation body
	}
	if got := atemHelloPacket(); !bytes.Equal(got, want) {
		t.Fatalf("hello packet = % x, want % x", got, want)
	}
}

func TestAtemCommandPacketBytes(t *testing.T) {
	pkt := buildAtemPacket(atemFlagAckRequest, 0x1234, 3, 7, []atemCommand{atemCmdSetProgram(2)})
	want := []byte{
		0x08, 0x18, // flags AckRequest(0x01)<<11 | length 24
		0x12, 0x34, // session
		0x00, 0x03, // ack id
		0, 0, // unused
		0x00, 0x07, // local packet id
		0, 0, // unused
		0x00, 0x0C, 0x00, 0x00, 'C', 'P', 'g', 'I', // record header + name
		0, 0, 0, 2, // payload: ME 0, source 2
	}
	if !bytes.Equal(pkt, want) {
		t.Fatalf("command packet = % x, want % x", pkt, want)
	}
	// And the same bytes parse back into the same command.
	parsed, err := parseAtemPacket(want)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.SessionID != 0x1234 || parsed.LocalID != 7 || len(parsed.Commands) != 1 || parsed.Commands[0].Name != "CPgI" {
		t.Fatalf("parsed = %+v", parsed)
	}
}

func TestAtemStateParsing(t *testing.T) {
	inpr := func(src int, long, short string) atemCommand {
		p := make([]byte, 44)
		binary.BigEndian.PutUint16(p[0:2], uint16(src))
		copy(p[2:22], long)
		copy(p[22:26], short)
		return atemCommand{Name: "InPr", Payload: p}
	}
	st := newAtemState()
	st.apply(atemCommand{Name: "_pin", Payload: []byte("ATEM Mini\x00\x00\x00")})
	st.apply(inpr(1, "Stage Camera", "CAM"))
	st.apply(inpr(2, "Media PC", "MED"))
	st.apply(atemCommand{Name: "PrgI", Payload: []byte{0, 0, 0, 1}})
	st.apply(atemCommand{Name: "PrvI", Payload: []byte{0, 0, 0, 2}})
	if st.ProductName != "ATEM Mini" {
		t.Fatalf("product = %q", st.ProductName)
	}
	if st.Program != 1 || st.Preview != 2 {
		t.Fatalf("program/preview = %d/%d", st.Program, st.Preview)
	}
	if got := st.inputName(1); got != "Stage Camera" {
		t.Fatalf("inputName(1) = %q", got)
	}
	if got := st.inputName(7); got != "Input 7" {
		t.Fatalf("inputName(7) = %q", got)
	}
}

// ---------- fake ATEM ----------
//
// SANDBOX NOTE: this VM's sandbox refuses UDP sends from listening
// (unconnected) sockets with "operation not permitted" — only
// connected (DialUDP) sockets may send, and only to their peer. A
// real ATEM on a real network has no such rule, and neither does
// the production dial path. So the fake is built from a CONNECTED
// socket bound to the ATEM's port and peered to the client's fixed
// test port (tests override atemDial to dial FROM that port), which
// keeps the whole exchange on real UDP over loopback while
// satisfying the sandbox. Do not "simplify" this back to ListenUDP
// — the tests will hang, not fail loudly.

type fakeAtem struct {
	conn     *net.UDPConn
	port     int
	mu       sync.Mutex
	program  int
	preview  int
	dumped   bool
	localSeq uint16
	gotCmds  []string
	done     chan struct{}
}

// useTestAtemDial points the production atemDial at real UDP with a
// fixed local port, so the fake can peer with the client.
func useTestAtemDial(t *testing.T, clientPort int) {
	t.Helper()
	orig := atemDial
	atemDial = func(address string) (atemTransport, error) {
		raddr, err := net.ResolveUDPAddr("udp", address)
		if err != nil {
			return nil, err
		}
		laddr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: clientPort}
		conn, err := net.DialUDP("udp", laddr, raddr)
		if err != nil {
			return nil, err
		}
		return &udpAtemTransport{conn: conn}, nil
	}
	t.Cleanup(func() { atemDial = orig })
}

func startFakeAtem(t *testing.T, clientPort, listenPort int) *fakeAtem {
	t.Helper()
	if listenPort == 0 {
		// Find a free port, release it, then bind it as the fake's
		// local address on a connected socket.
		tmp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		if err != nil {
			t.Fatal(err)
		}
		listenPort = tmp.LocalAddr().(*net.UDPAddr).Port
		tmp.Close()
	}
	laddr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: listenPort}
	raddr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: clientPort}
	conn, err := net.DialUDP("udp", laddr, raddr)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAtem{conn: conn, port: listenPort, program: 1, preview: 2, done: make(chan struct{})}
	go f.serve()
	t.Cleanup(func() { close(f.done); conn.Close() })
	return f
}

func (f *fakeAtem) nextID() uint16 {
	f.localSeq++
	return f.localSeq
}

func (f *fakeAtem) send(flags int, cmds []atemCommand) {
	pkt := buildAtemPacket(flags, 0x1234, 0, f.nextID(), cmds)
	_, _ = f.conn.Write(pkt)
}

func (f *fakeAtem) stateDump() {
	inpr := func(src int, long, short string) atemCommand {
		p := make([]byte, 44)
		binary.BigEndian.PutUint16(p[0:2], uint16(src))
		copy(p[2:22], long)
		copy(p[22:26], short)
		return atemCommand{Name: "InPr", Payload: p}
	}
	ver := atemCommand{Name: "_ver", Payload: []byte{0, 2, 0, 1}}
	pin := atemCommand{Name: "_pin", Payload: []byte("ATEM Mini")}
	f.send(atemFlagAckRequest, []atemCommand{ver, pin, inpr(1, "Stage Camera", "CAM"), inpr(2, "Media PC", "MED")})
	f.broadcastState()
}

func (f *fakeAtem) broadcastState() {
	f.mu.Lock()
	pg, pv := f.program, f.preview
	f.mu.Unlock()
	f.send(atemFlagAckRequest, []atemCommand{
		{Name: "PrgI", Payload: []byte{0, 0, 0, byte(pg)}},
		{Name: "PrvI", Payload: []byte{0, 0, 0, byte(pv)}},
	})
}

func (f *fakeAtem) serve() {
	buf := make([]byte, 4096)
	for {
		_ = f.conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, err := f.conn.Read(buf)
		if err != nil {
			select {
			case <-f.done:
				return
			default:
				continue
			}
		}
		pkt, perr := parseAtemPacket(buf[:n])
		if perr != nil {
			continue
		}
		if pkt.Flags&atemFlagNewSession != 0 {
			// Session answer: our session id, packet id 0, AckRequest.
			// A fresh hello starts a fresh session — the state dump
			// goes out again for it, like a real ATEM.
			f.mu.Lock()
			f.dumped = false
			f.mu.Unlock()
			resp := buildAtemPacket(atemFlagAckRequest, 0x1234, 0, 0, nil)
			_, _ = f.conn.Write(resp)
			continue
		}
		if pkt.Flags&atemFlagIsAck != 0 {
			f.mu.Lock()
			already := f.dumped
			f.dumped = true
			f.mu.Unlock()
			if !already {
				f.stateDump()
			}
			continue
		}
		// Command packet: record, ACK, apply, broadcast new state.
		changed := false
		for _, cmd := range pkt.Commands {
			f.mu.Lock()
			f.gotCmds = append(f.gotCmds, cmd.Name)
			switch cmd.Name {
			case "CPgI":
				f.program = int(binary.BigEndian.Uint16(cmd.Payload[2:4]))
				changed = true
			case "CPvI":
				f.preview = int(binary.BigEndian.Uint16(cmd.Payload[2:4]))
				changed = true
			case "DCut", "DAut":
				f.program, f.preview = f.preview, f.program
				changed = true
			}
			f.mu.Unlock()
		}
		ack := buildAtemPacket(atemFlagIsAck, 0x1234, pkt.LocalID, 0, nil)
		_, _ = f.conn.Write(ack)
		if changed {
			f.broadcastState()
		}
	}
}

// sendRolloverPacket ships one state packet carrying a DIFFERENT
// session ID, simulating an ATEM that rebooted mid-service.
func (f *fakeAtem) sendRolloverPacket() {
	pkt := buildAtemPacket(atemFlagAckRequest, 0x9999, 0, 77, []atemCommand{
		{Name: "PrgI", Payload: []byte{0, 0, 0, 2}},
	})
	_, _ = f.conn.Write(pkt)
}

func (f *fakeAtem) state() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.program, f.preview
}

func (f *fakeAtem) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.gotCmds...)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// ---------- end to end over the fake ----------

func TestAtemFakeEndToEnd(t *testing.T) {
	useTestAtemDial(t, 45701)
	fake := startFakeAtem(t, 45701, 0)
	sw := models.Switcher{Enabled: true, Transport: "ethernet", Address: "127.0.0.1", Port: fake.port}
	defer switcherClient.configure(models.Switcher{})
	switcherClient.configure(sw)

	waitFor(t, "manager to connect", func() bool {
		st, ok := switcherClient.currentState()
		return ok && st.Connected && st.ProductName == "ATEM Mini"
	})
	st, _ := switcherClient.currentState()
	if st.Program != 1 || st.Preview != 2 {
		t.Fatalf("initial state program/preview = %d/%d, want 1/2", st.Program, st.Preview)
	}
	if got := st.inputName(2); got != "Media PC" {
		t.Fatalf("inputName(2) = %q, want the ATEM-reported name", got)
	}

	ctx := &actionCtx{switcher: sw}
	press := func(a *models.Action) ActionResult {
		return runCameraAction(models.Camera{}, a, "down", ctx)
	}
	in2 := 2
	if r := press(&models.Action{Type: "atem-program", AtemInput: &in2}); !r.OK {
		t.Fatalf("atem-program press failed: %+v", r)
	}
	waitFor(t, "fake program to become 2", func() bool { pg, _ := fake.state(); return pg == 2 })
	waitFor(t, "client tally state to follow", func() bool {
		st, _ := switcherClient.currentState()
		return st.Program == 2
	})
	// Tally: the input-2 program button reads on air (1).
	b2 := &models.Button{Action: &models.Action{Type: "atem-program", AtemInput: &in2}}
	if got := buttonTally(b2); got != 1 {
		t.Fatalf("buttonTally(program input 2) = %d, want 1 (on air)", got)
	}
	// Preview input 1, then CUT: program and preview swap on the
	// fake, and the client must follow from the switcher's own
	// state broadcast (this is the tally path an operator relies on
	// when someone switches at the ATEM panel instead).
	in1 := 1
	if r := press(&models.Action{Type: "atem-preview", AtemInput: &in1}); !r.OK {
		t.Fatalf("atem-preview failed: %+v", r)
	}
	waitFor(t, "fake preview to become 1", func() bool { _, pv := fake.state(); return pv == 1 })
	if r := press(&models.Action{Type: "atem-cut"}); !r.OK {
		t.Fatalf("atem-cut failed: %+v", r)
	}
	waitFor(t, "client state after CUT", func() bool {
		st, _ := switcherClient.currentState()
		return st.Program == 1 && st.Preview == 2
	})
	// AUTO is accepted too (fire-and-forget: wait for the fake to
	// record it before asserting on the command list below).
	if r := press(&models.Action{Type: "atem-auto"}); !r.OK {
		t.Fatalf("atem-auto failed: %+v", r)
	}
	waitFor(t, "fake to record DAut", func() bool { return containsStr(fake.commands(), "DAut") })
	// The connection test reads back name + program from the live
	// session.
	res := testSwitcher(sw)
	if !res.OK || res.Name != "ATEM Mini" || res.Program == 0 {
		t.Fatalf("testSwitcher = %+v", res)
	}
	if cmds := fake.commands(); !containsStr(cmds, "CPgI") || !containsStr(cmds, "CPvI") || !containsStr(cmds, "DCut") || !containsStr(cmds, "DAut") {
		t.Fatalf("fake received commands %v", cmds)
	}
	// "up" phase is a no-op success (nothing is held on a switcher).
	if r := runCameraAction(models.Camera{}, &models.Action{Type: "atem-cut"}, "up", ctx); !r.OK || !r.Skipped {
		t.Fatalf("atem up phase = %+v", r)
	}
}

func TestAtemOneShotTestAndProbe(t *testing.T) {
	useTestAtemDial(t, 45702)
	fake := startFakeAtem(t, 45702, 0)
	sw := models.Switcher{Enabled: false, Transport: "ethernet", Address: "127.0.0.1", Port: fake.port}
	// Manager is NOT connected to this target: the test must do its
	// own handshake and still read back name + program.
	res := testSwitcher(sw)
	if !res.OK || res.Name != "ATEM Mini" || res.Program != 1 {
		t.Fatalf("one-shot testSwitcher = %+v", res)
	}
	// The probe used by the scanner (fixed port 9910) — exercised
	// here through atemProbeState against the fake's port.
	st, err := atemProbeState(fmt.Sprintf("127.0.0.1:%d", fake.port), 700*time.Millisecond)
	if err != nil || st.ProductName != "ATEM Mini" {
		t.Fatalf("atemProbeState = %+v, %v", st, err)
	}
}

func TestAtemScannerProbeOn9910(t *testing.T) {
	// probeAtem dials the real ATEM port; put the fake there. If
	// the sandbox forbids the port, skip rather than fail.
	if tmp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9910}); err != nil {
		t.Skipf("cannot bind UDP 9910 in this environment: %v", err)
	} else {
		tmp.Close()
	}
	useTestAtemDial(t, 45703)
	startFakeAtem(t, 45703, 9910)
	found, name := probeAtem("127.0.0.1")
	if !found || name != "ATEM Mini" {
		t.Fatalf("probeAtem = %v, %q", found, name)
	}
	r := assembleScanResult("127.0.0.1", probeFindings{atem: true, atemName: "ATEM Mini"}, time.Now())
	if r == nil || !r.Atem || r.Kind != "ATEM switcher (Blackmagic)" {
		t.Fatalf("assembled = %+v", r)
	}
	joined := strings.Join(r.Protocols, ",")
	if !strings.Contains(joined, "atem") {
		t.Fatalf("protocols = %v", r.Protocols)
	}
}

// A rebooted ATEM starts a new session; the pump must notice the
// foreign session ID and bail (so the manager re-handshakes)
// instead of ACKing into the void while presses report OK.
// (Adversarial review finding #3.)
func TestAtemSessionRolloverDetected(t *testing.T) {
	useTestAtemDial(t, 45704)
	fake := startFakeAtem(t, 45704, 0)
	target := fmt.Sprintf("127.0.0.1:%d", fake.port)
	tr, err := atemDial(target)
	if err != nil {
		t.Fatal(err)
	}
	sess := newAtemSession(tr)
	if err := sess.handshake(300 * time.Millisecond); err != nil {
		t.Fatalf("handshake: %v", err)
	}
	pumpErr := make(chan error, 1)
	go func() { pumpErr <- sess.pump() }()
	// Give the pump a moment to settle into its read loop, then
	// speak with a foreign session ID.
	time.Sleep(150 * time.Millisecond)
	fake.sendRolloverPacket()
	select {
	case err := <-pumpErr:
		if err == nil || !strings.Contains(err.Error(), "new session") {
			t.Fatalf("pump error = %v, want the new-session error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pump did not notice the session rollover")
	}
	sess.close()
}

// Hand-edited or imported switcher values this version cannot
// honor are coerced on load, on every path. (Review finding #4.)
// v2.2.0: "usb" is a real transport now (experimental, atemusb.go),
// so this test was updated to pin the NEW behavior — usb survives
// migration, and only values that are neither wire are coerced.
func TestMigrateSwitcherCoercesBadValues(t *testing.T) {
	got := models.MigrateSwitcher(models.Switcher{Enabled: true, Transport: "usb", Address: "192.168.1.240", Port: 99999})
	if got.Transport != "usb" || got.Port != 9910 {
		t.Fatalf("usb/99999 migrated to %+v, want usb kept with port coerced to 9910", got)
	}
	got = models.MigrateSwitcher(models.Switcher{Enabled: true, Transport: "carrier-pigeon", Address: "192.168.1.240", Port: 99999})
	if got.Transport != "ethernet" || got.Port != 9910 {
		t.Fatalf("unknown transport coerced to %+v, want ethernet/9910", got)
	}
	got = models.MigrateSwitcher(models.Switcher{Transport: "ethernet", Port: -3})
	if got.Port != 9910 {
		t.Fatalf("negative port coerced to %d, want 9910", got.Port)
	}
	got = models.MigrateSwitcher(models.Switcher{Transport: "ethernet", Port: 1234, Address: "10.0.0.9", Name: "ATEM Mini"})
	if got.Port != 1234 || got.Address != "10.0.0.9" || got.Name != "ATEM Mini" {
		t.Fatalf("valid values must survive migration, got %+v", got)
	}
}

func TestSwitcherActionWhenDisabled(t *testing.T) {
	ctx := &actionCtx{switcher: models.Switcher{Enabled: false, Transport: "ethernet", Address: "127.0.0.1", Port: 9910}}
	r := runCameraAction(models.Camera{}, &models.Action{Type: "atem-cut"}, "down", ctx)
	if r.OK || !strings.Contains(r.Error, "off") {
		t.Fatalf("disabled switcher press = %+v", r)
	}
}

// ---------- settings: migration, round-trip, fresh layout ----------

func TestSwitcherSettingsMigrationAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	// A v2.0.0-era file: no "switcher" key at all.
	old := `{"port":8088,"deckModel":"original","brightness":80,
	 "camera":{"type":"visca-ip","ip":"172.16.1.250","port":52381},
	 "buttons":[{"key":0,"label":"Wide","symbol":"","color":"#111111","textColor":"#ffffff","image":"","action":{"type":"preset-recall","preset":1}}]}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PTZ_SETTINGS", path)
	s := store.Load()
	if s.Switcher.Enabled || s.Switcher.Transport != "ethernet" || s.Switcher.Port != 9910 {
		t.Fatalf("migrated switcher = %+v", s.Switcher)
	}
	if s.Camera.IP != "172.16.1.250" || len(s.Buttons) != 1 || s.Button(0).Label != "Wide" {
		t.Fatalf("existing content changed: cam=%+v buttons=%+v", s.Camera, s.Buttons)
	}
	// Round-trip with a populated switcher section.
	s.Switcher = models.Switcher{Enabled: true, Transport: "ethernet", Address: "192.168.1.240", Port: 9910, Name: "ATEM Mini"}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	back := store.Load()
	if back.Switcher != s.Switcher {
		t.Fatalf("round-trip switcher = %+v, want %+v", back.Switcher, s.Switcher)
	}
}

func TestFreshSettingsGetSwitcherRow(t *testing.T) {
	t.Setenv("PTZ_SETTINGS", filepath.Join(t.TempDir(), "does-not-exist.json"))
	s := store.Load()
	if len(s.Buttons) != 4 {
		t.Fatalf("fresh buttons = %d, want 4", len(s.Buttons))
	}
	want := []struct {
		label, typ string
		input      int
	}{
		{"Camera", "atem-program", 1},
		{"Media", "atem-program", 2},
		{"CUT", "atem-cut", 0},
		{"AUTO", "atem-auto", 0},
	}
	for i, w := range want {
		b := s.Button(i)
		if b.Label != w.label || b.Action.Type != w.typ || b.Action.AtemInputOr(0) != w.input {
			t.Fatalf("fresh button %d = %+v (%+v)", i, b, b.Action)
		}
	}
}

// ---------- tally rendering ----------

func TestAtemTallyRender(t *testing.T) {
	b := &models.Button{Label: "Camera", Color: "#8b1a1a", TextColor: "#ffffff", Action: &models.Action{Type: "atem-program"}}
	red := renderButtonTally(b, 96, false, 1).NRGBAAt(0, 0)
	if red.R < 200 || red.G > 90 || red.B > 90 {
		t.Fatalf("program frame pixel = %v, want red", red)
	}
	green := renderButtonTally(b, 96, false, 2).NRGBAAt(0, 0)
	if green.G < 150 || green.R > 90 {
		t.Fatalf("preview frame pixel = %v, want green", green)
	}
	plain := renderButtonTally(b, 96, false, 0).NRGBAAt(0, 0)
	base := renderButton(b, 96, false).NRGBAAt(0, 0)
	if plain != base {
		t.Fatalf("tally 0 changed the render: %v vs %v", plain, base)
	}
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
