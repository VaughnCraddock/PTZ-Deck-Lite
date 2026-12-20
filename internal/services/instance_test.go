package services

// instance_test.go — tests for single-instance enforcement
// (v2.4.0, SETTINGS-APPDATA-DESIGN.md §9). Everything runs on
// fakes: a fake guard whose "other copy" can be told when to exit,
// a fake prompter, and recorded signal/notify calls. No real mutex
// or registry is touched; the real loopback+token endpoint is
// exercised over a real loopback HTTP server on an ephemeral port.

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGuardState is the shared "lock" two fake guards contend
// for. freeAfter is the number of FAILED TryAcquire calls after
// which the current holder "exits" and frees the guard; -1 means
// it never frees.
type fakeGuardState struct {
	held      bool
	freeAfter int
}

type fakeInstanceGuard struct {
	st    *fakeGuardState
	mine  bool
	tries int
}

func (g *fakeInstanceGuard) TryAcquire() (bool, error) {
	if g.mine {
		return true, nil
	}
	if !g.st.held {
		g.st.held = true
		g.mine = true
		return true, nil
	}
	g.tries++
	if g.st.freeAfter >= 0 && g.tries > g.st.freeAfter {
		// The other copy finished stopping: the guard is free.
		g.st.held = true // now held by us
		g.mine = true
		return true, nil
	}
	return false, nil
}

func (g *fakeInstanceGuard) Release() {
	if g.mine {
		g.st.held = false
		g.mine = false
	}
}

type flowRecorder struct {
	prompts  int
	signals  int
	notifies []string
}

func testInstanceDeps(g instanceGuard, rec *flowRecorder, choice promptChoice) instanceDeps {
	return instanceDeps{
		guard: g,
		prompt: func() promptChoice {
			rec.prompts++
			return choice
		},
		signalStop: func() bool {
			rec.signals++
			return true
		},
		notify: func(msg string) { rec.notifies = append(rec.notifies, msg) },
		// Short but real timings: grace ~60 ms, stop wait ~400 ms.
		stopTimeout: 400 * time.Millisecond,
		gracePeriod: 60 * time.Millisecond,
		poll:        5 * time.Millisecond,
		resignal:    20 * time.Millisecond,
	}
}

func heldGuard(freeAfter int) (*fakeInstanceGuard, *fakeGuardState) {
	st := &fakeGuardState{held: true, freeAfter: freeAfter}
	return &fakeInstanceGuard{st: st}, st
}

func TestInstanceFirstCopyAcquiresNoPrompt(t *testing.T) {
	st := &fakeGuardState{freeAfter: -1}
	g := &fakeInstanceGuard{st: st}
	rec := &flowRecorder{}
	if !runInstanceFlow(testInstanceDeps(g, rec, promptNo), false) {
		t.Fatal("first copy should proceed")
	}
	if rec.prompts != 0 || rec.signals != 0 || len(rec.notifies) != 0 {
		t.Fatalf("first copy: prompts=%d signals=%d notifies=%v, want all zero", rec.prompts, rec.signals, rec.notifies)
	}
}

func TestInstanceSecondCopyPromptNo(t *testing.T) {
	g, _ := heldGuard(-1)
	rec := &flowRecorder{}
	if runInstanceFlow(testInstanceDeps(g, rec, promptNo), false) {
		t.Fatal("a second copy whose user said No must not proceed")
	}
	if rec.prompts != 1 {
		t.Fatalf("prompts = %d, want 1", rec.prompts)
	}
	if rec.signals != 0 {
		t.Fatal("No must never signal the running copy to stop")
	}
	if len(rec.notifies) != 0 {
		t.Fatalf("No must exit quietly, notifies = %v", rec.notifies)
	}
}

