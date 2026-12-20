//go:build !windows

// conflicts_other.go — the non-Windows half of the startup
// conflict check (v2.6.0). There is no process scan on this
// platform: the scan returns an empty list, so the gate finds
// nothing and startup proceeds (Linux/macOS builds run the deck
// in simulation mode anyway — there is no exclusive hardware to
// fight over). The prompts are therefore unreachable here; if
// one ever were called, it prints and takes the safe side
// (exit / do not start), matching prompt_other.go's convention.
package services

import (
	"fmt"
)

func platScanProcesses() ([]procInfo, error) { return nil, nil }

func platPromptConflicts(blocks, warns []conflictFinding) conflictChoice {
	fmt.Println("Conflicting control software is running, and this platform has no prompt. PTZ Deck Lite will exit; close the other apps and start it again.")
	return conflictExit
}

func platPromptConflictRecheck() bool {
	fmt.Println("Close the conflicting apps, then start PTZ Deck Lite again.")
	return false
}

func platPromptConflictWarn(warns []conflictFinding) bool {
	fmt.Println("Software that may interfere is running, and this platform has no prompt. PTZ Deck Lite will exit; close it and start again, or start PTZ Deck Lite first.")
	return false
}

func platCloseConflictApps(blocks []conflictFinding) {
	// Unreachable (the scan finds nothing on this platform);
	// present so the gate's deps wire up on every platform.
}
