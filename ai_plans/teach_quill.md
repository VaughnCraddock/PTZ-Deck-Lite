# Quill guide to VSDinside N4 discovery on Windows

PTZ Deck Lite 3.9.0 already lists the VSDinside N4 (`5548:1004`) in its built-in
Stream Dock profiles. The fix was to select the correct HID collection and
frame both directions of Windows I/O correctly. Adding another USB ID or
choosing the N4 in Settings cannot fix a rejected HID read or write.

## What failed on the connected N4

| Observation | Diagnosis | Correction |
| --- | --- | --- |
| Windows listed two HID interfaces, while Lite stayed in simulation. Both reported usage page and usage as zero in the diagnostic build. | The first implementation checked for zero as the success result of `HidP_GetCaps`. That discarded valid capabilities. | Check for `HIDP_STATUS_SUCCESS` (`0x00110000`) and keep both `UsagePage` and `Usage`. |
| Lite logged a connection every two seconds, then returned to simulation. Windows reported “The supplied user buffer is not valid for the requested operation.” | The 512-byte input buffer had room for the device payload only. The read loop exited immediately and cleanup released the device. | Read 513 bytes and remove the leading zero report ID before decoding the ACK. |
| After integration with the universal driver, the log repeatedly said “Init recipe failed: The parameter is incorrect.” | Discovery had succeeded. The shared protocol builder emitted 1,024-byte payloads, but the Windows write lacked the leading report ID used in the working N4 build. | Wrap the transport before initialization. Prefix every outgoing payload with one zero byte, including image chunks and keepalives. Restore the working N4 startup sequence. |
| The N4 was live but the dashboard still reported simulation. | The dashboard checked only the Elgato connection. | Check both device families and use the Stream Dock status for an N4-only setup. |

The final integration changed the write framing and startup sequence together.
The successful run establishes that the combination worked on this unit. It
does not establish which individual startup commands every firmware requires.

## How the fix fits into the application

1. **Keep one owner per device.** [app.go](../internal/services/app.go) starts
   `streamDock.monitor` immediately and it retries discovery every two seconds.
   [deck.go](../internal/services/deck.go) limits its separate connection loop
   to Elgato. An earlier N4 prototype also opened the device through that loop.
   Keeping both paths would let two readers and two image writers compete for
   the same hardware. The universal driver uses Windows HID directly and needs
   neither Companion nor VSD Craft.
2. **Select the vendor collection.** [hid_windows.go](../internal/services/hid_windows.go)
   enumerates interfaces with SetupAPI and reads the top-level collection with
   `HidD_GetPreparsedData` and `HidP_GetCaps`. The observed `MI_00` was the vendor
   interface and `MI_01` was a keyboard. Both share the same VID and PID. Use
   the capabilities as the deciding evidence. Interface numbering is a sorting
   preference. For this exact USB pair, require usage page `0xFFA0` and usage
   `0x0001`. If the capability lookup fails, skip this N4 candidate and retry.
   Other profiles retain the family rule that an unknown usage page may pass.
3. **Resolve the layout.** [streamdock.go](../internal/services/streamdock.go)
   checks the effective vendor list from `DeckVIDSet()`. The defaults include
   `0x5548`. A custom vendor list must include it too.
   [streamdock_profiles.go](../internal/services/streamdock_profiles.go) looks
   for a built-in match before consulting user declarations. This unit resolves
   to profile `n4` even if a previous manual declaration used the same IDs.
4. **Adapt the transport once.** In `streamDockT.connect`, the Windows transport
   supports `ReadLoopSize`. For `isVSDN4()`, wrap it in `n4HID` before storing it
   or writing the first command. Keep the rest of the protocol in payload
   coordinates. The N4 Pro and other models sharing a layout may use different
   wire formats. Do not apply this wrapper to every device with VID `5548`.
