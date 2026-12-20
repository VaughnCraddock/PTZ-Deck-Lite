# PTZ Deck Lite - Camera Setup Wizard: Settings System Design

Design: Vaughn Craddock. This design was dictated by Vaughn Craddock in a design session on 2026-12-20 and is recorded here as the specification for the setup wizard's settings system.

Implementation note: Sam Sabin is a contributor to PTZ Deck Lite and holds credit for his implementation work on the project. This document covers design authorship only.

Status: design specification. The companion data file `profiles.json` is being compiled in parallel and ships with this document.

## 1. Purpose

PTZ Deck Lite is installed in halls by whoever is available, often someone who did not choose the camera and may not know its model. Today, camera setup is a blank settings page: the installer has to already know the camera's address, control port, login, and stream paths, and type them in correctly with no guidance.

The setup wizard replaces that blank page with a guided flow:

- Check the machine for required and conflicting software before setup starts (Section 2).
- Interview the installer for the few facts only they can supply (Section 3).
- Supply everything else from a built-in profiles database (Section 4), with every supplied value editable (Section 5).
- Degrade gracefully through three tiers of camera knowledge (Section 6).
- Where possible, detect the camera's working settings by probing it directly (Section 7).

The design goal is that a camera the installer cannot identify still ends up configured, and a camera the installer can identify takes under a minute.

## 2. Dependency checker

Before camera setup, the wizard checks the machine against the hall's selected configuration (which deck, which camera type, which controller or stand). The checks are not uniform: each device class has a different requirement.

### 2.1 Stream Deck: check for conflicts, require nothing

PTZ Deck Lite owns the Stream Deck directly. No third-party controller software is wanted on the machine, and none may be required by the wizard.

The checker flags the following as conflicts if installed or running:

- Elgato Stream Deck software
- Bitfocus Companion

Both have caused problems running alongside PTZ Deck Lite (field report, 2026-12-19). The wizard's job for the deck is to detect and report the conflict, not to require any software.

### 2.2 Mic stand: require the Arduino Uno R4 driver

The motorized mic stand connects over USB serial through an Arduino Uno R4. The Arduino Uno R4 USB serial driver must be installed before PTZ Deck Lite can open the stand's serial port. Without it, the port does not appear and the stand is unreachable, with no obvious cause shown to the installer.

The checker therefore:

