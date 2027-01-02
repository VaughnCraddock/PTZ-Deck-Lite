// conflicts_test.go — tests for the startup conflict check
// (v2.6.0): the process matching (exact names, case-insensitive,
// tier split, PID collection) and the gate's decision flow,
// driven with fakes the same way instance_test.go drives the
// single-instance flow. No test touches a real process list.
package services

import (
	"errors"
	"strings"
	"testing"
)

// ---- matching -------------------------------------------------

func TestFindConflictsMatchesCaseInsensitively(t *testing.T) {
	procs := []procInfo{
		{PID: 10, Name: "STREAMDECK.EXE"},
		{PID: 11, Name: "Companion.exe"},
		{PID: 12, Name: "explorer.exe"},
	}
	got := findConflicts(procs)
	if len(got) != 2 {
		t.Fatalf("want 2 findings, got %d: %+v", len(got), got)
	}
	if got[0].Rule.Display != "Elgato Stream Deck software" || got[0].PIDs[0] != 10 {
		t.Errorf("first finding wrong: %+v", got[0])
	}
	if got[1].Rule.Display != "Bitfocus Companion" || got[1].PIDs[0] != 11 {
		t.Errorf("second finding wrong: %+v", got[1])
	}
}

func TestFindConflictsExactNameOnly(t *testing.T) {
	// Substring lookalikes must NOT match: a helper or an
	// unrelated app with a similar name is not the control app.
	procs := []procInfo{
		{PID: 1, Name: "StreamDeckHelper.exe"},
		{PID: 2, Name: "NotCompanion.exe"},
		{PID: 3, Name: "myobs64.exe"},
		{PID: 4, Name: "StreamDeck.exe.bak"},
	}
	if got := findConflicts(procs); len(got) != 0 {
		t.Fatalf("lookalike names must not match, got %+v", got)
	}
}

func TestFindConflictsCollectsAllPIDs(t *testing.T) {
	procs := []procInfo{
		{PID: 20, Name: "Companion.exe"},
		{PID: 21, Name: "companion.exe"},
		{PID: 22, Name: "Companion.exe"},
	}
	got := findConflicts(procs)
	if len(got) != 1 {
		t.Fatalf("want 1 deduped finding, got %d", len(got))
	}
	if len(got[0].PIDs) != 3 {
		t.Fatalf("want 3 PIDs collected, got %v", got[0].PIDs)
	}
}

func TestFindConflictsTiers(t *testing.T) {
	procs := []procInfo{
		{PID: 1, Name: "obs64.exe"},
		{PID: 2, Name: "StreamDeck.exe"},
		{PID: 3, Name: "Zoom.exe"},
		{PID: 4, Name: "PTZ-Deck-Lite.exe"}, // ourselves: never a conflict
	}
	blocks, warns := splitFindings(findConflicts(procs))
	if len(blocks) != 1 || blocks[0].Rule.Display != "Elgato Stream Deck software" {
		t.Errorf("blocks wrong: %+v", blocks)
	}
	// Zoom is not in the table at all (Vaughn, 2027-01-02):
	// of these processes only OBS warns.
	if len(warns) != 1 || warns[0].Rule.Display != "OBS Studio" {
		t.Errorf("want 1 warn (OBS only; Zoom is not checked), got %+v", warns)
	}
}

func TestFindConflictsEmpty(t *testing.T) {
	if got := findConflicts(nil); len(got) != 0 {
		t.Fatalf("no processes must mean no findings, got %+v", got)
	}
	if got := findConflicts([]procInfo{{PID: 1, Name: "svchost.exe"}}); len(got) != 0 {
		t.Fatalf("unknown processes must be ignored, got %+v", got)
	}
}

// ---- dialog text ----------------------------------------------

func TestBuildBlocksMessageNamesAppsAndChoices(t *testing.T) {
	blocks, warns := splitFindings(findConflicts([]procInfo{
		{PID: 1, Name: "StreamDeck.exe"},
		{PID: 2, Name: "obs64.exe"},
	}))
	msg := buildBlocksMessage(blocks, warns)
	for _, want := range []string{
		"Elgato Stream Deck software", "the Stream Deck",
		"OBS Studio", "will NOT be closed for you",
		"Yes = Close these apps for me",
		"No = I will close them myself",
		"Cancel = Exit PTZ Deck Lite",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("blocks message missing %q:\n%s", want, msg)
		}
	}
}

