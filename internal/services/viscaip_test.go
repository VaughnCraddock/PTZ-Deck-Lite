package services

import (
	"net"
	"strings"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

// The VISCA-over-IP driver must put the exact serial VISCA packet on the
// wire as a UDP datagram — verified against a local listener.
func TestViscaIPDriverSendsPacket(t *testing.T) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port

	cam := models.Camera{Type: "visca-ip", IP: "127.0.0.1", Port: port, Address: 1}
	a := &models.Action{Type: "home"}
	res := viscaIPDriver{}.runAction(cam, a, "down", &actionCtx{})
	if !res.OK {
		t.Fatalf("runAction not OK: %+v", res)
	}
	buf := make([]byte, 64)
	_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := pc.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no datagram received: %v", err)
	}
	want := viscaPacket(cam, a, "down")
	got := buf[:n]
	if len(got) != len(want) {
		t.Fatalf("packet length %d, want %d (%x)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("packet byte %d = %02x, want %02x (full %x)", i, got[i], want[i], got)
		}
	}
}

// The preset offset (app counts from 1, VISCA cameras from 0) is
// applied exactly once, is clamped into range, and can never turn a
// preset-recall into a nil packet — for ANY preset value a settings
// file could hold. (Vaughn's suspicion, 2026-12-04, that the offset
// change broke sending: these cases pin why it cannot.)
func TestViscaPresetOffset(t *testing.T) {
	cam := models.Camera{Type: "visca-ip", IP: "127.0.0.1", Address: 1}
	cases := []struct {
		name   string
		preset *int
		wire   byte
	}{
		{"app 1 -> camera 0", ip(1), 0},
		{"app 2 -> camera 1", ip(2), 1},
		{"app 32 -> camera 31", ip(32), 31},
		{"preset 0 clamps to camera 0", ip(0), 0},
		{"unset preset defaults to app 1 -> camera 0", nil, 0},
		{"over-large preset clamps to 255", ip(300), 255},
	}
	for _, c := range cases {
		a := &models.Action{Type: "preset-recall", Preset: c.preset}
		pkt := viscaPacket(cam, a, "down")
		if pkt == nil {
			t.Fatalf("%s: preset-recall down packet is nil (would surface as Skipped)", c.name)
		}
		if len(pkt) != 7 || pkt[5] != c.wire {
			t.Fatalf("%s: packet %x, want 7 bytes with wire preset %d", c.name, pkt, c.wire)
		}
		if got := viscaWirePreset(a.PresetOr(1)); got != int(c.wire) {
			t.Fatalf("%s: viscaWirePreset = %d, want %d", c.name, got, c.wire)
		}
	}
	// The log note must show the mapping in the form Vaughn reads.
	if note := presetMappingNote(cam, 1); !strings.Contains(note, "app 1 -> camera 0") {
		t.Fatalf("mapping note = %q", note)
	}
	// PTZOptics counts from 1 like the app: its driver sends the app
	// number unchanged (drivers.go poscall) and the note says so.
	if note := presetMappingNote(models.Camera{Type: "ptzoptics-http"}, 3); !strings.Contains(note, "no offset") {
		t.Fatalf("ptzoptics mapping note = %q", note)
	}
}
