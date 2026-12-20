// qr.go — the Dashboard QR code (v2.2.0).
//
// The Dashboard shows the address a phone or tablet on the same
// network should open. Typing "http://192.168.1.50:8088" on a
// phone keyboard is exactly the kind of friction that stops an AV
// brother mid-meeting, so the Dashboard also shows a QR code for
// the same address (WEB-REMOTE-DESIGN.md asked for this from the
// v2 requirements on): point a camera at it, the page opens.
//
// Two properties matter:
//
//   - The address is computed HERE, from the PC's own network
//     interfaces — not in the browser from location.hostname,
//     which says "localhost" when the page was opened on the PC
//     itself and would send the phone nowhere. The candidates
//     are the scanner's (scanner.go localSubnets), with the
//     address for the URL picked by lanAddressRank — an RFC1918
//     LAN address first, so a virtual adapter's address never
//     sends the phone somewhere it cannot go.
//   - The QR encodes ONLY that URL — no credentials, no tokens,
//     nothing else — and it is generated per request, so an
//     address or port change is reflected the moment the Dashboard
//     refreshes. When network access is switched off there is
//     nothing for another device to open, and the endpoint (and
//     the Dashboard image) simply do not exist.
package services

import (
	"fmt"
	"net"
	"net/http"

	qrcode "github.com/skip2/go-qrcode"
)

// lanAddressRank orders candidate addresses for the LAN URL,
// best first: RFC1918 private addresses (the hall LAN a phone
// can actually join) beat Tailscale/CGNAT (100.64.0.0/10), which
// beat link-local (169.254.0.0/16), which beat anything else.
// localSubnets returns interfaces in OS enumeration order, which
// can put a virtual adapter first — the scanner legitimately
// wants all of them, but the QR/displayed address must be the
// one a phone on the local network can use.
func lanAddressRank(addr string) int {
	ip := net.ParseIP(addr)
	if ip == nil {
		return 4
	}
	if ip.IsPrivate() { // RFC1918: 10/8, 172.16/12, 192.168/16
		return 0
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1]&0xC0 == 64 {
		return 1 // CGNAT 100.64.0.0/10
	}
	if ip.IsLinkLocalUnicast() {
		return 2 // 169.254.0.0/16
	}
	return 3
}

// lanURLFromSubnets builds the app's LAN URL from detected
// subnets: the best-ranked subnet's address (see lanAddressRank;
// ties keep enumeration order) on the given port. Empty when no
// LAN interface was detected — the caller treats that as "no QR".
// Pure, so tests can pin it against fixed interface sets.
func lanURLFromSubnets(subs []subnetInfo, port int) string {
	if port < 1 || port > 65535 {
		return ""
	}
	best := ""
	bestRank := 5
	for _, s := range subs {
		if s.Address == "" {
			continue
		}
		if r := lanAddressRank(s.Address); r < bestRank {
			best, bestRank = s.Address, r
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf("http://%s:%d/", best, port)
}

// lanURL is the address phones/tablets on this network open,
// computed from the live interface list and the configured port.
func lanURL() string {
	stateMu.Lock()
	port := 0
	if settings != nil {
		port = settings.Port
	}
	stateMu.Unlock()
	return lanURLFromSubnets(localSubnets(), port)
}

// handleQRCode serves GET /api/qr.png: a fresh QR PNG of lanURL.
// 404 when network access is off (the code would point at an
// address the server is not listening on for other devices) or
// when no LAN address exists to encode.
func (controller) QRCode(w http.ResponseWriter, r *http.Request) {
	stateMu.Lock()
	allow := settings != nil && settings.AllowNetwork()
	stateMu.Unlock()
	if !allow {
		http.NotFound(w, r)
		return
	}
	url := lanURL()
	if url == "" {
		http.Error(w, "No network address detected on this PC, so there is nothing to put in a QR code", http.StatusNotFound)
		return
	}
	png, err := qrcode.Encode(url, qrcode.Medium, 256)
	if err != nil {
		http.Error(w, "Could not generate the QR code: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// No caching: the whole point is that the code always matches
	// the address and port in force right now.
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}
