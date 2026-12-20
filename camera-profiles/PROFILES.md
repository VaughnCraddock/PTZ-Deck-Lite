# PTZ Camera Settings Profiles — PTZ Deck Lite Setup Wizard

Compiled 2026-12-20. Research and data only; no app code was touched.

**How to read this:** manufacturer manuals first, dealer (B&H and similar) listings second, community sources only to fill gaps and always flagged. Nothing was guessed — a field we could not verify says **unknown**, and that is deliberate: the wizard's question script exists to ask about exactly those fields. Where sources disagreed, the disagreement is written down under **Contradictions**, not quietly resolved.

**The three patterns an installer will meet again and again:**

1. **PTZOptics platform** — default 192.168.100.88, RTSP `/1` and `/2` on port 554, VISCA UDP 1259 / TCP 5678. Sold as PTZOptics G2 and SMTAV's BA/BV series; HuddleCamHD's classic line is the same family.
2. **The 192.168.5.163 + `/live/av0` platform** — FoMaKo, newer SMTAV, BZBGear ADAMO, and Datavideo's PTC-140 all default to 192.168.5.163, and most stream at `/live/av0` + `/live/av1`. Same address does **not** mean same control ports — they differ per brand.
3. **Sony-style VISCA 52381** — BirdDog, Marshall, AVer, AIDA, Tenveo, and our ADKIDO all take VISCA over IP on UDP 52381.

---

## PTZOptics — 3 profiles

### G3 current line (Move SE, Studio SE, Move 4K, Studio 4K) — verified-from-manual
- **Price:** Move SE $1,149; Studio SE $1,149; Studio 4K $1,199; Move 4K from ~$1,799 (above the $1,500 cap). Best Buy / B&H listings, Dec 2026.
- **Control:** HTTP-CGI yes. VISCA over IP: PTZOptics VISCA UDP **1259**, TCP **5678**; also accepts Sony VISCA UDP **52381**. ONVIF supported (settings page in the web UI), port unknown.
- **RTSP:** main `rtsp://IP:554/1`, sub `rtsp://IP:554/2`.
- **Snapshot:** `http://IP/snapshot0.jpg` (stream 1) and `/snapshot1.jpg` (stream 2) — documented by PTZOptics for Move 4K and Link 4K; not confirmed for Move SE / Studio SE.
- **Defaults:** DHCP first, fallback **192.168.100.88**; **admin / admin**; web UI port **80**. Also answers at `ptzoptics.local`.
- **NDI:** Move SE — NDI|HX was a paid license upgrade on early units, native on later ones. Studio 4K — NDI|HX2 included. Move 4K — NDI|HX3 included.
- **Quirks:** IR remote shortcuts can force static 192.168.100.80 or .89. Because it ships in DHCP mode, it may not be at the fallback address — check the router's lease list.
- **Sources:** Move SE Quick Start Guide; PT-SUPERJOY-G1 and MiniJoy manuals; Studio 4K manual; PTZOptics docs site (snapshot endpoints).

### G2 generation (PT12X / PT20X / PT30X -G2) — mixed
- **Price:** unknown (discontinued).
- **Control:** HTTP-CGI yes (PTZOptics CGI sheet rev 1.4, 2020). VISCA over IP UDP **1259** / TCP **5678**, Sony VISCA UDP 52381. ONVIF unknown.
- **RTSP:** main `rtsp://IP:554/1`, sub `rtsp://IP:554/2`. **Snapshot:** `http://IP/snapshot.jpg`.
- **Defaults:** **static 192.168.100.88 as shipped (not DHCP)**; admin / admin; web port 80.
- **NDI:** built into NDI-suffixed models only; no license-upgrade path.
- **Quirks:** the static-as-shipped address is the big difference from G3 — it will never appear in DHCP leases.
- **Sources:** Telestream support article (static 192.168.100.88); PT20X-ZCAM manual (RTSP example); PTZOptics HTTP-CGI sheet (snapshot.jpg); joystick manuals (VISCA ports).

