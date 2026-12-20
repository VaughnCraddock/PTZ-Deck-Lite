//go:build !windows

// tray_other.go — non-Windows stub for the system tray.
// Only the Windows build has a tray icon (the shipping target); on
// Linux/macOS dev builds startTray does nothing and the app runs in
// the console exactly as it always has.
package services

// startTray is a no-op outside Windows.
func startTray(a trayActions) {}