func TestBuildWarnMessageNamesApps(t *testing.T) {
	_, warns := splitFindings(findConflicts([]procInfo{{PID: 1, Name: "obs64.exe"}}))
	msg := buildWarnMessage(warns)
	for _, want := range []string{"OBS Studio", "camera sources", "OK = Start anyway", "Cancel = Exit"} {
		if !strings.Contains(msg, want) {
			t.Errorf("warn message missing %q:\n%s", want, msg)
		}
	}
}

// ---- the gate flow --------------------------------------------

// fakeConflictDeps builds deps around a scripted scan: each call
// pops the next process list; when the script runs out, the last
// list repeats (an app that never closes).
type fakeConflictDeps struct {
	deps       conflictDeps
	scanScript [][]procInfo
	scanErr    error
	scanCalls  int

	blocksChoice  conflictChoice
	warnAnswer    bool
	recheckAnswer bool
	promptsBlocks int
	promptsWarn   int
	rechecks      int
	closedWith    [][]conflictFinding
	notices       []string
	persists      [][]string
	logs          []string
	scanErrOnCall int // 1-based scan call that returns scanErr; 0 = every call
}

func newFakeConflictDeps(script [][]procInfo) *fakeConflictDeps {
	f := &fakeConflictDeps{scanScript: script, blocksChoice: conflictExit, warnAnswer: true, recheckAnswer: true}
	f.deps = conflictDeps{
		scan: func() ([]procInfo, error) {
			f.scanCalls++
			if f.scanErr != nil && (f.scanErrOnCall == 0 || f.scanCalls == f.scanErrOnCall) {
				return nil, f.scanErr
			}
			if len(f.scanScript) == 0 {
				return nil, nil
			}
			head := f.scanScript[0]
			if len(f.scanScript) > 1 {
				f.scanScript = f.scanScript[1:]
			}
			return head, nil
		},
		promptBlocks: func(blocks, warns []conflictFinding) conflictChoice {
			f.promptsBlocks++
			return f.blocksChoice
		},
		promptRecheck: func() bool { f.rechecks++; return f.recheckAnswer },
		promptWarn: func(warns []conflictFinding) bool {
			f.promptsWarn++
			return f.warnAnswer
		},
		closeApps: func(blocks []conflictFinding) {
			f.closedWith = append(f.closedWith, blocks)
		},
		notify: func(msg string) { f.notices = append(f.notices, msg) },
		persistExit: func(lines []string) {
			f.persists = append(f.persists, append([]string(nil), lines...))
		},
		log: func(format string, args ...any) { f.logs = append(f.logs, format) },
	}
	return f
}

var (
	procsClean   = []procInfo{{PID: 1, Name: "explorer.exe"}}
	procsDeck    = []procInfo{{PID: 5, Name: "StreamDeck.exe"}}
	procsOBS     = []procInfo{{PID: 6, Name: "obs64.exe"}}
	procsDeckOBS = []procInfo{{PID: 5, Name: "StreamDeck.exe"}, {PID: 6, Name: "obs64.exe"}}
)

func TestGateCleanStartProceedsSilently(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsClean})
	if !runConflictGate(f.deps) {
		t.Fatal("clean start must proceed")
	}
	if f.promptsBlocks != 0 || f.promptsWarn != 0 || len(f.closedWith) != 0 {
		t.Errorf("clean start must not prompt or close anything: prompts=%d/%d closed=%d",
			f.promptsBlocks, f.promptsWarn, len(f.closedWith))
	}
}

func TestGateScanErrorFailsOpen(t *testing.T) {
	f := newFakeConflictDeps(nil)
	f.scanErr = errors.New("snapshot unavailable")
	if !runConflictGate(f.deps) {
		t.Fatal("a failed scan must fail OPEN (startup proceeds)")
	}
	if len(f.logs) == 0 {
		t.Error("a failed scan must be logged, never silent")
	}
	if f.promptsBlocks != 0 || len(f.closedWith) != 0 {
		t.Error("a failed scan must not prompt or close anything")
	}
}

func TestGateWarnOnlyContinueAndExit(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsOBS})
	f.warnAnswer = true
	if !runConflictGate(f.deps) {
		t.Fatal("warn + start anyway must proceed")
	}
	f2 := newFakeConflictDeps([][]procInfo{procsOBS})
	f2.warnAnswer = false
	if runConflictGate(f2.deps) {
		t.Fatal("warn + exit must exit")
	}
	if len(f2.notices) != 1 {
		t.Errorf("exit must show the plain notice once, got %d", len(f2.notices))
	}
	if len(f2.closedWith) != 0 {
		t.Error("warn-tier apps must never be closed by the gate")
	}
}

