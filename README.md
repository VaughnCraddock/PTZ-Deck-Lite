# PTZ Deck Lite — Go Edition

A single-binary port of PTZ Deck Lite (the Node.js app in `~/workspace/ptz-deck-lite`).
Built 2026-10-22 at Vaughn's direction, to his **2-file rule** — and since
v2.4.0 the deliverable is just **one file**: `PTZ-Deck-Lite.exe`. Settings
live in the user's AppData folder (`%LOCALAPPDATA%\PTZ Deck Lite\settings.json`),
so the exe can sit in a read-only install folder (Microsoft Store preparation);
a `settings.json` beside the exe from an older version is migrated to AppData
automatically on first run, and the old file is left in place. No Node.js, no
npm, no runtime folder, no first-run downloads — copy the exe to any Windows
10+ 64-bit PC and double-click it. It opens the editor in the browser itself.

## The web page (v2.0.0)

The page the app serves has three views, switched by the buttons at
the top. **Dashboard** (the default) shows the app title/version,
status cards (configured camera with passwords shown only as
Set / Not set, a real per-driver connection test that re-runs about
once a minute, Stream Deck detection + last repaint, preview state),
a small live camera preview, and a working on-screen replica of the
deck grid — presses go through the same `handleKey` path as the
physical deck, with a server-side dead-man watchdog (~1.5 s) that
stops the camera if a web client vanishes mid-hold. **Buttons only**
is just that grid. **Settings** is the full v1 editor plus system
settings, and carries the author footer at the bottom. A
`allowNetworkAccess` setting (Settings view + tray menu checkbox,
default ON) switches the web server between all-interfaces and
127.0.0.1-only binding, restarting just the web server in place.
New in v2: the ONVIF driver (`onvif.go`), the protocol-aware scanner
(HTTP + VISCA-over-IP + ONVIF + RTSP probes), and the preview gateway
(`preview.go`: HTTP snapshot/MJPEG proxying and an RTSP → fragmented
MP4 gateway the page plays with MSE; stream credentials are used
server-side only). The exe embeds the concept-3 icon + version info
from `rsrc_windows_amd64.syso` (regenerate with goversioninfo from
`versioninfo.json` + `assets/icons/ptz-deck-lite.ico`).

## What's inside (all commented — the code doubles as Go study material)

| File | Job |
|---|---|
| `main.go` | Startup wiring: settings → deck → web server (file header = full tour) |
| `conflicts.go` | Startup conflict check (v2.6.0): before any device opens, scan for other control apps (Stream Deck software, Companion, ...) that would fight this one for the equipment; `_windows`/`_other` halves do the scan, prompts and app closing |
| `server.go` | The `/api/*` JSON API — identical paths/shapes to the Node server |
| `settings.go` | settings.json format, defaults, migration |
| `models.go` | Editor grids + USB hardware IDs (from the Elgato core library) |
| `render.go` | Button picture renderer; fonts embedded via `//go:embed` |
| `deck.go` | Stream Deck protocol per generation (JPEG Gen2 / BMP Mini+original, brightness, key input) |
| `hid_windows.go` | Windows HID via SetupAPI + hid.dll syscalls — **pure Go, no CGo** |
| `hid_other.go` | Non-Windows stub → simulation mode |
| `drivers.go` | Dispatcher + PTZOptics HTTP driver |
| `visca.go` | VISCA serial packets (byte-identical to Node) |
| `serial.go` | Shared serial manager (ports stay open; Arduino reboot wait) |
| `serialcmd.go` | Generic serial device buttons (mic stand FWD/REV/STOP) |
| `osc.go` | OBSBOT OSC-over-UDP driver |
| `uvc.go` | UVC driver (Linux v4l2-ctl / command template) |
| `scanner.go` | Subnet camera scanner (64 goroutines) |
| `numpad.go` | Number Pad Mode (v2.5.0): scan-code key table, capture decisions, dispatch — see NUMPAD-DESIGN.md |
| `numpad_windows.go` | The Windows keyboard hook (WH_KEYBOARD_LL) + on-screen assistant window |
| `numpad_other.go` | Non-Windows stub — the mode reports itself unavailable |
| `main_test.go` | Protocol/render/settings test suite (`go test ./...`) |

## System tray (Windows)

The Windows build has no console window — it runs as a tray app.
When it's running you'll see a small camera-lens icon in the system
tray by the clock, with the tooltip "PTZ Deck Lite". The app keeps
running in the background when you close the settings browser tab;
the icon is how you reach it:

- **Double-click the icon** (or right-click → **Open settings**) —
  reopens the settings page at http://localhost:8088.
- **Right-click → Restart** — relaunches the app (handy after
  plugging in a Stream Deck) and shuts the old copy down.
- **Right-click → Quit** — stops the web server and the deck
  listener and exits completely.
- **Right-click → Number Pad Mode** (v2.5.0, ticked when on) —
  turns the keyboard number-pad control surface on or off, the
  same switch as the Settings view; **Show/hide number pad
  window** toggles its on-screen assistant. See NUMPAD-DESIGN.md.

