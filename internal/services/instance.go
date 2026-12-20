// instance.go — single-instance enforcement (v2.4.0,
// SETTINGS-APPDATA-DESIGN.md §9).
//
// Two copies of the app must never run at once: they would fight
// over the Stream Deck, the serial port, the cameras and the web
// port. The first thing main() does is run runInstanceFlow:
//
//   - This copy acquires the instance guard → it is the only copy;
//     startup proceeds.
//   - The guard is held → another copy is running. After a short
//     grace retry (the other copy may be mid-shutdown already),
//     the user is ASKED: stop the running copy and start this one?
//     Yes → the running copy is asked to stop gracefully (see the
//     loopback+token signal below) and this copy waits for the
//     guard to free — acquiring it is the proof the old copy is
//     fully gone. No / Cancel → this copy exits quietly and the
//     running copy is never touched.
//   - A tray Restart relaunch (restartWaitArg) never prompts: its
//     predecessor launched it BECAUSE it is quitting, so the new
//     copy just waits for the guard to free.
//
// Detection sits behind the instanceGuard interface so tests use
// fakes and never touch a real mutex/lock. The Windows guard is a
// named mutex (instance_windows.go) — a mutex dies with its
// process, so a crashed copy can never block a fresh start. Other
// platforms use an OS file lock on a lock file in the settings
// folder (instance_other.go), which the OS likewise releases when
// the process dies.
//
// The graceful-stop signal is deliberately NOT reachable from the
// LAN: the running copy writes a small instance file into the
// settings folder ({port, per-run random token, pid}) and serves
// POST /api/internal/quit, which only accepts LOOPBACK requests
// presenting that token, and triggers the exact same quit path as
// the tray's Quit.
package services

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// instanceGuard is the "only one copy" lock. TryAcquire must be
// atomic — two copies launched the same moment must not both win
// (the platform primitives provide that: mutex creation and file
// locking are single operations, not check-then-create).
type instanceGuard interface {
	TryAcquire() (acquired bool, err error)
	Release()
}

// instanceProd is the live platform guard. Tests swap in fakes.
var instanceProd instanceGuard = newPlatformInstanceGuard()

// promptChoice is the three-way answer to the already-running
// prompt. Cancel (including the dialog being dismissed any other
// way) means: no action at all, this copy exits quietly.
type promptChoice int

const (
	promptYes promptChoice = iota
	promptNo
	promptCancel
)

// Platform prompt/notify, behind vars so tests can fake them. The
// Windows prompter is a Yes/No/Cancel MessageBox; the non-Windows
// one prints the question and returns promptCancel (the safe side:
// no action, quiet exit).
var (
	promptAlreadyRunning  = platPromptAlreadyRunning
	notifyInstanceMessage = platNotifyInstance
)

// Timing for the flow (named constants, per §9): how long a second
// copy waits for the running copy to stop after asking it to, how
// long it quietly retries before prompting at all (a predecessor
// mid-shutdown frees the guard inside this window and no prompt is
// ever shown), and the poll interval while waiting.
const (
	instanceStopTimeout  = 10 * time.Second
	instanceGracePeriod  = 1500 * time.Millisecond
	instancePollInterval = 200 * time.Millisecond
	// How often a waiting copy re-sends its stop request while the
	// running copy is stopping (F3): frequent enough that a request
	// lost to the running copy's startup window is retried within a
	// second or so, rare enough not to hammer its web server.
	instanceResignalInterval = 1 * time.Second
)

// instanceDeps bundles everything runInstanceFlow needs, so tests
// drive the whole flow with fakes and short timeouts.
type instanceDeps struct {
	guard       instanceGuard
	prompt      func() promptChoice
	signalStop  func() bool // true = the stop request was delivered
	notify      func(msg string)
	stopTimeout time.Duration
	gracePeriod time.Duration
	poll        time.Duration
	// resignal is how often the stop request is RE-SENT while
	// waiting for the running copy to stop (v2.4.0 fix pass, F3):
	// a single send can be lost — above all when it lands while
	// the running copy is still starting up and its quit handler
	// is not wired yet (it now answers 503 then, which the sender
	// reads as "not delivered").
	resignal time.Duration
}

