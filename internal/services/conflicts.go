// conflicts.go — the startup conflict check (v2.6.0,
// CONFLICT-CHECK-SPEC.md, Sam Sabin's suggestion via Vaughn,
// 2026-12-19).
//
// The problem: on a PC that already runs other control software
// (Elgato's Stream Deck app, Bitfocus Companion, ...), PTZ Deck
// Lite used to start up and immediately fight that software for
// the same hardware, with no warning. A deck, a macro controller
// and a camera can each have only ONE owner at a time, so two
// control apps at once means broken or unpredictable control.
//
// What this file does: BEFORE main() opens any device (deck,
// camera, switcher, serial port, keyboard hook), it scans the
// running processes against the table below. Conflicts come in
// two tiers:
//
//   - tierBlock — the app WILL fight PTZ Deck Lite for control.
//     It must be closed before startup continues. The user picks:
//     close them for me (graceful close first, force kill only
//     if an app will not exit, and only after this click), close
//     them myself (then re-check), or exit PTZ Deck Lite.
//   - tierWarn — the app MAY interfere (OBS holding a camera,
//     Zoom/Teams on the UVC camera). The user is warned and
//     decides: start anyway, or exit. Warn-tier apps are NEVER
//     closed by the "close for me" choice — closing OBS could
//     kill a recording, and that is the user's call to make by
//     hand, not ours.
//
// Every detection and every user choice is written to the app
// log (logf), per the spec.
//
// The matching and the decision flow live here, platform-free,
// so they are unit-tested on any OS (conflicts_test.go). The
// platform halves are small:
//
//	conflicts_windows.go  CreateToolhelp32Snapshot scan,
//	                      MessageBox prompts, WM_CLOSE +
//	                      TerminateProcess closing.
//	conflicts_other.go    no scan (no findings), safe-side
//	                      prompts — Linux/macOS dev builds run
//	                      the deck in simulation mode anyway.
//
// A failed scan on the FIRST check FAILS OPEN: the check logs
// what happened and startup continues. A startup gate that can
// brick the app on a Windows API hiccup would be worse than the
// fights it prevents; the deck-open failure path in deck.go
// still says plainly when a device turns out to be held after
// all. But once a real conflict HAS been found and the user
// acted on it, a re-check that cannot run fails CLOSED (exit):
// devices are never opened on an unverified state. And when
// the gate exits the app, its detections and the user's choice
// are also appended to conflict-log.txt in the settings folder
// — the in-memory app log (log.go) dies with the process on
// that path, so without the file the record the spec asks for
// would exist nowhere.
package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// conflictTier is how hard a conflicting app blocks startup.
type conflictTier int

const (
	tierBlock conflictTier = iota // must close before devices open
	tierWarn                      // may interfere — warn, user decides
)

// conflictRule is one row of the known-conflicts table. To add a
// newly discovered conflicting app, add ONE row here (the spec
// asks for exactly that). ExeNames are process base names,
// matched case-insensitively and EXACTLY (never as a substring —
// "StreamDeckHelper.exe" is not the Stream Deck app).
type conflictRule struct {
	Display  string // name shown to the user
	Controls string // what it fights over, for the dialog + log
	Tier     conflictTier
	ExeNames []string // lowercase .exe base names
}

