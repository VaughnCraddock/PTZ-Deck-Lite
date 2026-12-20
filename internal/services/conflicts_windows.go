//go:build windows

// conflicts_windows.go — the Windows half of the startup
// conflict check (v2.6.0, CONFLICT-CHECK-SPEC.md): the process
// scan (CreateToolhelp32Snapshot, per the spec), the MessageBox
// prompts (same lazy-DLL pattern as prompt_windows.go), and the
// close-them-for-me action — WM_CLOSE to the app's windows
// first, a wait, and TerminateProcess only for apps that will
// not exit. All of it is behind the conflictDeps seams in
// conflicts.go, so the decision flow is tested without Windows.
package services

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

var (
	procCreateToolhelpSnapshot = kernel32DLL.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW        = kernel32DLL.NewProc("Process32FirstW")
	procProcess32NextW         = kernel32DLL.NewProc("Process32NextW")
	procTerminateProcess       = kernel32DLL.NewProc("TerminateProcess")
)

const (
	th32csSnapProcess = 0x00000002 // TH32CS_SNAPPROCESS
	processTerminate  = 0x000001   // PROCESS_TERMINATE

	confMbOKCancel    = uintptr(0x00000001) // MB_OKCANCEL
	confMbIconWarning = uintptr(0x00000030) // MB_ICONWARNING
	confIDOK          = 1                   // IDOK
	confIDCancel      = 2                   // IDCANCEL

	// How long "close for me" waits for an app to exit after
	// WM_CLOSE before it force-kills, and the poll interval
	// while waiting. Five seconds: Electron-class apps
	// (Companion) can take a few seconds to unload cleanly,
	// and a kill mid-shutdown can corrupt the target app's
	// own config.
	conflictCloseGrace = 5 * time.Second
	conflictClosePoll  = 150 * time.Millisecond
)

// processEntry32W mirrors PROCESSENTRY32W (Toolhelp). DwSize
// must be set to the struct size before Process32FirstW.
type processEntry32W struct {
	DwSize              uint32
	CntUsage            uint32
	Th32ProcessID       uint32
	Th32DefaultHeapID   uintptr
	Th32ModuleID        uint32
	CntThreads          uint32
	Th32ParentProcessID uint32
	PcPriClassBase      int32
	DwFlags             uint32
	SzExeFile           [260]uint16
}

// platScanProcesses lists the running processes via a Toolhelp
// snapshot. A failure is returned as an error — the gate treats
// it as "check could not run" and fails open (see conflicts.go).
func platScanProcesses() ([]procInfo, error) {
	h, _, callErr := procCreateToolhelpSnapshot.Call(th32csSnapProcess, 0)
	if h == 0 || h == ^uintptr(0) {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot: %v", callErr)
	}
	defer procCloseHandle.Call(h)
	var entry processEntry32W
	entry.DwSize = uint32(unsafe.Sizeof(entry))
	r, _, callErr := procProcess32FirstW.Call(h, uintptr(unsafe.Pointer(&entry)))
	if r == 0 {
		return nil, fmt.Errorf("Process32FirstW: %v", callErr)
	}
	var out []procInfo
	for {
		out = append(out, procInfo{
			PID:  entry.Th32ProcessID,
			Name: syscall.UTF16ToString(entry.SzExeFile[:]),
		})
		entry.DwSize = uint32(unsafe.Sizeof(entry))
		r, _, callErr := procProcess32NextW.Call(h, uintptr(unsafe.Pointer(&entry)))
		if r == 0 {
			// ERROR_NO_MORE_FILES (18) is the normal end of
			// the list. Any other error means the snapshot
			// was cut short mid-read: fail the scan rather
			// than hand back a partial list that looks
			// clean.
			if errno, ok := callErr.(syscall.Errno); ok && errno != 18 {
				return nil, fmt.Errorf("Process32NextW stopped mid-list: %v", callErr)
			}
			break
		}
	}
	return out, nil
}

// platPromptConflicts is the must-close dialog: Yes = close for
// me, No = close them myself, anything else (Cancel, ESC, the
// dialog closed, a failed call) = exit.
func platPromptConflicts(blocks, warns []conflictFinding) conflictChoice {
	r := platMessageBox(buildBlocksMessage(blocks, warns), "PTZ Deck Lite",
		mbYesNoCancel|confMbIconWarning|mbSetForeground)
	switch r {
	case idYes:
		return conflictCloseForMe
	case idNo:
		return conflictCloseMyself
	default:
		return conflictExit
	}
}

// platPromptConflictRecheck is the pause after "I will close
// them myself": the user closes the apps, then clicks OK and
// the gate re-scans. Cancel exits instead — without an exit on
// this dialog, a user who cannot close an app (elevated, stuck)
// could only loop through re-checks to reach one.
func platPromptConflictRecheck() bool {
	r := platMessageBox("Close the apps listed, then click OK to check again.\n\nClick Cancel to exit PTZ Deck Lite instead.", "PTZ Deck Lite",
		confMbOKCancel|mbIconInformation|mbSetForeground)
	return r == confIDOK
}

