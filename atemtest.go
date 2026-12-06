// atemtest.go — the REAL ATEM connection test (v2.1.0), the twin of
// cameratest.go. "Connected" on the dashboard means the switcher
// completed the ATEM handshake and reported its state — product
// name, model, and which input is on Program — never just "a port
// was open". The test is read-only: handshake and state readback
// cannot switch anything. (The design's optional "safe test
// command" — re-selecting the current Preview input — is available
// from the same readback data and changes nothing on air; the plain
// handshake test is what runs automatically.)
package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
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
func testSwitcher(sw Switcher) switcherTestResult {
	res := switcherTestResult{TestedAt: time.Now().Format(time.RFC3339)}
	if strings.TrimSpace(sw.Address) == "" {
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
	if st, ok := switcherClient.connectedTo(target); ok && st.Connected {
		return finish(st)
	}
	st, err := atemProbeState(target, 900*time.Millisecond)
	if err != nil {
		res.Message = "No ATEM answer at " + target + ": " + err.Error()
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
			_ = saveSettings(s)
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
	addr := ""
	if settings != nil {
		addr = strings.TrimSpace(settings.Switcher.Address)
	}
	stateMu.Unlock()
	if addr != "" {
		runSwitcherTestNow()
	}
}
