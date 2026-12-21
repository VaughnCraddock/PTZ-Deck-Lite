# Run in an x64 Visual Studio Developer PowerShell with the Windows SDK and Go.
param(
 [Parameter(Mandatory)][string]$IdentityName,
 [Parameter(Mandatory)][string]$Publisher,
 [Parameter(Mandatory)][string]$PublisherDisplayName,
 [version]$Version = '3.5.0.0'
)
$ErrorActionPreference = 'Stop'
if ($Version.Revision -ne 0) { throw 'Use a four-part Store version ending in .0.' }
$root = (Resolve-Path "$PSScriptRoot/../..").Path
$stage = Join-Path $root ("build/store/" + [guid]::NewGuid())
$assets = New-Item -ItemType Directory -Path "$stage/Assets" -Force
Push-Location $root
try {
 if ((go env GOARCH) -ne 'amd64' -or (go env GOOS) -ne 'windows') { throw 'Select Windows amd64 for the Store build.' }
 go build -buildvcs=false -tags production -ldflags '-s -w -H windowsgui' -o "$stage/PTZ-Deck-Lite.exe" ./cmd/desktop
 if ($LASTEXITCODE) { throw 'Desktop build failed.' }
 cl /nologo /std:c++17 /EHsc /MT /D_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS "$PSScriptRoot/startup.cpp" "/Fo$stage/startup.obj" "/Fe$stage/PTZDeckStartup.exe" /link /subsystem:windows windowsapp.lib
 if ($LASTEXITCODE) { throw 'Startup helper build failed.' }
 Remove-Item -LiteralPath "$stage/startup.obj"
 [xml]$manifest = Get-Content -LiteralPath "$PSScriptRoot/AppxManifest.xml" -Raw
 $manifest.Package.Identity.Name = $IdentityName
 $manifest.Package.Identity.Publisher = $Publisher
 $manifest.Package.Identity.Version = $Version.ToString()
 $manifest.Package.Properties.PublisherDisplayName = $PublisherDisplayName
 $manifest.Save("$stage/AppxManifest.xml")
 Add-Type -AssemblyName System.Drawing
 $icon = [Drawing.Image]::FromFile("$root/assets/icons/icon-256.png")
 try {
  foreach ($logo in @{StoreLogo=50; Tile=150; Small=44}.GetEnumerator()) {
   $bitmap = [Drawing.Bitmap]::new($icon, $logo.Value, $logo.Value)
   try { $bitmap.Save("$assets/$($logo.Key).png", [Drawing.Imaging.ImageFormat]::Png) }
   finally { $bitmap.Dispose() }
  }
 } finally { $icon.Dispose() }
 $out = "$root/build/PTZ-Deck-Lite-$Version-x64.msix"
 MakeAppx pack /o /d $stage /p $out
 if ($LASTEXITCODE) { throw 'MSIX packaging failed.' }
 Write-Output $out
} finally { Pop-Location }
