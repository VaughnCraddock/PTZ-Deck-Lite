// onvif.go — the ONVIF driver (v2.0.0): a small pure-Go ONVIF client
// built only on the standard library (net/http + encoding/xml), so the
// no-CGo single-exe build survives. ONVIF is SOAP/XML over HTTP.
//
// Camera.Port is the ONVIF port for this type (default 80; the hall's
// ADKIDO uses 2000) — the same "Port" field every network type uses.
//
// Preset quirk: ONVIF presets are named TOKENS, not numbers. The
// driver fetches the camera's preset list and maps button preset N to
// the Nth preset (stable sorted order), exactly as the design doc
// requires; the Settings view shows that list via /api/onvif/presets.
package services

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

// ---------- velocity scaling (unit-tested) ----------

// onvifMoveVelocity maps a button move speed (VISCA-style 1..24) onto
// ONVIF's -1..1 ContinuousMove velocity scale.
func onvifMoveVelocity(speed int) float64 {
	if speed < 0 {
		speed = 0
	}
	if speed > 24 {
		speed = 24
	}
	return float64(speed) / 24.0
}

// onvifZoomVelocity maps a button zoom/focus speed (0..7) onto -1..1.
func onvifZoomVelocity(speed int) float64 {
	if speed < 0 {
		speed = 0
	}
	if speed > 7 {
		speed = 7
	}
	return float64(speed) / 7.0
}

// ---------- preset token mapping (unit-tested) ----------

type onvifPreset struct {
	Token string `json:"token"`
	Name  string `json:"name"`
}