### Legacy HiSilicon generation — verified on our own live session, 2026-12-20
Identified by firmware **F2.HI v1.5.5**, SOC **v6.3.16**; the camera self-reports as "PTZOpticsCamera". H.264 only.
- **Control:** HTTP/CGI on web port **80** with **admin / admin** — this is what worked live. A "port 5678" value in the app did **not** work. VISCA-over-IP port: **unknown** (see Contradictions).
- **RTSP:** port 554, main `/1`, sub `/2`. **Snapshot:** `snapshot.jpg` works (stills preview — confirmed working).
- **Quirks:** `/video.cgi` returns **404**. RTSP-over-TCP preview starts then drops — use RTSP-over-UDP or snapshot stills. NDI: none. Default IP, ONVIF, serial baud, price: unknown.
- **Sources:** our live session on the installed camera, 2026-12-20.

---

## HuddleCamHD — 2 profiles (network models only; USB models have no network control)

### Classic IP PTZ line (HC12X / HC20X / HC30X) — mixed
- **Defaults:** static **192.168.100.88**; admin / admin; web port 80. (The HC-EPTZ-NDI webcam variant defaults to 192.168.100.99, and its IR shortcut `[#] + [*] + [#] + [9]` forces 192.168.100.89.)
- **Control:** HTTP-CGI yes (shared platform). VISCA over IP UDP 1259 / TCP 5678 — shared-platform values, dealer/community confidence, not read from a HuddleCamHD camera manual.
- **Unknown:** RTSP pattern (platform pattern is `/1` and `/2` — community), snapshot, ONVIF, serial baud, price.
- **NDI:** included on NDI-suffixed models.
- **Quirks:** discovery/IP changes use HuddleCamHD's "Upgrade" tool. USB-only models must not be offered network setup at all.
- **Sources:** HoneyOptics platform support docs; HuddleCamHD official site (EPTZ default .99); HC-EPTZ-NDI guide; HuddleView manual (web password "admin").

### SimplTrack2 / SimplTrack3 (HC20X-SIMPLTRACK3) — verified-from-manual
- **RTSP:** main `rtsp://IP:554/main.h264`, sub `rtsp://IP:554/sub.h264`, third `rtsp://IP:554/3.h264`.
- **Defaults:** **192.168.1.180** (static fallback; DHCP is the default mode). Serial VISCA **9600** baud.
- **Unknown:** web UI port, username, password (sister model HuddleView uses password "admin" — not confirmed here), VISCA-over-IP port, ONVIF, snapshot, price.
- **Quirks:** a genuinely different platform from the classic line — different RTSP paths and default IP. The RTSP port is configurable, and SimplTrack2 examples show non-554 ports, so confirm the port on the unit.
- **Sources:** SimplTrack3 user manual; SimplTrack2 documentation examples.

---

## BirdDog — 1 profile

### X1 / X1 Ultra — mixed
- **Price:** $895 (camaraptz.com, updated Dec 1, 2026).
- **Control:** web UI on port **80** plus a REST API on **8080**. VISCA over IP **UDP 52381**. Serial VISCA baud range 2400–38400.
- **Defaults:** DHCP (a fallback address exists; its value is unknown). Web password is **"birddog"** — not "admin"; the username is unknown.
- **RTSP:** served on port 554 where enabled; the URL path is unknown. ONVIF and snapshot unknown.
- **NDI:** HX2/HX3 native and included — BirdDog is NDI-first.
- **Quirks:** the "birddog" password is the number one trip-up on this brand. RTSP may need enabling first.
- **Sources:** BirdDog knowledge base (VISCA 52381, RTSP 554); X1 user manual (password, ports).

---

## Marshall Electronics — 2 profiles

### CV620 IP line (CV620-BI/WI, CV620-BI2/WI2) — verified-from-manual
- **Price — scope warning:** current CV620-BI2/WI2 street price is about **$2,089.95**, and the earlier CV620-BI about $1,799 — **above the $1,500 cap** even though the brand is in scope. Older generations sold under the cap.
- **Defaults:** **192.168.100.100**, **admin / 9999**, web port 80.
- **RTSP:** stream 1 `rtsp://IP:8557/h264`, stream 2 `rtsp://IP:8556/h264` — **not** port 554.
- **Control:** HTTP CGI yes. VISCA over IP **UDP 52381** (integrator docs). Serial baud 9600 or 38400. ONVIF supported (official cutsheet), port unknown.
- **NDI:** none on this line. **Snapshot:** unknown.
- **Quirks:** password 9999, not "admin". Ships static; DHCP can be enabled in the web UI.
- **Sources:** CV620-BI2 user manual; Marshall CV620 cutsheet; OpenAVC driver docs; Sweetwater / HDTV Supply listings.

