// preview.go — the preview gateway (v2.0.0).
// Browsers cannot play RTSP, and camera credentials must never reach
// the page. So this app fetches the camera's preview feed itself —
// using streamUsername/streamPassword when set, else the camera
// login — and serves it onward:
//
//	HTTP snapshot URL  -> /api/preview/snapshot.jpg (one JPEG, proxied)
//	HTTP MJPEG URL     -> /api/preview/stream (authenticated passthrough)
//	RTSP URL           -> /api/preview/stream (RTSP client -> H.264 ->
//	                      fragmented MP4, played by the page via MSE)
//
// Credentials and credentialed URLs are NEVER logged or returned:
// anything shown uses stripUserinfo().
package services

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/api"
	"ptzdecklite/internal/models"
)

// ---------- URL / credential helpers ----------

// previewKind classifies the configured preview URL.
func previewKind(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "rtsp", "rtsps":
		return "rtsp"
	case "http", "https":
		return "http"
	}
	return ""
}

// streamCreds resolves the credentials for the STREAM: the dedicated
// stream login when set, else the camera control login.
func streamCreds(cam models.Camera) (user, pass string) {
	if cam.StreamUsername != "" {
		return cam.StreamUsername, cam.StreamPassword
	}
	return cam.Username, cam.Password
}

// previewStatusObj is the /api/preview status payload. It contains no
// credentials and no credentialed URL.
func previewStatusObj() map[string]any {
	stateMu.Lock()
	cam := settings.Camera
	stateMu.Unlock()
	if cam.USBPreview {
		return map[string]any{"configured": cam.Device != "", "kind": "usb", "device": cam.Device, "url": "", "gateway": "USB camera on the controller PC"}
	}
	raw := strings.TrimSpace(cam.PreviewURL)
	kind := previewKind(raw)
	st := previewGW.state()
	out := map[string]any{
		"configured": raw != "",
		"kind":       kind,
		"url":        api.StripUserinfo(raw),
		"gateway":    st,
	}
	if raw == "" {
		out["gateway"] = "not configured — set a Preview stream URL in Settings"
	}
	return out
}

// ---------- gateway state ----------

var previewGW = &previewGateway{}

type previewGateway struct {
	mu     sync.Mutex
	status string
}

func (g *previewGateway) set(s string) {
	g.mu.Lock()
	g.status = s
	g.mu.Unlock()
}
func (g *previewGateway) state() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.status == "" {
		return "idle"
	}
	return g.status
}

