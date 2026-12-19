# Feature spec: startup conflict check

Source: Sam Sabin's suggestion, relayed by Vaughn 2026-12-19.
Status: BUILT in v2.6.0 (2026-12-19), released on its own
(Vaughn's call, 2026-12-19) rather than riding with the Setup
Wizard; the wizard moves to v2.7.0. Implementation:
conflicts.go (table, matching, gate flow), conflicts_windows.go
(scan, prompts, closing), conflicts_other.go, conflicts_test.go.

## Problem
On a PC that already runs other control software, PTZ Deck Lite starts and
immediately fights that software for the same hardware, with no warning.
Sam hit this with the Elgato Stream Deck software and Bitfocus Companion
running. The deck, the macro controllers, and the camera can each have only
one owner at a time (HID devices and serial COM ports are exclusive), so
two control apps running at once means broken or unpredictable control.

## Required behavior
1. At startup, before opening any device, scan the running processes
   against a known-conflicts list.
2. Also treat a failed device open (access denied / device busy) as a
   conflict signal, even if no known process matched.
3. If conflicts are found, show a dialog before the main UI that:
   - names each conflicting application and what it controls (deck,
     macro controller, camera),
   - offers three choices:
     a. "Close these apps for me" - PTZ Deck Lite closes them: graceful
        close first (WM_CLOSE to the main window), force kill only if an
        app does not exit, and only after the user clicks this option.
     b. "I will close them myself" - user closes them manually; a
        Re-check button re-runs the scan before continuing.
     c. "Exit PTZ Deck Lite" - quits with the plain notice that PTZ Deck
        Lite cannot control the equipment until the other apps release it.
4. After the conflicts clear, re-check once more before opening devices.
   If a device still cannot be opened, say so plainly and log it.
5. Log every detection and the user's choice to the app log.

## Known-conflicts list (initial)
Blocks control (must close):
- Elgato Stream Deck software (StreamDeck.exe)
- Bitfocus Companion (Companion.exe) - controls decks AND PTZ cameras
- VSDinside / Mirabox deck software
- Loupedeck software
- ATEM Software Control (switcher control)

May interfere (warn, user decides):
- OBS Studio (camera sources, deck plugins)
- Zoom / Teams holding the UVC camera
- PTZOptics or other vendor camera-control apps

## Implementation notes
- Windows process scan in Go via CreateToolhelp32Snapshot; match on
  process name, case-insensitive.
- Keep the list in one table in code so new conflicting apps are a
  one-line addition.
- Stretch goal, not in first version: mid-run detection if the deck is
  taken over while PTZ Deck Lite is already running.
