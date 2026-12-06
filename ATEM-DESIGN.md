# PTZ Deck Lite — ATEM Switcher Control Design

Requested by Vaughn, 2026-12-05 (voice call, after confirming v2.0.0
worked perfectly at the Kingdom Hall: physical buttons verified; the
web-access-from-other-computers feature not yet tested).

## Goal

Let the Stream Deck (and the on-screen web buttons, which share the
same press path) switch a Blackmagic ATEM Mini's video inputs, so the
ATEM itself can be tucked away and the operator runs the whole
meeting from one surface: pick the camera view or the media view,
and move the PTZ camera, all from the same deck.

## How ATEM control works

- ATEM switchers accept control over Ethernet using Blackmagic's
  UDP protocol (port 9910). ATEM Mini / Mini Pro / Mini Extreme all
  expose this. Ethernet is the standard third-party control path:
  Bitfocus Companion and Sofie's atem-connection both state flatly
  that devices must be controlled over a network and USB control is
  not supported by them.
- The same command records also travel over the ATEM Mini's USB-C
  cable in a tunnel protocol (the "8.6+" USB generation) — that is
  how Blackmagic's own ATEM Software Control runs the Mini over one
  USB cable while the same cable carries the webcam feed. So USB
  control exists, but third-party support is thin: the one
  open-source implementation found (2026-12-05) is a Rust workspace
  (embassy-bmd-atem / bmd-atem-atom) whose desktop USB backend is
  recent and still in hardware bring-up.
- USB control on Windows has two sharp edges: raw access needs the
  ATEM's vendor control interface bound to WinUSB (e.g. via Zadig),
  and replacing that driver stops ATEM Software Control from using
  the interface until it is reverted; and only one process may claim
  the USB control interface at a time (ATEM Software Control must be
  closed). Ethernet has neither problem — several controllers can
  be connected at once, and the USB webcam feed keeps working in
  parallel.

## Transports — both, per Vaughn (2026-12-05)

