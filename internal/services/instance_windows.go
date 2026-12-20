//go:build windows

// instance_windows.go — the Windows instance guard: a named mutex.
// CreateMutex is a single atomic operation, so two copies launched
// the same moment cannot both be told they created it — exactly
// one gets ERROR_ALREADY_EXISTS. The mutex is a kernel object tied
// to the process: when the running copy exits OR crashes, the OS
// destroys it once the last handle closes, so a crashed copy can
// never block a fresh start.
package services

import (
	"golang.org/x/sys/windows"
)

const instanceMutexName = "PTZDeckLite-SingleInstance"

type windowsInstanceGuard struct {
	handle windows.Handle
}

func newPlatformInstanceGuard() instanceGuard { return &windowsInstanceGuard{} }

func (g *windowsInstanceGuard) TryAcquire() (bool, error) {
	if g.handle != 0 {
		return true, nil // we already hold it (a re-poll after acquiring)
	}
	name, err := windows.UTF16PtrFromString(instanceMutexName)
	if err != nil {
		return false, err
	}
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			// Another copy created it first. CreateMutex still
			// handed us a handle to it — close it so this copy
			// holds nothing, and report "not acquired".
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			return false, nil
		}
		return false, err
	}
	g.handle = h
	return true, nil
}

func (g *windowsInstanceGuard) Release() {
	if g.handle != 0 {
		_ = windows.CloseHandle(g.handle)
		g.handle = 0
	}
}