// sortOnvifPresets returns the presets in a stable order (by token,
// then name) — the order button preset numbers map onto.
func sortOnvifPresets(in []onvifPreset) []onvifPreset {
	out := append([]onvifPreset{}, in...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Token != out[j].Token {
			return out[i].Token < out[j].Token
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// onvifPresetToken maps a 1-based app preset number to the Nth preset
// token. Out-of-range numbers clamp to the nearest real preset; an
// empty list yields "".
func onvifPresetToken(presets []onvifPreset, n int) string {
	sorted := sortOnvifPresets(presets)
	if len(sorted) == 0 {
		return ""
	}
	if n < 1 {
		n = 1
	}
	if n > len(sorted) {
		n = len(sorted)
	}
	return sorted[n-1].Token
}

// ---------- SOAP client ----------

type onvifClient struct {
	base     string // http://ip:port
	username string
	password string
	http     *http.Client

	mu           sync.Mutex
	profileToken string
	presets      []onvifPreset
	presetsAt    time.Time
	deviceInfo   map[string]string
	mediaPath    string
	ptzPath      string
}

func newOnvifClient(cam models.Camera) *onvifClient {
	port := cam.Port
	if port == 0 {
		port = 80
	}
	return &onvifClient{
		base:     fmt.Sprintf("http://%s:%d", cam.IP, port),
		username: cam.Username,
		password: cam.Password,
		http:     &http.Client{Timeout: 4 * time.Second},
	}
}

// wsseHeader builds a WS-Security UsernameToken header with a
// PasswordDigest: Base64(SHA1(nonce + created + password)).
func wsseHeader(username, password string) string {
	if username == "" {
		return ""
	}
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	created := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	h := sha1.New()
	h.Write(nonce)
	h.Write([]byte(created))
	h.Write([]byte(password))
	digest := base64.StdEncoding.EncodeToString(h.Sum(nil))
	return fmt.Sprintf(`<wsse:Security xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"><wsse:UsernameToken><wsse:Username>%s</wsse:Username><wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">%s</wsse:Password><wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">%s</wsse:Nonce><wsu:Created>%s</wsu:Created></wsse:UsernameToken></wsse:Security>`,
		xmlEscape(username), digest, base64.StdEncoding.EncodeToString(nonce), created)
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (c *onvifClient) soap(path, bodyXML string) ([]byte, error) {
	envelope := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tptz="http://www.onvif.org/ver20/ptz/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">` +
		`<s:Header>` + wsseHeader(c.username, c.password) + `</s:Header>` +
		`<s:Body>` + bodyXML + `</s:Body></s:Envelope>`
	req, err := http.NewRequest("POST", c.base+path, bytes.NewReader([]byte(envelope)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == 401 && c.username != "" {
		// Some cameras want plain HTTP Digest/Basic instead of WSSE.
		req2, err2 := http.NewRequest("POST", c.base+path, bytes.NewReader([]byte(envelope)))
		if err2 != nil {
			return nil, fmt.Errorf("ONVIF HTTP %d", resp.StatusCode)
		}
		req2.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
		req2.SetBasicAuth(c.username, c.password)
		resp2, err2 := c.http.Do(req2)
		if err2 != nil {
			return nil, err2
		}
		defer resp2.Body.Close()
		raw, _ = io.ReadAll(io.LimitReader(resp2.Body, 1<<20))
		if resp2.StatusCode >= 400 {
			return nil, fmt.Errorf("ONVIF HTTP %d", resp2.StatusCode)
		}
		return raw, nil
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("ONVIF HTTP %d: %s", resp.StatusCode, soapFaultText(raw))
	}
	if fault := soapFaultText(raw); fault != "" && bytes.Contains(raw, []byte("Fault")) {
		return nil, fmt.Errorf("ONVIF fault: %s", fault)
	}
	return raw, nil
}

func soapFaultText(raw []byte) string {
	var v struct {
		Body struct {
			Fault struct {
				Reason struct {
					Text string `xml:"Text"`
				} `xml:"Reason"`
			} `xml:"Fault"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &v); err != nil {
		return ""
	}
	return strings.TrimSpace(v.Body.Fault.Reason.Text)
}

// tryPaths calls soap on each candidate service path until one works,
// remembering the winner for later calls of the same service kind.
func (c *onvifClient) call(kind string, paths []string, body string) ([]byte, error) {
	c.mu.Lock()
	known := ""
	if kind == "media" {
		known = c.mediaPath
	} else if kind == "ptz" {
		known = c.ptzPath
	}
	c.mu.Unlock()
	if known != "" {
		return c.soap(known, body)
	}
	var lastErr error
	for _, p := range paths {
		raw, err := c.soap(p, body)
		if err == nil {
			c.mu.Lock()
			if kind == "media" {
				c.mediaPath = p
			} else if kind == "ptz" {
				c.ptzPath = p
			}
			c.mu.Unlock()
			return raw, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

var (
	onvifDevicePaths = []string{"/onvif/device_service"}
	onvifMediaPaths  = []string{"/onvif/media_service", "/onvif/media", "/onvif/device_service"}
	onvifPTZPaths    = []string{"/onvif/ptz_service", "/onvif/ptz", "/onvif/device_service"}
)

// ---------- ONVIF operations ----------

func (c *onvifClient) getDeviceInformation() (map[string]string, error) {
	raw, err := c.soap("/onvif/device_service", `<tds:GetDeviceInformation/>`)
	if err != nil {
		return nil, err
	}
	var v struct {
		Body struct {
			Resp struct {
				Manufacturer    string `xml:"Manufacturer"`
				Model           string `xml:"Model"`
				FirmwareVersion string `xml:"FirmwareVersion"`
				SerialNumber    string `xml:"SerialNumber"`
				HardwareID      string `xml:"HardwareId"`
			} `xml:"GetDeviceInformationResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	r := v.Body.Resp
	return map[string]string{
		"manufacturer": r.Manufacturer, "model": r.Model,
		"firmware": r.FirmwareVersion, "serial": r.SerialNumber, "hardwareId": r.HardwareID,
	}, nil
}

func (c *onvifClient) getProfiles() (string, error) {
	c.mu.Lock()
	if c.profileToken != "" {
		tok := c.profileToken
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()
	raw, err := c.call("media", onvifMediaPaths, `<trt:GetProfiles/>`)
	if err != nil {
		return "", err
	}
	var v struct {
		Body struct {
			Resp struct {
				Profiles []struct {
					Token string `xml:"token,attr"`
				} `xml:"Profiles"`
			} `xml:"GetProfilesResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	if len(v.Body.Resp.Profiles) == 0 {
		return "", fmt.Errorf("camera returned no ONVIF profiles")
	}
	tok := v.Body.Resp.Profiles[0].Token
	c.mu.Lock()
	c.profileToken = tok
	c.mu.Unlock()
	return tok, nil
}

func (c *onvifClient) getPresets() ([]onvifPreset, error) {
	c.mu.Lock()
	if len(c.presets) > 0 && time.Since(c.presetsAt) < 30*time.Second {
		p := c.presets
		c.mu.Unlock()
		return p, nil
	}
	c.mu.Unlock()
	tok, err := c.getProfiles()
	if err != nil {
		return nil, err
	}
	raw, err := c.call("ptz", onvifPTZPaths, fmt.Sprintf(`<tptz:GetPresets><tptz:ProfileToken>%s</tptz:ProfileToken></tptz:GetPresets>`, xmlEscape(tok)))
	if err != nil {
		return nil, err
	}
	var v struct {
		Body struct {
			Resp struct {
				Presets []struct {
					Token string `xml:"token,attr"`
					Name  string `xml:"Name"`
				} `xml:"Preset"`
			} `xml:"GetPresetsResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	var out []onvifPreset
	for _, p := range v.Body.Resp.Presets {
		out = append(out, onvifPreset{Token: p.Token, Name: p.Name})
	}
	out = sortOnvifPresets(out)
	c.mu.Lock()
	c.presets, c.presetsAt = out, time.Now()
	c.mu.Unlock()
	return out, nil
}

func (c *onvifClient) gotoPreset(token string) error {
	prof, err := c.getProfiles()
	if err != nil {
		return err
	}
	_, err = c.call("ptz", onvifPTZPaths, fmt.Sprintf(`<tptz:GotoPreset><tptz:ProfileToken>%s</tptz:ProfileToken><tptz:PresetToken>%s</tptz:PresetToken></tptz:GotoPreset>`, xmlEscape(prof), xmlEscape(token)))
	return err
}

func (c *onvifClient) setPreset(name string) (string, error) {
	prof, err := c.getProfiles()
	if err != nil {
		return "", err
	}
	raw, err := c.call("ptz", onvifPTZPaths, fmt.Sprintf(`<tptz:SetPreset><tptz:ProfileToken>%s</tptz:ProfileToken><tptz:PresetName>%s</tptz:PresetName></tptz:SetPreset>`, xmlEscape(prof), xmlEscape(name)))
	if err != nil {
		return "", err
	}
	var v struct {
		Body struct {
			Resp struct {
				Token string `xml:"PresetToken"`
			} `xml:"SetPresetResponse"`
		} `xml:"Body"`
	}
	_ = xml.Unmarshal(raw, &v)
	c.mu.Lock()
	c.presets, c.presetsAt = nil, time.Time{}
	c.mu.Unlock()
	return v.Body.Resp.Token, nil
}

func (c *onvifClient) gotoHome() error {
	prof, err := c.getProfiles()
	if err != nil {
		return err
	}
	_, err = c.call("ptz", onvifPTZPaths, fmt.Sprintf(`<tptz:GotoHomePosition><tptz:ProfileToken>%s</tptz:ProfileToken></tptz:GotoHomePosition>`, xmlEscape(prof)))
	return err
}

func fnum(v float64) string { return fmt.Sprintf("%.3f", v) }

func (c *onvifClient) continuousMove(pan, tilt, zoom float64) error {
	prof, err := c.getProfiles()
	if err != nil {
		return err
	}
	vel := fmt.Sprintf(`<tt:PanTilt x="%s" y="%s"/><tt:Zoom x="%s"/>`, fnum(pan), fnum(tilt), fnum(zoom))
	_, err = c.call("ptz", onvifPTZPaths, fmt.Sprintf(`<tptz:ContinuousMove><tptz:ProfileToken>%s</tptz:ProfileToken><tptz:Velocity>%s</tptz:Velocity></tptz:ContinuousMove>`, xmlEscape(prof), vel))
	return err
}

func (c *onvifClient) stop() error {
	prof, err := c.getProfiles()
	if err != nil {
		return err
	}
	_, err = c.call("ptz", onvifPTZPaths, fmt.Sprintf(`<tptz:Stop><tptz:ProfileToken>%s</tptz:ProfileToken><tptz:PanTilt>true</tptz:PanTilt><tptz:Zoom>true</tptz:Zoom></tptz:Stop>`, xmlEscape(prof)))
	return err
}

// test performs the real startup/status exchange: device information
// plus profiles. "Connected" means the camera actually answered.
func (c *onvifClient) test() (map[string]string, error) {
	info, err := c.getDeviceInformation()
	if err != nil {
		return nil, err
	}
	if _, err := c.getProfiles(); err != nil {
		return info, err
	}
	return info, nil
}

// ---------- driver ----------

type onvifDriver struct{}

// client cache: one client per camera address so profile/preset
// lookups are not repeated on every press.
var onvifClients = struct {
	sync.Mutex
	m map[string]*onvifClient
}{m: map[string]*onvifClient{}}

// onvifCacheKey identifies a cached client. Finding 4: the key
// includes a SHA-256 hash of the password (never the password
// itself, and the hash is never logged), so changing the password
// in Settings yields a NEW client instead of silently reusing the
// one built with the old password until restart.
func onvifCacheKey(cam models.Camera) string {
	port := cam.Port
	if port == 0 {
		port = 80
	}
	sum := sha256.Sum256([]byte(cam.Password))
	return fmt.Sprintf("%s:%d|%s|%s", cam.IP, port, cam.Username, hex.EncodeToString(sum[:]))
}

func onvifFor(cam models.Camera) *onvifClient {
	key := onvifCacheKey(cam)
	onvifClients.Lock()
	defer onvifClients.Unlock()
	if cl, ok := onvifClients.m[key]; ok {
		return cl
	}
	cl := newOnvifClient(cam)
	onvifClients.m[key] = cl
	return cl
}

func (onvifDriver) status(cam models.Camera) (bool, string) {
	if strings.TrimSpace(cam.IP) == "" {
		return false, "Set the camera IP for the ONVIF camera."
	}
	port := cam.Port
	if port == 0 {
		port = 80
	}
	return true, fmt.Sprintf("ONVIF at %s:%d (verified by the connection test)", cam.IP, port)
}

func (onvifDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	if a == nil || a.Type == "" || a.Type == "none" {
		return ActionResult{OK: true, Skipped: true}
	}
	if strings.TrimSpace(cam.IP) == "" {
		return ActionResult{OK: false, Error: "No camera IP set for the ONVIF camera."}
	}
	cl := onvifFor(cam)
	t := a.Type
	if phase == "up" {
		if models.IsMomentaryAction(t) {
			if err := cl.stop(); err != nil {
				return ActionResult{OK: false, Error: "ONVIF stop: " + err.Error(), Query: "ONVIF Stop"}
			}
			return ActionResult{OK: true, Query: "ONVIF Stop"}
		}
		return ActionResult{OK: true, Skipped: true}
	}
	switch {
	case t == "preset-recall":
		presets, err := cl.getPresets()
		if err != nil {
			return ActionResult{OK: false, Error: "ONVIF preset list: " + err.Error()}
		}
		token := onvifPresetToken(presets, a.PresetOr(1))
		if token == "" {
			return ActionResult{OK: false, Error: "This camera has no ONVIF presets stored yet — save one first."}
		}
		if err := cl.gotoPreset(token); err != nil {
			return ActionResult{OK: false, Error: "ONVIF GotoPreset: " + err.Error(), Query: "ONVIF GotoPreset " + token}
		}
		return ActionResult{OK: true, Query: fmt.Sprintf("ONVIF GotoPreset %s (button preset %d)", token, a.PresetOr(1))}
	case t == "preset-save":
		name := fmt.Sprintf("Preset %d", a.PresetOr(1))
		token, err := cl.setPreset(name)
		if err != nil {
			return ActionResult{OK: false, Error: "ONVIF SetPreset: " + err.Error()}
		}
		return ActionResult{OK: true, Query: fmt.Sprintf("ONVIF SetPreset %q -> %s", name, token)}
	case t == "home":
		if err := cl.gotoHome(); err != nil {
			return ActionResult{OK: false, Error: "ONVIF GotoHomePosition: " + err.Error(), Query: "ONVIF GotoHomePosition"}
		}
		return ActionResult{OK: true, Query: "ONVIF GotoHomePosition"}
	case strings.HasPrefix(t, "move-"):
		panV := onvifMoveVelocity(a.PanOr(10))
		tiltV := onvifMoveVelocity(a.TiltOr(10))
		var px, py float64
		if strings.Contains(t, "left") {
			px = -panV
		} else if strings.Contains(t, "right") {
			px = panV
		}
		if strings.Contains(t, "up") {
			py = tiltV
		} else if strings.Contains(t, "down") {
			py = -tiltV
		}
		if err := cl.continuousMove(px, py, 0); err != nil {
			return ActionResult{OK: false, Error: "ONVIF ContinuousMove: " + err.Error(), Query: "ONVIF ContinuousMove"}
		}
		return ActionResult{OK: true, Query: fmt.Sprintf("ONVIF ContinuousMove pan=%.2f tilt=%.2f", px, py)}
	case strings.HasPrefix(t, "zoom-"):
		zv := onvifZoomVelocity(a.SpeedOr(5))
		if t == "zoom-out" {
			zv = -zv
		}
		if err := cl.continuousMove(0, 0, zv); err != nil {
			return ActionResult{OK: false, Error: "ONVIF ContinuousMove (zoom): " + err.Error(), Query: "ONVIF ContinuousMove zoom"}
		}
		return ActionResult{OK: true, Query: fmt.Sprintf("ONVIF ContinuousMove zoom=%.2f", zv)}
	case strings.HasPrefix(t, "focus-"):
		return ActionResult{OK: true, Skipped: true, Query: "ONVIF focus is not part of the PTZ service — skipped"}
	}
	return ActionResult{OK: true, Skipped: true}
}