func TestGateBlocksExitClosesNothing(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsDeck})
	f.blocksChoice = conflictExit
	if runConflictGate(f.deps) {
		t.Fatal("blocks + exit must exit")
	}
	if len(f.closedWith) != 0 {
		t.Error("nothing may be closed when the user picks Exit")
	}
	if len(f.notices) != 1 {
		t.Errorf("exit must show the plain notice once, got %d", len(f.notices))
	}
}

func TestGateBlocksDismissedIsExit(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsDeck})
	f.blocksChoice = conflictChoice(99) // dialog dismissed / failed
	if runConflictGate(f.deps) {
		t.Fatal("a dismissed blocks dialog must be treated as Exit")
	}
	if len(f.closedWith) != 0 {
		t.Error("a dismissed dialog must never close apps")
	}
}

func TestGateCloseMyselfThenClean(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsDeck, procsClean})
	f.blocksChoice = conflictCloseMyself
	if !runConflictGate(f.deps) {
		t.Fatal("close-myself then a clean re-check must proceed")
	}
	if f.rechecks != 1 {
		t.Errorf("want exactly 1 re-check pause, got %d", f.rechecks)
	}
	if f.scanCalls != 2 {
		t.Errorf("gate must re-scan after close-myself, scans=%d", f.scanCalls)
	}
	if len(f.closedWith) != 0 {
		t.Error("close-myself must never have the app close anything")
	}
}

func TestGateCloseForMeClosesBlocksOnlyThenRescans(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsDeckOBS, procsOBS})
	f.blocksChoice = conflictCloseForMe
	if !runConflictGate(f.deps) {
		t.Fatal("close-for-me then blocks cleared must proceed")
	}
	if len(f.closedWith) != 1 {
		t.Fatalf("closeApps must be called exactly once, got %d", len(f.closedWith))
	}
	got := f.closedWith[0]
	if len(got) != 1 || got[0].Rule.Display != "Elgato Stream Deck software" {
		t.Errorf("closeApps must receive ONLY the blocks tier (OBS is warn-tier), got %+v", got)
	}
	if f.scanCalls != 2 {
		t.Errorf("gate must re-scan after close-for-me, scans=%d", f.scanCalls)
	}
	// Second scan: only OBS remains -> warn prompt, answered yes.
	if f.promptsWarn != 1 {
		t.Errorf("remaining warn-tier app must still warn after blocks clear, prompts=%d", f.promptsWarn)
	}
}

func TestGateCloseForMeAppStaysRunningThenExit(t *testing.T) {
	// The script never clears: the app ignored the close. The
	// gate must ask again (not loop silently, not proceed), and
	// the user's second answer — Exit — ends it.
	f := newFakeConflictDeps([][]procInfo{procsDeck})
	choices := []conflictChoice{conflictCloseForMe, conflictExit}
	f.deps.promptBlocks = func(blocks, warns []conflictFinding) conflictChoice {
		f.promptsBlocks++
		c := choices[0]
		if len(choices) > 1 {
			choices = choices[1:]
		}
		return c
	}
	if runConflictGate(f.deps) {
		t.Fatal("blocks that never clear + Exit must exit")
	}
	if len(f.closedWith) != 1 {
		t.Errorf("closeApps must be called once (only on the explicit click), got %d", len(f.closedWith))
	}
	if f.promptsBlocks != 2 {
		t.Errorf("gate must re-prompt when the re-scan still finds blocks, prompts=%d", f.promptsBlocks)
	}
}

// ---- review-driven pins (2026-12-19 adversarial review) -------

func TestGateExitPersistsRecord(t *testing.T) {
	// On the exit path the in-memory app log dies with the
	// process, so the gate must hand its record to persistExit —
	// otherwise the detection and the user's choice exist
	// nowhere afterward.
	f := newFakeConflictDeps([][]procInfo{procsDeck})
	f.blocksChoice = conflictExit
	if runConflictGate(f.deps) {
		t.Fatal("blocks + exit must exit")
	}
	if len(f.persists) != 1 {
		t.Fatalf("exit must persist the record exactly once, got %d", len(f.persists))
	}
	joined := strings.Join(f.persists[0], "\n")
	if !strings.Contains(joined, "Elgato Stream Deck software") {
		t.Errorf("persisted record must name the detected app:\n%s", joined)
	}
}

