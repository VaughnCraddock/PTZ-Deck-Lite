# PTZ Deck Lite v3.9.0 - Microsoft Store package staging

Built 2026-12-28 from branch `universal-deck-support` (commit
709684c7768d835fc29406edcb1486363d04ecb3) on top of
`n3-deck-support` (514af1b). The .msix IS built and validated —
see "Validation" below. NOT submitted; the Partner Center steps
are in ~/workspace/your_files/PTZ-Deck-Lite-v3.9.0-Partner-Center-Update.md
and the final submission needs Vaughn's own sign-in.

## The package

- File: PTZDeckLite_3.9.0.0_x64.msix, 7,409,683 bytes,
  SHA-256 5c00d2f91a7747556364de91c14ed4e225b23544318df27c75bb8a28564fb5f5.
  A copy is in ~/workspace/your_files/PTZ-Deck-Lite-v3.9.0.msix
  (identical SHA-256).
- Contents match the v3.5.0 package layout exactly (11 files):
  AppxManifest.xml, AppxBlockMap.xml, [Content_Types].xml,
  PTZ-Deck-Lite.exe, PTZDeckStartup.exe, and the 6 Assets files.
- Manifest: Identity Name V.Craddock.PTZDeckLite, Publisher
  CN=4EDCF1C9-F1E2-4C45-BFC1-D9A55F5799E1, Version 3.9.0.0,
  ProcessorArchitecture x64; PublisherDisplayName V. Craddock.
  The manifest is the v3.5.0 package's manifest with only the
  Version changed.
- PTZDeckStartup.exe is carried over byte-for-byte from the
  v3.5.0 package (the startup helper is version-independent;
  this PC has no Visual Studio / MakeAppx install, so the
  packaging/windows/build.ps1 pipeline could not run here).
- Assets are the v3.5.0 package's, unchanged.
- The package is packed unsigned (makemsix, the same tool as the
  2.4.x–3.0.0 packages). The Store re-signs after certification.

## The build

- Exe built on VCCHomeOfficePC: `go build -tags production
  -ldflags "-s -w -H windowsgui" -o build/PTZ-Deck-Lite.exe
  ./cmd/desktop`, 17,361,920 bytes, SHA-256
  0d181d494a355023a639427054474f813d4a4a5363e8c9b1c1987c4748cc7218.
  Embedded FileVersion reads 3.9.0 (versioninfo.json bumped,
  rsrc_windows_amd64.syso regenerated with goversioninfo).
- `go vet ./...` clean. `go test ./...` — all packages pass,
  including the new stream-dock profile tests and the unchanged
  v3.6.0 N3 suite (the N3 regression anchor).

## Validation of the produced .msix (2026-12-28)

- Opens as a zip with the same 11 entries as the v3.5.0 package.
- The manifest inside reads Version 3.9.0.0 with the correct
  Name / Publisher / PublisherDisplayName.
- The exe inside hashes to the same SHA-256 as the release exe
  above.
- No settings.json inside the package.

## Open items

1. GitHub push of n3-deck-support + universal-deck-support is
   blocked on the Git Credential Manager prompt (see the packet
   in your_files). Local commits are complete.
2. Partner Center submission is staged, not submitted — it
   needs Vaughn's sign-in (packet in your_files).