## The one format difference

Settings files are interchangeable with the Node edition, with one addition:
an uploaded button picture is stored **inside** settings.json as base64
(`imageData`) instead of in an `images/` folder — that's what keeps the
deliverable at just the exe. If a Node-edition `images/` folder sits next to the exe at first
run, its pictures are folded into settings.json automatically, once.

## Build

```sh
export PATH=~/workspace/tools/go/bin:$PATH   # Go 1.27.3 (official tarball, hash-verified)
go test ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags '-s -w' -o PTZ-Deck-Lite.exe .
```

Windows cross-compiles from Linux because every dependency is pure Go
(`go.bug.st/serial`, `golang.org/x/image`, `golang.org/x/sys`).

## Verification status (2026-10-22)

- `go test ./...` — all pass: VISCA bytes exact, OSC encoding, serial payloads,
  deck packet headers + JPEG/BMP payloads reassembled and decoded, input-report
  parsing, renderer wire formats, Node-settings load, scanner vs fake camera.
- Linux build live-smoked: bootstrap, instant camera retarget, fake camera
  received exactly `poscall&1`, `up&10&10` → `ptzstop`; upload persisted into
  settings.json; previews pixel-checked (photo cover-crop, dim band, label,
  gold border).
- **Not yet run on a real Stream Deck or real hall hardware** — same standing
  caveat as every PTZ Deck Lite edition. First run at the hall is the test:
  close the Elgato software first.
- Windows exe: 10,372,608 bytes, SHA-256 `07319081cf075327f6053c9c727fb92297e9d396da92f678a9b2f0cf7b9802f8`.

## First real-hardware use — Kingdom Hall, 2026-12-04

Vaughn set up an **ADKIDO 20X PTZ** camera at a Kingdom Hall (factory IP
192.168.1.123; on the hall network **172.16.1.250**). The camera does not
speak PTZOptics HTTP CGI — it needs **VISCA over IP (UDP 52381)**.

- New driver `viscaip.go` (VISCA packets over UDP, configurable IP/port/
  address) + editor panel; exe built with `-H windowsgui` so there is no
  console window. Delivered as `PTZ-Deck-Lite-visca-ip-2026-12-04.zip`.
- Field bug 1: physical deck presses did nothing while editor Test buttons
  fired the camera. Cause: key-input read used a blocking read on an async
  HID handle (writes used the async handle correctly, so pictures drew
  fine). Fixed; delivered as `PTZ-Deck-Lite-buttonfix-2026-12-04.zip`.
  Vaughn confirmed presses work. Elgato software was uninstalled on the
  hall PC.
- Field bug 2: uploaded button pictures showed only the solid background
  color. Cause: the editor's own older settings snapshot saved back over
  the picture data, keeping only the file name (e.g. `key-10.jpg`) and
  dropping the image. Fixed so a settings save can never wipe a stored
  picture; delivered as `PTZ-Deck-Lite-picturefix-2026-12-04.zip`. Vaughn
  confirmed pictures show on the keys.
- **Preset numbering (Vaughn's rule):** the ADKIDO's first preset is camera
  preset 0. The app counts from 1 — button preset 1 calls camera preset 0,
  preset 2 calls camera preset 1, etc. — for recall and save on VISCA.
- **Startup preset:** editor dropdown (presets 1–32 plus None, default
  Preset 1); on app start the camera is sent to the selected preset.
- **Window actions** (delivered as `PTZ-Deck-Lite-features-2026-12-04.zip`):
  "show an app's second window fullscreen" (JW Library) and "toggle two
  apps" (Zoom's second window takes over the same display while JW Library
  minimizes; toggling back restores it). Both have a Program display
  dropdown (front-of-hall screen). Unverified on the hall PC: which window
  is picked as the "second" one — a "Custom window" option lists open
  windows as a fallback.
- **Pending:** tray/TSR mode (icon by the clock, menu Open / Restart /
  Quit). The current build hides the console but has no tray icon.
- **Fine movement controls (Vaughn, 2026-12-04, at the Kingdom Hall):**
  up/down/left/right/zoom-in/zoom-out currently move in too great an
  increment — he wants extremely fine controls baked into the app for
  those buttons (per-button fine nudge mode, e.g. a short timed step at
  low speed, adjustable in the editor).

## License

PTZ Deck Lite is free software, licensed under the **GNU Affero
General Public License, version 3** (AGPLv3) — see the `LICENSE`
file in this repository. Copyright (C) 2026 Vaughn Craddock.

In plain terms: anyone may use, study, share, and improve this
software, including charging for their own installation or support
work. But any version they share with others — or let others use
over a network — must stay under this same license, with its source
code available and the original credit intact, so improvements flow
back to benefit everyone. There is no warranty.

The name "PTZ Deck Lite" and the app icon are Vaughn Craddock's.
The license covers the code, not the name or icon: a modified
version must use its own name and must not present itself as the
original.

Contributions are welcome by pull request. Nothing merges into
this project without the maintainer's review and approval.