// ---------- HTTP digest auth (for snapshot/MJPEG feeds) ----------

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// httpDigestAuth answers a WWW-Authenticate: Digest challenge.
func httpDigestAuth(user, pass, method, uri, challenge string) string {
	get := func(k string) string {
		for _, part := range strings.Split(challenge, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, k+"=") {
				v := strings.TrimPrefix(part, k+"=")
				return strings.Trim(v, `"`)
			}
		}
		return ""
	}
	realm, nonce, qop := get("realm"), get("nonce"), get("qop")
	ha1 := md5hex(user + ":" + realm + ":" + pass)
	ha2 := md5hex(method + ":" + uri)
	cnonceB := make([]byte, 8)
	_, _ = rand.Read(cnonceB)
	cnonce := hex.EncodeToString(cnonceB)
	var resp string
	if qop == "auth" {
		resp = md5hex(ha1 + ":" + nonce + ":00000001:" + cnonce + ":auth:" + ha2)
	} else {
		resp = md5hex(ha1 + ":" + nonce + ":" + ha2)
	}
	h := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`, user, realm, nonce, uri, resp)
	if qop == "auth" {
		h += `, qop=auth, nc=00000001, cnonce="` + cnonce + `"`
	}
	if op := get("opaque"); op != "" {
		h += `, opaque="` + op + `"`
	}
	return h
}

// fetchPreviewHTTP GETs the camera's HTTP preview URL applying the
// stream credentials server-side (Basic first, Digest on challenge).
func fetchPreviewHTTP(ctx context.Context, cam models.Camera, rawURL string) (*http.Response, error) {
	user, pass := streamCreds(cam)
	client := &http.Client{Timeout: 10 * time.Second}
	do := func(auth string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
		if err != nil {
			return nil, err
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		} else if user != "" {
			req.SetBasicAuth(user, pass)
		}
		return client.Do(req)
	}
	resp, err := do("")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == 401 && user != "" {
		ch := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		if strings.HasPrefix(strings.ToLower(ch), "digest") {
			u, _ := url.Parse(rawURL)
			uri := u.RequestURI()
			return do(httpDigestAuth(user, pass, "GET", uri, strings.TrimSpace(ch[len("Digest"):])))
		}
		// Retry once with explicit Basic (some cams ignore the first).
		return do("Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
	}
	return resp, nil
}

// ---------- handlers ----------

func (controller) PreviewSnapshot(w http.ResponseWriter, r *http.Request) {
	stateMu.Lock()
	cam := settings.Camera
	stateMu.Unlock()
	if cam.USBPreview {
		serveUSBPreview(w, r, cam.Device, false)
		return
	}
	raw := strings.TrimSpace(cam.PreviewURL)
	switch previewKind(raw) {
	case "http":
		resp, err := fetchPreviewHTTP(r.Context(), cam, raw)
		if err != nil {
			previewGW.set("snapshot failed: " + err.Error())
			api.WriteJSON(w, 502, map[string]any{"ok": false, "error": "snapshot fetch failed"})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			previewGW.set(fmt.Sprintf("snapshot HTTP %d", resp.StatusCode))
			api.WriteJSON(w, 502, map[string]any{"ok": false, "error": fmt.Sprintf("camera snapshot answered HTTP %d", resp.StatusCode)})
			return
		}
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "image/jpeg"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-store")
		previewGW.set("snapshot ok")
		_, _ = io.Copy(w, io.LimitReader(resp.Body, 8<<20))
	case "rtsp":
		// One JPEG cannot be produced from an H.264 RTSP stream
		// without a decoder; the MSE stream below is the RTSP path.
		api.WriteJSON(w, 501, map[string]any{"ok": false, "error": "snapshot is not available for RTSP previews — use /api/preview/stream"})
	default:
		api.WriteJSON(w, 404, map[string]any{"ok": false, "error": "no preview URL configured"})
	}
}

func (controller) PreviewStream(w http.ResponseWriter, r *http.Request) {
	stateMu.Lock()
	cam := settings.Camera
	stateMu.Unlock()
	if cam.USBPreview {
		serveUSBPreview(w, r, cam.Device, true)
		return
	}
	raw := strings.TrimSpace(cam.PreviewURL)
	switch previewKind(raw) {
	case "http":
		resp, err := fetchPreviewHTTP(r.Context(), cam, raw)
		if err != nil {
			previewGW.set("stream failed: " + err.Error())
			api.WriteJSON(w, 502, map[string]any{"ok": false, "error": "preview stream fetch failed"})
			return
		}
		defer resp.Body.Close()
		if ct := resp.Header.Get("Content-Type"); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("Cache-Control", "no-store")
		previewGW.set("streaming (http proxy)")
		fl, _ := w.(http.Flusher)
		buf := make([]byte, 32*1024)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				if fl != nil {
					fl.Flush()
				}
			}
			if err != nil {
				return
			}
		}
	case "rtsp":
		if err := serveRTSPPreview(w, r, cam, raw); err != nil {
			previewGW.set("rtsp stream stopped: " + err.Error())
		}
	default:
		api.WriteJSON(w, 404, map[string]any{"ok": false, "error": "no preview URL configured"})
	}
}

// ---------- RTSP client ----------

type rtspClient struct {
	conn   net.Conn
	br     *bufio.Reader
	cseq   int
	sessID string
	url    string
	user   string
	pass   string
	realm  string
	nonce  string
}

func (c *rtspClient) request(method, uri string, headers map[string]string) (int, map[string]string, []byte, error) {
	c.cseq++
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: PTZDeckLite\r\n", method, uri, c.cseq)
	if c.sessID != "" && method != "OPTIONS" && method != "DESCRIBE" {
		fmt.Fprintf(&b, "Session: %s\r\n", c.sessID)
	}
	if c.nonce != "" && c.user != "" {
		fmt.Fprintf(&b, "Authorization: %s\r\n", c.digest(method, uri))
	}
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %s\r\n", k, headers[k])
	}
	b.WriteString("\r\n")
	if _, err := c.conn.Write([]byte(b.String())); err != nil {
		return 0, nil, nil, err
	}
	return c.readResponse()
}

func (c *rtspClient) digest(method, uri string) string {
	ha1 := md5hex(c.user + ":" + c.realm + ":" + c.pass)
	ha2 := md5hex(method + ":" + uri)
	resp := md5hex(ha1 + ":" + c.nonce + ":" + ha2)
	return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`, c.user, c.realm, c.nonce, uri, resp)
}

