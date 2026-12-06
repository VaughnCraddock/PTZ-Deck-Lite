# PTZ Deck Lite — Release Notes

Newest version on top. (The December 4, 2026 builds before this one
— visca-ip, buttonfix, features, log, jwfix, jwfix2 — were made
before version numbers started and are not listed here.)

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
