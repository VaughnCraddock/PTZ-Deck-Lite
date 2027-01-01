# PTZ Deck Lite — Go Edition

## Windows quick start

PTZ Deck Lite runs as a native Windows x64 application. Its Wails desktop window
requires the Microsoft Edge WebView2 Runtime. Go is only needed to build or
debug the app.

1. **Launch the dashboard.** Double-click `PTZ-Deck-Lite.exe` to start the
   controller and open its dashboard. A local build is in `build\PTZ-Deck-Lite.exe`.
2. **Start automatically at sign-in (optional).** Launch the executable from the
   folder where you plan to keep it. In **Settings**, enable **Start on login**.
   At your next Windows sign-in, the controller starts in the system tray.
3. **Reopen or quit.** Closing the window leaves the controller running.
   Double-click its tray icon by the clock to reopen it. To stop the controller,
   right-click the icon and choose **Quit**.

To run from source in VS Code, select **PTZ Deck Lite (desktop)** and press
**F5**. For build commands, see the [desktop build guide](cmd/desktop/BUILD.md).

## About

A single-binary port of PTZ Deck Lite (the Node.js app in `~/workspace/ptz-deck-lite`).
Built 2026-10-22 at Vaughn's direction, to his **2-file rule** — and since
v2.4.0 the deliverable is just **one file**: `PTZ-Deck-Lite.exe`. Settings
live in the user's AppData folder (`%LOCALAPPDATA%\PTZ Deck Lite\settings.json`),
so the exe can sit in a read-only install folder (Microsoft Store preparation);
a `settings.json` beside the exe from an older version is migrated to AppData
automatically on first run, and the old file is left in place. The executable
includes all editor assets.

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
from `cmd/desktop/rsrc_windows_amd64.syso` (regenerate with goversioninfo from
`cmd/desktop/versioninfo.json` + `assets/icons/ptz-deck-lite.ico`).

## Dashboard camera preview

In **Settings → Camera**, choose **Camera to control** and click **Use this camera now**. Choosing a network camera also switches the dashboard away from USB video. For PTZOptics HTTP, the monitor refreshes `/snapshot.jpg` on the selected camera’s web port. If your model uses a different path, enter its preview URL before applying. **Use main camera for video** restores automatic source selection after a manual override.

### USB camera preview

To use a USB camera for dashboard video, open **Settings → Camera**, enable
**Use USB video for the dashboard**, click **Find USB cameras**,
select a device, and click **Use this camera now**. The desktop dashboard and
web viewers receive video from that camera on the controller PC. Clear the
checkbox and apply again to use the saved preview URL. Windows uses its native
camera APIs. Linux needs `ffmpeg` on the controller's PATH for USB preview.

## Source layout

| Directory | Contents |
|---|---|
| `cmd/desktop/` | Wails window, desktop dashboard assets in `ui/`, and Windows executable resources |
| `cmd/server/` | Foreground server entry point |
| `internal/api/` | HTTP routes, request checks, public settings responses and the PWA manifest |
| `internal/services/` | Shared startup, device drivers, tray integration and handlers that operate on live equipment |
| `internal/models/` | Settings types and defaults, editor grids and Stream Deck hardware definitions |
| `internal/database/` | JSON settings storage, legacy file migration and atomic writes |
| `frontend/src/` | Browser editor HTML, CSS and JavaScript |
| `frontend/components/` | Editor components, including the number-pad grid |
| `assets/` | Application icons and design artwork |

## System tray (Windows)

The Windows build has no console window — it runs as a tray app.
When it's running you'll see a small camera-lens icon in the system
tray by the clock, with the tooltip "PTZ Deck Lite". The app keeps
running in the background when you close the desktop window;
the icon is how you reach it:

- **Double-click the icon** (or right-click → **Open settings**) —
  restores the desktop window and opens Settings.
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

## Run and build

From the repository root, use Go 1.27 or later.

```sh
go run ./cmd/desktop
```

For a foreground controller, run `go run ./cmd/server` and open the URL
printed in the console (default `http://localhost:8088`). Ctrl+C shuts it
down. Both commands use the same settings, devices, editor and single-instance
guard. The desktop command opens a Wails window with a camera monitor, equipment
status, live control deck and settings editor. The browser dashboard remains
available on the configured web port.
The server exits if another instance or a startup conflict needs an operator's
decision.

```sh
go test ./...
go build -o ptz-deck-server ./cmd/server
```

Build the Windows desktop executable in PowerShell on 64-bit Windows:

```powershell
go build -tags production -ldflags "-s -w -H windowsgui" -o PTZ-Deck-Lite.exe ./cmd/desktop
```

To cross-compile the same executable from Linux:

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -ldflags '-s -w -H windowsgui' -o PTZ-Deck-Lite.exe ./cmd/desktop
```

The executable embeds the editor, fonts and icons. Building the frontend
requires only the Go build command.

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

## Contributors

- **Vaughn Craddock** — creator and maintainer.
- **Sam Sabin** (GitHub: samsabin97-glitch) — the v3.0 desktop
  rebuild: the Wails desktop app and the restructured source
  layout (`cmd/desktop`, `cmd/server`, `internal/…`), the USB
  camera preview, the phone and tablet styling, the dynamic
  Dashboard QR code, and the button sizing corrections.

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
