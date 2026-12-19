# Settings Move to AppData — Design (v2.4.0)

Vaughn's direction (2026-12-13): in the Microsoft Store preparation
version, move the app settings to the user's AppData folder, and
update settings backup/restore to work with that change.

Why: a Microsoft Store (MSIX) install lives in a read-only folder —
the app cannot write `settings.json` next to its own .exe there.
AppData is writable in both the classic and the Store install, so
from v2.4.0 on there is ONE settings location for every install
flavour. No dual behaviour, no Store-only code path.

## 1. Exact paths

Canonical file: `<settingsDir>/settings.json`.

`<settingsDir>` resolution, in order:

1. **`$PTZ_SETTINGS`** (unchanged): if set, it names the settings
   FILE directly and wins over everything. No migration runs and no
   AppData folder is created. This is the test/dev override the
   existing test suite depends on.
2. **`$LOCALAPPDATA`** non-empty → `$LOCALAPPDATA/PTZ Deck Lite`.
   On a real Windows PC this is `C:\Users\<name>\AppData\Local`, so
   the file is `%LOCALAPPDATA%\PTZ Deck Lite\settings.json` —
   **Local, not Roaming**, on purpose: camera IPs, COM ports and
   deck layouts describe THIS PC's hardware and must not roam to
   another machine.
3. **`os.UserConfigDir()`** → `<configDir>/PTZ Deck Lite`. This is
   the fallback when LOCALAPPDATA is unset, and the normal route on
   non-Windows builds: Linux `~/.config/PTZ Deck Lite`, macOS
   `~/Library/Application Support/PTZ Deck Lite`.
4. **Home fallback**: if UserConfigDir fails, `os.UserHomeDir()` +
   `.ptz-deck-lite`.
5. **Last resort**: the exe folder itself (the pre-v2.4.0 location),
   so a pathological environment degrades to the old behaviour
   instead of the app not running at all. Logged loudly.

The folder is created (`MkdirAll`) on first run, before any write.

## 2. Migration — nobody loses a layout

Runs once inside `loadSettings()`, only when `$PTZ_SETTINGS` is
unset. "Old" = `settings.json` beside the .exe; "new" = the AppData
file from §1.

| Old | New | Behaviour |
|---|---|---|
| absent | absent | Fresh install: build defaults (with the standard switcher-row buttons, as today) and WRITE them to the new file immediately, so the file and folder exist from the first run. |
| present | absent | MIGRATE: copy the old file's bytes to the new path (atomic write, §4), then load from the new file through the normal parse/migrate pipeline. The old file is left in place, byte-unchanged. |
| absent | present | Load the new file. Normal v2.4.0+ run. |
| present | present | **AppData wins.** Load the new file; the old file is ignored and left untouched. |

Rules that protect the user's layout:

- **The old file is never deleted or modified.** It becomes inert.
  Why: it is the user's only pre-move backup if anything about the
  new location misbehaves, deleting user data on a first run is
  irreversible, and a user who copies the app folder to another PC
  (the documented v1 support flow) carries their old settings.json
  with it — where the new install on that PC will migrate it again.
- **Migration copies bytes, then parses from the NEW path** — so a
  migrated file goes through exactly the same defaults/migration
  pipeline (camera, switcher, dials, strip) as any AppData file.
  v2.2.0 and v2.3.0 files, dial/gesture assignments included, load
  losslessly.
- **Crash mid-copy cannot corrupt anything**: the copy is a
  temp-file-plus-rename in the AppData folder (§4). A crash leaves
  either no new file (migration simply retries next start) or a
  complete one. The old file is untouched either way.
- **Copy failure** (e.g. AppData not writable): log it plainly and
  fall back to using the OLD path for this run, so the app keeps
  working with the user's real settings; migration retries on the
  next start.
- A corrupt new file behaves exactly as a corrupt file does today:
  defaults in memory, the file itself not overwritten until the
  user saves something.

