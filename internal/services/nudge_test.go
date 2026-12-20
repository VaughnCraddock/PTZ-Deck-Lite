package services

// nudge_test.go — the fine-nudge (pulse) mode added in v1.1.0.
// A nudge button must send drive-then-stop on ONE press (the stop is
// automatic after the pulse), send nothing on release, and leave
// hold-to-move buttons behaving exactly as before.

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

func boolp(v bool) *bool { return &v }

func TestNudgeDefaultsAndClamps(t *testing.T) {
	if (&models.Action{}).NudgeOn() {
		t.Fatal("action without nudge field must be hold-to-move")
	}
	if !(&models.Action{Nudge: boolp(true)}).NudgeOn() {
		t.Fatal("nudge:true must enable nudge mode")
	}
	if (&models.Action{Nudge: boolp(false)}).NudgeOn() {
		t.Fatal("nudge:false must stay hold-to-move")
	}
	cases := []struct {
		name string
		a    *models.Action
		want int
	}{
		{"unset defaults to 120", &models.Action{}, 120},
		{"below floor clamps to 30", &models.Action{PulseMs: ip(5)}, 30},
		{"above ceiling clamps to 1000", &models.Action{PulseMs: ip(5000)}, 1000},
		{"in range passes through", &models.Action{PulseMs: ip(200)}, 200},
	}
	for _, c := range cases {
		if got := c.a.PulseOr(); got != c.want {
			t.Fatalf("%s: PulseOr = %d, want %d", c.name, got, c.want)
		}
	}
	// A pre-v1.1.0 settings fragment (no nudge fields at all) must
	// decode to hold-to-move with the default pulse.
	var a models.Action
	if err := json.Unmarshal([]byte(`{"type":"move-up","panSpeed":4}`), &a); err != nil {
		t.Fatal(err)
	}
	if a.NudgeOn() || a.PulseOr() != 120 {
		t.Fatalf("legacy action decoded wrong: %+v", a)
	}
	// Nudge applies only to the hold-to-move kinds.
	for _, typ := range []string{"move-up", "move-down-left", "zoom-in", "zoom-out", "focus-in", "focus-out"} {
		if !models.IsMomentaryAction(typ) {
			t.Fatalf("%s should be momentary", typ)
		}
	}
	for _, typ := range []string{"preset-recall", "preset-save", "home", "none", "serial-send", "window-show"} {
		if models.IsMomentaryAction(typ) {
			t.Fatalf("%s should NOT be momentary", typ)
		}
	}
}

// recordingDriver is a test double for the driver registry: it just
// remembers the phases it was called with.
type recordingDriver struct{ phases []string }

func (d *recordingDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	d.phases = append(d.phases, phase)
	return ActionResult{OK: true, Query: "fake " + phase}
}
func (d *recordingDriver) status(cam models.Camera) (bool, string) { return true, "fake" }

func withFakeDriver(t *testing.T) *recordingDriver {
	t.Helper()
	fake := &recordingDriver{}
	old := drivers["ptzoptics-http"]
	drivers["ptzoptics-http"] = fake
	t.Cleanup(func() { drivers["ptzoptics-http"] = old })
	return fake
}

func TestNudgeSendsDriveThenStop(t *testing.T) {
	fake := withFakeDriver(t)
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	a := &models.Action{Type: "move-up", Nudge: boolp(true), PulseMs: ip(40)}

	start := time.Now()
	res := runCameraAction(cam, a, "down", &actionCtx{})
	elapsed := time.Since(start)
	if !res.OK || res.Skipped {
		t.Fatalf("nudge down result = %+v, want OK and not skipped", res)
	}
	if elapsed < 35*time.Millisecond {
		t.Fatalf("nudge returned after %v — the pulse wait did not happen", elapsed)
	}
	if len(fake.phases) != 2 || fake.phases[0] != "down" || fake.phases[1] != "up" {
		t.Fatalf("driver phases = %v, want [down up]", fake.phases)
	}
	// Release sends nothing in nudge mode.
	res = runCameraAction(cam, a, "up", &actionCtx{})
	if !res.Skipped {
		t.Fatalf("nudge up result = %+v, want Skipped", res)
	}
	if len(fake.phases) != 2 {
		t.Fatalf("driver phases after release = %v, want still [down up]", fake.phases)
	}
}

func TestHoldToMoveUnchangedWithoutNudge(t *testing.T) {
	fake := withFakeDriver(t)
	cam := models.Camera{Type: "ptzoptics-http", IP: "127.0.0.1"}
	a := &models.Action{Type: "zoom-in"} // no nudge fields — pre-v1.1.0 behaviour
	runCameraAction(cam, a, "down", &actionCtx{})
	if len(fake.phases) != 1 || fake.phases[0] != "down" {
		t.Fatalf("hold down phases = %v, want [down] only (no auto-stop)", fake.phases)
	}
	runCameraAction(cam, a, "up", &actionCtx{})
	if len(fake.phases) != 2 || fake.phases[1] != "up" {
		t.Fatalf("hold up phases = %v, want [down up]", fake.phases)
	}
	// Nudge set on a one-shot action must not pulse it either.
	fake.phases = nil
	p := &models.Action{Type: "preset-recall", Preset: ip(1), Nudge: boolp(true), PulseMs: ip(30)}
	runCameraAction(cam, p, "down", &actionCtx{})
	if len(fake.phases) != 1 || fake.phases[0] != "down" {
		t.Fatalf("preset phases = %v, want [down] only", fake.phases)
	}
}

// End to end through the real VISCA-over-IP driver: one nudge press
// must put exactly two datagrams on the wire — the drive packet,
// then the stop packet — in that order.
func TestNudgeViscaIPWireSequence(t *testing.T) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port

	cam := models.Camera{Type: "visca-ip", IP: "127.0.0.1", Port: port, Address: 1}
	a := &models.Action{Type: "zoom-in", Speed: ip(1), Nudge: boolp(true), PulseMs: ip(30)}
	res := runCameraAction(cam, a, "down", &actionCtx{})
	if !res.OK || res.Skipped {
		t.Fatalf("nudge down result = %+v", res)
	}
	read := func() []byte {
		buf := make([]byte, 64)
		_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, _, err := pc.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("missing datagram: %v", err)
		}
		return buf[:n]
	}
	gotDrive, gotStop := read(), read()
	wantDrive, wantStop := viscaPacket(cam, a, "down"), viscaPacket(cam, a, "up")
	if string(gotDrive) != string(wantDrive) {
		t.Fatalf("first datagram = %x, want drive packet %x", gotDrive, wantDrive)
	}
	if string(gotStop) != string(wantStop) {
		t.Fatalf("second datagram = %x, want stop packet %x", gotStop, wantStop)
	}
	// And the release must not send a third packet.
	res = runCameraAction(cam, a, "up", &actionCtx{})
	if !res.Skipped {
		t.Fatalf("nudge release result = %+v, want Skipped", res)
	}
	buf := make([]byte, 64)
	_ = pc.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := pc.ReadFromUDP(buf); err == nil {
		t.Fatal("release sent an unexpected extra datagram")
	}
}