### CV630-IP / CV630-NDI (4K line) — mixed
- **Price:** unknown (above the cap).
- **RTSP:** main `rtsp://IP:8554/hevc`, subs `rtsp://IP:8557/h264` and `rtsp://IP:8556/h264`.
- **Defaults:** 192.168.100.100, admin / 9999, web port 80. VISCA over IP 52381 (platform value). ONVIF supported, port unknown. Snapshot unknown.
- **NDI:** CV630-IP none; CV630-NDI includes NDI|HX3.
- **Quirks:** the 4K main stream is HEVC — H.264-only players should take the 8557 sub stream.
- **Sources:** CV630-IP manual; CV630-NDI manual; OpenAVC docs.

---

## AVer — 1 profile

### PTZ310 / PTZ330 line (UV2 / UNV2) — mixed
- **Price:** PTZ310 about $1,359–$1,399 street; PTZ310UV2 4K is $2,500 (above the cap). Dealer listings, Dec 2026.
- **Control:** CGI on port **80**; VISCA over IP **UDP 52381**; serial 9600 (family value). Web port 80.
- **Defaults:** **DHCP**; **admin / admin** (some firmware: "administrator").
- **RTSP:** port 554, but the URL path for the current line is **unknown** — do not borrow the old PTC115 path (`/live_st1`); that is a different model.
- **Unknown:** ONVIF, snapshot, sub-stream path.
- **NDI:** only on the UNV2 (NDI) variants.
- **Quirks:** the camera **forces a credential change at first login** — admin/admin may stop working after first setup, by design. On some dual-lens models the PoE+ port defaults to static **192.168.1.168** while the Ethernet port uses DHCP.
- **Sources:** AVer PTZ310UV2-series manual; AVer PTZ Management docs (averusa.com); dealer listings.

---

## Lumens — 2 profiles

### HD line (VC-A50P / A51P / A53 platform) — verified-from-manual
- **RTSP:** main `rtsp://IP:8557/h264`, sub `rtsp://IP:8556/h264`, MJPEG `rtsp://IP:8555/mjpeg` — the Marshall-style per-stream port scheme.
- **Defaults:** **admin / 9999**; web port **80**.
- **Unknown:** VISCA-over-IP port (it must be **enabled in the OSD** first — Televic's integration guide), ONVIF, snapshot, serial baud, price, and the default IP (see Contradictions).
- **NDI:** none on this line.
- **Sources:** VC-A50P installation manual (mylumens.com); VC-A61P manual (HTTP 80 / HTTPS 81); Televic Confero guide.

### VC-A61P (4K) — mixed
- **RTSP:** main `rtsp://IP:8554/hevc`; subs on 8557/8556 as above. Web port 80, HTTPS 81. Credentials admin / 9999 (platform).
- **Unknown:** default IP, VISCA-over-IP port, ONVIF, snapshot, serial baud, price.
- **Sources:** Lumens OBS Plugin manual; VC-A61P manual.

---

## Datavideo — 1 profile

### PTC-140 / PTC-140NDI — mixed
- **Price:** PTC-140NDI launched at $1,249 (2020); current street price unknown.
- **Defaults:** static **192.168.5.163**; admin / admin. Web UI port unknown.
- **Control — the big caveat:** IP control is **DVIP, Datavideo's proprietary protocol, over TCP 5002** (integrator documentation). There is **no documented VISCA over IP** — a generic VISCA-over-IP controller will not drive this camera over the network. Serial VISCA/Pelco exists (baud options 2400–115200; the camera's default baud is unknown — an integrator module defaults to 9600 but warns not to assume).
- **Unknown:** RTSP path and port, ONVIF, snapshot.
- **NDI:** PTC-140NDI includes NDI|HX; base PTC-140 none.
- **Sources:** PTC-140NDI instruction manual (default IP, credentials); multicam.systems integrator docs (DVIP 5002).

