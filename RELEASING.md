# Releasing PTZ Deck Lite (v3.0 structure)

## Current Store build

Use `packaging/windows/build.ps1` from an x64 Visual Studio Developer PowerShell with Go and the Windows SDK installed. It builds the startup helper and includes the sign-in task in the MSIX.

```powershell
.\packaging\windows\build.ps1 -IdentityName 'V.Craddock.PTZDeckLite' -Publisher 'CN=4EDCF1C9-F1E2-4C45-BFC1-D9A55F5799E1' -PublisherDisplayName 'V. Craddock' -Version 3.1.0.0
```

The older `store-package/` build record describes the v3.0.0 package. Its staged binaries are not included in Git. Use the script for the next submission.

## Vaughn's standing rules (set 2026-12-04, unchanged)

- Every build gets a **version number** (semver: bump patch for
  fixes, minor for features, major for a structural change like
  the v3.0 rebuild). The version goes in the zip name and is
  shown in the app (editor header, tray tooltip, startup log).
- What changed goes in **release notes** — `RELEASE-NOTES.md`,
  newest version on top, one short plain-language section per
  version. Do NOT name zips after the fix (no `-jwfix`-style
  suffixes).
- Zip name pattern: `PTZ-Deck-Lite-v<MAJOR.MINOR.PATCH>-<YYYY-MM-DD>.zip`,
  exe only at the zip root (never ship settings.json — the user's
  existing settings on their PC must survive an upgrade).
- **The GUI gate (Vaughn's hard rule, 2026-12-19): every shipped
  Windows exe must be a GUI-subsystem binary — PE subsystem
  measured 2, never 3 (Console).** A console-subsystem build
  opens a terminal window at launch (the v2.4.0 bug). If a build
  measures 3, it fails the gate: rebuild it. Nothing ships that
  way. The measurement is taken on the finished artifact — the
  exe in the zip and the exe inside the MSIX — not assumed from
  the build flags.

## Where the version lives

1. `internal/services/app.go` — `const appVersion`
   (shown in the editor header, tray tooltip, startup log).
2. `cmd/desktop/versioninfo.json` — FixedFileInfo
   FileVersion/ProductVersion (Major/Minor/Patch) and the
   StringFileInfo FileVersion/ProductVersion strings.
3. `cmd/desktop/rsrc_windows_amd64.syso` — regenerated from
   versioninfo.json after every bump:
   `cd cmd/desktop && goversioninfo -64 -icon=../../assets/icons/ptz-deck-lite.ico -o=rsrc_windows_amd64.syso`

## Source layout (v3.0)

- `cmd/desktop` — the Wails desktop app (the shipped exe).
  Its `BUILD.md` is the build reference.
- `cmd/server` — the headless server entry point (same
  controller, no window).
- `internal/services`, `internal/api`, `internal/models`,
  `internal/database` — the controller, HTTP API, settings
  model, and settings store.
- `frontend/` — the web UI the desktop window and the server
  both serve.
- `store-package/` — the Microsoft Store staging folder
  (manifest, staged `pkg/`, the packed .msix).
- `store-listing/` — the Store listing text and screenshots.

## Build steps

1. Bump the version in the three places above; regenerate the
   syso. Grep the tree for the old version string in version
   positions to be sure nothing was missed (release-notes
   history sections legitimately keep old numbers).
2. Add the new section at the top of `RELEASE-NOTES.md`.
3. Test: `go test ./...`
   - `internal/services` and `internal/database` must pass.
   - `cmd/desktop` tests cannot RUN on a Linux box without the
     gtk4 / webkitgtk-6.0 development libraries (Wails' Linux
     webview dependencies). That is an environment limit, not a
     failure. Prove they compile instead:
     `GOOS=windows go test -c -o /dev/null ./cmd/desktop`
   - `GOOS=windows go vet ./...` must be clean.
4. Build the Windows desktop exe (from the repo root; Go 1.27+).
   On Windows:
   `go build -tags production -ldflags "-s -w -H windowsgui" -o ./build/PTZ-Deck-Lite.exe ./cmd/desktop`
   Cross-compiling from Linux:
   `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -ldflags '-s -w -H windowsgui' -o ./build/PTZ-Deck-Lite.exe ./cmd/desktop`
   The desktop window needs the Microsoft Edge WebView2 Runtime
   on the user's PC (ships with Windows 11 and with Edge on
   Windows 10).
5. **Measure the PE subsystem of `build/PTZ-Deck-Lite.exe`. It
   must read 2 (GUI).** (Read the optional-header Subsystem
   field: PE offset at 0x3C, Subsystem at PE+24+68 for PE32+.)
   Also confirm the embedded FileVersion matches the release
   version. If either check fails, stop and fix the build.
6. Portable zip: put `PTZ-Deck-Lite.exe` — alone — at the root
   of `PTZ-Deck-Lite-v<X.Y.Z>-<YYYY-MM-DD>.zip`. No
   settings.json, no other files.
7. Microsoft Store package:
   - Stage `store-package/pkg/`: `AppxManifest.xml`, the
     `Assets/` logos, and the release exe as
     `PTZ-Deck-Lite.exe`. No settings.json in the package, ever.
   - The manifest identity comes from `STORE-IDENTITY.md`
     (kept with the project records): Name
     `V.Craddock.PTZDeckLite`, Publisher
     `CN=4EDCF1C9-F1E2-4C45-BFC1-D9A55F5799E1`,
     PublisherDisplayName `V. Craddock`, DisplayName
     `PTZ Deck Lite`. Set the manifest `Version` to the release
     version with a trailing `.0` (3.0.0 → 3.0.0.0). Keep the
     copy at `store-package/AppxManifest.xml` identical to the
     one in `pkg/`.
   - Pack unsigned (the Store re-signs after certification):
     `makemsix pack -d store-package/pkg -p store-package/PTZDeckLite_<X.Y.Z.0>_x64.msix`
     (makemsix from Microsoft's MSIX SDK; this project's build
     of it lives at
     `~/workspace/msix-sdk-build/msix-packaging/.vs/bin/makemsix`).
   - Validate the finished .msix before it goes anywhere:
     - Opens as a zip; contains AppxManifest.xml,
       AppxBlockMap.xml, [Content_Types].xml, the exe, and the
       6 Assets files.
     - Block map: recompute every block's SHA-256 from the
       packaged data and compare against AppxBlockMap.xml —
       0 mismatches; file sizes match too.
     - Manifest identity matches STORE-IDENTITY.md character
       for character; Version is the new one.
     - The packaged exe hashes to the same SHA-256 as the
       release exe from step 4, and measures PE subsystem 2.
     - No settings.json inside the package.
   - Copy the .msix to `~/workspace/your_files/PTZ-Deck-Lite-v<X.Y.Z>.msix`.
8. Record the build in `store-package/README.md`: build
   command, exe size and SHA-256, zip and MSIX sizes and
   SHA-256s, test results, and the validation numbers.

## After the package

These are separate, deliberate steps — not part of the build:

- GitHub: merge the release branch by pull request (author
  credited, maintainer approves), tag `v<X.Y.Z>`, and publish a
  GitHub Release whose notes are the RELEASE-NOTES.md section,
  with the portable zip attached.
- Microsoft Store: in Partner Center, start an update on the
  existing product (Store ID 9PM6X15RV2NJ), upload the .msix,
  replace the screenshots, paste the "What's new" text from
  `store-listing/LISTING.md`, and submit for certification.
  Submission is Vaughn's step (or done at his direction).
