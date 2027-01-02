# PTZ Deck Lite — Release Notes

Newest version on top. (The December 4, 2026 builds before this one
— visca-ip, buttonfix, features, log, jwfix, jwfix2 — were made
before version numbers started and are not listed here.)

## v3.13.0 - 2027-01-02

- **Lutron lighting control (PR #11, Sam Sabin).** A deck
  button can now switch Lutron Caseta lights through a Lutron
  Smart Bridge on the local network (LEAP): pair the bridge
  once in Settings (a button press on the bridge confirms
  it), then assign a button to turn a light on, off, or
  toggle it. The button shows the light's live state. The
  pairing credentials stay on this PC only (encrypted with
  Windows DPAPI) and are never part of settings backups.
- **Every built-in deck model is now selectable.** The Model
  picker in Settings is one combined list, sorted
  alphabetically and shown as a scrolling list: the Elgato
  models plus all 14 built-in VSDinside / Mirabox-family
  models (Stream Dock N3, N4 Pro, XL, the Ajazz AKP153 line,
  and the rest). Before, those models were auto-detect only
  and appeared as a read-only list. A connected dock of any
  built-in model now syncs the editor to its layout (before,
  only the N4 did), and models with knobs get the dial panel.
- **Zoom window toggle fix.** The built-in Zoom preset now
  raises the running meeting window ("Zoom meeting") instead
  of Zoom's home window ("Zoom Workplace") — the same match
  as the proven custom entry.
- **No more Zoom startup warning.** Zoom running is the
  normal state on hall machines, so Zoom no longer triggers
  the startup may-interfere warning. The other startup
  conflict checks are unchanged.
- **Automatic version bumps (PR #10).** From this release
  on, merging a pull request into main bumps the version
  automatically (patch per merge, minor for a PR labelled
  "enhancement") and drafts the release-notes section.
  Store submission stays manual.

## v3.12.1 - 2026-12-31

The Microsoft Store moves straight from 3.11.0 to this
version: it is the first Store release of the v3.12.0 feature
set below, plus a status-refresh fix by Sam Sabin (PR #8).

- **Status refresh fix (PR #8).** After a connection
  succeeded, the main screen could stop updating and the
  statuses stayed on "Checking...". The dashboard refresh ran
  after an editor-panel update that could fail first, so the
  refresh never completed. The dashboard now refreshes first,
  before the optional editor panels, and the stream-dock
  panel functions are defined at top level where the refresh
  can always reach them.
- **Multiple pages, saved layouts and favorites (PR #9).**
  Decks are no longer limited to one grid of buttons: add
  more pages and switch between them from the app or from the
  deck itself. Layouts can be saved in the app, up to 10
  favorites are kept, and buttons rearrange by dragging or a
  two-click move.
- **More N4 assignments (PR #9).** The VSDinside N4 dial
  rotation, dial push and touch-bar taps can each be assigned
  independently, including page navigation; the touch-bar
  clock can show 12-hour or 24-hour time.
- **Backup and restore cover everything (PR #9).** Backups
  now include favorites and all pages; imports are validated
  and the import size limit is 100 MiB.

## v3.12.0 — 2026-12-31

All changes in this release are by Sam Sabin (PR #9). Stream
Deck / VSD decks gain multiple pages of buttons, saved layouts
and favorites.

- **Multiple pages.** A deck is no longer limited to one grid
  of buttons: add more pages, and switch pages from the app or
  from the deck itself (page navigation can be assigned to the
  N4 dial and touch-bar controls).
- **Saved layouts and favorites.** Deck layouts can be saved
  in the app, and up to 10 favorites are kept persistently.
- **Rearrange by dragging.** Buttons can be rearranged by
  drag-and-drop or a two-click move, and the layout is saved.
- **More N4 assignments.** The N4 dial rotation, dial push and
  touch-bar taps can each be assigned independently, including
  page navigation; the touch-bar clock can show 12-hour or
  24-hour time.
- **Backup and restore cover everything.** Backups now include
  favorites and all pages. Imports are validated (pages,
  favorites and N4 assignments) and the import size limit is
  100 MiB.

## v3.11.0 — 2026-12-28

Two features Vaughn asked for on the December 28 call: PTZ Deck
Lite can now take its instructions from a PTZ Deck Touch (relay
mode), and buttons can run PC macros.

- **Relay mode (Settings → PTZ Deck Touch relay).** With relay
  mode on, a PTZ Deck Touch drives the camera configured in
  Lite. The Touch's stick moves the camera in proportion to its
  deflection and stops the moment the stick centres, the link
  drops, or the event stream goes quiet — the camera is never
  left moving. Controls assigned an action on the Touch itself
  (preset recalls and saves, pan / tilt / zoom holds, the mic
  stand boom) arrive as EVT v=2 action lines and are carried
  out here; this is the Lite half the Touch firmware has been
  waiting for (its DESIGN.md called it "Lite 3.8"). Lite either
  listens on a port for a Touch (or a bridge for one) to
  connect, or connects out to a Touch console address — the
  Touch serves its consoles on TCP port 2323 — and the same
  event lines can also arrive on a serial port, for example
  from an Arduino on a podium PC. Raw Touch controls (D-pad,
  deck keys, knobs, the screen dial) fire only what you assign
  each one in the settings file's relay section; nothing is
  assigned for you. Relay mode is OFF unless you turn it on,
  and the Dashboard status shows whether a Touch is actually
  connected.
- **PC macro buttons.** New button actions: start a program on
  this PC (path plus optional arguments), send a keystroke or
  hotkey (ctrl+shift+t, alt+F4, win+d, F-keys, named keys) to
  the program in front, and press a media key (play/pause, next,
  previous, stop, volume up/down, mute). Two new window actions
  join window-show / window-toggle: minimize and maximize an
  app's window, picked by the same JW Library / Zoom / custom
  window rule. Macros are Windows actions, like the window
  buttons; on other platforms the buttons say so instead of
  failing quietly.

## v3.10.0 — 2026-12-28

All changes in this release are by Sam Sabin, built on the v3.9.0
universal Stream Dock support. His VSDinside N4 now connects and
works in Lite, and the N4 touch bar is fully supported.

- **N4 discovery fixed on Windows.** Lite 3.9.0 listed the N4
  (5548:1004) in its built-in profiles but could not open it: the
  driver picked the wrong HID collection and framed reads and
  writes without the report ID byte Windows requires. The driver
  now selects the vendor collection by its usage page and usage,
  reads 513-byte reports, and prefixes outgoing reports with the
  report ID. The fix is documented in ai_plans/teach_quill.md.
- **Automatic model detection.** A connected N4 is detected and
  selected in the deck model dropdown automatically.
- **Touch bar display.** The N4 touch bar (not painted in v3.9.0)
  now displays content in four independent sections, each with
  its own content and tap assignment.
- **Touch bar layout editor.** The touch bar layout settings are
  in a collapsible editor section.
- **Button press animations.** Picture keys show the Elgato-style
  held-key animation while pressed.
- **Custom declarations under "Other".** Declaring an unlisted
  VSDinside / Mirabox device now starts from the "Other" option
  in the deck model dropdown.
- **Dashboard connection reporting.** The dashboard now reports
  the Stream Dock connection state correctly for N4-only setups
  (it previously checked only the Elgato connection).

## v3.9.0 — 2026-12-28

Lite now supports the whole VSDinside / Mirabox stream dock family,
not just the N3. Built-in profiles cover 14 models — the N3, N4,
N4 Pro, 293V3, Stream Dock XL, HSV 293S, Ajazz AKP153 and AKP153E,
Streonor S15, M18, M18V3, N1, K1 Pro and their rebadges — and any
other deck in the family can be added by declaring its layout in
Settings (picture-key rows and columns, plain-key rows and columns,
knob count, touch strip, key size). A declaration is saved per
device and never assigns anything: a new deck's keys and knobs
start unassigned, like every other control in Lite.

- **One verified model, the rest from public data.** The N3 profile
  is the bench-verified driver from v3.6.0 and is unchanged. The
  other profiles were built from public data (Bitfocus Companion's
  surface module and the OpenDeck community plugins) and are marked
  "from public data, not bench-verified" in Settings until each one
  gets bench time.
- **N4 family.** 5 x 2 picture keys, four knobs, and the touch
  strip's four soft keys and swipe gestures. The strip soft keys
  and knob pushes do not send press/release pairs on this hardware;
  Lite synthesizes a tap from the events they do send. The strip's
  own display is not painted in this version.
- **Known limits.** The Mirabox N1 boots into a built-in numpad
  layer and needs a mode-switch command this driver does not send
  yet. The Stream Dock XL's LED strips and the K1 Pro's RGB ring
  are not driven. Picture painting on models other than the N3
  follows each model's published key size and rotation, unverified
  on hardware.

## v3.6.0 — 2026-12-23

PTZ Deck Lite now works with the VSDinside Stream Dock N3 out of
the box, next to the Elgato Stream Decks it already supported.
The N3 protocol support was measured on our own bench deck with
PTZ Deck Interrogator — the connect sequence, the input map and
the picture format were all verified against the real hardware
before this driver was written. Your existing settings carry
over unchanged.

- **Stream Dock N3 support.** When an N3 is plugged in, Lite
  finds it, runs its connect sequence and keeps it alive on its
  own. No setup step and no vendor software needed.
- **Keys.** The six picture keys (1A, 2A, 3A, 1B, 2B, 3B) are
  Lite buttons 1 to 6 and show those buttons' labels, repainted
  whenever a label, a button picture or the brightness changes.
  The bottom row (1C, 2C, 3C) is buttons 7 to 9.
- **Knobs.** The three knobs work like Stream Deck + dials:
  K1, K2 and K3 are dials 1, 2 and 3. Turns and pushes run
  whatever those dials are set to in Settings. The deck assigns
  nothing itself — it only routes to the configuration you
  already have.
- **Live check still to come.** The protocol is proven with
  this same deck on the bench relay, but this build has not yet
  been run against the physical N3 itself — the bench deck is
  attached to the relay board, not to a PC. That check comes
  before this version is published.

## v3.5.0 — 2026-12-20

Settings are easier to read and navigate, and USB serial setup is
easier to check. Your existing settings carry over unchanged.

- **Settings layout.** Group Stream Deck+ dial assignments, touch
  strip display, and strip gestures. Place USB serial settings
  directly above Stream Deck configuration.
- **USB serial test.** Check whether the selected port is present
  and writable, then send STOP. The test can be cancelled during
  the Arduino startup wait. The current Arduino command protocol
  has no reply, so a successful write cannot confirm a board
  acknowledgement.
- **Serial command log.** Record the full transmitted command,
  including line endings, for button and podium dial commands.
- **Desktop restart.** Add a styled Restart app control to the
  desktop navigation and relaunch the app through it.
- **Typography.** Increase the Settings text size and spacing for
  easier reading.

## v3.4.0 — 2026-12-20

Version 3.4.0 ships two pieces of work together: Sam Sabin's
serial work from the v3.3.0 section below (serial command
dropdowns, and camera and microphone-boom controls running
together on separate ports), and the "Check this PC"
dependency check, which was also prepared under the 3.3.0
number and renumbered so the two could ship as one release.
Your settings carry over unchanged.

- **Serial command dropdowns (Sam Sabin).** Choose FWD, REV,
  STOP, or None for the press and release actions. Use Custom
  for other text commands or hex bytes. Saved custom commands
  remain available.
- **Camera and boom controls work together (Sam Sabin).** A
  boom's serial startup no longer blocks camera commands on
  another port. Stream Deck buttons and dials keep their
  device commands ordered while the other device remains
  responsive. Web controls also release held serial commands
  if the connection is lost.
- **Separate serial ports (Sam Sabin).** If a VISCA serial
  camera and the boom are set to the same COM port, the app
  reports the conflict before sending a boom command. Select
  a separate adapter for each device.
- **Check this PC (Vaughn; field finding by Sam Sabin).** A
  new section in Settings checks only what this hall uses,
  and reports each item in plain words: Ready, Needs
  attention, or Not used at this hall. It also runs once,
  quietly, each time the app starts — no popup. The check
  stores nothing — its results live only while the app runs.
- **Motorized stand check.** If a serial device is set up,
  the check looks for its COM port and opens it at the
  configured baud. Opening the port is the whole check — it
  never sends a command, so the stand cannot move. If the
  port is missing or cannot be opened, the item shows the
  Arduino Uno R4 setup steps (install the Arduino IDE, add
  the "Arduino UNO R4 Boards" package, reconnect, confirm
  the COM port in Device Manager, close the IDE, pick the
  port in Settings) with the official Arduino link. A port
  the app already has open for real commands reports Ready
  without being touched again.
- **Deck software check.** If the Elgato Stream Deck
  software or Bitfocus Companion is running, the check says
  so and names which one — both fight PTZ Deck Lite for the
  deck. On non-Windows builds the item says it was not
  checked rather than pretending.
- **Camera line.** No new test: the item shows the camera's
  existing connection-test result, or the driver's status
  line when no test has run yet.

## v3.3.0 — 2026-12-20

The button editor now offers selectable serial commands, and camera
and microphone-boom controls can run together on separate ports.
Your existing settings carry over unchanged.

- **Serial command dropdowns.** Choose FWD, REV, STOP, or None for
  the press and release actions. Use Custom for other text commands
  or hex bytes. Saved custom commands remain available.
- **Camera and boom controls work together.** A boom's serial startup
  no longer blocks camera commands on another port. Stream Deck
  buttons and dials keep their device commands ordered while the
  other device remains responsive. Web controls also release held
  serial commands if the connection is lost.
- **Separate serial ports.** If a VISCA serial camera and the boom
  are set to the same COM port, the app reports the conflict before
  sending a boom command. Select a separate adapter for each device.

## v3.2.0 — 2026-12-20

Version 3.2.0 ships Sam Sabin's 3.1.0 work (the section below:
deck hot-plug, held-key lighting on the deck, the Stream Deck +
picture correction, Settings hidden on the phone and tablet
remote, and the Windows startup options) together with a new
fine-control set for camera movement, added by Vaughn after a
field session where micro-adjustments over the PTZOptics HTTP
connection felt clunky. Your settings carry over unchanged, and
nothing about your existing buttons changes until you assign
the new actions below.

- **Move speed buttons (Vaughn).** New button actions step the
  move speed for the whole deck up or down, one step per press,
  or hand speed back to each button's own setting. One control
  now covers every move, zoom and focus button instead of
  editing buttons one at a time. The Dashboard shows the
  current speed. The speed is remembered only while the app
  runs — it is not saved in your settings.
- **Fine mode (Vaughn).** A toggle button: while fine mode is
  on, every move button crawls at speed 2 for careful framing.
  Press it again to go back to normal speed. Zoom and focus
  are not slowed down by fine mode.
- **Nudge buttons (Vaughn).** A nudge button moves the camera
  one small, consistent step per tap — fine speed for a fifth
  of a second, then an automatic stop, in all eight directions.
- **One shared HTTP client for PTZOptics commands (Vaughn).**
  Camera commands on the PTZOptics HTTP connection now go
  through a single shared client instead of building one per
  command. Honest note: testing during this work showed the
  old per-command clients were already reusing connections
  underneath (Go shares one connection pool by default), so
  this is a tidy-up that makes the reuse explicit — it is
  not a promised speed change.

## v3.1.0 — 2026-12-20

Version 3.1.0 is a smaller update on top of the 3.0 rebuild,
contributed by Sam Sabin. It fixes how the app works with the
deck hardware day to day, tidies the phone and tablet remote,
and adds Windows startup options for packaged installs. Your
settings carry over unchanged.

- **Deck hot-plug (Sam Sabin).** A Stream Deck no longer has
  to be plugged in before the app starts. Plug it in after
  launch and it connects on its own, and the editor adopts its
  model. Unplug it and any keys you are physically holding are
  released and dial moves are stopped, the same dead-man rule
  the app already applies to its own controls.
- **Held keys light on the deck (Sam Sabin).** When you hold
  a key from the web page or the editor, that key now lights
  on the physical deck with a pulsing marker while it is held,
  including on keys that are showing live video. What you see
  on the deck now matches what your hand is doing on screen.
- **Stream Deck + key pictures corrected (Sam Sabin).** Key
  pictures were sent to the Stream Deck + rotated 180 degrees.
  They are now sent upright.
- **Settings hidden on phones and tablets (Sam Sabin).** The
  web remote on a phone or tablet no longer shows the Settings
  view; the Dashboard and Buttons views stay. It is a tidiness
  filter for the small screen, not a lock: the settings are
  still in the app on the PC, and a desktop browser still
  shows the full page.
- **Windows startup options (Sam Sabin).** In a packaged
  install (the Microsoft Store build), the app can now ask,
  once, whether it should start when you sign in to Windows
  and whether closing its window should leave it running in
  the notification area. The sign-in question only appears
  when the startup helper program is present in the package,
  and the Store package declares the startup task off by
  default, so nothing starts at sign-in unless you say yes.
  The portable build keeps using the existing start-on-login
  setting.
- **A log warning is back.** If a deck cannot be opened, the
  app logs a plain note that another app may be holding it
  (for example Elgato's Stream Deck software or Bitfocus
  Companion). The note is logged once per deck, not on every
  retry.

## v3.0.0 — 2026-12-20

Version 3.0.0 is a rebuild of how the app is put together,
contributed by Sam Sabin. The features you use are the same and
your settings carry over unchanged. The major version number
went up because the structure changed, not because anything was
taken away.

- **A real desktop window (Sam Sabin).** The app used to run in
  the tray and open its control page in your web browser. It now
  opens in its own window, built on the Wails toolkit, showing
  the same Dashboard, Buttons, and Settings views. Closing the
  window still leaves the app running in the tray. One honest
  requirement: the window needs the Microsoft Edge WebView2
  Runtime. It ships with Windows 11, and with Microsoft Edge on
  Windows 10.
- **USB camera preview (Sam Sabin).** A USB camera connected to
  the PC can now supply the Dashboard video — Settings, Camera,
  "Use the selected USB camera for dashboard video". The camera
  list is filled from the cameras Windows can see, and the video
  runs only while someone is looking at the Dashboard. This is
  the way to get a preview from a camera with no network stream
  of its own, such as a USB PTZ camera.
- **Live video on the deck keys and the touch strip (Sam
  Sabin).** A key can now show the camera's live video feed
  instead of a picture or a label — the new "Video on key"
  button action. The touch strip on a Stream Deck + can show
  the feed too. The video comes from the same preview source
  as the Dashboard: the USB camera preview, or the camera's
  HTTP preview stream. Each video key has its own rotation
  setting (original, 90 degrees clockwise, 180 degrees, or 90
  degrees counterclockwise), and the strip video has one too,
  for decks mounted sideways or upside down.
- **A headless server mode (Sam Sabin).** The same controller
  can also run with no window at all, serving the web page on
  its own — for a PC that is only ever used from a phone or a
  tablet.
- **Phone and tablet styling (Sam Sabin).** The web page now
  has styling sized for phones and tablets, and a refreshed
  theme, so the remote is easier to use on a small screen.
- **The Dashboard QR code follows the address you used (Sam
  Sabin).** The QR code used to point at the first network
  address the app found, which could be the wrong one on a PC
  with several. It now points at the address the page was
  actually opened with.
- **Button sizing corrections (Sam Sabin).** Buttons in the
  web page render at corrected sizes.
- **Dial settings save on their own (Sam Sabin).** Changing a
  dial or touch-strip assignment now saves just that control,
  instead of riding along with the main settings save.
- Everything from v2.6.0 and earlier is still here: the startup
  conflict check, Number Pad Mode, ATEM control, the mic stand
  control, and the rest. One small fix came in with the rebuild:
  the settings test data that had failed a test since v2.4.0
  now matches what the test asks for (Sam Sabin).

## v2.6.0 — 2026-12-19

- **New: the startup conflict check.** If other control software
  is already running when PTZ Deck Lite starts — the Elgato
  Stream Deck software, Bitfocus Companion, VSDinside/Mirabox
  deck software, Loupedeck, or ATEM Software Control — those
  apps and PTZ Deck Lite would fight over the same deck,
  cameras and switcher, and control would misbehave with no
  explanation. PTZ Deck Lite now checks BEFORE it opens any
  device and, if it finds a fight, says so up front: the dialog
  names each app and what it controls, and offers three
  choices — close the apps for me (a polite close first; a
  force close only if an app will not exit, and only after you
  click), close them myself (then a re-check), or exit PTZ Deck
  Lite. Apps that may only interfere — OBS Studio, Zoom, Teams,
  a vendor camera-control app — get a warning instead: start
  anyway or exit, your choice, and they are never closed for
  you. Every detection and every choice is written to the
  activity log; if you exit over a conflict, the record is
  also saved to a file (conflict-log.txt, in the settings
  folder) so it survives the app closing.
- The check is a snapshot at startup. It does not watch for
  apps started later — that may come in a future version. If
  the deck still cannot be opened after a clean check, the log
  now says plainly that another app may be holding it.
- If the check itself cannot run at the first look (a Windows
  hiccup reading the process list), startup continues anyway
  and the log says so — the check must never be the reason the
  app will not start. But once a real conflict has been found
  and you have acted on it, a re-check that cannot run stops
  the start instead: devices are never opened on an unverified
  state.
- Roadmap note: this feature took the v2.6.0 slot that was
  planned for the Setup Wizard. The wizard moves to v2.7.0.

## v2.5.0 — 2026-12-13

- **New: Number Pad Mode.** If your keyboard has a number pad,
  those 17 keys can now work as a second control surface — each
  key can hold the same kind of assignment as a Stream Deck
  button: a label, a symbol, a colour, a picture, and any action
  (presets, hold-to-move camera moves, ATEM switching, window
  actions, the mic stand, and the rest). Turn it on in Settings
  (the "Number pad" box) or from the tray menu's **Number Pad
  Mode** checkbox. It is **off unless you turn it on** — while it
  is off, the app does not touch your keyboard at all.
- **Nothing is pre-assigned.** Every pad key starts **Not set**
  and behaves exactly like a normal number-pad key — digit with
  NumLock on, navigation key with NumLock off — until you choose
  its action. Only assigned keys are captured: pressing one fires
  its action and the keystroke does not leak into the program you
  are using. Hold-to-move works like the deck buttons: hold the
  key to move, release to stop, and if anything interrupts (mode
  switched off, app closing) the app sends the stop itself.
- **A small on-screen number pad** appears while the mode is on:
  it stays on top of other windows, shows each key's picture and
  label (or "Not set"), lights up the key you are holding, and
  never steals the keyboard focus. Show or hide it from the tray
  menu or the Settings view; it remembers where you put it. The
  Settings view also shows whether capture is really running —
  if the keyboard hook could not start, it says so plainly
  instead of pretending.
- One honest limit: the pad's own **Num Lock** key can be
  assigned like any other — but then it fires its action instead
  of toggling NumLock. Leave it Not set if you still need it as
  Num Lock.
- **Fix pass (same day, after review, before this version went
  out):** a held number-pad key could, in one rare timing case,
  leave a camera moving after you let go of the key. That is
  fixed and covered by new tests that replay the exact failure.
  If the app ever does have to drop a key press, it now shows in
  the status and the activity log instead of staying silent, and
  the tray menu now shows "NOT capturing" rather than a plain
  tick if capture could not start.

## v2.4.0 — 2026-12-13

- **Your settings have a new home: the AppData folder.** Settings
  used to live in a `settings.json` file next to the app. They now
  live at `%LOCALAPPDATA%\PTZ Deck Lite\settings.json` (that is
  `C:\Users\<your name>\AppData\Local\PTZ Deck Lite\settings.json`).
  This is groundwork for a possible Microsoft Store version, whose
  install folder is read-only — AppData works for every kind of
  install, so there is one settings location for everyone. The app
  itself is now just the single .exe file.
- **The move happens by itself.** The first time v2.4.0 runs, it
  finds your old settings file next to the .exe and copies it to
  the new home — buttons, dials, strip gestures, camera and
  switcher settings all come across unchanged. The old file is left
  exactly where it was, untouched, as a backup. If both files exist,
  the AppData one is the one that counts.
- **Backup and restore, in the Settings view.** The Backup box now
  has **Export backup** and **Import backup** buttons. Export
  downloads a complete backup file; Import takes a backup file and
  checks it really is a PTZ Deck Lite backup before changing
  anything — a wrong or damaged file is refused and nothing is
  changed. That is the way to move your layout to a new PC now: no
  manual file copying. The Backup box also shows the exact path of
  your settings file, with an **Open settings folder** button that
  opens it in Explorer.
- **Saves are crash-safe.** Settings are now written by writing the
  new file alongside and swapping it in, so a crash or power cut
  mid-save can never leave a half-written settings file — you get
  either the old complete file or the new complete one.
- **Start on login — your choice, off unless you pick it.** A new
  option in the Settings view, "Start PTZ Deck Lite when I sign in
  to Windows", starts the app by itself when you sign in — minimized
  in the tray by the clock, without opening the editor in your
  browser. It stays off until you turn it on, and your choice is
  saved with your settings in the AppData folder.
- **Only one copy runs at a time.** If you open PTZ Deck Lite while
  it is already running, the new copy asks first — "PTZ Deck Lite is
  already running. Stop the running copy and start this one
  instead?" — with Yes, No and Cancel. Yes stops the running copy
  properly before the new one starts; No and Cancel leave the
  running copy exactly as it is.
- **Fix pass (same day, before this version was published).** Four
  safety fixes found by a review of the new features: importing a
  backup with an empty ("null") section can no longer wipe the
  matching part of your live settings — such a backup is refused
  and nothing changes; if saving fails while you change "Start on
  login", the Windows startup entry is put back to exactly what it
  was before, whatever that was; a second copy asking the running
  copy to stop during its first moments is now told to wait and
  retries until the request lands, instead of being told "OK" and
  then ignored; and the small file the app leaves in its settings
  folder to coordinate the one-copy-at-a-time check is now readable
  only by your own Windows account. A second review round then
  hardened the backup check further: the same empty-section trick
  spelled with different capital letters (for example "Buttons"
  instead of "buttons") is now refused too, a backup whose button
  list contains an empty entry is refused instead of crashing the
  import, and a settings file damaged in that same way now loads
  safely (the empty entries are dropped) instead of crashing the
  app at startup.
- Everything else behaves exactly as in v2.3.0: same buttons,
  dials, strip, switcher control and file format.

## v2.3.0 — 2026-12-13

- **The Stream Deck + dials now work.** On a Stream Deck +, each of
  the four dials can control camera pan, camera tilt, zoom, or the
  podium/mic stand — turning moves for as long as you keep turning,
  and faster turning means faster movement. A moment after you stop
  turning, the camera (or stand) stops by itself; the app also stops
  everything on shutdown, on unplugging the deck, and when the
  camera or settings change, so nothing is ever left moving.
  Pressing a dial stops it at once and switches that dial between
  normal and fine (slow, precise) movement.
- **Nothing is assigned until you assign it.** Every dial starts as
  "Not set" and does nothing — there are no factory guesses. You
  choose each dial's job in the Settings view; your choices are
  saved in settings.json and are still there after a restart. The
  strip above the dials shows each dial's job (or "Not set"), and
  updates when assignments or the camera change.
- **The touch strip is a control too.** Taps, long presses and
  swipes on the strip above the dials can each be set — again, only
  if you choose — to act like pressing the dial underneath, to stop
  everything, or (for swipes) to switch fine mode on all dials.
  Unassigned gestures do nothing.
- **Podium stand speed follows your hand.** With the standard
  FWD/REV/STOP stand sketch, a dial raises and lowers the stand by
  pulsing the motor, so a slow turn creeps and a fast turn runs. If
  your stand uses the older sketch that accepts a speed number,
  tick the new "speed number" box by the serial-device settings and
  the app sends the speed directly.
- Works with the VISCA cameras (serial and over IP) and PTZOptics
  HTTP cameras, and through the same path for ONVIF and OBSBOT
  cameras. Other Stream Deck models behave exactly as before, and
  existing settings files load unchanged — the dial section simply
  arrives empty until you fill it in.
- One honest caution: this build was verified with the full test
  suite, but no Stream Deck + was available in the lab — the first
  run on a real Plus is its hardware test, like the hall tests for
  earlier versions.

## v2.2.0 — 2026-12-05

- **Licensed under AGPLv3.** PTZ Deck Lite is now officially free
  software under the GNU Affero General Public License, version 3
  (the full text ships with the source as the LICENSE file). The
  Settings footer no longer says "Not for commercial use": the AGPL
  allows anyone to charge for their own installation and support
  work, while any version they share, or let others use over a
  network, must stay open, keep the original credit, and share its
  changes back so everyone benefits. The name PTZ Deck Lite and the
  app icon remain Vaughn Craddock's.
- **A QR code on the Dashboard.** Next to the network address, the
  Dashboard now shows a QR code for this PC's address on the hall
  network. Point a phone or tablet camera at it and the control
  page opens — no typing a long address on a small screen. The
  code holds only the address (no passwords or keys), it is
  generated fresh from the app's current settings each time the
  Dashboard loads, so it follows address and port changes made
  in Settings (a port change applies when the app next restarts
  its web server, as before), and it only appears while network
  access is switched on.
- **ATEM control over USB — experimental.** The switcher settings
  now offer USB as a second connection choice, for halls where the
  ATEM Mini is plugged into the PC by its USB-C cable and is not
  on the network. It is marked experimental: it speaks the ATEM's
  USB tunnel protocol directly, but it has not yet had its
  real-hardware test at a hall. USB needs a one-time driver change
  on the PC (point the ATEM's control interface at the WinUSB
  driver with the free Zadig tool); after that change, ATEM
  Software Control can no longer use that interface until the
  driver is put back, and it must stay closed while PTZ Deck Lite
  is using USB. Ethernet stays the recommended way to connect a
  switcher — it needs no driver change and everything keeps
  working at the same time.

## v2.1.0 — 2026-12-05

- **The deck can now run the video switcher too.** A Blackmagic
  ATEM (Mini, Mini Pro, Extreme) on the network can be controlled
  from the same buttons that move the camera, so the ATEM itself
  can stay hidden in the rack and the AV brother works from one
  surface. New button actions: take an input to Program (on air),
  load an input into Preview, CUT, and AUTO. Quick-pick buttons
  "ATEM Input 1 — Camera" and "ATEM Input 2 — Media" match the
  standard hall layout, and a brand-new setup starts with Camera,
  Media, CUT and AUTO already on the first four buttons.
- **Tally lights.** A switcher button's frame turns red while its
  input is live and green while it sits in preview — on the
  physical Stream Deck and on the web grid alike — and it follows
  changes made anywhere, even from ATEM Software Control on
  another PC.
- **Switcher setup is one fieldset in Settings.** Turn control on,
  type the ATEM's IP address, and use "Test switcher connection" —
  a real handshake that reports the switcher's name and which
  input is on air. The Dashboard gains a switcher status card next
  to the camera and deck cards, and the network scanner now finds
  ATEMs too: "Use this switcher" sets the address in one click. If
  the ATEM's address ever changes, the Dashboard notices a
  same-named switcher at a new address and offers it.
- **Ethernet now, USB later.** This version controls the ATEM over
  the network (the way Companion and other controllers do it); the
  USB webcam feed keeps working at the same time. USB control is
  designed for but not included — it needs a driver change on the
  PC that would block Blackmagic's own software, so it waits for
  its own release.
- Existing settings files, buttons and decks work exactly as
  before; the switcher section is added automatically, off until
  you turn it on. One caution: if you ever go back to v2.0.0 and
  save settings there, the old version drops the switcher section —
  coming back to v2.1.0 means typing the ATEM's address once more.

## v2.0.0 — 2026-12-05

- **Three views, and the Dashboard opens first.** The page now opens
  on a Dashboard with the app title and version, live status cards, a
  small camera preview, and a working on-screen copy of the deck
  buttons. A "Buttons only" view shows just the button grid (the
  clean view for running a meeting from a phone or tablet), and a
  "Settings" view holds all the settings plus the full button editor,
  exactly as before. There is no password anywhere — editing simply
  lives only in the Settings view, so nothing can be changed by
  accident from the Dashboard. The Settings view carries a small
  author line at the very bottom.
- **The web buttons really work.** Pressing a button on the Dashboard
  or Buttons-only grid fires it through the same path as a physical
  Stream Deck key — tap for presets, hold for move/zoom/focus — and
  the last-pressed highlight stays in sync between the web page and
  the deck. If a phone loses its connection mid-hold, the app stops
  the camera by itself after about a second and a half.
- **Network access switch.** A new setting (also in the tray menu)
  chooses whether other devices on the same network can open the
  pages, or only this PC can. It is ON by default, matching how the
  app has always behaved, and flipping it restarts just the web
  server — the deck keeps working.
- **Status you can trust.** When the app starts it now really tests
  the camera — an HTTP request, a VISCA inquiry packet, a serial
  port check, a device check, or a real ONVIF exchange, depending on
  the type — and keeps re-testing about once a minute. The Dashboard
  shows the configured camera with all its settings (passwords shown
  only as Set / Not set, never the value), the test result, and the
  Stream Deck's model, key count, icon size and last repaint result.
- **New camera type: ONVIF.** ONVIF PTZ cameras can now be controlled
  directly — presets, home, hold-to-move and zoom — with the camera's
  own preset list shown in Settings so you can see which preset each
  button number calls.
- **Smarter camera scanner.** The "Find cameras" scan now works for
  every camera type and probes each device for a web page, VISCA over
  IP, ONVIF, and RTSP video streams. "Use this camera" fills in the
  IP, the VISCA or ONVIF port, and the preview stream in one click.
- **Live preview on the Dashboard.** Each camera can carry a preview
  stream address (the scanner can find it) plus its own stream login
  when that differs from the camera login. The app fetches the stream
  itself — RTSP is converted to a browser-playable video stream,
  snapshot/MJPEG feeds are proxied — so the login never appears in
  the browser.
- **The app has its icon.** The lens-and-arrows icon now appears on
  the .exe (with version details naming PTZ Deck Lite 2.0.0), in the
  system tray, and as the web page's icon; the page can also be added
  to a phone's home screen like an app.
- **Security hardening.** Camera passwords are no longer sent to
  phones or browsers — only this PC's own Settings editor ever
  receives them — and the app now turns away settings-changing
  requests that come from other websites (cross-site request
  protection).
- Existing settings files load unchanged, and physical Stream Deck
  buttons work exactly as before.

## v1.1.0 — 2026-12-04

- **Fine nudge control for movement buttons.** Any Move, Zoom or
  Focus button can now be set to "Fine nudge" in the editor: a tap
  moves the camera for just the step length you choose (in
  milliseconds, 30–1000, default 120) and then stops on its own —
  one tiny step per tap, for aiming the camera in small increments
  instead of the big jumps a held button makes. For the finest
  control, pair nudge with low speeds (move speed 2–4, zoom/focus
  speed 0–1). Buttons without nudge set keep working exactly as
  before: they move for as long as they are held.
- The version number now shows in the settings page header and in
  the tray icon's tooltip, so the running build is easy to identify.