// conflictTable is the known-conflicts list from the spec.
// Blocks-control rows first, then may-interfere rows.
var conflictTable = []conflictRule{
	{Display: "Elgato Stream Deck software", Controls: "the Stream Deck", Tier: tierBlock,
		ExeNames: []string{"streamdeck.exe"}},
	{Display: "Bitfocus Companion", Controls: "decks and PTZ cameras", Tier: tierBlock,
		ExeNames: []string{"companion.exe"}},
	{Display: "VSDinside / Mirabox Stream Dock software", Controls: "the macro deck", Tier: tierBlock,
		ExeNames: []string{"streamdock.exe", "vsd craft.exe"}},
	{Display: "Loupedeck software", Controls: "the Loupedeck console", Tier: tierBlock,
		ExeNames: []string{"loupedeck.exe", "loupedeck2.exe"}},
	{Display: "ATEM Software Control", Controls: "the ATEM switcher", Tier: tierBlock,
		ExeNames: []string{"atem software control.exe"}},
	{Display: "OBS Studio", Controls: "camera sources", Tier: tierWarn,
		ExeNames: []string{"obs64.exe", "obs32.exe"}},
	// Zoom is deliberately NOT listed (Vaughn, 2027-01-02):
	// Zoom running is the normal state on the hall machines,
	// so it no longer raises the startup warning. The other
	// warn-tier apps are unchanged.
	{Display: "Microsoft Teams", Controls: "the UVC camera", Tier: tierWarn,
		ExeNames: []string{"ms-teams.exe", "teams.exe"}},
	{Display: "PTZOptics camera control app", Controls: "the PTZ camera", Tier: tierWarn,
		ExeNames: []string{"ptzoptics.exe"}},
}

// procInfo is one running process, as the platform scan reports
// it. Name is the executable base name in whatever case the OS
// reported; matching lowercases it.
type procInfo struct {
	PID  uint32
	Name string
}

// conflictFinding is one conflicting app found running: the
// table row it matched and every process ID running it (an app
// can have several processes under one name; they are reported
// and closed as one app).
type conflictFinding struct {
	Rule conflictRule
	PIDs []uint32
}

// findConflicts matches a process list against conflictTable.
// Pure function — the heart of the check, fully unit-tested.
// Findings come back in table order, one per matched rule, with
// all of that app's PIDs collected.
func findConflicts(procs []procInfo) []conflictFinding {
	var out []conflictFinding
	for _, rule := range conflictTable {
		var f *conflictFinding
		for _, p := range procs {
			name := strings.ToLower(strings.TrimSpace(p.Name))
			for _, exe := range rule.ExeNames {
				// Both sides are lowercased: the table asks
				// for lowercase entries, but a future row
				// typed in natural case must not silently
				// never match.
				if name == strings.ToLower(exe) {
					if f == nil {
						out = append(out, conflictFinding{Rule: rule})
						f = &out[len(out)-1]
					}
					f.PIDs = append(f.PIDs, p.PID)
					break
				}
			}
		}
	}
	return out
}

// splitFindings divides findings into the must-close tier and
// the may-interfere tier.
func splitFindings(findings []conflictFinding) (blocks, warns []conflictFinding) {
	for _, f := range findings {
		if f.Rule.Tier == tierBlock {
			blocks = append(blocks, f)
		} else {
			warns = append(warns, f)
		}
	}
	return blocks, warns
}

// verifiedAlivePIDs returns the PIDs from f that a FRESH process
// list still attributes to f's app — same PID *and* same process
// name. A PID alone is never trusted for a close/kill decision:
// the blocks dialog can sit open a long time, the app may exit
// meanwhile, and Windows can hand the freed PID to an unrelated
// process. Any liveness check that feeds WM_CLOSE or
// TerminateProcess goes through here (conflicts_windows.go).
func verifiedAlivePIDs(f conflictFinding, procs []procInfo) []uint32 {
	names := make(map[string]bool, len(f.Rule.ExeNames))
	for _, e := range f.Rule.ExeNames {
		names[strings.ToLower(e)] = true
	}
	var out []uint32
	for _, pid := range f.PIDs {
		for _, p := range procs {
			if p.PID == pid && names[strings.ToLower(strings.TrimSpace(p.Name))] {
				out = append(out, pid)
				break
			}
		}
	}
	return out
}

// conflictChoice is the user's answer to the blocks-tier dialog.
// Anything that is not an explicit CloseForMe or CloseMyself —
// the dialog dismissed, ESC, a failed dialog call — is treated
// as Exit by the flow: the safe side, matching the
// already-running prompt's convention (prompt_windows.go).
type conflictChoice int