func TestInstanceSecondCopyPromptCancel(t *testing.T) {
	g, _ := heldGuard(-1)
	rec := &flowRecorder{}
	if runInstanceFlow(testInstanceDeps(g, rec, promptCancel), false) {
		t.Fatal("a second copy whose user cancelled must not proceed")
	}
	if rec.signals != 0 {
		t.Fatal("Cancel must never signal the running copy to stop")
	}
	if len(rec.notifies) != 0 {
		t.Fatalf("Cancel must produce no message at all, notifies = %v", rec.notifies)
	}
}

func TestInstancePromptYesProceedsWhenGuardFrees(t *testing.T) {
	// Held through the grace window (~12 polls), frees during the
	// stop wait: Yes → signal → guard frees → proceed.
	g, _ := heldGuard(20)
	rec := &flowRecorder{}
	if !runInstanceFlow(testInstanceDeps(g, rec, promptYes), false) {
		t.Fatal("Yes + the running copy stops = the new copy should proceed")
	}
	if rec.prompts != 1 || rec.signals < 1 {
		t.Fatalf("prompts=%d signals=%d, want 1 prompt and at least 1 signal", rec.prompts, rec.signals)
	}
	if len(rec.notifies) != 0 {
		t.Fatalf("a successful takeover must not notify failure: %v", rec.notifies)
	}
}

func TestInstancePromptYesTimeoutReportsAndExits(t *testing.T) {
	g, _ := heldGuard(-1) // the running copy never stops (hung)
	rec := &flowRecorder{}
	if runInstanceFlow(testInstanceDeps(g, rec, promptYes), false) {
		t.Fatal("Yes + a hung running copy: the new copy must NOT start")
	}
	// F3: the stop request is RE-SENT while waiting, so a hung copy
	// sees many sends, not one.
	if rec.signals < 2 {
		t.Fatalf("signals = %d, want at least 2 (initial send + re-sends while waiting)", rec.signals)
	}
	if len(rec.notifies) != 1 || !strings.Contains(rec.notifies[0], "did not stop") {
		t.Fatalf("the timeout must be reported plainly, notifies = %v", rec.notifies)
	}
}

func TestInstanceGracePeriodAvoidsPrompt(t *testing.T) {
	// The running copy is already mid-shutdown: the guard frees
	// inside the grace window, so no prompt is ever shown.
	g, _ := heldGuard(3)
	rec := &flowRecorder{}
	if !runInstanceFlow(testInstanceDeps(g, rec, promptYes), false) {
		t.Fatal("guard freeing during grace should let this copy proceed")
	}
	if rec.prompts != 0 || rec.signals != 0 {
		t.Fatalf("prompts=%d signals=%d, want 0 and 0 (no prompt, no signal)", rec.prompts, rec.signals)
	}
}

func TestInstanceRestartWaitNeverPrompts(t *testing.T) {
	// Tray Restart seam: the predecessor is committed to quitting,
	// so a restart-wait copy waits and proceeds — no prompt, even
	// though the guard starts out held.
	g, _ := heldGuard(20)
	rec := &flowRecorder{}
	if !runInstanceFlow(testInstanceDeps(g, rec, promptNo), true) {
		t.Fatal("restart-wait copy should proceed once the predecessor stops")
	}
	if rec.prompts != 0 {
		t.Fatal("a restart-wait copy must never prompt")
	}
	if rec.signals != 0 {
		t.Fatal("a restart-wait copy does not signal — the predecessor is already quitting")
	}
}

func TestInstanceRestartWaitTimeout(t *testing.T) {
	g, _ := heldGuard(-1)
	rec := &flowRecorder{}
	if runInstanceFlow(testInstanceDeps(g, rec, promptNo), true) {
		t.Fatal("restart-wait copy must not start while the predecessor still holds the guard")
	}
	if rec.prompts != 0 {
		t.Fatal("a restart-wait copy must never prompt, even on timeout")
	}
	if len(rec.notifies) != 1 {
		t.Fatalf("the restart timeout must be reported plainly, notifies = %v", rec.notifies)
	}
}

