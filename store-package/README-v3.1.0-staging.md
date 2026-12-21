# PTZ Deck Lite v3.1.0 - Microsoft Store package staging


## v3.4.0 update (2026-12-20)

The staged package was re-based to v3.4.0: Sam Sabin's
v3.3.0 serial work from GitHub main (serial command
dropdowns; camera and microphone-boom controls isolated on
separate ports) combined with the "Check this PC"
dependency check, which had been built as a separate v3.3.0
on the v3.2.0 base and was ported onto Sam's rewritten
serial manager and renumbered. An adversarial review of the
merge surface required one fix (the checker's port
comparisons now use the app's serialPortKey normalization);
all tests pass, including -race on internal/services.
`pkg/AppxManifest.xml` now declares Version 3.4.0.0, and
`pkg/PTZ-Deck-Lite.exe` is the v3.4.0 build: 17,314,304
bytes, SHA-256
4bc099f72f4ca138e6d0920539ea86fc87a639a35bfd03693d22b18ee1ace0e8,
PE subsystem measured 2 (GUI), embedded FileVersion 3.4.0.
`pkg/PTZDeckStartup.exe` is unchanged from v3.2.0 (the
helper did not change). The portable zip
PTZ-Deck-Lite-v3.4.0-2026-12-20.zip is 7,199,919 bytes,
SHA-256 ea52795c50f5f3f486c7bfbc5c13c7abb117ee82f9f7633b5e55015bb4ad587d.
The packed PTZDeckLite_3.4.0.0_x64.msix is 7,436,208 bytes,
SHA-256 2bf7cec22a769665204ed4cefd4cc8b35df3d238fcbe1c3032c84ca7627444ac,
validated: identity and Publisher match STORE-IDENTITY.md,
Version 3.4.0.0, startupTask extension present
(Enabled=false), block map recomputed — 275 blocks, 0
mismatches — both packaged exes measure PE subsystem 2,
and there is no settings.json in the package. Everything
below (the staging history, the finish steps, and the
warning about build.ps1) still applies as written.

## v3.2.0 update (2026-12-20)

The staged package was re-based to v3.2.0 (Sam's 3.1.0 work
plus Vaughn's fine-control set, shipped together as one
release). `pkg/AppxManifest.xml` now declares Version
3.2.0.0, and `pkg/PTZ-Deck-Lite.exe` is the v3.2.0 build:
17,272,832 bytes, SHA-256
aa73e7a90356994439706b31872d86fb5c6f1783767578e64b6b4cf10e748b3f,
PE subsystem measured 2 (GUI), embedded FileVersion 3.2.0.
The blocker below is unchanged: PTZDeckStartup.exe still has
to be compiled on a Windows machine and dropped into `pkg/`
before packing, and the pack output name becomes
PTZDeckLite_3.2.0.0_x64.msix. Everything else in this note
(the 3.1.0 staging history, the finish steps, and the warning
about build.ps1) still applies as written.

Prepared 2026-12-20 from PR #2 head `7f5b2263` (Sam Sabin's
fixes on top of the v3.0.0 tree). NOT packed and NOT submitted.
The package is blocked on one file - see "Blocker" below.

## What is staged here

- `pkg/` - the package folder, ready to pack once the blocker
  clears. It contains:
  - `AppxManifest.xml` - the v3.1.0 manifest from this repo's
    `store-package/` (also at this folder level for reading).
    Identity verified against STORE-IDENTITY.md: Name
    V.Craddock.PTZDeckLite, Publisher
    CN=4EDCF1C9-F1E2-4C45-BFC1-D9A55F5799E1, Version 3.1.0.0,
    DisplayName PTZ Deck Lite, PublisherDisplayName
    V. Craddock. Capabilities unchanged from v3.0.0
    (runFullTrust, privateNetworkClientServer,
    internetClientServer), plus the new windows.startupTask
    extension (TaskId PTZDeckSignIn, Enabled=false) whose
    Executable is PTZDeckStartup.exe.
  - `PTZ-Deck-Lite.exe` - the v3.1.0 desktop exe, cross-compiled
    from Linux per cmd/desktop/BUILD.md: 17,257,984 bytes,
    SHA-256 f83e60c454bc673eea50cb48b91f14f953961a3c1389ed78c01a1b4c6cd9fa41.
    PE subsystem measured 2 (GUI). Embedded FileVersion 3.1.0.
  - `Assets/` - the six Store logos, unchanged from v3.0.0.
- No settings.json in the package, on purpose (same as always).

## Blocker: PTZDeckStartup.exe does not exist yet

The manifest declares the startup task extension with
Executable PTZDeckStartup.exe. That file is a small C++ helper
compiled from `packaging/windows/startup.cpp`. It can only be
built with the Microsoft C++ compiler and the Windows SDK
(C++/WinRT headers, windowsapp.lib). Neither exists on this
Linux VM (no MSVC, no Windows SDK, no MinGW cross toolchain),
so the helper cannot be compiled here, and it was not faked
or stubbed.

A test pack with this VM's makemsix did produce an .msix file
without the helper - makemsix does not check that
manifest-referenced executables exist. That file is not a
valid package: MakeAppx and Windows deployment reject a
package whose manifest references a missing executable, and
Partner Center ingestion checks the same thing. The test file
was deleted so it cannot be mistaken for the real package.

## To finish the package (Windows machine)

On a Windows PC with Visual Studio (MSVC) and the Windows SDK
installed - for example Vaughn's VCCHomeOfficePC:

1. Compile only the helper, using the compile line from
   `packaging/windows/build.ps1`:
   `cl /nologo /std:c++17 /EHsc /MT packaging/windows/startup.cpp /Fo<staging>\startup.obj /Fe<staging>\PTZDeckStartup.exe /link /subsystem:windows windowsapp.lib`
2. Put the resulting PTZDeckStartup.exe in this `pkg/` folder,
   next to PTZ-Deck-Lite.exe.
3. Pack: `makemsix pack -d store-package/pkg -p store-package/PTZDeckLite_3.1.0.0_x64.msix`
   (or MakeAppx pack with the same folder). Then validate the
   package the same way v3.0.0 was validated (block map
   recompute, manifest identity, both exes' PE subsystems,
   no settings.json) before uploading.

Do NOT run packaging/windows/build.ps1 end to end without a
review first: it packs from its own manifest template
(packaging/windows/AppxManifest.xml), which differs from the
Store manifest used for v2.4.0-v3.1.0 - it declares only the
runFullTrust capability (no internetClientServer or
privateNetworkClientServer, which the app needs for the local
network), it has no windows.fullTrustProcess extension, its
minimum Windows version is 10.0.19041.0 instead of
10.0.17763.0, and it generates different asset file names.
Compiling just the helper and packing the staged folder above
keeps the proven v3.0.0 package shape.

## Tests run on this tree (2026-12-20)

- `go test ./...` - internal/services ok (8.6s),
  internal/database ok. cmd/desktop tests cannot build on
  this Linux VM (gtk4 / webkitgtk-6.0 missing - the known
  environment limit); they compile clean for Windows
  (`GOOS=windows go test -c ./cmd/desktop`) and
  `GOOS=windows go vet ./...` is clean.
- Portable zip: ~/workspace/your_files/PTZ-Deck-Lite-v3.1.0-2026-12-20.zip,
  7,180,126 bytes, SHA-256
  6b3d4c6a74e984c9974369297b7b208f2142d026b19ea6968aadf7819a130667 -
  exe only at the root, no settings.json.