func (c *rtspClient) readResponse() (int, map[string]string, []byte, error) {
	statusLine, err := c.br.ReadString('\n')
	if err != nil {
		return 0, nil, nil, err
	}
	parts := strings.Fields(statusLine)
	if len(parts) < 2 {
		return 0, nil, nil, fmt.Errorf("bad RTSP status line")
	}
	code, _ := strconv.Atoi(parts[1])
	hdr := map[string]string{}
	for {
		line, err := c.br.ReadString('\n')
		if err != nil {
			return code, hdr, nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if i := strings.Index(line, ":"); i > 0 {
			hdr[strings.ToLower(strings.TrimSpace(line[:i]))] = strings.TrimSpace(line[i+1:])
		}
	}
	var body []byte
	if cl, ok := hdr["content-length"]; ok {
		n, _ := strconv.Atoi(cl)
		// Finding 5: never trust Content-Length — a hostile or broken
		// camera could name gigabytes and OOM the app. RTSP responses
		// here are status lines + SDP; 1 MB is generous.
		if n > maxRTSPResponseBytes {
			return code, hdr, nil, fmt.Errorf("RTSP response Content-Length %d exceeds the %d-byte cap", n, maxRTSPResponseBytes)
		}
		if n > 0 {
			body = make([]byte, n)
			if _, err := io.ReadFull(c.br, body); err != nil {
				return code, hdr, body, err
			}
		}
	}
	return code, hdr, body, nil
}

func (c *rtspClient) authFromChallenge(hdr map[string]string) {
	ch := hdr["www-authenticate"]
	if !strings.HasPrefix(strings.ToLower(ch), "digest") {
		return
	}
	ch = strings.TrimSpace(ch[len("Digest"):])
	get := func(k string) string {
		for _, part := range strings.Split(ch, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, k+"=") {
				return strings.Trim(strings.TrimPrefix(part, k+"="), `"`)
			}
		}
		return ""
	}
	c.realm, c.nonce = get("realm"), get("nonce")
}

// parseSDP extracts the H.264 video track control URL and the
// sprop-parameter-sets (SPS/PPS) from an SDP body.
func parseSDP(sdp string) (control string, sps, pps []byte) {
	mediaControl := ""
	inVideo := false
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "m=video"):
			inVideo = true
		case strings.HasPrefix(line, "m="):
			inVideo = false
		case strings.HasPrefix(line, "a=control:"):
			v := strings.TrimPrefix(line, "a=control:")
			if inVideo {
				control = v
			} else if mediaControl == "" {
				mediaControl = v
			}
		case strings.Contains(line, "sprop-parameter-sets="):
			i := strings.Index(line, "sprop-parameter-sets=")
			v := strings.TrimSpace(line[i+len("sprop-parameter-sets="):])
			sets := strings.Split(v, ",")
			if len(sets) >= 1 {
				sps, _ = base64.StdEncoding.DecodeString(strings.TrimSpace(sets[0]))
			}
			if len(sets) >= 2 {
				pps, _ = base64.StdEncoding.DecodeString(strings.TrimSpace(sets[1]))
			}
		}
	}
	if control == "" {
		control = mediaControl
	}
	return control, sps, pps
}

