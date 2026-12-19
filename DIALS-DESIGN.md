# PTZ Deck Lite — Stream Deck + Dial Support Design (v2.3.0)

Status: implemented in v2.3.0 (2026-12-13, Vaughn's direction — Samuel
Sabin asked about dial support the same day). No Stream Deck + hardware
exists in the lab: everything dial-related is compile- and unit-test
verified only. The first run on a real Plus at a hall is the hardware
test, exactly as with v1/v2 before their hall tests.

**No default assignments (Vaughn, 2026-12-13 — a correction that
superseded this build's original brief, which had proposed shipping
pan/tilt/zoom/podium pre-assigned):** every dial starts UNASSIGNED and
does nothing until the user chooses its function in the editor. The
choice is saved in settings.json and persists across restarts. An
unassigned dial's strip segment reads "Not set". Nothing in the app
ever pre-selects a dial function. The same rule was extended the
same day to strip gestures (section 9): no gesture is pre-assigned
either.

## 1. The extracted dial protocol

Every claim in this section was extracted from the shipped Node library
on disk — `@elgato-stream-deck` v7, the same library the Go key
protocol was ported from — not from memory. Paths below are relative to
`~/workspace/ptz-deck-lite/node_modules/@elgato-stream-deck/`.

### Framing: the report-ID byte

`node/dist/hid-device.js` strips the first byte of every HID read
(`const keyData = data.subarray(1)`) before the core sees it. That byte
is the HID report ID (0x01). The Go edition reads raw reports, so all
offsets in this doc are given **in the raw report** (report ID
included): raw offset = library offset + 1. This matches the existing
Go key path: the library's Plus `keyDataOffset` is 3
(`core/dist/models/definitions.js`, `plusProperties`), and the Go
`hwModels` entry for PID 0x0084 uses `KeyDataStart: 4`.

### Input dispatch (library offsets, `core/dist/services/input/gen2.js`)

`Gen2InputService.handleInput` switches on `data[0]`:

| data[0] | Meaning | Handler |
|---|---|---|
| 0x00 | Buttons | `ButtonOnlyInputService` (gen1.js): state at `data[keyDataOffset + hidIndex]` |
| 0x02 | LCD strip touch | `#handleLcdSegmentInput` |
| 0x03 | Encoders (dials) | `#handleEncoderInput` |
| 0x04 | NFC | `#handleNfcRead` (Plus has `hasNfcReader: false` — ignored) |

In raw Go reports: `rep[0]` = 0x01 (report ID), `rep[1]` = the type
byte above. The pre-v2.3.0 Go `handleReport` treated every report as a
button report; v2.3.0 branches on `rep[1]` first, so encoder/LCD
reports can never be misread as key states. This type byte exists
only on Gen 2 models: Gen 1-protocol models (Original, Mini) have no
type byte — their `rep[1]` is key 0's state — so the branch is
applied only when the model's generation is 2, and Gen 1 report
handling is unchanged from v2.2.0.

### Dial rotation and press (`#handleEncoderInput`, gen2.js)

Sub-type at `data[3]` (raw byte 4):

- `0x00` — press/release: for each encoder, state is
  `Boolean(data[4 + hidIndex])` (raw byte `5 + i`), compared against
  the tracked state; changes emit `down` / `up` for that encoder
  control.
- `0x01` — rotate: the report is viewed as an `Int8Array` and
  `value = intArray[4 + hidIndex]` (raw byte `5 + i`) — a **signed**
  per-dial detent delta (positive = clockwise). Non-zero values emit
  `rotate(control, value)`.

The Plus has 4 encoders, `hidIndex` 0–3, defined in
`core/dist/models/definitions.js` (`plusControls`: 4×2 button grid of
120 px keys, then one `lcd-segment` control, then encoders
`encoder-0..3`, each centred under a button column).

### LCD strip touch (`#handleLcdSegmentInput`, gen2.js)

Sub-type at `data[3]` (raw byte 4): 1 = short press, 2 = long press,
3 = swipe. Position is two little-endian uint16s at `data[5]` (x) and
`data[7]` (y) — raw bytes 6 and 8. A swipe adds a second position at
`data[9]` / `data[11]` (raw bytes 10 and 12). Events are
`lcdShortPress` / `lcdLongPress` / `lcdSwipe` (`core/dist/types.d.ts`).

### Writing the LCD strip

From `core/dist/models/definitions.js`: the Plus strip is ONE
`lcd-segment` control, `pixelSize` **800×100**, at panel bounds
(0, 380, 800, 100), `drawRegions: true` — so one wide image, or
rectangular regions of it, are written; there are no separate
per-dial displays.

