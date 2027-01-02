// winmgr.go — window-control buttons: put another app's window
// fullscreen on a chosen display (the hall's program display), and
// toggle two apps' windows on that display. Built for the Kingdom Hall
// AV setup Vaughn described 2026-12-04: JW Library's second window
// lives on the front-of-hall display; a Zoom button swaps Zoom's second
// window in (JW Library minimizes) and back out again.
//
// The platform halves live in winmgr_windows.go (real Win32 calls) and
// winmgr_other.go (stubs — window control is a Windows feature; the app
// still runs elsewhere, these buttons just report the limitation).
package services

import (
	"fmt"
	"strings"

	"ptzdecklite/internal/models"
)

// winTarget is one visible top-level window on the machine.
type winTarget struct {
	HWND      uintptr `json:"-"`
	PID       uint32  `json:"pid"`
	Process   string  `json:"process"` // exe base name, e.g. "Zoom.exe"
	Title     string  `json:"title"`
	Class     string  `json:"class"`
	X, Y      int32   `json:"-"`
	W, H      int32   `json:"-"`
	Minimized bool    `json:"minimized"`
	Topmost   bool    `json:"topmost"` // WS_EX_TOPMOST in the extended window style
}

// displayInfo is one monitor, numbered the way the editor's dropdown
// shows it (1-based, enumeration order, primary flagged).
type displayInfo struct {
	Index   int    `json:"index"`
	Name    string `json:"name"`
	Primary bool   `json:"primary"`
	X, Y    int32  `json:"-"`
	W       int32  `json:"width"`
	H       int32  `json:"height"`
}

// winRule selects windows: by process (substring, case-insensitive,
// spaces ignored) and optionally by a title substring.
//
// preferTopmost marks apps whose SECOND window runs always-on-top
// while the main window does not. Verified for JW Library by the
// open-source JwlMediaWin tool (AntonyCorbett, MIT), which manages
// exactly this window: the JW Library media window is the topmost
// top-level window of the JWLibrary process; the main interface
// window is not topmost. The off-primary-display heuristic alone
// grabs the main window when both windows sit on the primary
// display (field bug, 2026-12-04), so topmost outranks it.
// preferUntitled/mainTitle survive only as a low tiebreak for the
// same rule.
type winRule struct {
	label          string
	process        string
	titlePart      string
	preferTopmost  bool
	preferUntitled bool
	mainTitle      string
}

func ruleFor(app, process, title string) winRule {
	switch app {
	case "zoom":
		// v3.13.0: match the meeting window by title, exactly
		// like Vaughn's proven custom entry (Zoom.exe + "Zoom
		// meeting"). The old process-only rule matched every
		// Zoom window, and the general scoring could pick the
		// "Zoom Workplace" landing window instead of the
		// running meeting (field report, 2027-01-01).
		return winRule{label: "Zoom meeting window", process: "zoom.exe", titlePart: "Zoom meeting"}
	case "custom":
		return winRule{label: "custom window (" + process + ")", process: process, titlePart: title}
	default: // "jwlibrary" and anything unset
		return winRule{label: "JW Library second window", process: "jwlibrary", preferTopmost: true, preferUntitled: true, mainTitle: "JW Library"}
	}
}

func normProc(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "")
}

func (r winRule) matches(w winTarget) bool {
	if r.process == "" {
		return false
	}
	if !strings.Contains(normProc(w.Process), normProc(r.process)) {
		return false
	}
	if r.titlePart != "" && !strings.Contains(strings.ToLower(w.Title), strings.ToLower(r.titlePart)) {
		return false
	}
	return true
}

// pickWindow chooses the best matching window from the live window
// list. Apps like JW Library and Zoom hold several windows (main +
// second); see chooseWindow for how the second one is identified.
func pickWindow(rule winRule, displays []displayInfo) *winTarget {
	var matches []winTarget
	for _, w := range platListWindows() {
		if rule.matches(w) {
			matches = append(matches, w)
		}
	}
	return chooseWindow(rule, matches, displays)
}

// chooseWindow picks among already-matched windows. Order of signals:
//  1. preferTopmost rules (JW Library): a topmost match is the media
//     window — restrict the pool to topmost matches when any exist.
//  2. General scoring: a window parked off the primary display
//     (where second windows usually live), then not-minimized, then
//     the largest.
//  3. preferUntitled rules: on an exact score+size tie, an untitled
//     window beats one carrying the app's main title.
func chooseWindow(rule winRule, matches []winTarget, displays []displayInfo) *winTarget {
	if len(matches) == 0 {
		return nil
	}
	if len(matches) == 1 {
		return &matches[0]
	}
	pool := matches
	if rule.preferTopmost {
		var topmost []winTarget
		for _, w := range matches {
			if w.Topmost {
				topmost = append(topmost, w)
			}
		}
		if len(topmost) > 0 {
			pool = topmost
		}
	}
	primary := primaryDisplay(displays)
	best := 0
	bestScore := -1
	for i, w := range pool {
		score := 0
		if primary != nil && !rectCenterIn(w.X, w.Y, w.W, w.H, *primary) {
			score += 2 // already living on a side display: likely the second window
		}
		if !w.Minimized {
			score++
		}
		better := score > bestScore ||
			(score == bestScore && w.W*w.H > pool[best].W*pool[best].H)
		if !better && score == bestScore && w.W*w.H == pool[best].W*pool[best].H && rule.preferUntitled {
			// Low tiebreak: prefer untitled over the main title.
			if strings.TrimSpace(w.Title) == "" && strings.TrimSpace(pool[best].Title) != "" {
				better = true
			}
		}
		if better {
			best, bestScore = i, score
		}
	}
	return &pool[best]
}