// resolveRTSPURL joins a possibly-relative track control URL.
func resolveRTSPURL(base, control string) string {
	if control == "" || control == "*" {
		return base
	}
	if strings.HasPrefix(control, "rtsp://") || strings.HasPrefix(control, "rtsps://") {
		return control
	}
	if strings.HasSuffix(base, "/") {
		return base + control
	}
	return base + "/" + control
}

// ---------- H.264 RTP depacketizer ----------

// Finding 5 caps: a malformed/hostile stream must not grow memory
// without bound. A single H.264 access unit is far under 4 MB in
// practice, and an RTSP control response (status + SDP) is far
// under 1 MB.
const (
	maxFUBytes           = 4 << 20
	maxRTSPResponseBytes = 1 << 20
)

type h264Depacketizer struct {
	fuBuf []byte
}

// feed consumes one RTP payload and returns any complete NAL units.
func (d *h264Depacketizer) feed(payload []byte) [][]byte {
	if len(payload) == 0 {
		return nil
	}
	nalType := payload[0] & 0x1F
	switch {
	case nalType >= 1 && nalType <= 23:
		return [][]byte{append([]byte{}, payload...)}
	case nalType == 24: // STAP-A: [hdr][size][nal][size][nal]...
		var out [][]byte
		p := payload[1:]
		for len(p) >= 2 {
			n := int(binary.BigEndian.Uint16(p))
			p = p[2:]
			if n <= 0 || n > len(p) {
				break
			}
			out = append(out, append([]byte{}, p[:n]...))
			p = p[n:]
		}
		return out
	case nalType == 28: // FU-A fragmentation
		if len(payload) < 2 {
			return nil
		}
		fuHeader := payload[1]
		start := fuHeader&0x80 != 0
		end := fuHeader&0x40 != 0
		if start {
			d.fuBuf = []byte{(payload[0] & 0xE0) | (fuHeader & 0x1F)}
		}
		if d.fuBuf == nil {
			return nil
		}
		d.fuBuf = append(d.fuBuf, payload[2:]...)
		// Finding 5: if no end fragment ever arrives, an endless run
		// of fragments would grow fuBuf forever. Drop the whole run
		// once it passes the cap; the next start fragment begins a
		// fresh NAL.
		if len(d.fuBuf) > maxFUBytes {
			d.fuBuf = nil
			return nil
		}
		if end {
			nal := d.fuBuf
			d.fuBuf = nil
			return [][]byte{nal}
		}
	}
	return nil
}

// parseRTP splits an interleaved RTP packet into header info + payload.
func parseRTP(pkt []byte) (payload []byte, marker bool, pts uint32, ok bool) {
	if len(pkt) < 12 || pkt[0]>>6 != 2 {
		return nil, false, 0, false
	}
	cc := int(pkt[0] & 0x0F)
	ext := pkt[0]&0x10 != 0
	marker = pkt[1]&0x80 != 0
	pts = binary.BigEndian.Uint32(pkt[4:])
	off := 12 + cc*4
	if ext {
		if len(pkt) < off+4 {
			return nil, false, 0, false
		}
		extLen := int(binary.BigEndian.Uint16(pkt[off+2:])) * 4
		off += 4 + extLen
	}
	if off > len(pkt) {
		return nil, false, 0, false
	}
	// Strip padding if present.
	end := len(pkt)
	if pkt[0]&0x20 != 0 && end > off {
		end -= int(pkt[end-1])
		if end < off {
			return nil, false, 0, false
		}
	}
	return pkt[off:end], marker, pts, true
}

// ---------- fragmented MP4 muxer ----------

