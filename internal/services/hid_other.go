//go:build !windows

// hid_other.go — the non-Windows half of the deck plumbing.
// On Linux/macOS builds there is no deck transport yet, so the app runs in
// simulation mode: the editor, camera drivers and Test buttons all work,
// only the physical deck stays dark. The shipping target is Windows
// (hid_windows.go); Linux builds exist for development and API testing.
// The "//go:build !windows" line means "compile this file everywhere
// EXCEPT Windows" — the mirror image of hid_windows.go.
package services

// Non-Windows builds run the deck in simulation mode (the editor and all
// camera drivers still work). The shipping target is Windows; Linux builds
// are used for development and API testing.
func init() {
	hidEnumerateFn = func() []hidDeviceInfo { return nil }
	hidOpenFn = func(path string) (hidTransport, error) {
		return nil, errNoHID
	}
}

var errNoHID = &simpleError{"no HID transport on this platform"}

type simpleError struct{ s string }

func (e *simpleError) Error() string { return e.s }