const (
	conflictExit conflictChoice = iota
	conflictCloseForMe
	conflictCloseMyself
)

// conflictExitNotice is the plain notice the user gets when PTZ
// Deck Lite exits over a conflict (spec point 3c).
const conflictExitNotice = "PTZ Deck Lite cannot control the equipment until the other apps release it. Close the other control apps, then start PTZ Deck Lite again."

// conflictDeps bundles everything runConflictGate needs, so
// tests drive the whole flow with fakes (same pattern as
// instanceDeps in instance.go).
type conflictDeps struct {
	// scan lists the running processes.
	scan func() ([]procInfo, error)
	// promptBlocks shows the must-close dialog (warn-tier
	// findings are passed so they can be listed as "also
	// running"; they are never part of the closing).
	promptBlocks func(blocks, warns []conflictFinding) conflictChoice
	// promptRecheck is the "close them yourself, then click OK
	// to check again" pause shown after the CloseMyself choice;
	// false means the user chose to exit at that pause instead.
	promptRecheck func() bool
	// promptWarn shows the may-interfere warning; true means
	// "start anyway".
	promptWarn func(warns []conflictFinding) bool
	// closeApps closes the blocks-tier apps: graceful close
	// first, force kill only for apps that will not exit. It is
	// called ONLY after the user explicitly picked CloseForMe.
	closeApps func(blocks []conflictFinding)
	// notify shows a plain notice box (the exit path).
	notify func(msg string)
	// persistExit saves the gate's log lines to disk when the
	// gate exits the app — the in-memory app log dies with the
	// process on that path, so this file copy is the only
	// lasting record of the detection and the choice.
	persistExit func(lines []string)
	// log writes to the app log.
	log func(format string, args ...any)
}

// prodConflictDeps wires the gate to the real platform pieces.
func prodConflictDeps() conflictDeps {
	return conflictDeps{
		scan:          platScanProcesses,
		promptBlocks:  platPromptConflicts,
		promptRecheck: platPromptConflictRecheck,
		promptWarn:    platPromptConflictWarn,
		closeApps:     platCloseConflictApps,
		notify:        platNotifyInstance,
		persistExit:   persistConflictLog,
		log:           logf,
	}
}

// persistConflictLog appends the gate's log lines to
// conflict-log.txt in the settings folder. Best effort: a
// failure is reported through the app log, never fatal — this
// runs on an exit path and must not change it.
func persistConflictLog(lines []string) {
	dir := store.Dir()
	if dir == "" {
		return
	}
	path := filepath.Join(dir, "conflict-log.txt")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		logf("[conflict] Could not save the conflict record to %s: %v", path, err)
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "--- PTZ Deck Lite v%s, %s — startup conflict check; the app exited ---\n", appVersion, time.Now().Format("2006-01-02 15:04:05"))
	for _, l := range lines {
		fmt.Fprintln(f, l)
	}
}

// findingNames renders findings for a log line:
// "Elgato Stream Deck software, Bitfocus Companion".
func findingNames(findings []conflictFinding) string {
	names := make([]string, len(findings))
	for i, f := range findings {
		names[i] = f.Rule.Display
	}
	return strings.Join(names, ", ")
}

// buildBlocksMessage is the must-close dialog text. It names
// each app and what it controls, and spells out which button
// does what (MessageBox button labels are fixed Yes/No/Cancel,
// so the mapping is written into the text, the same approach as
// the already-running prompt).
func buildBlocksMessage(blocks, warns []conflictFinding) string {
	var b strings.Builder
	b.WriteString("Other control software is running that will fight PTZ Deck Lite for the same equipment:\n")
	for _, f := range blocks {
		fmt.Fprintf(&b, "\n• %s — controls %s", f.Rule.Display, f.Rule.Controls)
	}
	b.WriteString("\n\nThese apps must be closed before PTZ Deck Lite opens the equipment.")
	if len(warns) > 0 {
		b.WriteString("\n\nAlso running (may interfere — these will NOT be closed for you):")
		for _, f := range warns {
			fmt.Fprintf(&b, "\n• %s — %s", f.Rule.Display, f.Rule.Controls)
		}
	}
	b.WriteString("\n\nYes = Close these apps for me\nNo = I will close them myself (then re-check)\nCancel = Exit PTZ Deck Lite")
	return b.String()
}