// logPick records which window a window action picked, for field
// diagnosis in the in-page activity log.
func logPick(rule winRule, w *winTarget, target *displayInfo) {
	if w == nil {
		logf("[window] %s: no matching window found", rule.label)
		return
	}
	title := strings.TrimSpace(w.Title)
	if title == "" {
		title = "(no title)"
	}
	onDisplay := 0
	if target != nil {
		onDisplay = target.Index
	}
	logf("[window] %s: picked process=%s title=%q class=%s minimized=%v topmost=%v -> display %d",
		rule.label, w.Process, title, w.Class, w.Minimized, w.Topmost, onDisplay)
}

func primaryDisplay(displays []displayInfo) *displayInfo {
	for i := range displays {
		if displays[i].Primary {
			return &displays[i]
		}
	}
	if len(displays) > 0 {
		return &displays[0]
	}
	return nil
}

// resolveDisplay turns the button's saved 1-based display number into a
// display, defaulting to the first non-primary display (the usual
// program display) when unset or no longer present.
func resolveDisplay(want *int, displays []displayInfo) *displayInfo {
	if len(displays) == 0 {
		return nil
	}
	if want != nil {
		for i := range displays {
			if displays[i].Index == *want {
				return &displays[i]
			}
		}
	}
	for i := range displays {
		if !displays[i].Primary {
			return &displays[i]
		}
	}
	return &displays[0]
}

func rectCenterIn(x, y, w, h int32, d displayInfo) bool {
	cx, cy := x+w/2, y+h/2
	return cx >= d.X && cx < d.X+d.W && cy >= d.Y && cy < d.Y+d.H
}

// windowOnDisplay reports whether the window is up (not minimized) and
// sitting on the given display — the toggle's state check.
func windowOnDisplay(w *winTarget, d *displayInfo) bool {
	if w == nil || d == nil || w.Minimized {
		return false
	}
	return rectCenterIn(w.X, w.Y, w.W, w.H, *d)
}

// runWindowAction executes a window-control button press. These are
// one-shot actions: only the press ("down") does anything.
func runWindowAction(a *models.Action, phase string) ActionResult {
	if phase != "down" {
		return ActionResult{OK: true, Skipped: true}
	}
	if err := platWindowErr(); err != nil {
		return ActionResult{OK: false, Error: err.Error()}
	}
	displays := platListDisplays()
	target := resolveDisplay(a.WinDisplay, displays)
	if target == nil {
		return ActionResult{OK: false, Error: "No displays found"}
	}
	ruleA := ruleFor(a.WinApp, a.WinProcess, a.WinTitle)

	switch a.Type {
	case "window-minimize", "window-maximize":
		// v3.11.0 macro buttons: minimize / maximize the picked
		// window in place (no display move — that is window-show's
		// job). The window is picked by the same rule as the other
		// window actions.
		w := pickWindow(ruleA, displays)
		logPick(ruleA, w, target)
		if w == nil {
			return ActionResult{OK: false, Error: fmt.Sprintf("%s not found — is the app open?", ruleA.label)}
		}
		if a.Type == "window-minimize" {
			platMinimize(w.HWND)
			return ActionResult{OK: true, Query: fmt.Sprintf("%s minimized", ruleA.label)}
		}
		platMaximize(w.HWND)
		return ActionResult{OK: true, Query: fmt.Sprintf("%s maximized", ruleA.label)}

	case "window-show":
		w := pickWindow(ruleA, displays)
		logPick(ruleA, w, target)
		if w == nil {
			return ActionResult{OK: false, Error: fmt.Sprintf("%s not found — is the app open with its second window showing?", ruleA.label)}
		}
		platShowFullscreen(w.HWND, *target)
		return ActionResult{OK: true, Query: fmt.Sprintf("%s fullscreen on display %d", ruleA.label, target.Index)}

	case "window-toggle":
		ruleB := ruleFor(a.WinApp2, a.WinProcess2, a.WinTitle2)
		winA := pickWindow(ruleA, displays)
		logPick(ruleA, winA, target)
		winB := pickWindow(ruleB, displays)
		logPick(ruleB, winB, target)
		if winA == nil && winB == nil {
			return ActionResult{OK: false, Error: fmt.Sprintf("Neither %s nor %s was found — are the apps open?", ruleA.label, ruleB.label)}
		}
		if windowOnDisplay(winA, target) {
			// A is up on the program display: park A minimized on the
			// main display and bring B back fullscreen.
			if winA != nil {
				if p := primaryDisplay(displays); p != nil {
					platParkMinimized(winA.HWND, *p)
				}
			}
			if winB != nil {
				platShowFullscreen(winB.HWND, *target)
			}
			return ActionResult{OK: true, Query: fmt.Sprintf("%s parked, %s back on display %d", ruleA.label, ruleB.label, target.Index)}
		}
		// B (or nothing) is up: minimize B, put A fullscreen.
		if winB != nil {
			platMinimize(winB.HWND)
		}
		if winA == nil {
			return ActionResult{OK: false, Error: fmt.Sprintf("%s not found — is the app open with its second window showing?", ruleA.label)}
		}
		platShowFullscreen(winA.HWND, *target)
		return ActionResult{OK: true, Query: fmt.Sprintf("%s fullscreen on display %d, %s minimized", ruleA.label, target.Index, ruleB.label)}
	}
	return ActionResult{OK: false, Error: "Unknown window action"}
}