From `core/dist/services/lcdSegmentDisplay/generic.js`
(`StreamdeckDefaultLcdService`, constructed for the Plus in
`core/dist/models/plus.js` with `rotate = false`): the image buffer is
transformed with `{rotate: false, yFlip: false}` and JPEG-encoded —
**no 180° rotation**, unlike Gen 2 key images. Writes go through
`StreamdeckDefaultImageWriter` (`core/dist/services/imageWriter/imageWriter.js`):
1024-byte packets, header from
`StreamdeckDefaultLcdImageHeaderGenerator`
(`core/dist/services/imageWriter/headerGenerator.js`), header length
**16 bytes**:

| Byte(s) | Value |
|---|---|
| 0 | 0x02 |
| 1 | 0x0c |
| 2–3 | x, uint16 LE |
| 4–5 | y, uint16 LE |
| 6–7 | width, uint16 LE |
| 8–9 | height, uint16 LE |
| 10 | isLast (1 on the final packet) |
| 11–12 | part index, uint16 LE |
| 13–14 | body length of this packet, uint16 LE |
| 15 | 0 (unused) |

Payload per packet: 1024 − 16 = 1008 bytes of the JPEG.

## 2. Interaction model

- **Rotation → continuous movement.** A rotate event starts (or
  updates) a continuous move for the dial's assigned function:
  pan (move-left / move-right), tilt (move-up / move-down), zoom
  (zoom-in / zoom-out), or podium raise/lower. The move is dispatched
  through the existing `runCameraAction` doorway with synthetic
  `Action`s, so every driver gets dial control through the same code
  path as a held button — VISCA serial, VISCA over IP and PTZOptics
  HTTP are the verified targets; ONVIF and OBSBOT OSC also accept the
  same action types (ContinuousMove / OSC hold) and so work through
  the same path; UVC likewise. A driver that errors is logged and the
  dial state is cleared — no retry storm, no runaway.
- **Direction** is the sign of the delta: pan clockwise = right,
  tilt clockwise = up, zoom clockwise = in, podium clockwise = raise
  (FWD). Turning the other way while moving re-dispatches in the new
  direction immediately.
- **Speed follows turn rate** (section 3). When the measured rate
  changes the mapped speed by 2 or more steps, the move command is
  re-sent at the new speed; smaller changes are absorbed so a steady
  turn does not spam the camera.
- **DEAD-MAN STOP (safety-critical).** A PTZ camera — and the podium
  motor — keeps moving until told to stop. The dial engine therefore
  runs a watchdog tick (50 ms): if a dial has produced **no rotate
  event for 300 ms**, the engine dispatches the stop for that dial's
  active function (camera: the action's `up` phase through
  `runCameraAction`, which is each driver's real stop packet; podium:
  a literal `STOP` line) and clears the dial's active state. 300 ms
  is short enough that a stopped hand means a stopped camera within
  a third of a second, and long enough that normal detent spacing
  (~50–150 ms at a steady turn) never trips it. The same stop-all
  runs on: app shutdown (the engine's `stopAll` is called from the
  quit path), deck disconnect / read-loop end (the transport close
  path calls `stopAll`), camera switch (a camera-settings save stops
  dial motion first — the old camera must never be left moving under
  a configuration that now points elsewhere), and a dial being
  reassigned in Settings (the save path stops all dial motion before
  applying new assignments).
- **Unassigned dials are inert.** Rotation or press on a dial whose
  function is `unused` produces no camera command, no serial
  command, and no state change — the engine checks the assignment
  before anything else.
- **Dial press = stop + fine/coarse toggle.** Pressing an assigned
  dial (the encoder `down` event) immediately stops that dial's
  motion, and toggles that dial's fine mode. Fine mode caps the mapped speed
  (pan ≤ 4, tilt ≤ 4, zoom ≤ 2, podium duty ≤ 25%) for precise
  framing; coarse mode is the full range. The strip segment shows
  "FINE" while fine mode is on. Press release does nothing.
- **Strip touch:** the strip is a touch input as well as a display.
  What a tap, long press, or swipe DOES is the user's choice, per
  gesture, in the editor — nothing is pre-assigned, exactly like the
  dials. See section 9.

## 3. Turn-rate measurement and speed mapping

Each rotate event carries a signed detent delta. The engine keeps,
per dial, the last event time (injectable clock). The instantaneous
rate is `|delta| / dt` in detents/second, where `dt` is the time
since the same dial's previous rotate event, clamped to
[10 ms, 1 s] so a first event after a pause reads as a moderate
turn, not an infinite one. A single-detent event with no recent
history uses the floor rate of one detent per 150 ms (≈6.7/s).

Mapping (pure function `dialSpeedFor`, unit-tested, all clamps
explicit):