func box(typ string, payload ...[]byte) []byte {
	size := 8
	for _, p := range payload {
		size += len(p)
	}
	out := make([]byte, 0, size)
	var sz [4]byte
	binary.BigEndian.PutUint32(sz[:], uint32(size))
	out = append(out, sz[:]...)
	out = append(out, typ...)
	for _, p := range payload {
		out = append(out, p...)
	}
	return out
}

func fullBox(typ string, version byte, flags uint32, payload ...[]byte) []byte {
	head := []byte{version, byte(flags >> 16), byte(flags >> 8), byte(flags)}
	return box(typ, append([][]byte{head}, payload...)...)
}

func u32(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
func u64(v uint64) []byte { b := make([]byte, 8); binary.BigEndian.PutUint64(b, v); return b }
func u16(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }

// avcC builds the AVCDecoderConfigurationRecord from SPS/PPS.
func avcC(sps, pps []byte) []byte {
	if len(sps) < 4 {
		sps = []byte{0x67, 0x64, 0x00, 0x28}
	}
	out := []byte{1, sps[1], sps[2], sps[3], 0xFF}
	out = append(out, 0xE1)
	out = append(out, u16(uint16(len(sps)))...)
	out = append(out, sps...)
	out = append(out, 1)
	out = append(out, u16(uint16(len(pps)))...)
	out = append(out, pps...)
	return out
}

// spsDimensions parses width/height out of an H.264 SPS. Returns
// 1920x1080 when anything looks off — the player only uses these for
// the avc1 display size.
func spsDimensions(sps []byte) (int, int) {
	defer func() { _ = recover() }()
	if len(sps) < 2 {
		return 1920, 1080
	}
	// Strip emulation-prevention bytes, skip the NAL header.
	rbsp := []byte{}
	for i := 1; i < len(sps); i++ {
		if i >= 2 && sps[i] == 3 && sps[i-1] == 0 && sps[i-2] == 0 {
			continue
		}
		rbsp = append(rbsp, sps[i])
	}
	br := &bitReader{b: rbsp}
	br.u(8) // profile
	br.u(8) // constraints+reserved
	br.u(8) // level
	br.ue() // seq_parameter_set_id
	profile := 0
	if len(sps) > 1 {
		profile = int(sps[1])
	}
	if profile == 100 || profile == 110 || profile == 122 || profile == 244 || profile == 44 || profile == 83 || profile == 86 || profile == 118 || profile == 128 || profile == 138 || profile == 139 || profile == 134 {
		chroma := br.ue()
		if chroma == 3 {
			br.u(1)
		}
		br.ue()           // bit_depth_luma-8
		br.ue()           // bit_depth_chroma-8
		br.u(1)           // qpprime
		if br.u(1) == 1 { // seq_scaling_matrix_present
			n := 8
			if chroma != 3 {
				n = 8
			} else {
				n = 12
			}
			for i := 0; i < n; i++ {
				if br.u(1) == 1 {
					skipScalingList(br, 16)
				}
			}
		}
	}
	br.ue() // log2_max_frame_num-4
	pocType := br.ue()
	if pocType == 0 {
		br.ue()
	} else if pocType == 1 {
		br.u(1)
		br.se()
		br.se()
		cyc := br.ue()
		for i := 0; i < cyc; i++ {
			br.se()
		}
	}
	br.ue() // max_num_ref_frames
	br.u(1) // gaps
	wMbs := br.ue() + 1
	hMap := br.ue() + 1
	frameMbsOnly := br.u(1)
	if frameMbsOnly == 0 {
		br.u(1)
	}
	br.u(1) // direct_8x8
	cropL, cropR, cropT, cropB := 0, 0, 0, 0
	if br.u(1) == 1 { // frame_cropping
		cropL, cropR, cropT, cropB = br.ue(), br.ue(), br.ue(), br.ue()
	}
	w := wMbs*16 - (cropL+cropR)*2
	h := hMap * 16 * (2 - int(frameMbsOnly))
	h -= (cropT + cropB) * 2 * (2 - int(frameMbsOnly))
	if w <= 0 || h <= 0 || w > 7680 || h > 4320 {
		return 1920, 1080
	}
	return w, h
}

func skipScalingList(br *bitReader, size int) {
	last, next := 8, 8
	for i := 0; i < size; i++ {
		if next != 0 {
			d := br.se()
			next = (last + d + 256) % 256
		}
		if next != 0 {
			last = next
		}
	}
}

type bitReader struct {
	b   []byte
	pos int
}

func (r *bitReader) u(n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		byteIdx := r.pos / 8
		if byteIdx >= len(r.b) {
			r.pos++
			continue
		}
		bit := (r.b[byteIdx] >> (7 - uint(r.pos%8))) & 1
		v = v<<1 | uint32(bit)
		r.pos++
	}
	return v
}

