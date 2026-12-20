//go:build !windows

// atemusb_other.go — the non-Windows half of the ATEM USB
// transport. USB switcher control is implemented for Windows only
// (atemusb_windows.go, SetupAPI + WinUSB): the shipping target is
// the Windows AV PC the ATEM is plugged into. On any other
// platform, dialing the USB transport fails with a clear,
// plain-language error — never a crash or a hang — so the Linux
// development builds (and the test suite) can exercise the
// transport-selection and error paths honestly. The framing and
// adapter code in atemusb.go is platform-neutral and fully tested
// here; only the raw endpoint access is Windows-only.
package services

import "errors"

// errAtemUSBNeedsWindows is THE error a non-Windows build reports
// for any USB switcher attempt. It is a package-level value so
// tests can pin the exact wording users will see.
var errAtemUSBNeedsWindows = errors.New("USB switcher control needs Windows — this build cannot open the ATEM's USB interface. Use the Ethernet transport, or run PTZ Deck Lite on the Windows PC the ATEM is plugged into")

func dialAtemUSBBulkLink() (atemUSBBulkLink, atemUSBDeviceInfo, error) {
	return nil, atemUSBDeviceInfo{}, errAtemUSBNeedsWindows
}
