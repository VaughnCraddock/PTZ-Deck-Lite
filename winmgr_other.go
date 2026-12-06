//go:build !windows

// winmgr_other.go — non-Windows stub for the window-control buttons.
// Moving other apps' windows between displays is a Windows feature;
// elsewhere the editor still loads (empty display/window lists) and the
// buttons report the limitation instead of failing silently.
package main

import "errors"

func platWindowErr() error {
	return errors.New("Window control buttons need the Windows build of PTZ Deck Lite")
}

func platListWindows() []winTarget    { return nil }
func platListDisplays() []displayInfo { return nil }

func platShowFullscreen(hwnd uintptr, d displayInfo) {}
func platMinimize(hwnd uintptr)                      {}
func platParkMinimized(hwnd uintptr, d displayInfo)  {}