func (r *bitReader) ue() int {
	zeros := 0
	for {
		if r.u(1) == 1 || zeros > 31 {
			break
		}
		zeros++
	}
	if zeros == 0 {
		return 0
	}
	return int((1<<zeros)-1) + int(r.u(zeros))
}

func (r *bitReader) se() int {
	v := r.ue()
	if v%2 == 0 {
		return -v / 2
	}
	return (v + 1) / 2
}

// fmp4InitSegment builds ftyp + moov for the given SPS/PPS.
func fmp4InitSegment(sps, pps []byte) []byte {
	w, h := spsDimensions(sps)
	ftyp := box("ftyp", []byte("isom"), u32(0x200), []byte("isom"), []byte("iso6"), []byte("avc1"), []byte("mp41"))
	mvhd := fullBox("mvhd", 0, 0,
		u32(0), u32(0), u32(90000), u32(0), u32(0x10000), u16(0x100), u16(0),
		u32(0), u32(0),
		[]byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x40, 0, 0, 0},
		u32(0), u32(0), u32(0), u32(0), u32(0), u32(0),
		u32(2))
	avcc := box("avcC", avcC(sps, pps))
	avc1 := box("avc1",
		make([]byte, 6), u16(1), // reserved + data ref idx
		u16(0), u16(0), // pre-defined
		u32(0), u32(0), u32(0), // reserved
		u16(uint16(w)), u16(uint16(h)),
		u32(0x480000), u32(0x480000), // resolutions
		u32(0), u16(1), // reserved + frame count
		make([]byte, 32), // compressor name
		u16(0x18), []byte{0xFF, 0xFF},
		avcc)
	stsd := fullBox("stsd", 0, 0, u32(1), avc1)
	stts := fullBox("stts", 0, 0, u32(0))
	stsc := fullBox("stsc", 0, 0, u32(0))
	stsz := fullBox("stsz", 0, 0, u32(0), u32(0))
	stco := fullBox("stco", 0, 0, u32(0))
	stbl := box("stbl", stsd, stts, stsc, stsz, stco)
	mdhd := fullBox("mdhd", 0, 0, u32(0), u32(0), u32(90000), u32(0), u16(0x55c4), u16(0))
	hdlr := fullBox("hdlr", 0, 0, u32(0), []byte("vide"), u32(0), u32(0), u32(0), []byte("VideoHandler\x00"))
	vmhd := fullBox("vmhd", 0, 1, u16(0), u16(0), u16(0), u16(0))
	dref := fullBox("dref", 0, 0, u32(1), fullBox("url ", 0, 1))
	dinf := box("dinf", dref)
	minf := box("minf", vmhd, dinf, stbl)
	mdia := box("mdia", mdhd, hdlr, minf)
	tkhd := fullBox("tkhd", 0, 3,
		u32(0), u32(0), u32(1), u32(0), u32(0),
		u32(0), u32(0),
		u16(0), u16(0), u16(0), u16(0),
		[]byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x40, 0, 0, 0},
		u32(uint32(w<<16)), u32(uint32(h<<16)))
	trak := box("trak", tkhd, mdia)
	mvex := box("mvex", fullBox("trex", 0, 0, u32(1), u32(1), u32(0), u32(0), u32(0)))
	moov := box("moov", mvhd, trak, mvex)
	return append(ftyp, moov...)
}

