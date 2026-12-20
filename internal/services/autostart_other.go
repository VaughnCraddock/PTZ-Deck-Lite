//go:build !windows

// autostart_other.go — start-on-login is a Windows feature (the
// per-user Run key); other platforms answer with a plain error so
// the Settings toggle says so honestly instead of pretending.
package services

import (
	"errors"
)

var errAutostartUnsupported = errors.New("start on login is only supported on Windows")

type unsupportedAutostart struct{}

func newPlatformAutostart() autostartManager { return unsupportedAutostart{} }

func (unsupportedAutostart) Enable(string) error { return errAutostartUnsupported }
func (unsupportedAutostart) Disable() error      { return errAutostartUnsupported }
func (unsupportedAutostart) Current() (string, bool) {
	return "", false
}

func hasPackageIdentity() bool       { return false }
func configureStoreLaunch(bool) bool { return false }