---

## AIDA Imaging — 1 profile

### PTZ-X12/X20-IP, PTZ-NDI-X20, PTZ-NDI3-X20 — verified-from-manual
- **Price:** PTZ-X20-IP $1,090; PTZ-NDI-X20 $1,260; PTZ-NDI3-X20 $1,660 (above the cap). B&H / Adorama, Dec 2026.
- **Defaults:** **192.168.1.188 with DHCP OFF**; admin / admin; web port 80.
- **Control:** VISCA over IP **UDP 52381**; serial **9600** default; ONVIF listed in the manual, port unknown.
- **RTSP:** port 554; the URL path is **unknown** — the camera's OSD INFO screen displays the current RTSP URL, so read it off the unit.
- **Snapshot:** unknown.
- **NDI:** PTZ-NDI-X20 includes NDI|HX2; PTZ-NDI3-X20 includes HX3; PTZ-X20-IP none.
- **Quirks:** ships with DHCP off at a static address — on the wrong subnet it looks completely dead.
- **Sources:** AIDA official manuals (aidaimaging.com); B&H / Adorama listings.

---

## BZBGear — 2 profiles

### BG-VPTZ-HSU3 series — verified-from-manual
- **Price:** 20x $1,039.20; 30x $1,499 (Adorama).
- **Defaults:** **192.168.1.162**; web port 80. Username/password unknown.
- **Ports (from the manual's table):** RTSP 554, HTTP 80, VISCA **52381**, MSG 8080, WebSocket 8880. ONVIF supported, port unknown.
- **Unknown:** RTSP URL path, sub-stream, snapshot, serial baud.
- **NDI:** none.
- **Quirks:** the MSG and WebSocket ports in the table are not alternative PTZ control ports.
- **Sources:** BG-VPTZ-HSU3 manual (B&H lit file); Adorama listings.

### BG-ADAMO-4K / ADAMO-4KND — mixed
- **Defaults:** **192.168.5.163**; web port 80. Credentials unknown (see Contradictions for the sibling-manual note).
- **RTSP:** main `rtsp://IP:554/live/av0`, sub `rtsp://IP:554/live/av1`.
- **Control:** VISCA over IP and ONVIF both supported, but the ADAMO manual does **not** state either port — both unknown for this model.
- **NDI:** ADAMO-4K none; ADAMO-4KND includes NDI|HX3. Price and snapshot unknown.
- **Sources:** BG-ADAMO-4K manual (zoro.com copy); BG-BFS manual (sibling — see Contradictions).

---

## FoMaKo — 2 profiles

### Main platform (most current models) — mixed
- **Price:** KN30A Pro $599; FMK20UH $349 (Dec 2026 listings).
- **Defaults:** DHCP first, fallback **192.168.5.163**; admin / admin; web port 80.
- **RTSP:** main `rtsp://IP:554/live/av0`, sub `rtsp://IP:554/live/av1`.
- **ONVIF:** port **2000** (fuller manual's port table).
- **VISCA over IP:** FoMaKo's own manuals disagree — see Contradictions. Probe order for the wizard: UDP 1259, then TCP 5678, then 52381.
- **NDI:** NDI-version models only. Snapshot and serial baud unknown.
- **Sources:** FoMaKo user manuals (fomako.net), two editions (see Contradictions).

### K820N (4K NDI) — mixed
- **Price:** $999.
- **RTSP:** `rtsp://IP:554/1` per its own manual — **different from the /live/av0 pattern** of the main platform (intra-brand contradiction, recorded below).
- **Ports (K820N manual):** VISCA UDP 1259 / TCP 5678, Sony VISCA 52381, ONVIF 2000. NDI|HX included.
- **Defaults:** admin / admin, web 80; the 192.168.5.163 platform fallback is not separately confirmed for this model.
- **Sources:** K820N manual (Best Buy file copy).

---

## SMTAV — 2 profiles (at least two different platforms under one badge)

### PTZOptics-platform models (BA / BV series) — verified-from-manual
- **Defaults:** static **192.168.100.88**; **admin / admin** (plus a guest / guest account); web port 80.
- **Control:** HTTP-CGI explicitly on port 80. VISCA: PTZ TCP **5678**, UDP **1259**, Sony VISCA **52381**. Serial baud options 2400–38400.
- **RTSP:** main `rtsp://IP:554/1`, sub `rtsp://IP:554/2`. ONVIF supported, port unknown. Snapshot unknown.
- **Price:** unknown for these series (SMTAV's wider range runs ~$390–$749).
- **Quirks:** this is the PTZOptics platform under another badge — the PTZOptics G2 profile cross-checks undocumented values.
- **Sources:** SMTAV BA30X/BV20 manual; SMTAV support article (default IP); MS-4K72 guide.

### Newer AI-tracking / NDI platform — mixed
- **Price:** DX20 $390; DX30 $469; LJ5 20x $649; LJ5 30x $749 (Nov 2026 roundup).
- **Defaults:** **192.168.5.163** per SMTAV's product page — but see Contradictions (another SMTAV AI manual says 192.168.0.206). admin / admin.
- **Unknown:** RTSP path (the platform family commonly uses `/live/av0` + `/live/av1` — community pattern, unverified for SMTAV), VISCA port, web port, ONVIF port, snapshot, serial baud.
- **NDI:** on NDI models.
- **Sources:** SMTAV product page (smtav.com); SMTAV AI-tracking manual.

---

## Prisual — 1 profile

### TEM line (TEM-4K20N, PT20X-4K-N, PT20X-UL, Gen 5) — mixed
- **Price:** PT20X-4K-N $469; Gen 5 30x $549 (Dec 2026 listings).
- **RTSP:** first stream `rtsp://IP:554/1` (TEM-4K20N manual). Sub-stream path unknown.
- **Defaults:** password **"admin"** (dealer listing); username unknown; web port unknown. Gen 5 models ship **DHCP pre-configured**. Default IP is contradicted across community sources — see Contradictions.
- **Control:** VISCA over IP supported, port unknown. ONVIF unknown. Snapshot unknown.
- **NDI — licensing trap:** the PT20X-4K-N needs a **separate paid NDI license**; the PT20X-UL advertises a free NDI license upgrade. Check the exact model before promising NDI.
- **Sources:** TEM-4K20N manual; Amazon listing copy (Gen 5); thewearify.com and hometosight.com (community).

---

## Tenveo — 2 profiles (two platforms, one badge)

### VL / VHD line (TEVO-VL12U) — verified-from-manual
- **Price:** Tenveo PTZ ~$379; TEVO-VX30M-Ultra $999.
- **Defaults:** **192.168.1.205**; admin / admin; web port 80 (implied by the manual's bare http://IP login).
- **RTSP:** main `rtsp://IP:554/media/live/1/1` — a path unlike any other brand here. Sub-stream unknown.
- **Control:** VISCA over IP **UDP 52381** (Tenveo's own controller guide); serial options 2400–38400; ONVIF supported, port unknown.
- **NDI:** none on this line. Snapshot unknown.
- **Sources:** TEVO-VL12U manual; Tenveo joystick-controller guide.

### AI-tracking line (VL+AI) — mixed
- **Defaults:** **192.168.0.205**; admin / admin.
- **RTSP:** main `rtsp://IP:554/live/av0`, sub `rtsp://IP:554/live/av1`.
- **Unknown:** web port, price, snapshot, serial baud. VISCA 52381 is the brand-level value, not re-verified for this platform.
- **Quirks:** same brand, different platform from the VL line — default IP and RTSP pattern both differ. Identify the platform first.
- **Sources:** Tenveo VL+AI manual.

---

## AVKANS — 1 profile

### AI auto-tracking line (AV4KN, LV20N) — mixed
- **Price:** AV4KN $409; LV20N $351 (Dec 2026 listings).
- **Defaults:** **192.168.0.206** per the manual; admin / admin. Web port unknown.
- **RTSP:** sub verified — `rtsp://192.168.0.206:554/live/av1`. The **main-stream address is unknown**: the manual line for it was truncated in the source, and we did not assume `/live/av0`.
- **Control:** VISCA over IP port unknown (the manual section exists; its port was cut off in the source). Community evidence: the LV20N works with plain VISCA over **UDP 1259** (SkyWatch app, GitHub, developer-measured). ONVIF Profile S claimed by community sources, port unknown.
- **NDI:** on N-suffixed models (LV20N). Snapshot and serial baud unknown.
- **Sources:** AVKANS AI Auto Tracking manual; SkyWatch GitHub repo (community); worshipmetrics / surveillanceguides (community — see Contradictions).

---

## TONGVEO — 1 profile

### TONGVEO PTZ line — mixed (thinnest documentation in the database)
- **Price:** 20x 4K USB3.LAN model $459.
- **Known:** VISCA / Pelco-D / Pelco-P control and ONVIF are listed in the manual; NDI|HX2 on some models; shares the Tenveo-style platform and menus.
- **Unknown:** default IP (the manual's 192.168.110.206 is an *example*, not a stated default; a community source attributes 192.168.1.205), username/password, RTSP paths, VISCA-over-IP port, ONVIF port, web port, snapshot, serial baud.
- **Note:** Tenveo's defaults were deliberately **not** copied into this profile — same platform family is not proof of same defaults.
- **Sources:** TONGVEO HD AI manual; hometosight.com (community).

---

## ADKIDO — 1 profile (verified from our own hall install, Dec 2026)

### 20X PTZ
- **Control:** VISCA over IP port **52381**, camera address **1**. ONVIF port **2000**.
- **RTSP:** main `rtsp://IP:554/live/av0`, sub `rtsp://IP:554/live/av1`.
- **Defaults:** default IP **192.168.1.123** (our unit was re-addressed to 172.16.1.250); web login **admin / admin**.
- **Unknown:** web UI port (the login exists; the port was not recorded), snapshot, serial baud, price, NDI.
- **Quirks:** the RTSP pattern matches the 192.168.5.163 platform family, but ADKIDO's own defaults (IP, VISCA 52381) differ — keep this profile on its own verified values only.
- **Sources:** own install record, December 2026.

---

## OBSBOT — 2 profiles (a different control path entirely)

### Tiny series (Tiny, Tiny 2) — mixed
- **Not a network camera.** USB UVC only: no IP, no RTSP, no ONVIF, no web UI.
- **Control path:** the **OBSBOT Center app must be running** on the connected computer with its **OSC server enabled**; control is OSC through Center. The OSC receive port is user-configured in Center; its default is unknown. Tiny 2 also offers SDK / UVC control.
- **Wizard implication:** the check for this brand is "is Center running with OSC on?" — not an IP address.
- **Price:** unknown. **Sources:** OBSBOT OSC documentation (obsbot.com); BitFocus Companion obsbot-osc module page.

### Tail Air / Tail 2 — mixed
- **Control:** **OSC directly over the network** — OSC/TCP default port **57110** (third-party handler documentation, flagged; replies go to UDP 57120). OBSBOT support also states the Tail Air supports VISCA; its port is unknown.
- **NDI:** original Tail Air needs the USB-C Ethernet adapter **plus** an NDI license; Tail Air 2 NDI Edition includes NDI|HX3.
- **Unknown:** RTSP paths, default IP (DHCP), credentials, web UI, price.
- **Sources:** Fantago/Fantacore handler docs (third-party); OBSBOT support; dynamiccom.co.za spec listing (dealer).

---

## Contradictions found (recorded, not resolved)

1. **FoMaKo VISCA-over-IP port.** One FoMaKo manual lists a single "IP Visca port: 5678"; another FoMaKo manual's full table lists IP VISCA UDP 1259, TCP 5678, **and** Sony VISCA 52381. Wizard probe order: 1259 UDP → 5678 TCP → 52381.
2. **FoMaKo RTSP pattern.** The main platform streams at `/live/av0` + `/live/av1`, but the K820N's own manual documents `rtsp://IP:554/1`. Treated as a per-model difference.
3. **PTZOptics legacy VISCA.** A community reference claims legacy PTZOptics VISCA-over-IP is UDP 1259 and modern is 52381. PTZOptics' own joystick manuals say PTZOptics VISCA UDP is 1259 across generations and 52381 is the *Sony* protocol. Our live legacy session: port 5678 did not work; HTTP control on port 80 did. Legacy VISCA-over-IP port stays **unknown**.
4. **SMTAV default IP — three platforms, one badge.** 192.168.100.88 (PTZOptics-platform models, SMTAV's own support article) vs 192.168.5.163 (newer platform, SMTAV product page) vs 192.168.0.206 (an SMTAV AI-tracking manual). Identify the platform before applying any default.
5. **Prisual default IP.** 192.168.100.88 fallback (community, PT20X-4K-N) vs 192.168.1.205 (community, PT20X-UL). Both community-grade; neither adopted as fact.
6. **AVKANS default IP.** The manual says 192.168.0.206. Community guides variously claim 192.168.1.108, 192.168.0.100, or 10.7.0.99, and one source says the PTZ-U100 is typically 192.168.0.100 or 192.168.1.100 depending on firmware. The manual value is preferred for the AI-tracking model; the conflict is on record.
7. **Tenveo's internal split.** VL line: 192.168.1.205 + `/media/live/1/1`. AI line: 192.168.0.205 + `/live/av0`. Same brand, two platforms — not an error in this database.
8. **Lumens default IP.** A 2017 VC-A50P guide labels 192.168.100.150 as "(default IP address)", but it reads as an example. Recorded as contested; the field stays unknown.
9. **BG-ADAMO ports.** ADAMO's own manual does not state its VISCA or ONVIF ports. A sibling model on the same platform (BG-BFS) lists VISCA 3001 / ONVIF 2000 and admin/admin — recorded as sibling evidence only, **not** transferred to ADAMO.
10. **Scope vs price reality.** Marshall's current CV620-BI2/WI2 (~$2,089.95) and AVer's PTZ310UV2 ($2,500) street **above** the $1,500 cap, and AIDA's PTZ-NDI3-X20 is $1,660. The brands are in scope; several current models are not under the cap. Prices are recorded as found.

---

## Fields that stayed unknown, per brand

- **PTZOptics:** serial baud (all generations); ONVIF port (G3) and ONVIF entirely (G2); snapshot path for G3 HD models (Move SE / Studio SE); G2 current price; legacy generation's default IP, ONVIF, and VISCA-over-IP port.
- **HuddleCamHD:** classic line's RTSP pattern, snapshot, ONVIF, serial baud, price; SimplTrack's web UI port, username, password, VISCA-over-IP port, snapshot, price.
- **BirdDog:** web username, RTSP URL path and sub-stream, fallback IP value, ONVIF, snapshot.
- **Marshall:** ONVIF port and snapshot (both lines); CV630-IP price.
- **AVer:** RTSP URL path, sub-stream, ONVIF, snapshot.
- **Lumens:** VISCA-over-IP port, ONVIF, snapshot, serial baud, prices (both lines); default IP (contested).
- **Datavideo:** RTSP path and port, ONVIF, web UI port, serial default baud, snapshot, current price.
- **AIDA Imaging:** RTSP URL path, sub-stream, ONVIF port, snapshot.
- **BZBGear:** VPTZ-HSU3's RTSP path, sub-stream, credentials, snapshot, serial baud; ADAMO's VISCA port, ONVIF port, credentials, price, snapshot.
- **FoMaKo:** snapshot and serial baud (both profiles); K820N sub-stream.
- **SMTAV:** snapshot (both platforms); the newer platform's RTSP path, VISCA port, web UI port, ONVIF port; the PTZOptics-platform series' price and ONVIF port.
- **Prisual:** username, web UI port, VISCA port, ONVIF, snapshot, sub-stream path; default IP unresolved (contradiction #5).
- **Tenveo:** ONVIF port and snapshot (both lines); VL sub-stream path; AI line's web UI port and price.
- **AVKANS:** RTSP **main**-stream path, VISCA-over-IP port, web UI port, snapshot, serial baud.
- **TONGVEO:** nearly everything — default IP, credentials, RTSP paths, VISCA port, ONVIF port, web port, snapshot, serial baud. The wizard's question script earns its keep here.
- **ADKIDO:** web UI port, snapshot, serial baud, price, NDI.
- **OBSBOT:** Tiny/Center OSC default port; Tail RTSP paths, credentials, web UI; prices for both.

*Every unknown above is a question the setup wizard should ask the person standing at the hall — with the manual page or on-screen menu named where the answer lives.*