At startup the app logs (in-app log + console) which file is in
use and where it came from, e.g.
`Settings file: C:\Users\…\AppData\Local\PTZ Deck Lite\settings.json (migrated from the old beside-the-exe file)`.

## 3. Touchpoint audit (every settings read/write in the app)

Verified by grep over the whole tree at v2.3.0 (`settingsPath`,
`saveSettings`, `loadSettings`, `settings.json`, `os.WriteFile`):

- `settings.go` — `loadSettings` (the only reader), `saveSettings`
  (the only writer; `os.WriteFile` at old settings.go:611 is the
  ONLY settings write in the program). Both now resolve through
  §1/§2. `importLegacyImages` READS a neighbouring Node-edition
  `images/` folder beside the exe — read-only, not a settings
  write; it stays pointed at the exe folder on purpose (that is
  where a migrated Node install keeps its pictures).
- `main.go` — `loadSettings()` at startup; `saveSettings` after
  auto-adopting a connected deck's model, and in the tray
  network-access toggle. Both inherit the new path via
  `saveSettings`.
- `server.go` — `saveSettings` in the settings, camera, switcher,
  network-access and picture-upload handlers; the export handler
  marshals the in-memory settings (which are the AppData file's
  contents). All inherit.
- `atemtest.go` — `saveSettings` after a successful switcher test
  records the switcher's name. Inherits.
- `dials.go` — no file access; dial/gesture assignments persist
  through the settings save in `server.go`.
- Everything else writes NO files: the activity log is in-memory
  only (`log.go`), the deck/ATEM/camera drivers touch hardware,
  not disk. Nothing else beside the exe is written by the app.

Tests set the global `settingsPath` directly or via `$PTZ_SETTINGS`
(fixes_test, dials_test, v2_test, atem_test, v220_test) — both keep
working unchanged.

## 4. Atomic writes

`saveSettings` (and the migration copy) write via a shared helper:
marshal → write to a temp file in the SAME folder → rename over
the target. A crash or power cut mid-save leaves either the old
complete file or the new complete file, never a torn one — which
matters more now that the file lives in exactly one place. Same
permissions (0644) and same pretty-JSON formatting as before.

## 5. Backup / restore