5. **Initialize and maintain the session.** Send `DIS`, `LIG 0`, `LIG 100`,
   `CLE 0xff`, then `STP`. The repaint applies the user's brightness and images.
   Send `CONNECT` every eight seconds. Serialize display uploads and keepalives
   with `writeMu` so a command cannot interrupt a JPEG transfer. On disconnect,
   stop the keepalive, release held controls, stop dial movement and let the
   monitor rediscover the dock.

## Byte layout to preserve

| Direction | Shared protocol | Windows N4 report |
| --- | --- | --- |
| Device to app | 512-byte payload starting with `ACK` | 513 bytes including the report ID |
| App to device | 1,024-byte command or JPEG payload | 1,025 bytes including the report ID |

The adapter in [streamdock.go](../internal/services/streamdock.go) implements
the boundary as follows.

```go
func (t *n4HID) Write(payload []byte) error {
    report := make([]byte, len(payload)+1)
    copy(report[1:], payload)
    return t.hidTransport.Write(report)
}

func (t *n4HID) ReadLoop(handle func([]byte)) {
    t.readSized(513, func(rep []byte) {
        if len(rep) > 0 && rep[0] == 0 {
            rep = rep[1:]
        }
        handle(rep)
    })
}
```

After normalization, [sdDecodeInput](../internal/services/streamdock_proto.go)
expects `ACK` at offsets 0–2, the control code at 9 and the state at 10.
Removing the first byte unconditionally would damage an already normalized
ACK. Increasing the shared payload size to 1,025 would change JPEG chunk
boundaries and affect other models.

The N4's ten LCD keys send input codes 1–10. Their image upload slots in
editor order are `11, 12, 13, 14, 15, 6, 7, 8, 9, 10`. The four 176×112
strip panels use slots 1–4 in [streamdock_strip.go](../internal/services/streamdock_strip.go).
A working touch event and a blank strip can coexist. The strip needs its own
image uploads even when all ten keys are already painted.

## Distinguish the editor from a live connection

The editor ID is `vsd-n4`. The hardware profile ID is `n4`. Selecting the
editor layout offline does not open a USB handle. After connection,
`tryConnect` selects the matching layout unless an Elgato is already active.
[app.js](../frontend/src/app.js) also updates the dropdown on startup and
hot-plug. **Other** opens the declaration form for unlisted devices.

For a physical N4, inspect **streamDock.connected** in
[the status response](../internal/services/server.go). On an N4-only PC,
`deck.connected` can legitimately remain false. A single “Connected” log line
is insufficient because the driver logs the candidate before initialization
finishes.

## Troubleshooting and regression checks

Run these read-only PowerShell commands on the controller PC. Substitute the
configured port if Lite uses a port other than 8088.

```powershell
pnputil /enum-devices /connected | Select-String 'VID_5548&PID_1004'
$status = Invoke-RestMethod http://127.0.0.1:8088/api/status
$status | Select-Object version, deckModel, message, lastPressed
$status.streamDock | Format-List
```

1. If Windows lists no matching device, check the USB data cable and port.
   If it lists the device but opening fails, close competing deck software
   and check that only one Lite build is running.
2. Check for `connected = true`, `profileId = n4`, `lcdKeys = 10`,
   `stripDisplay = true` and `lastRepaint = ok`. Check again after at least
   one eight-second keepalive. Look in `/api/log` for initialization failures,
   read errors or repeated connections.
3. Use an unassigned key to check for one DOWN and one UP event from
   `streamdock`. Check dial and strip input separately. If events arrive but an
   action does nothing, inspect its assignment and target connection.
4. Visually confirm key order, orientation and four strip zones. A successful
   write reports host-side completion only. Unplug and reconnect the N4 and
   confirm recovery without selecting a model. Repeat with an Elgato attached
   to check that the two drivers retain separate ownership.

**Evidence from the original session.** The Windows N4 reported a live
connection and successful repaints. Lite recorded physical DOWN and UP events
for the Media key. That key's ATEM command was skipped because switcher
control was disabled. Later runs also logged strip soft-key events. These
observations cover the attached `5548:1004` unit. The visual checks, other
firmware variants and simultaneous-device checks above remain separate
verification steps.