// platPromptConflictWarn is the may-interfere warning: OK =
// start anyway, Cancel = exit. A dialog that could not be
// shown at all (result 0 — e.g. no interactive desktop yet on
// a start-on-login launch) must not become a hard exit the
// user never chose: the warn tier only ever warns, so that
// case logs the failure and starts anyway.
func platPromptConflictWarn(warns []conflictFinding) bool {
	r := platMessageBox(buildWarnMessage(warns), "PTZ Deck Lite",
		confMbOKCancel|confMbIconWarning|mbSetForeground)
	switch r {
	case confIDOK:
		return true
	case confIDCancel:
		return false
	default:
		logf("[conflict] The may-interfere warning dialog could not be shown — starting anyway (warning only).")
		return true
	}
}

// postCloseToProcessWindows sends WM_CLOSE to every top-level
// window owned by pid — the polite way to ask an app to exit,
// the same as clicking its X button.
func postCloseToProcessWindows(pid uint32) {
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid == pid {
			procPostMessage.Call(hwnd, wmClose, 0, 0)
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
}

// terminateProcess force-kills pid. True when the kill call
// itself succeeded (the caller re-checks liveness separately).
func terminateProcess(pid uint32) bool {
	h, _, _ := procOpenProcess.Call(processTerminate|processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer procCloseHandle.Call(h)
	r, _, _ := procTerminateProcess.Call(h, 0)
	return r != 0
}

// platCloseConflictApps closes the blocks-tier apps the user
// picked "close for me" for: WM_CLOSE to each app's windows,
// a grace wait, then TerminateProcess for the survivors. Every
// app's outcome is logged. It never touches warn-tier apps
// (the gate only ever passes blocks), and never our own
// process.
//
// The findings handed in came from a scan taken BEFORE a
// dialog that may have sat open a long time, so nothing is
// closed on their say-so: the targets are re-verified against
// a FRESH snapshot first, and every liveness decision after
// that goes through verifiedAlivePIDs (PID *and* process
// name). A PID freed when an app exits can be reused by an
// unrelated process — closing or killing on a stale PID could
// take down an innocent app.
func platCloseConflictApps(blocks []conflictFinding) {
	own := uint32(os.Getpid())
	fresh, err := platScanProcesses()
	if err != nil {
		logf("[conflict] Could not re-check the running apps before closing anything (%v) — nothing was closed. Close the apps by hand, or restart PTZ Deck Lite and try again.", err)
		return
	}
	current := make(map[string]conflictFinding)
	for _, f := range findConflicts(fresh) {
		current[f.Rule.Display] = f
	}
	var live []conflictFinding
	for _, f := range blocks {
		cf, ok := current[f.Rule.Display]
		if !ok {
			logf("[conflict] %s is no longer running — nothing to close.", f.Rule.Display)
			continue
		}
		live = append(live, cf)
	}
	// Polite pass: WM_CLOSE to every target's windows.
	targets := 0
	for _, f := range live {
		for _, pid := range f.PIDs {
			if pid == own {
				logf("[conflict] Skipped closing our own process while closing %s.", f.Rule.Display)
				continue
			}
			targets++
			postCloseToProcessWindows(pid)
		}
	}
	if targets == 0 {
		return
	}
	// aliveNow re-scans and reports, per finding, the PIDs
	// still running under that app's own name.
	aliveNow := func() (map[string][]uint32, error) {
		procs, err := platScanProcesses()
		if err != nil {
			return nil, err
		}
		out := make(map[string][]uint32, len(live))
		for _, f := range live {
			out[f.Rule.Display] = verifiedAlivePIDs(f, procs)
		}
		return out, nil
	}
	// Grace period: poll until every target has exited.
	deadline := time.Now().Add(conflictCloseGrace)
	var alive map[string][]uint32
	for {
		a, err := aliveNow()
		if err != nil {
			logf("[conflict] Could not re-check whether the apps closed (%v) — leaving them as they are.", err)
			return
		}
		alive = a
		anyLeft := false
		for _, pids := range alive {
			if len(pids) > 0 {
				anyLeft = true
			}
		}
		if !anyLeft || time.Now().After(deadline) {
			break
		}
		time.Sleep(conflictClosePoll)
	}
	// Force-kill the survivors — the PIDs in `alive` were
	// name-verified at the last poll, moments ago.
	forced := make(map[uint32]bool)
	for _, f := range live {
		for _, pid := range alive[f.Rule.Display] {
			if terminateProcess(pid) {
				forced[pid] = true
			}
		}
	}
	verifyFailed := false
	if len(forced) > 0 {
		time.Sleep(300 * time.Millisecond)
		if a, err := aliveNow(); err == nil {
			alive = a
		} else {
			// Do not guess: if the verification scan failed,
			// the log says so instead of reporting a kill
			// that may not have happened (or vice versa).
			verifyFailed = true
		}
	}
	for _, f := range live {
		wasForced := false
		for _, pid := range f.PIDs {
			if forced[pid] {
				wasForced = true
			}
		}
		still := len(alive[f.Rule.Display]) > 0
		switch {
		case verifyFailed && wasForced:
			logf("[conflict] %s was force-closed, but the result could not be verified.", f.Rule.Display)
		case still:
			logf("[conflict] Could not close %s — it is still running (it may be running as administrator). It must be closed by hand.", f.Rule.Display)
		case wasForced:
			logf("[conflict] %s did not exit when asked, so it was force-closed.", f.Rule.Display)
		default:
			logf("[conflict] Closed %s.", f.Rule.Display)
		}
	}
}
