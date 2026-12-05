# PTZ Deck Lite — Web Remote and No-Elgato Mode Design

Status: design prepared 2026-11-10 after Vaughn asked whether a congregation
without an Elgato Stream Deck could run the system on the AV PC and control the
camera from a phone, tablet, or another web browser.

## V2 dashboard requirements — Vaughn, 2026-12-05 (at the Kingdom Hall)

Vaughn's next-version vision, stated on a live call from the hall. This section
supersedes the PIN/pairing recommendation further down.

- **Reachable by other devices on the same network** (Vaughn, 2026-12-05).
  Already true in the code today: `main.go` binds the server with
  `addr := fmt.Sprintf(":%d", settings.Port)` — all interfaces, not
  localhost-only — so a phone or tablet on the hall LAN can open
  `http://<AV-PC-IP>:8088` right now. V2 makes this a designed feature:
  the dashboard displays the PC's LAN address and a QR code for it, the
  guide covers the one-time Windows Firewall "allow on Private network"
  prompt, and the AV PC gets a DHCP reservation so the address never
  changes. **The network reach is a switch Vaughn controls** (his words:
  "something that can be turned on and off"): a new additive settings field
  `allowNetworkAccess` (default ON, matching today's behavior). ON = server
  binds all interfaces; OFF = server binds 127.0.0.1 only, so the app
  answers only on its own PC. The switch lives in the Settings view and is
  mirrored in the tray menu for quick control at the PC; flipping it
  restarts just the web server in place (no app restart, the physical
  Elgato path is unaffected either way). The dashboard shows the state
  plainly: the LAN address + QR when ON, "This PC only" when OFF.
  Caveats to state in the guide: guest Wi-Fi with client isolation
  blocks device-to-device traffic even on the same SSID, and until the v2
  view split ships, that LAN address opens today's full editor — the view
  separation is what makes handing the address out safe.
- **The default page is a Dashboard + Live Controls page, not the editor.**
  Top of page: app title, version, and overall system status.
- **Status cards, auto-tested the moment the app starts** (and refreshed
  periodically — "configured" is not the same as "verified"):
  - *Configured camera*: name, connection type, and ALL of its settings shown
    read-only (IP, control port, camera address, COM/device/OSC fields as
    applicable). The camera password is shown only as Set / Not set — never
    its value.
  - *Camera connection*: a REAL test per driver, not just the configured
    message. (Current gap: the VISCA-over-IP driver's `status()` only reports
    what is configured, and `/api/camera-test` returns that same message for
    non-HTTP types.) HTTP cameras get a web request; VISCA-over-IP/serial get
    a safe inquiry packet that never moves the camera; serial/UVC check the
    port/device exists.
  - *Elgato / Stream Deck*: detected or not, model, key count, icon size,
    and whether the last repaint succeeded.
  - *Preview*: stream found or not, and which stream the preview is using.
- **Small preview window on the dashboard** for the configured camera.
  Verified from the ADKIDO 20X manual: RTSP main `rtsp://<ip>:554/live/av0`,
  sub-stream `rtsp://<ip>:554/live/av1`, ONVIF port 2000, VISCA over IP port
  52381, codecs H.264/H.265/MJPEG. Browsers cannot play RTSP directly, so the
  PC app gateways it: sub-stream converted to a browser-playable form
  (WebRTC/MSE-style component), with a refreshed-snapshot fallback for cameras
  that offer a JPEG snapshot. Preview stays small and muted; controls are the
  main job.
- **Web controls on the same dashboard: a full on-screen replica of the
  Elgato setup** — the same grid layout as the detected/selected deck model,
  same labels, symbols, colors, and pictures, and EVERY button works:
  click/tap fires it through the same `handleKey` path as the physical deck
  (tap = press, hold = move, release = stop), with the last-pressed highlight
  kept in sync between web and deck. This is the fallback controller: if the
  Elgato breaks, is unplugged, or was never bought, the web page alone can
  still call every preset and run every control. (Distinct from today's
  editor grid, where clicking a button only selects it for editing and only
  the separate Test button fires the selected one.)
- **Three views, switched by buttons on the page** (Vaughn, 2026-12-05):
  1. **Dashboard** (what opens first): title, status cards, small preview,
     and the working button grid.
  2. **Controls-only view**: a "buttons only" button hides EVERYTHING else —
     settings, status, all of it — leaving just the Elgato button/preset
     grid on screen. This is the view for running a meeting, and the clean
     full-screen view for a phone or tablet.
  3. **Settings view**: a **Settings button** opens it. It shows all the
     system settings AND the button editor — today's whole editor page
     becomes this view.
- **Settings protection with NO password** (Vaughn's explicit decision,
  2026-12-05, refined minutes later): there is no password anywhere. The
  protection is separation — the dashboard and controls-only views never
  edit anything; every setting and the button editor live only in the
  Settings view, reached by one deliberate click on the Settings button, so
  nobody changes a setting by accident while running a meeting. (This
  replaces the earlier same-call idea of a PC-only setup mode / server-side
  refusal: Vaughn's final word is that the Settings view itself carries the
  editing ability.)
- **Protocol-aware scanner (fixes a confirmed bug).** Today
  `renderCamPanel()` hides the scan panel unless the type is PTZOptics HTTP,
  and the scanner itself only probes TCP port 80 and looks for "ptzoptics" in
  the web page — so VISCA-over-IP cameras can neither be scanned for nor
  identified. The v2 scanner probes every candidate host for:
  - HTTP web UI (port 80) + camera web-page link,
  - VISCA over IP (UDP inquiry on 52381, plus the port in settings — the
    ADKIDO web UI also lists a "Visca port" default of 3001),
  - ONVIF (WS-Discovery and the ONVIF port, 2000 on the ADKIDO) for
    name/model and stream URIs,
  - RTSP video streams (port 554; known path patterns such as `/live/av0`
    main and `/live/av1` sub, or the ONVIF stream URI).
  Results show IP, protocols found, stream URLs found, and (in Setup Mode) a
  "Use this camera" action that fills in the camera IP, VISCA port, and the
  preview stream in one click. Stream scanning applies to ANY VISCA-over-IP
  camera, not just one brand.
- **New camera type: ONVIF over IP** (Vaughn, 2026-12-05). Added to the
  existing type list (PTZOptics HTTP, VISCA over IP, VISCA serial, VISCA over
  USB/UVC, OBSBOT OSC). Fields: IP, ONVIF port (default 80; the ADKIDO uses
  2000), and the camera username/password the settings already store.
  Actions map onto the existing button actions: preset-recall → ONVIF
  GotoPreset, preset-save → SetPreset, home → GotoHomePosition,
  hold-to-move → ContinuousMove (button speeds scaled to ONVIF's −1..1
  velocity), release → Stop, zoom likewise. The startup status test is a real
  ONVIF exchange (device information + profiles), so "connected" means the
  camera actually answered. Implementation note: ONVIF is SOAP/XML over
  HTTP — write a small pure-Go client on the standard library so the
  no-CGo, single-exe cross-compile survives. Known quirk to handle: ONVIF
  presets are named tokens, not bare numbers — the driver fetches the
  camera's preset list and maps button preset N to the Nth camera preset;
  the Settings view shows that list so the mapping is visible.
- **Editable preview link, on every camera type** (Vaughn, 2026-12-05). The
  camera settings gain a **Preview stream URL** field: auto-filled by the
  scanner / ONVIF stream lookup when one is found, and hand-editable at any
  time in the Settings view (examples shown per type, e.g.
  `rtsp://<ip>:554/live/av1`). The dashboard preview plays whatever this
  field holds. New settings fields: `previewUrl`, plus stream credentials
  below.
- **Stream credentials for ALL configuration types** (Vaughn, 2026-12-05).
  Some cameras put the video stream itself behind a username and password,
  and that login is not always the control login. So every network camera
  type gets **stream username / stream password** fields (`streamUsername`,
  `streamPassword`), defaulting to "same as the camera login" with an
  override when they differ. The PC app — never the browser — uses them:
  it authenticates to the camera (RTSP digest/basic, or HTTP auth for
  snapshot/MJPEG feeds) and serves the preview to the page itself, so
  credentials never appear in the page, in a stream URL shown on screen, or
  in the activity log.
- **App icon — chosen** (Vaughn, 2026-12-05): concept 3, the camera lens with
  four-way arrows (teal/white on navy). One artwork for the exe, the system
  tray, and the web page (favicon + header). Full set already built in
  `assets/icons/`: `ptz-deck-lite.ico` (16–256 px), PNG sizes 16–512,
  `favicon.ico`; tray-size test at 16 px verified readable on light and dark
  backgrounds. When the v2 build embeds it, the exe version info should also
  carry Vaughn's name as author.
- **The Settings view contains the FULL current button editor** (Vaughn,
  2026-12-05 — he checked the mockup and the editor was only a footnote):
  all deck buttons shown in the grid, click one to select it, and the
  complete per-button configuration exactly as today's editor has it —
  up-to-3 label lines, symbol, background/text colors, picture upload,
  action type with its own options (preset number, move/zoom speeds,
  serial-send payloads and line endings), quick-pick templates, Test
  button, Clear button. Nothing about button configuration is reduced in
  v2; it only changes WHERE it lives (Settings view) and what a grid
  click does there (select-to-edit instead of fire).
- **Author credit** (Vaughn, 2026-12-05): at the BOTTOM of the Settings view
  only — deliberately NOT on the dashboard / front screen. Small and modest,
  not big or ostentatious, but informative: name AND email. Footer line:
  "Made by Vaughn Craddock · vaughncraddock@gmail.com · Not for commercial
  use." in small print, alongside the app version number. (Same address and
  spirit as the guide's existing end notice.)
- **Compatibility contract — move, never break** (Vaughn's hard rule,
  2026-12-05). Everything above is additive. Existing `settings.json` files
  load unchanged: new fields (`previewUrl`, `streamUsername`,
  `streamPassword`, the ONVIF type) arrive through the same
  `migrateCamera` fill-from-defaults pattern the settings loader already
  uses — no renamed or dropped fields, no reformatting of anyone's working
  hall configuration. All existing camera types and every configured button
  keep working exactly as before, and the physical Elgato path (deck
  listener → `handleKey`) is untouched by the web work: the web grid calls
  the same handler, it does not replace it. Gate for calling v2 done: the
  full existing Go test suite passes (verified green at spec time,
  2026-12-05) plus a real-deck button test on the hall setup.
- **Build order**: (1) dashboard shell + startup auto-tests + read-only
  settings display; (2) the three views + settings separation; (3) web
  control grid in sync with the deck; (4) protocol-aware scanner incl.
  VISCA-over-IP + stream discovery; (5) ONVIF driver + preview-link and
  stream-credential fields; (6) preview gateway on the sub-stream.

## Short answer

Yes. This should be an additional operating mode of the existing Go edition,
not a separate camera-control engine.

The PC application remains the control hub. It talks to the camera using the
existing drivers (PTZOptics HTTP, VISCA serial, UVC, or OBSBOT OSC). Phones and
tablets talk only to the PC application through a touch-friendly web page.
That relay design is important: a browser on a phone cannot directly use a
USB/serial camera connection, and direct browser-to-camera requests are also
affected by camera authentication and browser cross-origin rules.

## What already exists

Verified against the Go source on 2026-11-10:

- `main.go` starts an HTTP server using the configured port (default 8088).
- The server address is written as `:8088`, so the Go server is not coded as
  localhost-only. Windows Firewall can still block a phone until the program
  is allowed on the local network.
- `server.go` already exposes `POST /api/test-button`; it calls the same
  `handleKey` path used by a physical Stream Deck.
- Configured buttons, labels, colors, uploaded images, actions, presets, and
  the existing button-preview endpoint can therefore be reused by a remote
  page.
- The program already continues in simulation mode when no deck is found;
  the camera and web server do not fundamentally depend on Elgato hardware.

The current web page is an editor, however, not a safe live operator remote.
It exposes camera settings, button editing, picture upload, preset-save
actions, scanning, and settings import/export. It also has no login or PIN.
It should not simply be handed to every phone on a hall network as the live
control surface.

## Product modes

One executable should support all three modes:

1. **Deck + Web** — a Stream Deck is connected, and a phone/tablet can mirror
   and operate the same configured buttons.
2. **Web only / No Elgato** — no Stream Deck is required or expected. Startup
   should say “Web control ready” rather than treating the missing deck as a
   problem.
3. **Deck only** — the web remote can be disabled where a congregation does
   not want network control.

## Operator page: `/remote`

The remote page is separate from the editor and is designed for live use:

- Large touch targets for phones and tablets in portrait or landscape.
- Camera selector tabs when more than one camera is configured.
- Preset buttons using the same labels, symbols, colors, and images as the
  physical deck layout.
- A hold-to-move pan/tilt pad, hold-to-zoom controls, Home, and a prominent
  Stop control.
- The currently selected preset and last command result are shown clearly.
- Preset Save and other destructive/configuration actions are hidden by
  default. An operator PIN can unlock them for an authorized person.
- “Add to Home Screen” support so the page behaves like an app without an
  app-store download.
- No camera password, editor, scanner, upload, import, or general settings
  controls on the operator page.

Suggested address pattern:

```text
http://<AV-PC-LAN-IP>:8088/remote
```

Example only:

```text
http://192.168.1.50:8088/remote
```

At startup the PC app should display every usable local address and a QR code
for the remote page. The AV PC should have a DHCP reservation or static LAN
address so the bookmark/QR code does not break when its address changes.

## Network model

```text
Phone / tablet / laptop browser
          |
          | Wi-Fi or Ethernet on the hall LAN
          v
PTZ Deck Lite running on the AV PC  ---- existing camera driver ----> Camera
          |
          +---- optional future switcher driver --------------------> Switcher
```

Rules:

- No internet connection is required.
- The phone and AV PC must be able to reach each other on the local network.
  A guest Wi-Fi VLAN with client isolation can prevent that even when both
  devices appear to be “on Wi-Fi.”
- Do not port-forward the control page to the public internet. For control
  away from the hall, use Tailscale or another VPN.
- The PC must be awake and the application must be running.

## Safety requirements before live use

### Dead-man stop

A hold-to-move command starts with a button-down event and stops with a
button-up event. A phone can lose Wi-Fi, lock, crash, or close the page after
button-down. The server must therefore maintain a momentary-control watchdog:

- While a movement/zoom/focus control is active, the browser sends a short
  heartbeat.
- If the heartbeat stops for a defined short interval, the server sends the
  matching camera stop command automatically.
- The browser also sends stop on pointer release, pointer cancel, losing
  pointer capture, page hide, visibility change, and window blur.
- A visible Stop button sends stop for the active camera/control.

This watchdog does not exist in the current code and is a required addition,
not an optional refinement.

### One active operator

More than one browser can connect, but simultaneous movement commands can
fight. The production design should use a simple control lease:

- The first operator who touches a movement/preset control receives control
  for a short renewable period.
- Other screens can watch status but see “In use by <device name>.”
- Presets and movement renew the lease; inactivity releases it.

A simpler first release could allow last-input-wins, but the lease is safer
and easier for a congregation to understand.

### Access control

The existing editor and API are unauthenticated. Before enabling LAN remote
control as a shipped feature:

- Add a remote-access PIN or pairing code shown/approved on the AV PC.
  (SUPERSEDED 2026-12-05: Vaughn chose NO password — see the V2 section at
  the top of this doc for the Live Mode lock + local Setup Mode design.)
- Keep the editor/admin interface separate from the operator session.
- Do not expose camera passwords to the remote browser.
- Store only a salted hash of the remote PIN in settings, never the PIN as
  plain text intended for display.
- Preset Save remains disabled for a normal operator session.

## Multiple cameras

The current PTZ Deck Lite settings model contains one active camera. Instant
retargeting can point that one configuration at another IP camera, but that
is not the same as a proper multi-camera controller.

For halls with more than one PTZ camera, extend settings to a camera list:

```json
{
  "cameras": [
    { "id": "stage", "name": "Stage Camera", "type": "ptzoptics-http" },
    { "id": "platform", "name": "Platform Camera", "type": "visca-serial" }
  ]
}
```

Each camera keeps its own driver settings and button/preset layout or preset
labels. The remote page gets one tab per camera. Existing one-camera settings
files migrate to a one-item camera list.

## Video switcher integration

A video switcher is not required for camera preset control. The switcher
chooses which camera appears on the program feed; PTZ Deck Lite moves the
camera and recalls its shots. Those are separate jobs that can share one
phone screen after switcher support is added.

Switcher control is model-specific:

- Blackmagic ATEM models use Blackmagic’s network/USB control system and
  would need a dedicated driver and hardware testing.
- Other switchers may use IP, RS-232 serial, USB, infrared, or no external
  control at all.
- A generic design can provide `none/manual`, ATEM, generic serial, and
  generic HTTP drivers later, but the exact switcher brand/model determines
  what is possible.

The first web-remote release should control cameras only and leave the
physical switcher workflow unchanged. A second phase can add switcher input
buttons above the camera controls if the hall’s model supports control.

## Live video preview

Preset control does not require video inside the web page; the operator can
watch the hall display, confidence monitor, or streaming program feed.

A live preview inside the phone page is a separate feature. RTSP does not
play directly in ordinary mobile browsers, so it would require a supported
camera web stream or a PC-side conversion/proxy. Do not let preview delay the
control release.

## Implementation phases

### Phase 1 — Safe web-only camera remote

- Add `/remote` with the configured button layout.
- Make “no deck connected” a normal web-only state.
- Display LAN URLs and a QR code at startup.
- Add the server-side dead-man stop.
- Enforce Live Mode read-only settings (no password, per Vaughn 2026-12-05)
  and hide destructive actions.
- Add DHCP-reservation/static-address setup guidance and a Windows Firewall
  check to the guide.

### Phase 2 — Multi-camera and operator management

- Camera list and tabs.
- Control lease and named operator sessions.
- Per-camera preset pages.

### Phase 3 — Switcher drivers

- Start with the exact switcher model used by the target congregation.
- Add input-selection controls to the same remote page.

### Phase 4 — Optional live preview

- Only for camera/switcher combinations with a browser-compatible or
  proxyable preview feed.

## Verification required

- Existing Go test suite passes.
- Browser tests for preset down/up and hold-to-move down/up.
- Disconnect the browser during a movement and prove the server watchdog
  sends stop.
- Test with no Stream Deck connected.
- Test with a Stream Deck connected and confirm physical and web controls do
  not corrupt each other’s state.
- Test on Android and iPhone/iPad browsers over the hall LAN.
- Confirm Windows Firewall behavior on a clean Windows profile.
- Real-hardware test with the target camera before calling the feature
  complete.
