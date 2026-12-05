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
