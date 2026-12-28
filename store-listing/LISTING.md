# PTZ Deck Lite - Microsoft Store listing (v3.4.0 update)

Status: prepared 2026-12-20 for the v3.4.0 update. The base
description was approved by Vaughn on 2026-12-15; the v3.0.0
refresh below (desktop app, USB camera preview, live video on
deck keys, credits) went in with the v3.0.0 update, which is
live in the Store. For v3.4.0 the description, features,
screenshots, privacy text, capability justification, and
certification notes are all unchanged from v3.0.0. Only the
"What's new in this version" text below is new; it replaces
the v3.0.0 text in the submission. Version 3.4.0 ships two
pieces of work together: serial command dropdowns and
independent camera and microphone-boom controls (Sam Sabin,
prepared as 3.3.0), and the "Check this PC" dependency check
in Settings (Vaughn's idea, from Sam Sabin's field finding
about the Arduino Uno R4 driver), also prepared as 3.3.0 and
renumbered so the two ship as one release. Version 3.2.0 ships Sam
Sabin's PR #2 work (deck hot-plug, held-key lighting on the
deck, the Stream Deck + picture correction, Settings hidden
on the phone and tablet remote, and Windows startup options
for packaged installs — prepared as 3.1.0 but never submitted
on its own) together with Vaughn's fine-control set for
camera movement (move speed buttons, fine mode, nudge
buttons, and a shared-connection tidy-up for PTZOptics HTTP
commands).

## App name

PTZ Deck Lite

## Description (paste into the listing)

PTZ Deck Lite controls PTZ cameras from a Stream Deck or Stream
Deck-like macro controller, from the dials and touch strip on a macro
controller, or from a web page on your local network. (Contact the
developer if your macro controller is not compatible.)

Version 3.0 runs as a desktop app in its own window. Earlier
versions opened the control page in a web browser. The window
shows the same Dashboard, Buttons, and Settings views, and the
web page on your local network still works the same way. The
desktop window uses the Microsoft Edge WebView2 Runtime, which
is included with Windows 11 and with Microsoft Edge on
Windows 10.

You set up the buttons in the app. A button can move the camera, recall
a preset, zoom, switch a video input, or run another action from the
list. Nothing is assigned for you. Every button, dial, and strip
gesture starts set to do nothing, and you choose what each one does.
Your choices are saved.

Camera support covers PTZOptics cameras over HTTP, VISCA over a serial
port, VISCA over IP, ONVIF cameras, and OBSBOT cameras over OSC. The
app can scan your local network to find a camera.

A USB camera connected to the PC can supply the video preview
on the Dashboard. In Settings you pick the camera from the ones
Windows can see. The video runs only while the Dashboard is
being viewed. This works with cameras that have no network
stream of their own.

The camera's live video can also play on the deck itself. A
key can be set to "Video on key" and shows the live feed
instead of a picture or a label, and the touch strip on a
Stream Deck + can show the feed too. The video comes from the
same preview source as the Dashboard. Each video key has its
own rotation setting - original, 90 degrees clockwise, 180
degrees, or 90 degrees counterclockwise - and the strip video
has one too, for decks mounted sideways or upside down.

The app also controls a Blackmagic ATEM switcher. The connection is
Ethernet. USB works too, on an experimental basis. ATEM buttons sit on
the same grid as the camera buttons. A button can take an input to
program or preview, or run a CUT or AUTO transition.

The app serves a web page on your local network. A phone or tablet on
the same network can open the page and use the same buttons. The
Dashboard view shows a QR code that opens the page. You can turn
network access off in Settings. The page then stays on the PC only.

The app can also run a motorized mic stand or podium lift. The stand
connects over a USB serial port. It uses the FWD, REV, and STOP
commands.

The app runs from the system tray. Settings are stored in your AppData
folder, at %LOCALAPPDATA%\PTZ Deck Lite\settings.json. The Settings
view has backup export and import. You can use them to move your
button layout to another PC. Settings from earlier versions carry
over unchanged.

PTZ Deck Lite is free software. It is licensed under the GNU Affero
General Public License, version 3 (AGPLv3). The source code is
public. See the project page on GitHub.

Credits: PTZ Deck Lite is created and maintained by Vaughn
Craddock. The version 3.0 desktop rebuild, the USB camera
preview, the live video on deck keys, and the phone and tablet
styling were contributed by Sam Sabin.

## Supplemental fields (Store listings page)

- Short title: PTZ Deck Lite
- Voice title: P T Z Deck Lite
- Short description: Control PTZ cameras from a Stream Deck or
  Stream Deck-like macro controller, from a desktop app window,
  or from a web page on your local network. Also controls
  Blackmagic ATEM switchers over Ethernet.
- Keywords: PTZ camera control; Stream Deck; macro controller; ATEM
  switcher; VISCA; ONVIF; live streaming production

## Product features (paste one per field on the Store listings page)

