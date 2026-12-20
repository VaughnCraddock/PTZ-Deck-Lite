//go:build !windows

// instance_other.go — the non-Windows instance guard: an OS file
// lock (flock) on a lock file in the settings folder. flock is a
// single atomic operation — two copies racing for it cannot both
// win — and the OS releases the lock when the holding process
// exits OR crashes, so a crashed copy can never block a fresh
// start. The lock file itself is left behind; only the lock on it
// matters.
package services

import (
	"os"
	"path/filepath"
	"syscall"
)

type fileInstanceGuard struct {
	f *os.File
}

func newPlatformInstanceGuard() instanceGuard { return &fileInstanceGuard{} }

func (g *fileInstanceGuard) TryAcquire() (bool, error) {
	if g.f != nil {
		return true, nil // we already hold it (a re-poll after acquiring)
	}
	dir := instanceStateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "instance.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return false, nil // another copy holds the lock
	}
	g.f = f
	return true, nil
}

func (g *fileInstanceGuard) Release() {
	if g.f != nil {
		_ = syscall.Flock(int(g.f.Fd()), syscall.LOCK_UN)
		_ = g.f.Close()
		g.f = nil
	}
}
