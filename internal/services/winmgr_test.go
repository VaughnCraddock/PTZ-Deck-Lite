package services

// winmgr_test.go — the window picker. The JW Library media window is
// identified the way the open-source JwlMediaWin tool does it: it is
// the TOPMOST top-level window of the JWLibrary process, while the
// main interface window is not topmost. The old off-primary/largest
// heuristic grabbed the MAIN window when both sat on the primary
// display (field bug, 2026-12-04). These tests pin the topmost-first
// order and pin Zoom's unchanged behaviour.

import "testing"

func testDisplays() []displayInfo {
	return []displayInfo{
		{Index: 1, Name: "Display 1", Primary: true, X: 0, Y: 0, W: 1920, H: 1080},
		{Index: 2, Name: "Display 2", Primary: false, X: 1920, Y: 0, W: 1920, H: 1080},
	}
}

func TestPickJWLibraryTopmostWinsOnPrimary(t *testing.T) {
	rule := ruleFor("jwlibrary", "", "")
	main := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "JW Library", X: 100, Y: 100, W: 1600, H: 900}
	// Per JwlMediaWin the media window also carries "JW Library" in
	// its name — topmost is the discriminator, not the title.
	media := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "JW Library", Topmost: true, X: 200, Y: 200, W: 800, H: 450}
	got := chooseWindow(rule, []winTarget{main, media}, testDisplays())
	if got == nil || !got.Topmost {
		t.Fatalf("expected the topmost media window, got %+v", got)
	}
	// Order must not matter, and an untitled topmost window wins too.
	mediaUntitled := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "", Topmost: true, X: 200, Y: 200, W: 800, H: 450}
	got = chooseWindow(rule, []winTarget{mediaUntitled, main}, testDisplays())
	if got == nil || !got.Topmost {
		t.Fatalf("reversed/untitled: expected the topmost media window, got %+v", got)
	}
}

func TestPickJWLibraryBothUntitledTopmostWins(t *testing.T) {
	rule := ruleFor("jwlibrary", "", "")
	// Field case (2026-12-04, jwfix2): JW Library's WinUI frame
	// windows report an EMPTY Win32 title, so BOTH candidates reach
	// the picker untitled — the main window bigger and on the
	// primary display. Topmost alone must identify the media window.
	main := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "", X: 100, Y: 100, W: 1600, H: 900}
	media := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "", Topmost: true, X: 2100, Y: 100, W: 1920, H: 1080}
	got := chooseWindow(rule, []winTarget{main, media}, testDisplays())
	if got == nil || !got.Topmost {
		t.Fatalf("both untitled: expected the topmost media window, got %+v", got)
	}
	got = chooseWindow(rule, []winTarget{media, main}, testDisplays())
	if got == nil || !got.Topmost {
		t.Fatalf("both untitled, reversed: expected the topmost media window, got %+v", got)
	}
}

func TestPickJWLibraryNoTopmostFallsBackToOffPrimary(t *testing.T) {
	rule := ruleFor("jwlibrary", "", "")
	onPrimary := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "JW Library", X: 100, Y: 100, W: 1600, H: 900}
	offPrimary := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "JW Library", X: 2100, Y: 100, W: 800, H: 450}
	got := chooseWindow(rule, []winTarget{onPrimary, offPrimary}, testDisplays())
	if got == nil || got.X != 2100 {
		t.Fatalf("expected the off-primary window from general scoring, got %+v", got)
	}
}

func TestPickJWLibraryUntitledIsOnlyATiebreak(t *testing.T) {
	rule := ruleFor("jwlibrary", "", "")
	// Exact tie on score and size: the untitled window wins.
	titled := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "Media", X: 100, Y: 100, W: 800, H: 450}
	untitled := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "", X: 300, Y: 100, W: 800, H: 450}
	got := chooseWindow(rule, []winTarget{titled, untitled}, testDisplays())
	if got == nil || got.Title != "" {
		t.Fatalf("expected the untitled window on an exact tie, got %+v", got)
	}
	// But untitled does NOT outrank size: a larger titled window wins.
	big := winTarget{PID: 1, Process: "JWLibrary.exe", Title: "Media", X: 100, Y: 100, W: 1600, H: 900}
	got = chooseWindow(rule, []winTarget{big, untitled}, testDisplays())
	if got == nil || got.Title != "Media" {
		t.Fatalf("untitled tiebreak outranked size: got %+v", got)
	}
}

func TestPickZoomUnchangedByTopmost(t *testing.T) {
	rule := ruleFor("zoom", "", "")
	// Zoom has no preferTopmost: a small topmost window on the primary
	// display must not beat the larger ordinary window.
	big := winTarget{PID: 2, Process: "Zoom.exe", Title: "Zoom Meeting", X: 100, Y: 100, W: 1600, H: 900}
	smallTopmost := winTarget{PID: 2, Process: "Zoom.exe", Title: "", Topmost: true, X: 200, Y: 200, W: 800, H: 450}
	got := chooseWindow(rule, []winTarget{big, smallTopmost}, testDisplays())
	if got == nil || got.Title != "Zoom Meeting" {
		t.Fatalf("zoom picking changed: expected the larger window, got %+v", got)
	}
	// And the off-primary preference still applies to Zoom.
	offPrimary := winTarget{PID: 2, Process: "Zoom.exe", Title: "Zoom Meeting", X: 2100, Y: 100, W: 800, H: 450}
	got = chooseWindow(rule, []winTarget{big, offPrimary}, testDisplays())
	if got == nil || got.X != 2100 {
		t.Fatalf("zoom picking changed: expected the off-primary window, got %+v", got)
	}
}
