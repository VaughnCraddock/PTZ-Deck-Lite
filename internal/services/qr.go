package services

import (
	"fmt"
	"net"
	"net/http"
	"net/url"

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
	subs := localSubnets()
	// Ask the OS which interface carries the default route. UDP connect
	// selects a local address without transmitting a packet.
	if conn, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		preferred := conn.LocalAddr().(*net.UDPAddr).IP.String()
		conn.Close()
		for i, sub := range subs {
			if sub.Address == preferred {
				subs[0], subs[i] = subs[i], subs[0]
				break
			}
		}
	}
	return lanURLFromSubnets(subs, port)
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
	var target string
	if origin := r.URL.Query().Get("origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			http.Error(w, "Expected an HTTP or HTTPS server address", http.StatusBadRequest)
			return
		}
		target = u.Scheme + "://" + u.Host + "/"
	} else {
		target = lanURL()
	}
	if target == "" {
		http.Error(w, "No network address detected on this PC, so there is nothing to put in a QR code", http.StatusNotFound)
		return
	}
	png, err := qrcode.Encode(target, qrcode.Medium, 256)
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
