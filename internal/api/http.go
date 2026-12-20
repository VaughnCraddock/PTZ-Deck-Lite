package api

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ---------- cross-site request guard (Finding 2) ----------
// A web page open on the AV PC (or any LAN device) can fire a
// cross-origin "simple request" POST (text/plain, no preflight) at
// this server and flip settings — the browser will happily send it
// even though it cannot read the response. So every POST /api/* is
// guarded: when an Origin header is present it must name exactly
// this server's own host (host:port as sent in Host); Origin "null"
// is rejected outright. Requests with no Origin (curl, same-origin
// non-browser clients) are allowed. JSON POST endpoints must also
// carry Content-Type: application/json — a cross-site simple request
// cannot set that header without a preflight, which the Origin
// check then governs. (Checked /api/upload's handler: it takes a
// JSON body like every other POST here, so no endpoint is exempt.)

func originMatchesHost(origin, host string) bool {
	if origin == "" || origin == "null" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Host == host
}

func apiGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Baseline security headers on every response (v2.0.0 launch pass).
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/") {
			if origin := r.Header.Get("Origin"); origin != "" && !originMatchesHost(origin, r.Host) {
				WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Cross-origin request rejected"})
				return
			}
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mt != "application/json" {
				WriteJSON(w, http.StatusUnsupportedMediaType, map[string]any{"ok": false, "error": "POST /api/* requires Content-Type: application/json"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// WriteJSON sends a JSON response with its status and content length.
func WriteJSON(w http.ResponseWriter, code int, obj any) {
	body, _ := json.Marshal(obj)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

// ReadBody reads up to the editor upload limit.
func ReadBody(r *http.Request) []byte {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 25*1024*1024))
	return raw
}