// fmp4MediaSegment builds one moof+mdat for a single access unit
// (a slice of length-prefixed NAL units), keyed by decode timestamp.
func fmp4MediaSegment(seq uint32, decodeTime uint64, au []byte, keyframe bool) []byte {
	mfhd := fullBox("mfhd", 0, 0, u32(seq))
	// tfhd flags 0x020000 = default-base-is-moof (sample data located
	// relative to this moof, via trun's data-offset).
	tfhd2 := fullBox("tfhd", 0, 0x020000, u32(1))
	tfdt := fullBox("tfdt", 1, 0, u64(decodeTime))
	sampleFlags := uint32(0x01010000) // non-keyframe, not depended on
	if keyframe {
		sampleFlags = 0x02000000
	}
	trunPayload := u32(1)                                      // sample count
	trunPayload = append(trunPayload, u32(uint32(len(au)))...) // sample size
	trun := fullBox("trun", 0, 0x000101, u32(0) /*data-offset placeholder*/, trunPayload, u32(sampleFlags))
	traf := box("traf", tfhd2, tfdt, trun)
	moof := box("moof", mfhd, traf)
	// Patch trun data-offset: offset from start of moof to mdat data.
	dataOffset := len(moof) + 8
	// trun sits inside moof; find its fullbox data-offset field: it is
	// the 4 bytes right after trun's size/type/version-flags + count.
	// Easier: rebuild trun with the real offset now that moof size is
	// known (sizes don't change).
	trun2 := fullBox("trun", 0, 0x000101, u32(uint32(dataOffset)), trunPayload, u32(sampleFlags))
	traf2 := box("traf", tfhd2, tfdt, trun2)
	moof = box("moof", mfhd, traf2)
	mdat := box("mdat", au)
	return append(moof, mdat...)
}

// accessUnitToAVCC converts Annex-B or raw NAL units to the
// length-prefixed (AVCC) sample format fMP4 expects, and reports
// whether the AU contains an IDR (keyframe).
func accessUnitToAVCC(nals [][]byte) ([]byte, bool) {
	var out []byte
	key := false
	for _, nal := range nals {
		if len(nal) == 0 {
			continue
		}
		if nal[0]&0x1F == 5 {
			key = true
		}
		out = append(out, u32(uint32(len(nal)))...)
		out = append(out, nal...)
	}
	return out, key
}

// ---------- RTSP -> fMP4 serving ----------