| Function | Rate → speed | Range (driver's real range) |
|---|---|---|
| pan | `1 + round(23 × min(rate,30)/30)` | 1–24 (VISCA pan max) |
| tilt | `1 + round(19 × min(rate,30)/30)` | 1–20 (VISCA tilt max) |
| zoom | `round(7 × min(rate,30)/30)` | 0–7 (VISCA zoom max) |
| podium | duty/speed = `min(rate,30)/30` | 0.0–1.0 (see section 4) |

The PTZOptics HTTP driver receives the same numbers its buttons
already send (pan/tilt speeds and a zoom speed), so no driver change
was needed. ONVIF rescales internally (its existing velocity mapping
takes 1–24 / 0–7), which is why the canonical VISCA ranges are the
right common currency.

## 4. Podium stand speed — both firmware variants

Sam Sabin's stand (Arduino Uno + BTS7960, `serialcmd.go`): newline
ASCII at the configured baud (9600 in the current sketch), `FWD`
raises, `REV` lowers, `STOP` stops; the motor runs until STOP.

- **Speed-argument firmware** (the older 115200-baud sketch variant):
  when `serialDevice.speedArg` is set true in Settings, the engine
  sends `FWD <speed>` / `REV <speed>` with speed = `round(255 ×
  intensity)` clamped 1–255, re-sending when the value changes by 16
  or more. Dead-man expiry sends plain `STOP`.
- **Plain FWD/REV/STOP firmware** (the current shipping sketch — the
  default): speed is emulated by **pulse/duty cycle**. The pulse
  period is 200 ms. While a podium turn is active, the engine's tick
  drives a two-state machine: motor ON (`FWD`/`REV` sent once) for
  `intensity × 200 ms` (minimum 40 ms so the motor actually starts),
  then OFF (`STOP`) for the remainder of the period. At intensity
  ≥ 0.98 the motor is simply left on (continuous). Reversing
  direction sends `STOP` then the new direction at the next tick.
  Dead-man expiry, press, panic stop, disconnect and shutdown all
  send `STOP` immediately if the motor is on — the stand is never
  left running. Pulse state lives in the dial engine and is driven
  by the same 50 ms tick; the whole sequence is unit-tested against
  a fake clock and a capturing serial sender.

The existing button path for the stand (`serial-send` buttons) is
unchanged.

## 5. Settings schema

Additive, like every version since v2.0.0 — a v2.2.0 settings file
loads unchanged. Per Vaughn's 2026-12-13 correction (see the note at
the top of this doc), there are NO default functions: a file with no
dial section loads with every dial unassigned, and only the user's
own editor choices ever fill the section in:

```json
"dials": [
  {"index": 0, "function": "unused"},
  {"index": 1, "function": "unused"},
  {"index": 2, "function": "unused"},
  {"index": 3, "function": "unused"}
],
"serialDevice": { "name": "...", "comPort": "COM3", "baud": 9600, "speedArg": false }
```

- `function` is one of `pan`, `tilt`, `zoom`, `podium`, `unused`.
  Migration: an absent/short `dials` array is padded with `unused`;
  an unknown function string is coerced to `unused` (never honoured,
  never crashes); more than 4 entries are truncated; entries are
  normalised so position i carries index i. Once the user assigns
  functions, those exact values round-trip through save/load
  unchanged (unit-tested).
- `serialDevice.speedArg` (default false) selects the podium
  firmware variant in section 4.
- Node-edition settings have no `dials` key either, so migration
  from the Node edition keeps working the same way.

## 6. LCD strip labels

`renderStripImage` draws the full 800×100 strip as four 200 px
segments (one above each dial, matching the encoder geometry in
`definitions.js`: each encoder is centred under a button column, and
the strip divides evenly into four 200 px columns). Each segment
shows the function's name (PAN / TILT / ZOOM / PODIUM) or — for an
unassigned dial — the plain words "Not set", plus "FINE" when fine
mode is on for that dial. The strip is re-rendered and
re-written (JPEG, section 1 packets) whenever the deck repaints —
startup, settings save (which covers assignment changes), and camera
changes saved through Settings — reusing the deck's existing
`writeChunked` machinery and render.go's embedded-font text drawing.
Non-Plus decks skip the strip entirely.

## 7. Web editor changes

The Settings view gains one fieldset, "Stream Deck + dials", with
four dropdowns whose first choice — and the state every dial starts
in — is "Not set — dial does nothing"; the others are Pan / Tilt /
Zoom / Podium stand. A "stand firmware accepts a speed number"
checkbox sits with the serial-device fields it belongs to. The
assignments ride the normal Settings save (`POST /api/settings`,
same Origin/Content-Type guard as every POST): the save path stops
all dial motion first, validates the functions, stores them, and
repaints the strip. The three-view structure and the no-password
rule are unchanged; the panel explains itself as inert on decks
without dials.

## 8. Non-Plus decks