func TestGateWarnExitPersistsRecord(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsOBS})
	f.warnAnswer = false
	if runConflictGate(f.deps) {
		t.Fatal("warn + exit must exit")
	}
	if len(f.persists) != 1 {
		t.Errorf("warn-exit must persist the record once, got %d", len(f.persists))
	}
}

func TestGateProceedDoesNotPersist(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsDeck, procsClean})
	f.blocksChoice = conflictCloseForMe
	if !runConflictGate(f.deps) {
		t.Fatal("close-for-me then clean must proceed")
	}
	if len(f.persists) != 0 {
		t.Error("a proceeding start keeps the in-app log; nothing may be persisted")
	}
}

func TestGateRecheckCancelExits(t *testing.T) {
	f := newFakeConflictDeps([][]procInfo{procsDeck})
	f.blocksChoice = conflictCloseMyself
	f.recheckAnswer = false
	if runConflictGate(f.deps) {
		t.Fatal("cancelling at the re-check pause must exit")
	}
	if f.scanCalls != 1 {
		t.Errorf("no re-scan may happen after a re-check cancel, scans=%d", f.scanCalls)
	}
	if len(f.notices) != 1 || len(f.persists) != 1 {
		t.Errorf("re-check cancel is an exit: notice=%d persist=%d", len(f.notices), len(f.persists))
	}
}

func TestGateRecheckScanErrorExits(t *testing.T) {
	// First scan fine (conflict found), the user acts, then the
	// RE-CHECK scan fails: startup must NOT fail open here —
	// devices are never opened on an unverified state.
	f := newFakeConflictDeps([][]procInfo{procsDeck, procsClean})
	f.scanErr = errors.New("snapshot unavailable")
	f.scanErrOnCall = 2
	f.blocksChoice = conflictCloseMyself
	if runConflictGate(f.deps) {
		t.Fatal("a failed re-check after a confirmed conflict must exit, not proceed")
	}
	if len(f.notices) != 1 || len(f.persists) != 1 {
		t.Errorf("re-check failure exit: notice=%d persist=%d", len(f.notices), len(f.persists))
	}
}

func TestVerifiedAlivePIDsRequiresNameMatch(t *testing.T) {
	f := conflictFinding{
		Rule: conflictRule{Display: "Elgato Stream Deck software", ExeNames: []string{"streamdeck.exe"}},
		PIDs: []uint32{5},
	}
	if got := verifiedAlivePIDs(f, []procInfo{{PID: 5, Name: "StreamDeck.exe"}}); len(got) != 1 {
		t.Errorf("same PID + same name must read alive, got %v", got)
	}
	// The PID-reuse case: the app exited and Windows gave its
	// PID to an unrelated process. PID alone must NOT read alive.
	if got := verifiedAlivePIDs(f, []procInfo{{PID: 5, Name: "Unrelated.exe"}}); len(got) != 0 {
		t.Errorf("a reused PID under another name must NOT read alive, got %v", got)
	}
	if got := verifiedAlivePIDs(f, []procInfo{{PID: 6, Name: "StreamDeck.exe"}}); len(got) != 0 {
		t.Errorf("the app under a NEW pid is not the old finding's pid, got %v", got)
	}
	if got := verifiedAlivePIDs(f, nil); len(got) != 0 {
		t.Errorf("no processes means nothing alive, got %v", got)
	}
}

func TestConflictTableHygiene(t *testing.T) {
	// Matching lowercases both sides, but the table's contract
	// is lowercase .exe names; a malformed row should fail here,
	// not silently never fire in production.
	seen := map[string]bool{}
	for _, r := range conflictTable {
		if r.Display == "" || r.Controls == "" {
			t.Errorf("rule with empty Display/Controls: %+v", r)
		}
		if seen[r.Display] {
			t.Errorf("duplicate Display %q", r.Display)
		}
		seen[r.Display] = true
		if len(r.ExeNames) == 0 {
			t.Errorf("rule %q has no exe names", r.Display)
		}
		for _, e := range r.ExeNames {
			if e != strings.ToLower(e) || !strings.HasSuffix(e, ".exe") {
				t.Errorf("rule %q exe name %q must be lowercase and end in .exe", r.Display, e)
			}
		}
	}
}
