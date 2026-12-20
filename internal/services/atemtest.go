// atemtest.go — the REAL ATEM connection test (v2.1.0), the twin of
// cameratest.go. "Connected" on the dashboard means the switcher
// completed the ATEM handshake and reported its state — product
// name, model, and which input is on Program — never just "a port
// was open". The test is read-only: handshake and state readback
// cannot switch anything. (The design's optional "safe test
// command" — re-selecting the current Preview input — is available
// from the same readback data and changes nothing on air; the plain
// handshake test is what runs automatically.)
package services

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

type switcherTestResult struct {
	OK       bool   `json:"ok"`
	Message  string `json:"message"`
	Name     string `json:"name,omitempty"`  // switcher product name, e.g. "ATEM Mini"
	Model    string `json:"model,omitempty"` // same source as Name on ATEMs (the _pin string)
	Program  int    `json:"program"`
	Preview  int    `json:"preview"`
	TestedAt string `json:"testedAt"`
}

var (
	swTestMu   sync.Mutex
	lastSwTest *switcherTestResult
)

// testSwitcher verifies the configured switcher. When the manager
// already holds a live session to the same target, its continuously
// updated state IS the readback; otherwise a one-shot handshake is
// performed (this is also what the Settings test button exercises
// before switcher control is enabled).
func testSwitcher(sw models.Switcher) switcherTestResult {
	res := switcherTestResult{TestedAt: time.Now().Format(time.RFC3339)}
	// USB needs no address (the ATEM is the one plugged into this
	// PC); Ethernet without one can only be a setup mistake.
	if strings.TrimSpace(strings.ToLower(sw.Transport)) != "usb" && strings.TrimSpace(sw.Address) == "" {
		res.Message = "No ATEM address set — type one in Settings or scan for the switcher"
		return res
	}
	target := atemTargetAddress(sw)
	finish := func(st atemState) switcherTestResult {
		res.OK = true
		res.Name = st.ProductName
		res.Model = st.ProductName
		res.Program = st.Program
		res.Preview = st.Preview
		res.Message = fmt.Sprintf("ATEM answered at %s — %s, program is input %d (%s), preview input %d (%s)",
			target, defStr(st.ProductName, "ATEM switcher"), st.Program, st.inputName(st.Program), st.Preview, st.inputName(st.Preview))
		return res
	}
	// USB, once switcher control is ENABLED, belongs to the live
	// session manager alone: only one process may claim the
	// device, and on Windows both opens share read/write, so an
	// independent test dial during the manager's handshake window
	// or retry sleeps could interleave init/atom streams with the
	// live session. The test therefore derives its result from the
	// manager's current state instead of dialling. (A DISABLED USB
	// switcher has no manager session to defer to, so the Settings
	// test before enabling still probes directly, below.)
	if sw.Enabled && models.SwitcherTransportIsUSB(sw) {
		if st, ok := switcherClient.connectedTo(target); ok && st.Connected {
			return finish(st)
		}
		if ferr := switcherClient.lastFailure(target); ferr != "" {
			res.Message = "ATEM over USB is not connected — " + ferr
		} else {
			res.Message = "ATEM over USB is not connected yet — the app is still trying; check the USB cable and that the ATEM is on"
		}
		return res
	}
	if st, ok := switcherClient.connectedTo(target); ok && st.Connected {
		return finish(st)
	}
	// The probe goes through the same transport factory as the live
	// session (dialAtemTransport), so the test proves the wire the
	// buttons will actually use — Ethernet or USB alike.
	st, err := atemProbeSwitcher(sw, 900*time.Millisecond)
	if err != nil {
		if models.SwitcherTransportIsUSB(sw) {
			// The probe's underlying errors already carry the
			// plain-language reason (driver missing, device
			// busy, needs Windows…); a "No ATEM answer" prefix
			// would misdescribe all of those.
			res.Message = err.Error()
		} else {
			res.Message = "No ATEM answer at " + target + ": " + err.Error()
		}
		return res
	}
	return finish(st)
}

// runSwitcherTestNow tests the configured switcher, stores the
// result for the status API, and — on success — remembers the
// switcher's reported name in settings, which is what the
// moved-ATEM detection compares future scans against.
func runSwitcherTestNow() switcherTestResult {
	stateMu.Lock()
	sw := settings.Switcher
	stateMu.Unlock()
	r := testSwitcher(sw)
	swTestMu.Lock()
	changed := lastSwTest == nil || lastSwTest.OK != r.OK
	lastSwTest = &r
	swTestMu.Unlock()
	// Log transitions only — the periodic re-test runs every
	// minute, and a switcher that is simply off must not evict the
	// activity log one FAILED line at a time. (Review finding #2.)
	if r.OK {
		if changed {
			logf("[test] Switcher test: OK — %s", r.Message)
		}
		if r.Name != "" && r.Name != sw.Name {
			stateMu.Lock()
			settings.Switcher.Name = r.Name
			s := settings
			stateMu.Unlock()
			_ = store.Save(s)
		}
	} else if changed {
		logf("[test] Switcher test: FAILED — %s", r.Message)
	}
	return r
}

func lastSwitcherTest() *switcherTestResult {
	swTestMu.Lock()
	defer swTestMu.Unlock()
	return lastSwTest
}

// startSwitcherTestLoop mirrors the camera test loop: once shortly
// after startup, then about once a minute — but only while a
// switcher address is configured, so the card stays honest without
// spraying handshakes when no ATEM exists.
func startSwitcherTestLoop() {
	go func() {
		time.Sleep(1200 * time.Millisecond)
		maybeTestSwitcher()
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for range t.C {
			maybeTestSwitcher()
		}
	}()
}

func maybeTestSwitcher() {
	stateMu.Lock()
	runnable := false
	if settings != nil {
		// Ethernet: only when an address is configured. USB: the
		// ATEM is either plugged into this PC or it is not — the
		// test is what finds out, so it runs whenever USB is the
		// chosen transport.
		runnable = strings.TrimSpace(settings.Switcher.Address) != "" ||
			strings.TrimSpace(strings.ToLower(settings.Switcher.Transport)) == "usb"
	}
	stateMu.Unlock()
	if runnable {
		runSwitcherTestNow()
	}
}