Nothing changes. Dial parsing only runs for reports whose type byte
is 0x02/0x03 on a model with dials; the strip writer only runs on
the Plus; every other model's repaint, input and settings behaviour
is byte-for-byte the v2.2.0 behaviour.

## 9. Touch strip controls (added per Vaughn, 2026-12-13)

Vaughn's second same-day addition: the strip must be read as well
as written.

### Protocol

Already extracted in section 1 (`#handleLcdSegmentInput` in
`core/dist/services/input/gen2.js`): raw report byte 1 = 0x02,
sub-type at raw byte 4 (1 = short press, 2 = long press, 3 =
swipe), first position as LE uint16s at raw bytes 6 (x) and 8 (y),
swipe end position at raw bytes 10 and 12. Coordinates are in strip
pixels: x ∈ [0, 800), y ∈ [0, 100).

### What the hardware genuinely supports — and the design that follows

- A tap/long-press carries ONE position. The strip divides into the
  same four 200 px segments as the labels, so a position honestly
  names ONE dial's segment — no finer claim is made (a tap is not
  treated as pointing at a word or an icon within a segment).
- A swipe carries a start AND an end position, so it honestly names
  a direction. It does not name a single segment (it crosses them),
  so swipe actions are whole-strip actions only.
- There are no dial "pages/banks" in this app (four dials, four
  functions), so the "swipe switches pages" idea has nothing to
  switch between and was NOT implemented — inventing pages just to
  give swipes a job would add a mode the operator can get lost in
  mid-meeting.

Choosable actions (all default to Not set; Vaughn's no-defaults
rule applies to gestures exactly as to dials):

| Gesture | Choices |
|---|---|
| Tap | Not set / Act like pressing the dial under the tap / Stop everything |
| Long press | Not set / Act like pressing the dial under the press / Stop everything |
| Swipe left | Not set / Stop everything / Switch fine mode on/off for all dials |
| Swipe right | Not set / Stop everything / Switch fine mode on/off for all dials |

"Act like pressing the dial" runs the identical code as a physical
dial press (stop that dial + toggle its fine mode) — and if that
dial is itself unassigned, the gesture is a no-op too. Migration
keeps each gesture to actions that make sense for it (a swipe can
never hold "press-dial", a tap can never hold "fine-all"); unknown
values coerce to "unused".

### Settings schema (additive)

```json
"strip": {"tap": "unused", "longPress": "unused", "swipeLeft": "unused", "swipeRight": "unused"}
```

A v2.2.0 file has no "strip" key and loads with all gestures
unassigned. Assignments ride the same Settings save as the dials
and persist across restarts (round-trip unit-tested).

### Hostile-input rules (the reviewer will attack this — by design)

Touch coordinates come straight from a USB report and are treated
as untrusted:

- The parser bounds-checks every byte it reads; a truncated swipe
  report (< 14 raw bytes) yields no event at all.
- `stripSegmentFor` rejects x outside [0, 800) or y outside
  [0, 100) with "no segment" — a gesture with an out-of-range
  position is a no-op, never an array index.
- A swipe whose end x is out of range, or whose horizontal travel
  is ≤ 40 px, has no direction and is a no-op.
- Gesture dispatch re-validates the stored action string before
  acting; anything unrecognised is "unused".

Strip rendering is unaffected by gesture assignments except that
the fine-mode indicator a gesture can toggle is already drawn per
segment.

## Known limitations

- **No diagonal moves from two dials.** Two dials assigned pan and
  tilt cannot drive the camera diagonally at the same time. Every
  dial command is a single-axis move, and starting one axis
  temporarily stops the other axis (each driver's move command
  replaces the previous one). Turning one dial at a time works
  fully; simultaneous two-dial diagonal movement would need a
  combined two-axis command path and is not attempted in v2.3.0.

## Verification

- Unit tests (`dials_test.go`): report parsing from byte fixtures
  built to the formats above (rotation signs, press states, LCD
  short/long/swipe), malformed/short/garbage reports (no panics),
  rate→speed mapping incl. clamping, dead-man timing on a fake clock,
  podium pulse sequences and the speed-arg variant, strip packet
  headers + JPEG reassembly/decode, v2.2.0 settings back-compat —
  plus the three tests Vaughn's no-defaults correction requires:
  a fresh settings file has all dials unassigned; an unassigned
  dial produces NO camera or stand commands; assignments persist
  across a save/load round-trip — and the touch equivalents:
  tap/long-press/swipe parsing fixtures, malformed touch reports
  that never panic and never fire, an unassigned gesture producing
  no commands, and an assigned gesture firing and persisting.
- `go test ./...`, `go vet ./...`, and the race detector over the
  dial tests.
- NOT verified: any real Stream Deck + (none in the lab), a real
  camera move from a dial, or the real stand. Those wait for the
  first hall/home test with a Plus connected.
