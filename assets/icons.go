// pwa.go — the app icon set, embedded so the exe serves its own
// favicon and the page is installable (Add to Home Screen) with no
// extra files — the 2-file rule still holds. Icon artwork: concept 3,
// the camera lens with four-way arrows (Vaughn, 2026-12-05).
package assets

import _ "embed"

//go:embed icons/favicon.ico
var FaviconICO []byte

//go:embed icons/icon-192.png
var Icon192PNG []byte

//go:embed icons/icon-512.png
var Icon512PNG []byte

//go:embed icons/icon-32.png
var Icon32PNG []byte
