# Feature request — window control buttons (Vaughn, 2026-12-04, at the Kingdom Hall)

New button action family: manage other apps' second windows on a chosen
display, for the hall AV setup (JW Library + Zoom feeding the hall monitors
through the same PC the Stream Deck and ATEM are plugged into).

## Button 1 — JW Library second window to fullscreen
- Press: find JW Library's second (media/presentation) window and make it
  appear FULLSCREEN on the selected display.
- The button config lets the user SELECT the display number it targets.

## Button 2 — Zoom second window toggle
- Press once: Zoom's second window goes fullscreen on that SAME display,
  and JW Library's second window is minimized.
- Press again (toggle off): the Zoom window leaves the secondary display
  and comes back minimized onto the main display.
- ASSUMPTION to confirm with Vaughn: on toggle-off, JW Library's window
  returns fullscreen on the display (that is the natural reading of the
  toggle, but he did not say it outright).

## Implementation notes (for build time)
- Windows-only, pure Go via user32.dll lazy DLL calls (no cgo):
  EnumWindows / GetWindowText / GetClassName / GetWindowThreadProcessId,
  ShowWindow, SetWindowPos, EnumDisplayMonitors for the display picker.
- Window identity: pick from a live list of open windows in the editor
  (process + title + class), stored as a match rule per button — JW
  Library's media window title varies with content, so match on process
  and window class, not an exact title. Zoom's second window likewise
  (Zoom.exe, its meeting-window class).
- New action type in the editor, e.g. "window" with modes:
  show-fullscreen (app/window rule + display #) and toggle-pair
  (window A vs window B + display #).
- State for the toggle lives in the app (which window is currently up).

## Status
BUILT 2026-12-04 (same evening, at Vaughn's go) and shipped in
PTZ-Deck-Lite-features-2026-12-04.zip (Drive, Custom Apps > PTZ Deck
Lite, exe PTZ-Deck-Lite-fixed3.exe). Includes: window-show and
window-toggle action types, per-button Program display dropdown fed by
/api/displays, open-window picker for custom rules (/api/windows),
quick-pick buttons for both features. Also in that build: the VISCA
preset offset (app preset 1 -> camera preset 0) and the Startup
preset dropdown (editor, Stream Deck section; on launch the app
recalls the chosen preset; unset defaults to preset 1, "None" = off).
NOT yet field-verified: the second-window picking heuristic (prefer
the match living off the primary display, then largest) needs a real
test on the hall PC with JW Library and Zoom open; the custom window
picker is the fallback if the wrong window gets picked.
