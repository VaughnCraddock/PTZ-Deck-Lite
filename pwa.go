// pwa.go — the app icon set, embedded so the exe serves its own
// favicon and the page is installable (Add to Home Screen) with no
// extra files — the 2-file rule still holds. Icon artwork: concept 3,
// the camera lens with four-way arrows (Vaughn, 2026-12-05).
package main

import _ "embed"

//go:embed assets/icons/favicon.ico
var faviconICO []byte

//go:embed assets/icons/icon-192.png
var icon192PNG []byte

//go:embed assets/icons/icon-512.png
var icon512PNG []byte

//go:embed assets/icons/ptz-deck-lite.ico
var appICO []byte

//go:embed assets/icons/icon-32.png
var icon32PNG []byte

const pwaManifest = `{
  "name": "PTZ Deck Lite",
  "short_name": "PTZ Deck",
  "description": "Camera control deck for PTZ cameras",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "background_color": "#101418",
  "theme_color": "#0b3b4d",
  "icons": [
    {"src": "/icon-192.png", "sizes": "192x192", "type": "image/png"},
    {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png"}
  ]
}`
