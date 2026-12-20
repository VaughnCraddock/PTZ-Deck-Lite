//go:build windows

// autostart_windows.go — the Windows half of start-on-login: the
// per-user Run key (HKCU\Software\Microsoft\Windows\CurrentVersion\
// Run), value name "PTZ Deck Lite". Per-user on purpose: no admin
// rights needed, and the entry follows the person who turned it on.
// Uses golang.org/x/sys/windows/registry, already a dependency.
package services

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const (
	autostartRunKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	autostartValueName  = "PTZ Deck Lite"
)

type windowsAutostart struct{}

func newPlatformAutostart() autostartManager {
	if hasPackageIdentity() {
		return packagedStartup{}
	}
	return windowsAutostart{}
}

func (windowsAutostart) Enable(command string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autostartRunKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(autostartValueName, command)
}

func (windowsAutostart) Disable() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRunKeyPath, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil // no Run key at all — already off
		}
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(autostartValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	// "Value not present" is success: turning off when already off
	// is not an error.
	return nil
}

func (windowsAutostart) Current() (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(autostartValueName)
	if err != nil {
		return "", false
	}
	return v, true
}