func prodInstanceDeps() instanceDeps {
	return instanceDeps{
		guard:      instanceProd,
		prompt:     func() promptChoice { return promptAlreadyRunning() },
		signalStop: signalRunningCopyToStop,
		notify: func(msg string) {
			logf("[app] %s", msg)
			notifyInstanceMessage(msg)
		},
		stopTimeout: instanceStopTimeout,
		gracePeriod: instanceGracePeriod,
		poll:        instancePollInterval,
		resignal:    instanceResignalInterval,
	}
}

// waitForGuard polls TryAcquire until the guard is acquired or the
// timeout passes. Acquiring is the proof the other copy is fully
// gone (its process released the guard on the way out).
func waitForGuard(d instanceDeps, timeout time.Duration) bool {
	start := time.Now()
	for {
		if acquired, err := d.guard.TryAcquire(); err == nil && acquired {
			return true
		}
		if time.Since(start) >= timeout {
			return false
		}
		time.Sleep(d.poll)
	}
}

// waitForGuardResignalling is waitForGuard plus periodic re-sends
// of the stop request (F3). The first send has already happened in
// runInstanceFlow; this re-sends every d.resignal until the guard
// frees or the timeout passes.
func waitForGuardResignalling(d instanceDeps, timeout time.Duration) bool {
	interval := d.resignal
	if interval <= 0 {
		interval = instanceResignalInterval
	}
	start := time.Now()
	lastSignal := start
	for {
		if acquired, err := d.guard.TryAcquire(); err == nil && acquired {
			return true
		}
		if time.Since(start) >= timeout {
			return false
		}
		if time.Since(lastSignal) >= interval {
			d.signalStop()
			lastSignal = time.Now()
		}
		time.Sleep(d.poll)
	}
}

// runInstanceFlow is the single-instance decision, run FIRST in
// main(). It returns true when this copy may proceed with startup
// (the guard is held by us), false when it must exit without
// starting anything.
func runInstanceFlow(d instanceDeps, restartWait bool) bool {
	if acquired, err := d.guard.TryAcquire(); err == nil && acquired {
		return true
	} else if err != nil {
		// The guard itself failed (not "another copy holds it"):
		// say so plainly and run anyway — a broken lock must not
		// brick the app at a hall. This is the one path where two
		// copies could coexist, and it takes a platform failure,
		// not a normal launch.
		logf("[app] WARNING: the single-instance check failed (%v) — starting anyway", err)
		return true
	}
	// Another copy holds the guard.
	if restartWait {
		// Tray Restart seam: our predecessor launched us and is
		// already committed to quitting. Never prompt — just wait
		// for it to finish stopping.
		if waitForGuard(d, d.stopTimeout) {
			return true
		}
		d.notify("The previous copy of PTZ Deck Lite did not stop in time, so this copy will close. The running copy has not been changed.")
		return false
	}
	// Brief grace retry before prompting: if the running copy is
	// already mid-shutdown (its user just quit it, or a restart is
	// in flight), the guard frees here and no prompt ever appears.
	if waitForGuard(d, d.gracePeriod) {
		return true
	}
	switch d.prompt() {
	case promptYes:
		// Ask the running copy to stop gracefully, and keep asking
		// while we wait (F3): one send can be lost — e.g. it lands
		// while the running copy is still starting up and cannot
		// accept it yet. A missing or stale instance file means no
		// send can be delivered — that is treated exactly like a
		// hung copy: wait the full timeout, then report plainly.
		// Never force-kill.
		d.signalStop()
		if waitForGuardResignalling(d, d.stopTimeout) {
			return true
		}
		d.notify("PTZ Deck Lite is still running and did not stop, so this copy will close. Nothing was force-closed.")
		return false
	default:
		// No and Cancel both leave the running copy untouched and
		// exit quietly — Cancel with no message of any kind.
		return false
	}
}