1. Verifies the driver is present (the stand's serial port enumerates).
2. If it is missing, stops and gives the installer the driver download link and step-by-step install instructions, in the wizard, at that moment.
3. Re-checks before continuing.

### 2.3 Cameras: no third-party software

Camera control and video use network protocols only (VISCA over IP, ONVIF, maker web commands such as the PTZOptics CGI interface, RTSP). No camera-side third-party software is required or checked.

## 3. The camera interview

When the installer selects a camera (by model, by brand, or after detection in Section 7), the wizard asks for the facts that are specific to that hall's installation:

- Camera IP address
- Username
- Password
- Video stream link (RTSP)

Known values from the selected profile (Section 4) are pre-filled so the installer confirms or edits rather than typing from scratch. The IP address is never pre-filled from a profile; it belongs to the hall's network.

Password handling follows the existing PTZ Deck Lite v2 behavior: passwords are stored server-side only and are never sent to the browser.

## 4. The profiles system

### 4.1 Scope

The profile list covers cameras at $1500 and under, the range halls actually buy, as sold on B&H and Amazon. Brands in scope:

- PTZOptics
- HuddleCamHD (network models only; the USB models have no network interface and no web page, so the wizard cannot configure them)
- BirdDog
- Marshall
- AVer
- Lumens
- Datavideo
- AIDA
- BZBGear
- FoMaKo
- SMTAV
- Prisual
- Tenveo
- AVKANS
- TONGVEO
- ADKIDO

### 4.2 What a profile contains

Each profile pre-fills the settings an installer would otherwise have to look up:

- Control method (maker web commands, VISCA over IP, ONVIF) and control port
- RTSP stream paths for the main and sub streams
- Snapshot URL, where the camera offers one
- Default IP address and default credentials
- Web interface port
- Known quirks for that model or generation

### 4.3 PTZOptics is covered by generation

PTZOptics settings differ materially between hardware generations, so PTZOptics profiles are keyed by generation, not only by model name. The legacy HiSilicon generation (firmware F2.HI v1.5.5, SOC v6.3.16) is the first captured entry; see the worked example in Section 8. A camera that reports only a family name can still match a generation profile.

## 5. The override rule (requirement)

Selecting a model pre-fills its settings. That pre-fill is a starting point, never a lock-in. The following are requirements, not options:

1. Every pre-filled field stays editable after selection.
2. At selection time, the UI states plainly that the settings came from the selected model and that the user can override any of them by entering their own settings.
3. Overrides save into that installation's settings and take effect like any hand-entered value.
4. A working override can be saved back as a corrected profile, or as a new profile. This is how the database grows: a hall that fixes a wrong profile value in the field can contribute the correction instead of the next hall hitting the same error.

## 6. Three tiers of camera knowledge

The wizard handles cameras at three levels of prior knowledge.

### Tier 1 - Known model

The installer selects the exact model (or generation). All profile settings pre-fill (Section 4). The installer supplies the IP address and confirms the rest (Section 3).

### Tier 2 - Known brand, unknown model

The installer selects the brand. The wizard offers the brand's common stream patterns and settings variants as a pick list. The installer picks one; the values pre-fill and stay editable under the override rule (Section 5).

### Tier 3 - Unknown camera: the question script

For a camera that is not in the list, the wizard does not present a blank form. It presents a script of questions that directs the installer to the manufacturer's manual, or to the camera's own web page, to fetch each fact and enter it. Each question names where the answer is found.

1. What is the camera's IP address, and is this computer on the same network as the camera? (Find it: the camera's network settings page in its web interface, your router's client list, or the manual's default-address section.)
2. What port does the camera's web page answer on? (Find it: the address you use to open the camera's web page. In the worked example in Section 8 the answer was 80, not the 5678 that had been entered.)
3. What are the username and password - still the factory default printed in the manual, or changed since install? (Find it: the manual's login or default-settings section, or whoever installed the camera.)
4. How does the camera take control - VISCA over IP (and on which port), ONVIF, or the maker's web commands? (Find it: the manual's control, protocol, or remote-control section.)
5. What are the RTSP addresses for the main stream and the sub stream? (Find it: the manual's streaming or RTSP section. In the worked example the answers were /1 and /2 on port 554.)
6. Does the camera offer a snapshot address for preview? (Find it: the manual's snapshot or CGI section, or the camera web page's preview settings. In the worked example, snapshot.jpg worked when the RTSP preview would not stay up.)

Answers save into the installation's settings exactly like profile values, and can be saved back as a new profile under the override rule.

## 7. Auto-detection

Some cameras are already mounted - in a ceiling, out of reach - and nobody at the hall knows what they are. For these, the wizard probes the camera at its IP address and deduces its settings.

### 7.1 Probe layers

Probes run in this order; each layer narrows the candidate set:

1. Port scan of the camera's IP for known service ports: web (80, 443), RTSP (554), VISCA over IP (52381, 1259), ONVIF ports, SDK (8000), RTMP (1935). Which ports answer is itself evidence.
2. Web fingerprint: the web page title, Server header, and login page branding identify the maker and usually the family. (PTZ Deck Lite's existing scanner already identifies PTZOptics cameras this way.)
3. ONVIF interrogation: WS-Discovery finds ONVIF cameras. GetDeviceInformation returns the manufacturer, model, firmware version, and serial number from the camera itself. GetProfiles returns the camera's own RTSP stream URIs, so stream paths come from the camera rather than from a guess.
4. RTSP DESCRIBE against the candidate stream paths from the profiles database. The response pattern (200, 401, 404 or 405) reveals which paths exist. This is the deduction that was done by hand in the worked example: /live/av1 returned DESCRIBE 405, /2 answered.
5. VISCA inquiry: a VISCA inquiry packet (for example a power or version inquiry) sent to the VISCA port proves the control path answers, without moving the camera.
6. Snapshot test: request the candidate snapshot URLs to confirm a working preview path.

### 7.2 Probes are read-only

Detection must never move or reconfigure the camera. Probes consist of reads and inquiry packets only. No movement commands, no preset recalls, no settings writes are permitted during detection.

### 7.3 Detection is empirical; the user picks from verified options

Identification alone is not enough. A camera may report only a family name (the worked example's camera reported "PTZOpticsCamera" and nothing more specific). The wizard therefore tries the candidate methods and keeps only the ones verified to work:

- A stream or preview method counts as working only when a real picture is received from the camera.
- A control method counts as working only when the camera answers an inquiry.

When more than one method works, the wizard presents all working options in a dropdown, with the actual picture shown for each video option, so the installer can compare (for example, smooth video from the sub stream against a still from the snapshot address, or main stream against sub stream) and select the one they want. The same applies to control: if both VISCA over IP and ONVIF answer, both are offered.

Working methods the user does not choose are still saved in that camera's settings as known-working alternates, so a later failure of the chosen method does not require re-detection.

### 7.4 Limits

Two limits are inherent and the wizard copy should not pretend otherwise:

- A password that was changed from the factory default cannot be recovered by scanning. If the camera requires a login nobody knows, detection stops at that wall and the fallback is the Tier 3 question script (Section 6).
- Some cameras report only a family name, with no model. In that case the wizard presents best-match candidate profiles (by family or generation) for the user to pick from, and verifies the pick empirically per Section 7.3.

## 8. Worked example: legacy PTZOptics, 2026-12-20

This is the failure the design is built to prevent. It happened on 2026-12-20 while helping another hall remotely (Quick Assist), on PTZ Deck Lite v3.0.0 with a Stream Deck Neo.

The camera: a legacy PTZOptics at 192.168.1.250, firmware F2.HI v1.5.5, SOC v6.3.16 (legacy HiSilicon generation, H.264 only). It self-reports as "PTZOpticsCamera"; its exact retail model badge is unknown. Nobody at the hall could identify it further.

What was wrong, and what the wizard now handles:

- Control did not respond. The settings carried control port 5678 and blank username and password fields. The camera answers control on port 80 with the factory login (admin / admin). With port 80 and the login entered, the app's connection test reported Camera OK. (Tier 1 and Tier 2 profiles carry the correct control port and default login; Tier 3 question 2 and question 3 exist because of this failure. Open item for the build: check whether 5678 is PTZ Deck Lite's own default for the PTZOptics connection type; if it is, that default should be 80.)
- Preview did not work. The preview stream URL carried an ADKIDO-style path, /live/av1, which this camera refuses (RTSP DESCRIBE 405). PTZOptics streams are /1 (main) and /2 (sub) on port 554. The /2 sub stream connected but dropped under RTSP over TCP ("RTSP stream stopped... use of closed network connection"), a known weakness of this generation. The snapshot address (snapshot.jpg) worked and was confirmed as the preview: a still image rather than smooth video. (Section 7.3 exists because of this: both the sub stream and the snapshot were candidate preview methods; only empirical testing showed which one held up, and the installer, not the wizard, makes the final pick.)
- http://192.168.1.250/video.cgi returns 404 on this camera; it has no such endpoint. Recorded in the generation profile's quirks so the wizard never suggests it for this generation.

Under this design, that session becomes: run detection, the wizard reports a PTZOptics-family camera, offers the legacy-generation profile, verifies control on port 80 and both preview candidates, and the installer picks the snapshot preview knowing it is a still.

## 9. Profile data: profiles.json

Profiles ship as data, separate from wizard code, in `profiles.json` (compiled in parallel with this document; both ship in the same PR). Each profile carries:

- Brand
- Model or generation
- Approximate price (for the $1500-and-under scope check)
- Control methods and ports
- RTSP stream patterns (main and sub)
- Snapshot URL, where offered
- Default IP address
- Default credentials
- Web interface port
- NDI notes
- Known quirks
- Sources and a confidence marking for the entry

Installer overrides and saved-back profiles (Section 5) are stored in the installation's own settings, not by editing the shipped `profiles.json` in place.