- **Export** — unchanged endpoint (`POST /api/export`, POST-only
  behind the cross-site guard, complete file, passwords included —
  downloading a backup is the user's deliberate act). It exports
  the current settings, which now live in AppData. UI button
  relabelled "Export backup".
- **Import** — NEW dedicated endpoint `POST /api/import` (the old
  UI posted parsed JSON at the generic settings-save endpoint,
  which accepted any JSON object). The UI sends the chosen file's
  raw contents. Validation happens BEFORE anything live changes:
  1. Body must be a JSON **object** (arrays, scalars, empty and
     unparseable bodies are rejected, HTTP 400).
  2. It must contain at least one known top-level settings key
     (`port`, `deckModel`, `brightness`, `camera`, `serialDevice`,
     `switcher`, `dials`, `strip`, `buttons`, `startupPreset`,
     `allowNetworkAccess`) — a random JSON file is rejected with
     "That doesn't look like a PTZ Deck Lite settings backup".
  3. It is then parsed through the SAME pipeline as a file load:
     seeded from defaults, camera/switcher/dial/strip migrations
     applied — so a v2.2.0/v2.3.0 backup restores losslessly.
  Only after all three pass: dial motion stops, the in-memory
  settings swap (with the same button-picture preservation the
  settings-save endpoint applies), the result is saved to the
  AppData file, the ATEM supervisor reconfigures and the deck
  repaints. A rejected import changes nothing — not the in-memory
  settings, not the file on disk. `GET /api/import` answers 405,
  like export.
- **Settings view** — the Backup box shows the full settings file
  path (served to the Settings view only, via
  `/api/editor-settings`, following the existing redaction
  pattern — the path is not broadcast to every LAN phone through
  bootstrap) and an **Open settings folder** button
  (`POST /api/open-settings-folder`; Windows opens Explorer at the
  folder, other platforms answer with a plain "not supported here"
  and the path stays visible as text). The stale help note
  ("settings.json next to server.js" — Node-edition wording) is
  replaced with the AppData story below.

## 6. Support story — how a user finds their settings now

- Settings view → Backup box shows the exact file path and has an
  "Open settings folder" button.
- The startup log line names the file in use.
- To move to a new PC: use Export backup on the old PC, Import
  backup on the new one — no manual file copying. (Copying the
  whole app folder still works too: the old beside-the-exe
  settings.json migrates on first run, §2.)
- Uninstalling the Store/classic app leaves the AppData folder
  behind, so a reinstall picks the layout back up.

## 7. What does NOT change

The three views and the no-password rule; every button, dial,
strip, ATEM, scanner and preview behaviour; the settings FILE
FORMAT (byte-compatible with v2.3.0 and the Node edition); the
release zip still contains the exe only. The deliverable story
changes from "exe + settings.json" to "just the exe — settings
live in AppData", and README/main.go comments are updated to say
so.

## 8. Start on login (added to v2.4.0, Vaughn 2026-12-13)

A Settings-view toggle, "Start PTZ Deck Lite when I sign in to
Windows", stored as `startOnLogin` in the AppData settings file.
**Default OFF** — absent field means off, and nothing about
startup behaviour changes until the user turns it on.

- **Classic exe**: the per-user Run key
  (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value
  name "PTZ Deck Lite") points at the current exe path. Toggling
  on writes it, toggling off deletes it. A dedicated endpoint
  (`POST /api/start-on-login`) applies the registry change FIRST
  and only then saves the setting — if the registry write fails,
  the endpoint answers with a plain error, the saved setting
  stays off, and the UI says so; the toggle never claims to be
  on when it isn't.
- **Self-heal**: on startup, if `startOnLogin` is on, the app
  re-writes the Run entry with the exe's CURRENT path, so moving
  or replacing the exe (e.g. dropping in a newer version in a
  different folder) never leaves a stale entry pointing at a
  file that is gone. If that refresh fails, it is logged plainly
  and the app runs as normal.
- **Starts minimized**: the Run entry launches the exe with a
  `--minimized` flag that only the startup entry uses. With the
  flag, the app starts as it always does (tray icon, web server,
  deck) but does NOT pop the editor open in the browser — it
  just lives in the tray. A normal manual launch has no flag
  and opens the app exactly as before. The toggle's wording
  says this: "Start PTZ Deck Lite when I sign in to Windows
  (starts minimized in the tray)".
- The registry access sits behind a small interface
  (`autostartManager`) so tests use a fake and never touch a real
  registry; the Windows implementation uses
  `golang.org/x/sys/windows/registry`, other platforms return a
  plain "not supported" error.
- **Microsoft Store build (future, design note only)**: an MSIX
  package must NOT use the Run key — it declares the
  `windows.startupTask` extension in its manifest instead, and
  the user's on/off choice is managed by Windows (Task Manager /
  Settings) with the app reading the task's state. The startup
  task cannot pass a `--minimized` flag; the packaged app
  detects that it was activated by the startup task (activation
  kind) and starts minimized on that basis instead — same user
  experience, different mechanism. When the Store package is
  built, the toggle's backend swaps to that API; the setting
  and the UI wording stay the same. Nothing MSIX is built in
  v2.4.0.

## 9. Single instance (added to v2.4.0, Vaughn 2026-12-13)

Two copies of the app must never run at once — they would fight
over the Stream Deck, the serial port, the cameras and the web
port. Enforcement is the FIRST thing `main()` does, before
settings, deck or server startup (`instance.go`).