Vaughn's hall ATEM Mini is currently USB-only (webcam into the AV
PC, not on the network), and he asked for BOTH options. The
switcher driver is therefore designed transport-independent, the
same way the Rust implementation does it ("one command, either
transport"): one command/tally layer, two transports, chosen in
Settings:

1. **Ethernet (recommended, ships first in v2.1.0).** One cable from
   the ATEM to the hall switch; set its IP once via Blackmagic's
   Switcher Utility over USB. USB stays plugged in for the webcam
   feed at the same time.
2. **USB (phase 2, after Ethernet is proven at the hall).** Direct
   implementation of the USB tunnel protocol. Windows caveats above
   (WinUSB driver swap, single-claim, ATEM Software Control closed)
   must be surfaced in the UI and the guide, not discovered live.

## Design (v2.1.0 candidate, minor feature bump per RELEASING.md)

- New Settings section: **Switcher (ATEM)** — enable toggle, IP
  address, connect/test button, live status shown on the Dashboard
  next to the camera and deck status cards. Connection tested for
  real at startup and about once a minute, same pattern as the
  camera status test in v2.0.0.
- New button actions in the editor, picked exactly the way camera
  actions are picked today (Vaughn, 2026-12-05: "just like we say
  this button is pan left, tilt up, zoom in — I want to say this
  button calls ATEM input 1, this button calls ATEM input 2"):
  - **Switcher: Program input N** (take input N straight to air)
  - **Switcher: Preview input N**
  - **Switcher: CUT**
  - **Switcher: AUTO transition**
  Plus matching quick-pick templates in the editor, mirroring the
  camera quick-picks: "ATEM Input 1 — Camera" and "ATEM Input 2 —
  Media" pre-labeled for the standard hall layout, so a fresh setup
  is two clicks per button.
  Input numbers 1-8 (model dependent). Buttons can be labeled with
  the input's job (Camera, Media, etc.); where the ATEM reports its
  own input names, offer to pull them in.
- **Tally feedback:** the app tracks the ATEM's current Program and
  Preview inputs and paints the matching deck/web buttons — red for
  the input on air, green for preview — updated live when the input
  changes, whoever changed it. This is what makes the hidden-ATEM
  setup safe: the operator can always see what is live.
- Web buttons fire switcher actions through the same path as deck
  buttons, so a phone or tablet can switch too (subject to the
  existing network on/off switch).
- Camera and switcher actions stay independent: a button either
  moves the camera or switches the ATEM, never both at once. A
  combined "show this camera" macro (switch + recall preset) is a
  possible later step, deliberately not in the first cut.

## Any button, mixed layout (Vaughn, 2026-12-05)

Switcher control is not a separate mode or page. "Switcher:
Program input N" (and Preview / CUT / AUTO) are simply more
choices in the same per-button action picker the camera actions
already live in. Any button on any deck size can be a switcher
button, and camera buttons and switcher buttons mix freely on one
grid — e.g. on a 15-key deck: CAMERA and MEDIA with their tally
colors, CUT and AUTO beside them, and the PTZ presets and move
pad filling the rest. The operator runs the whole meeting from
that one surface and never touches the ATEM, which is the point
of the feature. The web grid mirrors the same mixed layout, so a
phone or tablet gets the identical surface.

## Finding and testing the ATEM (Vaughn, 2026-12-05)

- **Static address first.** The guide will recommend giving the
  ATEM a static IP (set once in Blackmagic's Switcher Utility over
  USB) or a DHCP reservation on the hall router. The app cannot set
  the ATEM's address itself, so it is designed to cope when the
  address is NOT fixed:
- **Scanner finds the ATEM.** The existing subnet scanner gains an
  ATEM probe alongside the camera probes: it sends the ATEM
  connection hello over UDP port 9910 across the local /24, and an
  ATEM answers the handshake and identifies itself (model and the
  switcher's name). One click on the scan result makes it the
  configured switcher, same pattern as click-to-use for cameras.
- **Moved-ATEM recovery.** If the configured ATEM stops answering
  and a scan finds an ATEM with the same name/model at a different
  address, the Dashboard status card says so and offers the new
  address instead of just reporting it dead.
- **Real connection test.** The Settings test button (and the
  startup/minute-ly status check) completes the actual ATEM
  handshake and reads back the switcher's state — name, model, and
  which input is currently on Program — so "connected" means the
  ATEM really responded, not just that a port was open. A "send a
  safe test command" option re-selects the current Preview input,
  which proves commands get through without changing anything on
  air.

## Open questions (asked Vaughn 2026-12-05)

1. Which model at the hall: ATEM Mini, Mini Pro, or Mini Extreme?
   (Vaughn has consistently said "ATEM Mini" — treat as the original
   Mini, 4 inputs, unless a hall test says otherwise.)
2. ANSWERED 2026-12-05: it is USB-only today (webcam into the AV
   PC). Vaughn wants both Ethernet and USB control available — see
   Transports above.
3. ANSWERED 2026-12-05: only inputs 1 and 2 are used. Input 1 =
   the PTZ camera (stage view). Input 2 = Media, the AV computer's
   HDMI output (videos, pictures, comments from apps — anything on
   the computer screen). Inputs 3 and 4 are not used. Default
   layout therefore ships two program buttons, CAMERA and MEDIA,
   plus CUT and AUTO; inputs 3/4 stay available in the editor for
   halls that use them.

## Non-goals for the first cut

- No audio mixer control on the ATEM (Fairlight) — video input
  selection only.
- No media pool / graphics control.
- Other macro boards (Loupedeck, X-Keys, MIDI pads) are not new
  drivers yet; the v2 web grid already covers any device with a
  browser. Revisit if Vaughn wants a specific board supported.

## Verification needed before calling it done

- Full Go test suite green, including new ATEM command-encoding
  tests against a fake switcher.
- Adversarial review pass (Standard tier), same as v2.0.0.
- Real-hardware test at the hall: deck button takes each input to
  air, tally colors follow, ATEM physically hidden. NOTE: Vaughn
  has no ATEM at home (2026-12-05), so this test waits for a hall
  visit; the build proceeds against a fake switcher, same pattern
  as v1/v2 before their hall tests.