// --- the instance file + stop signal ---

// instanceFile is the small record the running copy leaves in the
// settings folder so a second copy can ask it to stop: where its
// web server listens, the per-run random token the stop endpoint
// demands, and its pid (for humans reading the file, nothing more).
type instanceFile struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

// instanceToken is THIS run's token, set by writeInstanceFile and
// checked by POST /api/internal/quit. Empty means no file was
// written, and the endpoint then refuses every request.
var instanceToken string

// instanceQuitFunc is wired by main() to the same requestQuit the
// tray's Quit uses, so an accepted stop request runs the exact
// tray-Quit shutdown sequence.
var instanceQuitFunc func()

// instanceStateDir is the folder the instance file and the
// non-Windows lock file live in: the settings file's folder.
func instanceStateDir() string {
	if v := os.Getenv("PTZ_SETTINGS"); v != "" {
		return filepath.Dir(v)
	}
	return store.Dir()
}

func instanceFilePath() string {
	return filepath.Join(instanceStateDir(), "instance.json")
}

// writeInstanceFile records this run's port + a fresh random token.
// A failure is logged plainly and leaves instanceToken empty (the
// stop endpoint then refuses everything — the safe side).
func writeInstanceFile(port int) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		logf("[app] Could not create the single-instance token: %v", err)
		return
	}
	f := instanceFile{Port: port, Token: hex.EncodeToString(raw), PID: os.Getpid()}
	data, err := json.Marshal(f)
	if err != nil {
		return
	}
	if err := os.MkdirAll(instanceStateDir(), 0o755); err != nil {
		logf("[app] Could not write the instance file: %v", err)
		return
	}
	// The file carries the stop token, so it is owner-only (0600).
	// os.WriteFile does NOT change the permissions of a file that
	// already exists, so chmod explicitly after writing — a file
	// left by an older build at 0644 must not stay world-readable
	// (v2.4.0 fix pass, F6).
	path := instanceFilePath()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		logf("[app] Could not write the instance file: %v", err)
		return
	}
	if err := os.Chmod(path, 0o600); err != nil {
		logf("[app] Could not restrict the instance file's permissions: %v", err)
		return
	}
	instanceToken = f.Token
}

// removeInstanceFile deletes this run's instance file on clean
// shutdown, so no stale file outlives the copy it describes. (A
// stale file after a crash is harmless: its token matches nothing
// running, and the stop flow treats an undeliverable signal as a
// hung copy — wait, report, exit.)
func removeInstanceFile() {
	_ = os.Remove(instanceFilePath())
	instanceToken = ""
}

// signalRunningCopyToStop reads the instance file and POSTs the
// stop request to the running copy's loopback endpoint with its
// token. False means the signal could not be delivered (no file,
// unreadable file, request failed, or the copy refused).
func signalRunningCopyToStop() bool {
	data, err := os.ReadFile(instanceFilePath())
	if err != nil {
		return false
	}
	var f instanceFile
	if err := json.Unmarshal(data, &f); err != nil || f.Port < 1 || f.Port > 65535 || f.Token == "" {
		return false
	}
	req, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("http://127.0.0.1:%d/api/internal/quit", f.Port), strings.NewReader("{}"))
	if err != nil {
		return false
	}
	// The API guard requires a JSON content type on every POST.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-PTZ-Instance-Token", f.Token)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// instanceTokenOK reports whether a presented token is this run's
// token (constant-time compare; an empty run token matches
// nothing, not even an empty presented one).
func instanceTokenOK(presented string) bool {
	if instanceToken == "" || presented == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(presented), []byte(instanceToken)) == 1
}