- **Detection.** An `instanceGuard` interface
  (`TryAcquire() (bool, error)` / `Release()`). Windows: a named
  mutex, `PTZDeckLite-SingleInstance`, via `CreateMutex`. Mutex
  creation is a single atomic operation — two copies launched the
  same moment cannot both be told they created it; exactly one
  sees `ERROR_ALREADY_EXISTS`. The mutex is a kernel object tied
  to the process: **when the running copy exits or crashes, the
  OS destroys it, so a crashed copy can never block a fresh
  start.** Other platforms: `flock` on an `instance.lock` file in
  the settings folder — likewise atomic, and likewise released by
  the OS on process death. A start-on-login minimized instance
  holds the guard exactly like any other copy.
- **The prompt.** If the guard is held, the new copy first waits
  a short **grace period (1.5 s)**, retrying the guard: if the
  running copy was already mid-shutdown, the guard frees inside
  the window and the new copy proceeds with **no prompt at all**.
  Otherwise the user is asked (Windows `MessageBox`,
  `MB_YESNOCANCEL`, behind a platform prompter function so tests
  fake it): *"PTZ Deck Lite is already running. Stop the running
  copy and start this one instead?"* — three choices:
  - **Yes** — ask the running copy to stop gracefully (below),
    then wait for the guard.
  - **No** — the new copy exits; the running copy is untouched.
  - **Cancel** — dismiss with no action at all: no stop signal,
    no follow-up message, the new copy exits quietly. The dialog
    being closed any other way (the X, ESC, a failed call) is
    also Cancel. On non-Windows builds there is no GUI prompt:
    the question is printed to the console and the answer
    defaults to Cancel — the safe side.
- **The stop signal.** The running copy writes `instance.json`
  into the settings folder at startup — `{port, token, pid}`,
  the token a fresh random value per run — and removes it on
  clean shutdown. The second copy reads it and POSTs to
  `POST /api/internal/quit`. That endpoint accepts **only**
  loopback requests presenting the token (constant-time
  compare); it appears in no UI and is useless without the token,
  which never leaves this PC. On acceptance it triggers the
  **exact same quit path as the tray's Quit** (the same
  `requestQuit` main() wires to the tray), so the shutdown
  sequence is the tray-Quit sequence. The second copy then polls
  `TryAcquire` — acquiring the guard is the proof the old copy is
  fully gone — and only then starts.
- **Timeout.** The wait after Yes is **10 s**
  (`instanceStopTimeout`). If the guard never frees, the new copy
  reports plainly (message box + log line) that the running copy
  did not stop and closes. **It never force-kills, and two copies
  never end up running from this path.**
- **Failure modes.**
  - *Running copy hung*: signal delivered (or not), guard never
    frees → timeout → plain report, new copy exits.
  - *Instance file missing or stale* (e.g. the running copy
    predates this feature, or crashed before writing): the signal
    cannot be delivered; treated exactly like a hung copy — after
    Yes, wait the full timeout, report plainly, exit. A stale
    file's token matches nothing running, so it can never stop
    the wrong thing.
  - *First copy mid-shutdown as the second launches*: covered by
    the 1.5 s grace retry — no spurious prompt.
  - *The guard itself errors* (not "held", an actual platform
    failure): logged as a warning and the app starts anyway — a
    broken lock must not brick the app at a hall. This is the
    only path where two copies could coexist, and it takes a
    platform failure, not a normal launch.
- **Tray Restart seam.** A restart is the old copy launching the
  new copy *before* quitting, which would trip this check. The
  relaunched copy carries `--tray-restart-wait`, and a copy
  launched with that arg **never prompts**: it waits for the
  guard (same 10 s timeout) because its predecessor is already
  committed to quitting, then proceeds. If the predecessor
  somehow does not stop, the relaunched copy reports plainly and
  closes rather than starting a second copy. The `--minimized`
  passthrough rides the same relaunch: a tray Restart of a
  start-on-login (minimized) copy relaunches it minimized.