1. Runs as a desktop app in its own window, and from the system
   tray
2. Control PTZ cameras from a Stream Deck or Stream Deck-like macro
   controller
3. Use the dials and touch strip on a Stream Deck + or a compatible
   macro controller
4. Camera support: PTZOptics over HTTP, VISCA over serial, VISCA over
   IP, ONVIF, and OBSBOT over OSC, with a network scan to find a
   camera
5. Control a Blackmagic ATEM switcher over Ethernet from the same
   button grid
6. Every button, dial, and strip gesture is assigned by you. Nothing
   is assigned for you
7. Web remote: a phone or tablet on your local network can use the
   same buttons, opened by a QR code on the Dashboard
8. Camera video preview on the Dashboard, on the deck keys,
   and on the Stream Deck + touch strip, including USB cameras
   with no network stream
9. Run a motorized mic stand or podium lift over a USB serial port
10. Settings backup and restore, to move your button layout to
    another PC

## What's new in this version (paste for the v3.9.0 update)

Version 3.9 adds support for the VSDinside and Mirabox stream dock
family, next to the Elgato Stream Decks already supported. Built-in
profiles cover the N3, N4, N4 Pro, 293V3, Stream Dock XL, HSV 293S,
Ajazz AKP153 and AKP153E, Streonor S15, M18, M18V3, N1 and K1 Pro,
including their rebadged versions. Any other deck in this family
can be added in Settings by declaring its layout: picture-key rows
and columns, plain-key rows and columns, knob count, touch strip,
and picture key size. The N4's touch strip soft keys and swipe
gestures work as controls. A new deck's keys and knobs start
unassigned, like every other control in Lite. The N3 support from
the previous version is unchanged.

For v3.9.0 the description, features, screenshots, privacy text,
capability justification, and certification notes are unchanged
from v3.5.0. Only the What's new text above is new.

## What's new in this version (paste for the v3.4.0 update)

Version 3.4 adds dropdowns for serial button commands. Choose FWD,
REV, STOP, or None for a press or release, or use Custom for other
commands. Camera and microphone-boom controls can now run together
on separate serial ports, including from Stream Deck buttons and
dials. Held serial commands also release if the web connection is
lost.

Version 3.4 also adds a "Check this PC" check in Settings. It
checks only what your hall uses — the motorized stand's
serial port, other deck software, and the camera's
connection status — and reports each one in plain words:
Ready, Needs attention, or Not used at this hall. If the
stand's port is missing or cannot be opened, the check
shows the Arduino Uno R4 setup steps. The check never
sends a command, so the stand does not move, and it also
runs once quietly each time the app starts. Your settings
carry over unchanged.

Version 3.2 adds fine control for camera movement, and
includes the deck improvements contributed by Sam Sabin. New
move speed buttons step the speed of every move, zoom and
focus button up or down from the deck, a fine mode toggle
makes move buttons crawl for careful framing, and nudge
buttons move the camera one small step per tap. PTZOptics
HTTP commands now go through one shared connection pool. A Stream Deck can now be plugged in after the app
starts and it connects on its own, and unplugging it safely
releases any held keys. Keys you hold from the web page or
the editor now light on the physical deck while they are
held, including on keys showing live video. Key pictures on
the Stream Deck + are no longer sent rotated. The phone and
tablet web remote no longer shows the Settings view; the
Dashboard and Buttons views stay. In the Store build, the
app can ask whether it should start when you sign in to
Windows and whether it should keep running in the
notification area when its window closes; the startup task
is off unless you say yes. Your settings carry over
unchanged.

## Category

Photo & video. The app's job is camera control and video switching for
live production. It is not an office or task tool, so Productivity
does not fit.

## Age rating - draft answers for the questionnaire

- Violence: none.
- Sexual content: none.
- Profanity: none.
- Controlled substances: none.
- Gambling: none.
- Fear or horror content: none.
- User interaction: none. The app has no chat, no accounts, and no way
  for users to contact each other.
- Personal information: the app collects none and shares none.
- Location: the app does not read or send location.
- Purchases: none. The app is free and has no in-app purchases.
- Ads: none.

Expected result: the lowest rating in each system (Everyone, PEGI 3,
and the local equivalents).

## Privacy note (paste where the form asks)

PTZ Deck Lite collects no personal information. It sends nothing to
the developer. It has no accounts, no analytics, and no ads.

The app talks to equipment on your own local network. That equipment
is the cameras, video switcher, and serial device you set up in the
app. The app also serves a control page to devices on your local
network. You can turn that network access off in Settings.

Passwords you type into the app, such as a camera password, are stored
in the app's settings file on your own PC. They are not sent anywhere
else.

Note for Vaughn: Win32 products must always have a privacy policy in
Partner Center, even when the app collects nothing. You do not need
to host a web page for this. On the Support info page you can paste
the text above directly into Partner Center, and the Store will use
it in every market. A hosted link is the other option, not a must.

