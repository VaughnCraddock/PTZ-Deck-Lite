# PTZ Deck Lite v3.0.0 - Microsoft Store package staging

Built 2026-12-20 from the v3.0 tree (Sam Sabin's `ui-update-v1`
restructure, version-bumped to 3.0.0). Rebuilt later the same
day to match the merged main branch (PR #1, merge commit
da4fd68, tip d9098d9): the rebuild adds Sam's viewfinder
commit — live camera video on deck keys and on the Stream
Deck + touch strip, with a per-key video rotation setting.
The .msix IS built and
validated — see "Validation" below. NOT submitted; submission is
a separate step (see the Partner Center packet in
~/workspace/your_files/).

## What is here

- `pkg/` - the staged package folder, packed as-is. It contains:
  - `AppxManifest.xml` - the package manifest (also copied to
    this folder as `AppxManifest.xml` for easy reading).
  - `PTZ-Deck-Lite.exe` - the v3.0.0 desktop exe, built from
    `cmd/desktop` (see "The build" below).
    SHA-256: 2fbf9d9a45f67717c6aad955011105d61c49b6ed5ed06ff277e84d45d4b25109
  - `Assets/` - the Store logos, unchanged from the v2.4.0
    staging (made from the app's own icon). Sizes: StoreLogo
    50x50, Square44x44Logo 44x44 plus targetsize-24 and
    targetsize-48 unplated variants, Square150x150Logo 150x150,
    Wide310x150Logo 310x150.
- There is no settings.json in the package, on purpose. The app
  creates it at run time in %LOCALAPPDATA%\PTZ Deck Lite.
- The package is packed unsigned. The Store re-signs the package
  after certification. Do not sign it with a local certificate.

## Manifest facts

- Identity Name: V.Craddock.PTZDeckLite
- Identity Publisher: CN=4EDCF1C9-F1E2-4C45-BFC1-D9A55F5799E1
- Identity Version: 3.0.0.0, ProcessorArchitecture x64
- DisplayName: PTZ Deck Lite
- PublisherDisplayName: V. Craddock
- Application: Executable PTZ-Deck-Lite.exe, EntryPoint
  Windows.FullTrustApplication, with a windows.fullTrustProcess
  extension.
- TargetDeviceFamily: Windows.Desktop, min 10.0.17763.0,
  max tested 10.0.26100.0.
- Capabilities: runFullTrust (restricted), privateNetworkClientServer,
  internetClientServer — unchanged from v2.4.0–v2.6.0.

## The build

- Source: the v3.0 tree (Wails desktop app), at the merged
  main tip — Sam's ten commits including the viewfinder
  (d9098d9). Version bumped to
  3.0.0 in `internal/services/app.go` (appVersion) and
  `cmd/desktop/versioninfo.json`; `rsrc_windows_amd64.syso`
  regenerated with goversioninfo (same size as the 2.6.0 syso,
  166,316 bytes; embedded Fixed FileVersion reads 3.0.0.0).
  In `app.go` the version bump and Sam's viewfinder startup
  change (runVideoKeys started after the deck repaint) are
  both present; the file differs from Sam's d9098d9 version
  only on the version line.
- Build command (cross-compiled from Linux, per
  cmd/desktop/BUILD.md):
  `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -ldflags '-s -w -H windowsgui' -o ./build/PTZ-Deck-Lite.exe ./cmd/desktop`
- Exe: 17,229,824 bytes, SHA-256
  2fbf9d9a45f67717c6aad955011105d61c49b6ed5ed06ff277e84d45d4b25109.
- **PE gate: the exe measures subsystem 2 (GUI)** — measured on
  the build output and again on the exe extracted from the
  finished MSIX. Embedded FileVersion 3.0.0.0.
- Tests: `go test ./...` — internal/services ok (8.6s; the
  conflict-gate tests, the Node settings test, and the
  viewfinder's TestRepaintPreservesVideoFrames all pass),
  internal/database ok. cmd/desktop tests cannot run on this
  Linux VM (Wails needs gtk4 / webkitgtk-6.0 system libraries);
  they compile clean for Windows
  (`GOOS=windows go test -c ./cmd/desktop`). `GOOS=windows go
  vet ./...` clean.
- Portable zip: ~/workspace/your_files/PTZ-Deck-Lite-v3.0.0-2026-12-20.zip,
  7,168,895 bytes, SHA-256
  691ef02f4cc1bd9329addf4f0528e5a576871b1aba2a3735cb9bba360d889e8a —
  exe only at the root, no settings.json.
- Pack: `makemsix pack -d store-package/pkg -p store-package/PTZDeckLite_3.0.0.0_x64.msix`
  (same makemsix build as the 2.4.x–2.6.0 packages).
- Result: `PTZDeckLite_3.0.0.0_x64.msix` in this folder,
  7,331,148 bytes, SHA-256
  56837a44b3a18b7f9e1dc37015ba00dfb36faee3df228d26d7c071b36d3f8ec5.
  A copy is in ~/workspace/your_files/PTZ-Deck-Lite-v3.0.0.msix
  (identical SHA-256).

## Validation of the produced .msix (2026-12-20)

- Opens as a zip. Contains AppxManifest.xml, AppxBlockMap.xml,
  [Content_Types].xml, PTZ-Deck-Lite.exe, and all 6 Assets
  files.
- Block map verified by recompute: 8 payload files, 270 blocks,
  every block's SHA-256 recomputed from the packaged data and
  compared against AppxBlockMap.xml — 0 mismatches. File sizes
  in the block map also match.
- The manifest inside the package matches STORE-IDENTITY.md
  character for character (Name, Publisher, PublisherDisplayName,
  DisplayName) and Version is 3.0.0.0.
- The exe inside the package hashes to the same SHA-256 as the
  release exe above and measures subsystem 2 (GUI).
- No settings.json inside the package.

## Open items (carried from the v2.4.0 staging notes)

1. Publisher GUID is unverified in text. The Publisher value
   came from STORE-IDENTITY.md; Vaughn read it aloud on a voice
   call. If one character is wrong, Partner Center rejects the
   package upload, and the fix is to correct the manifest and
   pack again. (The 2.4.0–2.6.0 packages were built with the
   same value.)
2. Submission is a separate step, done at Vaughn's direction.
   Steps and paste-ready texts are in
   ~/workspace/your_files/PTZ-Deck-Lite-v3.0.0-Partner-Center-Update.md.