func serveRTSPPreview(w http.ResponseWriter, r *http.Request, cam models.Camera, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "bad preview URL"})
		return err
	}
	user, pass := streamCreds(cam)
	if u.User != nil {
		// A credentialed URL pasted by hand: use it server-side only.
		if user == "" {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		u.User = nil
		rawURL = u.String()
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":554"
	}
	conn, err := net.DialTimeout("tcp", host, 4*time.Second)
	if err != nil {
		api.WriteJSON(w, 502, map[string]any{"ok": false, "error": "cannot reach the camera stream"})
		return err
	}
	defer conn.Close()
	cl := &rtspClient{conn: conn, br: bufio.NewReader(conn), url: rawURL, user: user, pass: pass}
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	code, hdr, _, err := cl.request("OPTIONS", rawURL, nil)
	if err == nil && code == 401 {
		cl.authFromChallenge(hdr)
		code, hdr, _, err = cl.request("OPTIONS", rawURL, nil)
	}
	if err != nil {
		api.WriteJSON(w, 502, map[string]any{"ok": false, "error": "RTSP OPTIONS failed"})
		return err
	}
	code, hdr, sdpBody, err := cl.request("DESCRIBE", rawURL, map[string]string{"Accept": "application/sdp"})
	if err == nil && code == 401 {
		cl.authFromChallenge(hdr)
		code, hdr, sdpBody, err = cl.request("DESCRIBE", rawURL, map[string]string{"Accept": "application/sdp"})
	}
	if err != nil || code != 200 {
		api.WriteJSON(w, 502, map[string]any{"ok": false, "error": fmt.Sprintf("RTSP DESCRIBE failed (code %d)", code)})
		return fmt.Errorf("describe code %d", code)
	}
	control, sps, pps := parseSDP(string(sdpBody))
	trackURL := resolveRTSPURL(rawURL, control)
	code, hdr, _, err = cl.request("SETUP", trackURL, map[string]string{"Transport": "RTP/AVP/TCP;unicast;interleaved=0-1"})
	if err != nil || code != 200 {
		api.WriteJSON(w, 502, map[string]any{"ok": false, "error": fmt.Sprintf("RTSP SETUP failed (code %d)", code)})
		return fmt.Errorf("setup code %d", code)
	}
	if s := hdr["session"]; s != "" {
		cl.sessID = strings.Split(s, ";")[0]
	}
	code, _, _, err = cl.request("PLAY", rawURL, nil)
	if err != nil || code != 200 {
		api.WriteJSON(w, 502, map[string]any{"ok": false, "error": fmt.Sprintf("RTSP PLAY failed (code %d)", code)})
		return fmt.Errorf("play code %d", code)
	}
	_ = conn.SetDeadline(time.Time{}) // stream until the client goes away
	go func() {                       // teardown when the browser disconnects
		<-r.Context().Done()
		conn.Close()
	}()

	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	previewGW.set("streaming (rtsp -> mp4)")

	dep := &h264Depacketizer{}
	var curNals [][]byte
	var curPTS uint32
	haveAU := false
	seq := uint32(0)
	var baseTime uint64
	firstPTS := true
	flushAU := func() error {
		if !haveAU || len(curNals) == 0 {
			return nil
		}
		// SPS/PPS ride along in-band on many cameras; extract them so
		// the init segment can be (re)built before the first keyframe.
		au, key := accessUnitToAVCC(curNals)
		if seq == 0 {
			// Find SPS/PPS for the init segment: prefer SDP, else AU.
			isps, ipps := sps, pps
			for _, nal := range curNals {
				switch nal[0] & 0x1F {
				case 7:
					isps = nal
				case 8:
					ipps = nal
				}
			}
			if _, err := w.Write(fmp4InitSegment(isps, ipps)); err != nil {
				return err
			}
			if fl != nil {
				fl.Flush()
			}
			baseTime = uint64(curPTS) * 90 / 90 // RTP clock is 90kHz; timescale 90000 -> 1:1
			_ = baseTime
			firstPTS = false
		}
		dt := uint64(curPTS)
		seq++
		if _, err := w.Write(fmp4MediaSegment(seq, dt, au, key)); err != nil {
			return err
		}
		if fl != nil {
			fl.Flush()
		}
		curNals = nil
		haveAU = false
		return nil
	}
	_ = firstPTS

	hdrBuf := make([]byte, 4)
	for {
		// Interleaved frame header: '$', channel, length(2).
		if _, err := io.ReadFull(cl.br, hdrBuf); err != nil {
			return err
		}
		if hdrBuf[0] != '$' {
			// Could be an RTSP response (e.g. to a keepalive) — resync
			// by scanning for the next '$'.
			continue
		}
		length := int(binary.BigEndian.Uint16(hdrBuf[2:]))
		pkt := make([]byte, length)
		if _, err := io.ReadFull(cl.br, pkt); err != nil {
			return err
		}
		if hdrBuf[1] != 0 {
			continue // RTCP channel
		}
		payload, marker, pts, ok := parseRTP(pkt)
		if !ok {
			continue
		}
		nals := dep.feed(payload)
		for _, nal := range nals {
			t := nal[0] & 0x1F
			if t == 7 || t == 8 {
				if t == 7 {
					sps = nal
				} else {
					pps = nal
				}
				if seq == 0 {
					continue // init segment carries them
				}
			}
			if !haveAU {
				haveAU = true
				curPTS = pts
			}
			curNals = append(curNals, nal)
		}
		if marker && haveAU {
			if err := flushAU(); err != nil {
				return err
			}
		}
	}
}