// buildWarnMessage is the may-interfere dialog text.
func buildWarnMessage(warns []conflictFinding) string {
	var b strings.Builder
	b.WriteString("These apps are running and may interfere with PTZ Deck Lite:\n")
	for _, f := range warns {
		fmt.Fprintf(&b, "\n• %s — %s", f.Rule.Display, f.Rule.Controls)
	}
	b.WriteString("\n\nPTZ Deck Lite can start anyway, but the equipment may misbehave while they are running.\n\nOK = Start anyway\nCancel = Exit PTZ Deck Lite")
	return b.String()
}

// runConflictGate is the startup gate. It returns true when
// startup may proceed to open devices, false when the user
// chose to exit. It loops: after the user closes apps (either
// way), it RE-SCANS before returning true, so devices are only
// opened once the blocks tier is actually clear (spec point 4).
func runConflictGate(d conflictDeps) bool {
	// lines collects everything the gate logs, so the exit
	// path can persist the record to disk (see persistExit).
	var lines []string
	log := func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
		d.log(format, args...)
	}
	// exit is the shared exit path: persist the record first,
	// then show the plain notice.
	exit := func() bool {
		d.persistExit(lines)
		d.notify(conflictExitNotice)
		return false
	}
	acted := false // the user has acted on a confirmed conflict
	for {
		procs, err := d.scan()
		if err != nil {
			if acted {
				// A confirmed conflict was acted on; a
				// re-check that cannot run must not wave
				// startup through on an unverified state.
				log("[conflict] The re-check after closing apps could not run (%v) — exiting rather than opening devices on an unverified state.", err)
				return exit()
			}
			// First check: fail open, loudly. A broken scan
			// must never brick a fresh start, but it is
			// never silent either.
			log("[conflict] Startup conflict check could not run (%v) — starting anyway. If another control app is running, it may fight PTZ Deck Lite for the equipment.", err)
			return true
		}
		blocks, warns := splitFindings(findConflicts(procs))
		if len(blocks) == 0 && len(warns) == 0 {
			return true
		}
		if len(blocks) == 0 {
			for _, w := range warns {
				log("[conflict] May interfere: %s (controls %s) is running.", w.Rule.Display, w.Rule.Controls)
			}
			if d.promptWarn(warns) {
				log("[conflict] User chose to start anyway with %s running.", findingNames(warns))
				return true
			}
			log("[conflict] User chose to exit rather than start with %s running.", findingNames(warns))
			return exit()
		}
		for _, f := range blocks {
			log("[conflict] Conflict: %s (controls %s) is running — it must be closed before PTZ Deck Lite opens the equipment.", f.Rule.Display, f.Rule.Controls)
		}
		for _, w := range warns {
			log("[conflict] May interfere: %s (controls %s) is also running.", w.Rule.Display, w.Rule.Controls)
		}
		switch d.promptBlocks(blocks, warns) {
		case conflictCloseForMe:
			log("[conflict] User chose: close the conflicting apps for me (%s).", findingNames(blocks))
			acted = true
			d.closeApps(blocks)
			// Loop: re-scan before any device opens.
		case conflictCloseMyself:
			log("[conflict] User chose: close the conflicting apps themselves (%s).", findingNames(blocks))
			acted = true
			if !d.promptRecheck() {
				log("[conflict] User chose to exit at the re-check pause.")
				return exit()
			}
			// Loop: re-scan before any device opens.
		default:
			// conflictExit, or the dialog dismissed any other
			// way — the safe side is to exit without touching
			// anything.
			log("[conflict] User chose to exit PTZ Deck Lite. %s", conflictExitNotice)
			return exit()
		}
	}
}