## Screenshots

Four new screenshots were captured on 2026-12-20 for this
update. They are in this folder, in `screenshots-v3/` (copies in
~/workspace/your_files/ptz-v3-screenshots/):

1. screenshot-1-dashboard.png - the Dashboard view. Status cards
   for the configured camera and ATEM switcher, and the QR code
   for opening the page on a phone.
2. screenshot-2-buttons.png - the Buttons only view. The button
   grid with labels and actions on all 15 keys.
3. screenshot-3-settings.png - the Settings view. The camera
   setup form filled in, the USB camera preview option, the mic
   stand section, and the ATEM section.
4. screenshot-4-numpad.png - the Number pad panel in Settings,
   with Number Pad Mode on and several keys assigned.

How they were captured: the app's headless server build
(cmd/server, the same web UI the desktop window shows) was run
with a demo settings file - one sample PTZ camera ("Hall
Camera", 192.168.1.120), an ATEM switcher, all 15 deck buttons
assigned, and a few number pad keys assigned - and the pages
were rendered in a headless browser at 1920 x 1080. PNG files,
1920 x 1080, which meets the Store size rule (at least
1366 x 768 for desktop).

Honest notes about these captures:

- The Dashboard connection tests read FAILED in shot 1. The
  demo camera and switcher are not real devices, so nothing
  answered during the capture. The cards still show a fully set
  up system, which is what the shot is for.
- Shot 4 carries the note that number pad capture is not
  running because the capture build was the Linux server, which
  has no keyboard hook. On Windows the note does not appear.
- The captures predate Sam's viewfinder commit, which the
  rebuilt package adds. The four views are unchanged in layout
  by it; none of the shots shows a key playing live video,
  which needs a real camera and deck to capture.
- Optional retakes on the Windows PC, with real equipment:
  the Dashboard with the hall camera connected and its preview
  playing, and the number pad panel from the Windows build.
  The v3 shots above are usable as they are if Vaughn prefers.

## Restricted capability justification (paste on Submission options)

PTZ Deck Lite is a Win32 desktop program packaged as MSIX. It needs
runFullTrust because its job is to control hardware on the user's own
desk and network. It talks to a Stream Deck or similar macro
controller over USB. It talks to PTZ cameras and a Blackmagic ATEM
switcher over the local network. It can open a USB serial port to run
a motorized mic stand. It serves a control page to phones and tablets
on the local network, and the user can turn that off in Settings. It
stores its settings in the user's AppData folder. None of that works
inside an app container. The app installs no services or drivers. It
collects no personal information. It has no accounts, no analytics,
and no ads.

## Notes for certification (paste on Submission options)

No account or sign-in is needed. There is no test account because the
app has no accounts at all.

The app controls hardware, so a test PC with no camera, no switcher,
and no macro controller is expected. The app still opens and can be
tested without any of that hardware:

1. Start the app. It opens its own window and also runs from the
   system tray. The window uses the Microsoft Edge WebView2
   Runtime, which is part of Windows 11 and of Microsoft Edge
   on Windows 10.
2. The Dashboard, Buttons, and Settings views all open with no
   hardware connected. Buttons start unassigned on purpose. The
   user chooses what each button does, and the choice is saved.
3. In Settings, the camera form, the network scan, the backup export
   and import, and the network access on/off switch can all be used
   with nothing connected. A scan that finds no camera is a normal
   result, not an error.
4. Camera, switcher, and stand actions only do something after the
   user enters that equipment in Settings. With nothing set up, those
   actions have nothing to send to, and the app stays usable.

The app makes no outbound connection to the developer. It only talks
to equipment the user set up, on the user's own local network or USB
ports.

## Submission checklist

1. GitHub first (see the Partner Center packet): Sam's
   `ui-update-v1` branch merged by pull request, Vaughn
   approving; then a v3.0.0 GitHub Release with the release
   notes and the portable zip.
2. The package is built and validated at
   ~/workspace/your_files/PTZ-Deck-Lite-v3.0.0.msix
   (7,331,148 bytes, SHA-256
   56837a44b3a18b7f9e1dc37015ba00dfb36faee3df228d26d7c071b36d3f8ec5).
   It is unsigned on purpose. Microsoft re-signs it after
   certification.
3. Check the Publisher text in STORE-IDENTITY.md against Partner
   Center, character by character. It was read aloud on a call.
   It was not typed. One wrong character and Partner Center
   rejects the package upload. (The 2.4.0-2.6.0 packages were
   built with the same value.)
4. In Partner Center: start an update, upload the .msix, paste
   in the listing text from this file (description, features,
   and the What's new text), replace the screenshots with the
   four in screenshots-v3/, paste the privacy text on the
   Support info page, paste the restricted capability
   justification and the notes for certification on Submission
   options, and confirm the age rating answers are unchanged.
5. Review the submission, then press Submit.
