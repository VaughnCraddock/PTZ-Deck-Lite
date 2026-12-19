# PTZ Deck Lite — Number Pad Mode Design (v2.5.0)

Status: implemented in v2.5.0 (2026-12-13, Vaughn's direction).
Number Pad Mode turns the number pad of a full-size keyboard into a
second control surface: each of the 17 pad keys can carry the same
kind of assignment as a Stream Deck button (label, symbol, colour,
picture, any action), and a small always-on-top assistant window
shows the pad layout with each key's picture and label.

**No default assignments (Vaughn's standing rule, same as the
dials in v2.3.0):** every pad key starts unassigned ("Not set") and
does nothing — it does not even swallow the keystroke — until the
user assigns it in the editor. The mode itself also defaults OFF:
with the mode off the app installs no keyboard hook and touches
nothing about the keyboard.

## 1. Key identification — scan codes, not virtual keys

Windows reports two different identities for a key press:

- a **virtual-key code** (VK), which is what the key *means* after
  the keyboard layout and modifier state are applied, and
- a **scan code** plus an **extended flag**, which is *which
  physical key* was pressed.

The VK is useless for identifying pad keys. With NumLock on,
NumPad7 reports `VK_NUMPAD7`; with NumLock off, the very same
physical key reports `VK_HOME`. Any design keyed on VKs would have
to chase NumLock state and would break the moment the user toggles
it. The scan code does not change: NumPad7 is scan code `0x47`
with the extended flag **clear** in both NumLock states.

The one ambiguity scan codes have is the navigation cluster
(Home / End / arrows / PgUp / PgDn / Insert / Delete), which reuses
the same scan codes as the pad — and that is exactly what the
extended flag separates: the nav-cluster keys report the same scan
code with the extended flag **set**. So a pad key is identified by
the pair *(scan code, extended flag)*:

| # | Key | Scan | Ext | | # | Key | Scan | Ext |
|---|---|---|---|---|---|---|---|
| 0 | NumLock | 0x45 | – | | 9 | Num5 | 0x4C | – |
| 1 | Divide (/) | 0x35 | ✓ | | 10 | Num6 | 0x4D | – |
| 2 | Multiply (*) | 0x37 | – | | 11 | Num1 | 0x4F | – |
| 3 | Subtract (−) | 0x4A | – | | 12 | Num2 | 0x50 | – |
| 4 | Num7 | 0x47 | – | | 13 | Num3 | 0x51 | – |
| 5 | Num8 | 0x48 | – | | 14 | Enter | 0x1C | ✓ |
| 6 | Num9 | 0x49 | – | | 15 | Num0 | 0x52 | – |
| 7 | Add (+) | 0x4E | – | | 16 | Decimal (.) | 0x53 | – |
| 8 | Num4 | 0x4B | – | | | | | |

(17 keys, indices 0–16 in the order above — physical grid order,
left to right, top to bottom, with Add and Enter counted once at
their top-left cell.) The two extended pad keys are exactly the two
that need it: pad Divide (0x35 extended) vs the main keyboard's `/`
(0x35, not extended), and pad Enter (0x1C extended) vs the main
Enter (0x1C, not extended). NumLock itself is 0x45 not extended;
some keyboards report it with the extended flag set instead, so the
lookup accepts 0x45 with **either** flag value (no nav-cluster key
uses 0x45, so this is unambiguous and safe).

The mapping is a pure function (`padKeyIndex(scan, extended)`) over
a static table (`padKeys` in numpad.go) and is unit-tested for all
17 keys plus the nav-cluster collisions (Home = 0x47 extended must
NOT match, main Enter = 0x1C not extended must NOT match, and so
on).

### NumLock behaviour in this mode

- Identity never depends on NumLock (scan codes, above).
- An **assigned** pad key fires its action whether NumLock is on
  or off, and its keystrokes are swallowed (section 2), so NumLock
  state is irrelevant to it.
- An **unassigned** pad key is never touched: it passes through to
  Windows untouched and behaves exactly as it normally would —
  a digit with NumLock on, a navigation key with NumLock off.
- The pad's own NumLock key is itself assignable like any other
  pad key. If the user assigns it, pressing it fires the action and
  no longer toggles NumLock (the keystroke is swallowed). That is
  the user's explicit choice; unassigned, it toggles NumLock as
  usual.

## 2. Capture / swallow rules

The hook is a Windows low-level keyboard hook (`WH_KEYBOARD_LL`).
For every key event it reads the `KBDLLHOOKSTRUCT` and decides —
in the pure function `numPadController.decide`, shared by the real
hook and the unit tests:

1. **Injected keys are never captured.** If the event carries
   `LLKHF_INJECTED` (synthetic input from macro software, on-screen
   keyboards, or this app's own tooling), it passes through. This
   prevents capture loops and means the mode never fights other
   input software.
2. **Not a pad key** (scan/ext pair not in the table) → pass
   through.
3. **Pad key, unassigned** → pass through, completely: the
   keystroke behaves exactly as Windows normally would (digit or
   nav key, per NumLock).
4. **Pad key, assigned** → **swallow** both the press and the
   release (the hook callback returns non-zero instead of calling
   `CallNextHookEx`), so no digit or nav keystroke leaks into
   whatever application has focus — a hall operator must never
   type "777" into a presentation by moving a camera. The event is
   enqueued for dispatch (section 3).

"Assigned" means the key's stored button has an action whose type
is set and is not `"none"`. A key with only a label/picture but the
"— Nothing —" action counts as unassigned and passes through.

The callback itself does no work beyond decide + enqueue: no
camera I/O, no logging, no allocation-heavy work. Low-level hooks
have a system timeout; a slow callback gets the hook silently
removed by Windows, so dispatch happens on a dedicated goroutine
(section 3).

## 3. Dispatch — the same doorway as deck buttons

Accepted events are handed to one dispatch goroutine, which runs
a per-key state machine:

- **Press** of a key that is not logically down: mark down,
  dispatch phase `"down"`.
- **Press** of a key already logically down: keyboard auto-repeat —
  ignored (the hook still swallowed it, so the repeat does not
  leak, but no second dispatch happens).
- **Release** of a key that is logically down: mark up, dispatch
  phase `"up"`.
- **Release** of a key that is not logically down: ignored (can
  happen if the mode was enabled while the key was already held).

**Queue and drop policy (rewritten in the v2.5.0 fix pass — the
first build's policy failed adversarial review).** The first build
queued EVERY swallowed event (auto-repeats included) on one
128-entry queue and suppressed repeats later, in the state
machine. A held key floods ~30 repeats/sec; one slow dispatch
(2.5 s camera timeout) filled the queue, the physical release was
dropped, and the camera moved forever. The fixed design:

- **Transition gate at enqueue.** The controller tracks each key's
  EFFECTIVE state (dispatched state + queued transitions) under a
  mutex, synchronously in the enqueue path. An event that is not a
  state transition — an auto-repeat press, a stray release —
  consumes NO queue space. Only genuine transitions are queued, so
  the queue can only ever hold real press/release edges.
- **Two queues, releases first.** Genuine presses go to the press
  queue (128 entries). Releases and dead-man releaseAll ops go to
  a priority queue the dispatch goroutine always drains first.
  Pending releases are bounded (at most one per key, by the gate),
  so a release is **undroppable**: it always gets processed once
  the dispatch in flight finishes. releaseAll rides the same
  priority path, so the rescue never queues behind press backlog.
- **Per-key sequence numbers.** Each queued transition carries a
  per-key sequence. A release that overtakes its own press (it can
  — priority queue) is DEFERRED and runs immediately after its
  press is processed, so per-key order is always press-then-
  release. A releaseAll VOIDS every still-queued transition for
  every key: a press enqueued before the rescue but not yet
  dispatched is skipped when reached, so nothing queued earlier
  can start a camera moving after the rescue.
- **Drops are loud, never silent.** Only a genuine PRESS can still
  drop (a pathological flood of real transitions across many keys
  during a stalled dispatch). A dropped press reverts the key's
  effective state (the next repeat retries; the eventual release
  is suppressed as stray), increments a counter reported in
  `/api/status` (`numPad.droppedEvents`), and writes a throttled
  warning line to the activity log.

Regression coverage: `TestNumPadProbeAReleaseSurvivesRepeatFlood`,
`TestNumPadProbeBReleaseAllPriority`, and
`TestNumPadDroppedPressesAreCounted` replicate the reviewer's
probes (stalled dispatcher + repeat flood + release; releaseAll
against a stalled, backed-up queue; counted overflow).

Dispatch itself mirrors `handleKey` (server.go) exactly: it builds
the same `actionCtx` (serial device, switcher, and a save-position
closure that stores onto the pad button) and calls
`runCameraAction` with the pad key's stored `*Action`, source
`"numpad"`. So every driver — and nudge pulses, ATEM actions,
window actions, serial sends — behaves for a pad key exactly as
for a deck button, including hold-to-move: momentary actions
(`move-*` / `zoom-*` / `focus-*`) start on `"down"` and stop on
`"up"`.

### Dead-man safety

If the app loses track of a held key, a camera must never be left
moving. Whenever any of these happens while pad keys are logically
down, the controller first fires the `"up"` dispatch for every
down key (a releaseAll op on the priority queue — it runs before
any further press is dispatched, voids anything still queued, and
the caller waits until the ups have actually been dispatched):

- the mode is toggled off (Settings view, tray, or a settings
  save/import that changes assignments),
- the hook is stopped for any reason,
- the app shuts down (the quit path calls the numpad shutdown
  alongside the dial engine's `StopAll`),
- the single-instance handoff: the outgoing copy's shutdown runs
  the same quit path, so it releases its keys (and unhooks) before
  it exits; the incoming copy installs its own hook only after it
  has acquired the instance guard — there is never a moment with
  two of this app's hooks capturing.

## 4. Hook lifecycle and failure modes

- **Install:** when the mode is on — at startup if the saved
  setting says on, and at the moment it is toggled on. The hook
  lives on a dedicated OS thread that also owns the assistant
  window (section 5) and runs a standard Win32 message loop,
  which `WH_KEYBOARD_LL` requires.
- **Uninstall:** when the mode is toggled off, on app shutdown,
  and (via the shutdown path) during the single-instance handoff.
- **Failure is reported honestly, never papered over.** If
  `SetWindowsHookExW` fails (or the hook thread cannot start), the
  mode does NOT claim to be capturing: the manager records the
  error, the status the editor and tray read reports
  `enabled: true, active: false` plus the error text, the failure
  is written to the activity log, and the Settings view shows
  "Number pad is ON in settings but capture is NOT running —
  &lt;error&gt;". The setting stays on so a later restart can
  succeed, but nothing anywhere claims capture that is not
  happening.
- **Platform honesty:** the hook exists only on Windows. The
  platform layer sits behind the `numPadPlatform` interface
  (`numpad_windows.go` / `numpad_other.go`, the same split as
  `hid_*` / `autostart_*`); non-Windows builds get a stub whose
  `Start` returns a plain "number pad mode needs Windows" error,
  which flows into the same honest status. All shared logic
  (table, state machine, decisions, settings) is platform-free and
  unit-tested on Linux.
- Windows can silently remove a low-level hook whose callback
  times out; the callback's decide + enqueue design (section 2)
  is the mitigation. If the message loop thread dies, `Stop` /
  restart of the mode re-creates it.

## 5. The assistant window

A small native Win32 window (pure Go, lazy-DLL syscalls, the
codebase's existing style — no browser window, no new
dependencies):

- **Always on top, never activating:** `WS_EX_TOPMOST |
  WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW`, shown with
  `SW_SHOWNOACTIVATE`, and `WM_MOUSEACTIVATE` answered with
  `MA_NOACTIVATE` — it never steals keyboard focus, including when
  clicked. Clicks on it do nothing (it is a display, not a control
  surface); it can be dragged by its caption, and its close box
  hides it instead of quitting anything.
- **Contents:** the pad grid in physical layout (4 columns × 5
  rows; Add spans rows 2–3, Enter spans rows 4–5, 0 spans columns
  1–2 of row 5). Each cell shows the assigned button's rendered
  image — the same `renderKeyImage` output the deck and the web
  previews use, so picture, symbol and label all appear exactly as
  assigned — drawn with GDI from a DIB section (the tray icon's
  technique). Unassigned cells are greyed and read "Not set" under
  the key's name. The cell of a physically held key gets a gold
  highlight frame, driven by the state machine's state changes
  (repaint of that cell only).
- **Show/hide:** appears when the mode turns on; hides when the
  mode turns off; a manual toggle lives in the tray menu and in
  the Settings view. The user's show/hide preference is saved
  (`numPad.showAssistant`); turning the mode on always shows it
  again. The close box counts as a manual hide.
- **Position:** the window opens at the bottom-right of the work
  area by default. Its position IS saved (`numPad.assistantX/Y`,
  written when it moves, throttled) and restored on the next show
  — it was cheap and clean to keep, so it is kept.

## 6. Settings schema

One new top-level section, additive like every version since
v2.0.0 — a v2.4.0 settings file has no `"numPad"` key and loads
with the mode OFF and the whole pad unassigned:

```json
"numPad": {
  "enabled": false,
  "showAssistant": true,
  "assistantX": 1500,
  "assistantY": 700,
  "keys": [ null, {"key": 1, "label": "Divide", "...": "a normal Button"}, null ]
}
```

- `keys` always has exactly 17 entries in the grid order of
  section 1 once migrated; an entry is `null` or a `Button` whose
  action is unset/`"none"` when the key is unassigned. Entries
  reuse the deck `Button` type, so label / symbol / colour /
  picture (`imageData`) / action all come along unchanged and the
  editor's existing action editor applies as-is. Migration pads a
  short array with `null`s, truncates a long one, and normalises
  each entry's `key` field to its index.
- `enabled` defaults **false** — absent means off, the same
  convention as `startOnLogin`: capture must never appear unasked.
- The key is registered in `knownSettingsKeys`, so backup import
  recognises (and null-guards) it like every other section.

## 7. Editor layout

The Settings view gains a "Number pad" fieldset:

- The **Number Pad Mode** checkbox (a dedicated endpoint applies
  it immediately, like start-on-login, so the hook starts/stops
  the moment it is flipped — it does not wait for "Save all
  settings"), with a status line that reports the honest capture
  state from the status API (off / capturing / on-but-not-running
  + the error).
- A **Show/hide on-screen number pad** button (the manual
  assistant toggle).
- The **pad grid**: 4 columns × 5 rows in the physical layout
  (Add spanning rows 2–3, Enter rows 4–5, 0 spanning two columns),
  each cell showing the key's name, its rendered preview image,
  its label and action — or "Not set". Clicking a cell opens that
  key in the **same button editor** used for deck buttons (label,
  symbol, colours, picture upload, action type + parameters, Test
  and Clear buttons all work on the pad key; uploads and previews
  use pad-specific endpoints that mirror the deck ones). Clicking
  a deck-grid cell switches the editor back to deck buttons.
- The tray menu mirrors the mode checkbox ("Number Pad Mode",
  ticked when on) and adds "Show/hide number pad window". Fix
  pass: the tray menu is rebuilt on every right-click, so when
  the mode is enabled but capture is NOT active (hook failed),
  the item shows unticked with the label "Number Pad Mode — NOT
  capturing (see Settings)" instead of a plain tick over a dead
  hook; clicking it still toggles the setting as before.

## 8. Verification

- Unit tests (`numpad_test.go`, Linux, fakes only — no real hook):
  the full scan/ext → key table and the nav-cluster separations;
  NumLock-independence (identity takes no VK at all); the decide
  function (assigned swallows press+release, unassigned passes,
  injected passes, mode-off captures nothing); auto-repeat
  suppression; press/release dispatch through a fake dispatcher
  incl. hold-to-move stop on release; dead-man release on
  mode-off and on shutdown with keys down; hook-install failure
  reporting `active: false` with the error kept; assignment
  persistence round-trip; a v2.4.0-shaped settings file (no
  `numPad` key) loading with mode off and all 17 keys unassigned.
- `go vet ./...` and the full `go test ./...` suite (the one known
  pre-existing `TestLoadNodeSettings` Node-fixture failure is
  untouched, as before).
- **Not verified** (no Windows hardware in the lab): the real
  hook's behaviour under a live Windows session, the assistant
  window's focus behaviour and GDI rendering, and a real camera
  move from a physical pad key. Those wait for the first run on
  Vaughn's PC, exactly as the dial support did in v2.3.0.

## 9. Known limitations (named in the v2.5.0 fix pass)

- **Windows can silently remove a timed-out low-level hook, and
  the app cannot reliably detect it.** If the hook callback ever
  exceeds the system's low-level-hook timeout (the callback is
  deliberately tiny — decide + enqueue — but a heavily loaded
  machine is outside the app's control), Windows unhooks without
  telling the app. The mode's `active` status may then over-report
  ("capturing" while nothing is captured) until the app restarts
  or the mode is toggled. There is no supported heartbeat that
  proves a `WH_KEYBOARD_LL` hook is still installed; the editor's
  status line is honest about everything the app CAN know.
- **The Decide path takes a mutex the save-position flow can hold
  across disk I/O.** `Decide` reads the current assignment through
  the settings lock; the pre-existing `savePosition` closure
  (shared with the deck buttons, unchanged by this feature) holds
  that lock while it writes settings to disk. A slow disk can
  therefore briefly delay hook decisions (events still queue in
  Windows; the risk is latency, not loss). Noted, not restructured
  — the pattern predates Number Pad Mode and fixing it is a
  separate change to the shared deck path.
- **Pause/Break shares scan code 0x45 with NumLock on many
  keyboards.** Table note 1 already says the pad NumLock entry
  accepts either extended-flag value because nothing else in the
  pad's scan range uses 0x45 — but the Pause/Break key also
  reports 0x45 (typically with the extended flag set, sometimes
  with no key-up event at all). If the pad NumLock key is ASSIGNED
  an action, pressing Pause may fire it. **First-run Windows
  checklist addition:** with the pad NumLock key assigned, press
  Pause/Break and confirm whether it triggers the NumLock key's
  action on the actual keyboard in use; if it does, leave the pad
  NumLock key unassigned on that machine.
