# Releasing PTZ Deck Lite (per Vaughn, 2026-12-04)

Vaughn's rule, set during the Kingdom Hall session on 2026-12-04:

- Every build gets a **version number** (semver: bump patch for fixes,
  minor for features). The version goes in the zip name and is shown in
  the app (tray tooltip / editor header) when practical.
- What changed goes in **release notes** — a `RELEASE-NOTES.md` in this
  repo, newest version on top, one short plain-language section per
  version. Do NOT name zips after the fix (no more `-jwfix`, `-buttonfix`,
  `-features` suffixes).
- Zip name pattern: `PTZ-Deck-Lite-v<MAJOR.MINOR.PATCH>-<YYYY-MM-DD>.zip`,
  exe only at the zip root (never ship settings.json — the user's
  existing settings on their PC must survive an upgrade).
- Applies from the next build after 2026-12-04. The Dec 4 builds
  (visca-ip, buttonfix, features, log, jwfix, jwfix2) predate the rule
  and stay as they are — Vaughn said not to redo them.

## Microsoft Store package

From an x64 Visual Studio Developer PowerShell with Go, the C++ build tools, and the Windows SDK installed, run the following from the repository root. Substitute the identity name, publisher and publisher display name assigned in Partner Center.

```powershell
.\packaging\windows\build.ps1 -IdentityName 'YourPackageIdentity' -Publisher 'CN=YourPublisherId' -PublisherDisplayName 'Your Publisher' -Version 3.1.0.0
```

Use this script for Store submissions. It includes the startup helper and declares the initially disabled Windows sign-in task. The script writes an unsigned x64 MSIX in `build`. For a release, supply the appropriate four-part version ending in zero.

On the first interactive launch, the app asks separately about continuing in the tray after the window closes and launching at Windows sign-in. Choosing Cancel defers that question until the next interactive launch. Windows Startup Apps and the app's Start on login setting control the sign-in task. With background operation enabled, the sign-in launch opens in the tray. With background operation declined, it opens the window.