func TestInstanceSimultaneousLaunchExactlyOneWins(t *testing.T) {
	st := &fakeGuardState{freeAfter: -1}
	a := &fakeInstanceGuard{st: st}
	b := &fakeInstanceGuard{st: st}
	gotA, errA := a.TryAcquire()
	gotB, errB := b.TryAcquire()
	if errA != nil || errB != nil {
		t.Fatalf("TryAcquire errors: %v / %v", errA, errB)
	}
	if gotA == gotB {
		t.Fatalf("two simultaneous copies: acquired = %v and %v, want exactly one true", gotA, gotB)
	}
	// A crashed copy releases the guard (the OS does this for the
	// real mutex/flock): a fresh copy can then acquire.
	winner := a
	if !gotA {
		winner = b
	}
	winner.Release() // stands in for the winner's process dying
	c := &fakeInstanceGuard{st: st}
	gotC, err := c.TryAcquire()
	if err != nil || !gotC {
		t.Fatalf("after the holder is gone, a fresh TryAcquire = (%v, %v), want (true, nil)", gotC, err)
	}
}

// --- the stop endpoint: loopback + token, nothing else ---

func swapInstanceQuit(t *testing.T, token string) chan struct{} {
	t.Helper()
	oldToken, oldFunc := instanceToken, instanceQuitFunc
	quitCh := make(chan struct{}, 1)
	instanceToken = token
	instanceQuitFunc = func() { quitCh <- struct{}{} }
	t.Cleanup(func() { instanceToken, instanceQuitFunc = oldToken, oldFunc })
	return quitCh
}

func postInternalQuit(t *testing.T, h http.Handler, remoteAddr, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/internal/quit", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remoteAddr
	if token != "" {
		req.Header.Set("X-PTZ-Instance-Token", token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestInternalQuitEndpointGuards(t *testing.T) {
	quitCh := swapInstanceQuit(t, "tok-123")
	h := routes()
	// Wrong token from loopback: refused, no quit.
	if rec := postInternalQuit(t, h, "127.0.0.1:5000", "tok-WRONG"); rec.Code != 403 {
		t.Fatalf("wrong token: code %d, want 403", rec.Code)
	}
	// Right token from a LAN address: refused, no quit.
	if rec := postInternalQuit(t, h, "192.168.1.50:5000", "tok-123"); rec.Code != 403 {
		t.Fatalf("non-loopback: code %d, want 403", rec.Code)
	}
	// No token at all: refused.
	if rec := postInternalQuit(t, h, "127.0.0.1:5000", ""); rec.Code != 403 {
		t.Fatalf("missing token: code %d, want 403", rec.Code)
	}
	select {
	case <-quitCh:
		t.Fatal("a refused request triggered the quit path")
	case <-time.After(200 * time.Millisecond):
	}
	// Right token from loopback: accepted, and the quit path fires.
	if rec := postInternalQuit(t, h, "127.0.0.1:5000", "tok-123"); rec.Code != 200 {
		t.Fatalf("loopback + token: code %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	select {
	case <-quitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("an accepted stop request never reached the quit path")
	}
}

// End to end on Linux: the real signal sender reads the instance
// file and stops a real running copy's HTTP server.
func TestSignalRunningCopyToStopEndToEnd(t *testing.T) {
	quitCh := swapInstanceQuit(t, "") // writeInstanceFile sets the real token
	dir := t.TempDir()
	t.Setenv("PTZ_SETTINGS", filepath.Join(dir, "settings.json"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: routes()}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	writeInstanceFile(port)
	if instanceToken == "" {
		t.Fatal("writeInstanceFile did not set a token")
	}
	if !signalRunningCopyToStop() {
		t.Fatal("signalRunningCopyToStop should have delivered the stop")
	}
	select {
	case <-quitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("the running copy's quit path never fired")
	}
	// And with no instance file, the signal is undeliverable.
	removeInstanceFile()
	if signalRunningCopyToStop() {
		t.Fatal("with no instance file the signal must report undeliverable")
	}
}
