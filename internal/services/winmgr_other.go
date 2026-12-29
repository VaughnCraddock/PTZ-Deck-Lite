//go:build !windows

// winmgr_other.go — non-Windows stub for the window-control buttons.
// Moving other apps' windows between displays is a Windows feature;
// elsewhere the editor still loads (empty display/window lists) and the
// buttons report the limitation instead of failing silently.
package services

import "errors"

func platWindowErr() error {
	return errors.New("Window control buttons need the Windows build of PTZ Deck Lite")
}

// platOpenFolder: opening a folder in the OS file manager is a
// Windows feature for now (v2.4.0); the Settings view still shows
// the settings file path as text on other platforms.
func platOpenFolder(dir string) error {
	return errors.New("Opening the settings folder is not supported on this platform — your settings file path is shown above")
}

func platListWindows() []winTarget    { return nil }
func platListDisplays() []displayInfo { return nil }

func platShowFullscreen(hwnd uintptr, d displayInfo) {}
func platMinimize(hwnd uintptr)                      {}
func platMaximize(hwnd uintptr)                      {}
func platParkMinimized(hwnd uintptr, d displayInfo)  {}
