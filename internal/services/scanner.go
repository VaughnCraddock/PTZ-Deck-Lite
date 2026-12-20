// scanner.go — the "Find cameras" subnet scanner (v2.0.0:
// protocol-aware). Each candidate host in the /24 is probed for:
//
//	HTTP web UI on port 80 (title / Server banner + camera web link)
//	VISCA over IP — UDP inquiry on 52381 AND the port in the current
//	  camera settings when different (e.g. the ADKIDO's 3001)
//	ONVIF — WS-Discovery Probe (UDP 3702, multicast-style unicast)
//	  plus a direct device query on ports 2000 and 80
//	RTSP — OPTIONS/DESCRIBE on 554 for /live/av0, /live/av1 and root
//
// A host is listed when ANY protocol answers. Results carry the
// protocols found, the camera name/model when known, and the stream
// URLs found, so the page can offer a one-click "Use this camera".
// Go idea: 64 worker goroutines pull addresses from a channel — the
// classic fan-out pattern; per-probe timeouts are short so a /24
// still finishes in seconds.
package services

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

type subnetInfo struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	Subnet    string `json:"subnet"`
	CIDR      string `json:"cidr"`
}

func localSubnets() []subnetInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []subnetInfo{}
	}
	seen := map[string]bool{}
	var out []subnetInfo
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}
			parts := strings.Split(ip4.String(), ".")
			base := strings.Join(parts[:3], ".")
			if seen[base] {
				continue
			}
			seen[base] = true
			out = append(out, subnetInfo{Interface: ifc.Name, Address: ip4.String(), Subnet: base, CIDR: base + ".0/24"})
		}
	}
	if out == nil {
		out = []subnetInfo{}
	}
	return out
}

var titleRe = regexp.MustCompile(`(?i)<title[^>]*>([^<]{1,80})</title>`)

type scanResult struct {
	IP              string `json:"ip"`
	Responds        bool   `json:"responds"`
	Status          int    `json:"status"`
	Server          string `json:"server"`
	Title           string `json:"title"`
	LikelyPtzOptics bool   `json:"likelyPtzOptics"`
	Kind            string `json:"kind"`
	Ms              int64  `json:"ms"`
	// v2.0.0 protocol-aware fields:
	Protocols  []string `json:"protocols"`
	CameraName string   `json:"cameraName,omitempty"`
	Model      string   `json:"model,omitempty"`
	StreamURLs []string `json:"streamUrls"`
	ViscaPort  int      `json:"viscaPort,omitempty"`
	OnvifPort  int      `json:"onvifPort,omitempty"`
	WebURL     string   `json:"webUrl,omitempty"`
	// v2.1.0: ATEM switcher finding (atem.go). SwitcherName is the
	// product name the ATEM reported about itself ("ATEM Mini").
	Atem         bool   `json:"atem,omitempty"`
	SwitcherName string `json:"switcherName,omitempty"`
}

// scanIdentify is indirected for tests (fake camera).
var scanIdentify = func(ip string) *scanResult {
	started := time.Now()
	client := &http.Client{Timeout: 900 * time.Millisecond}
	resp, err := client.Get("http://" + ip + "/")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20001))
	body := string(raw)
	hay := strings.ToLower(resp.Header.Get("Server") + "\n" + resp.Header.Get("Www-Authenticate") + "\n" + body)
	isPtz := strings.Contains(hay, "ptzoptics") || strings.Contains(hay, "ptz optics")
	title := ""
	if m := titleRe.FindStringSubmatch(body); m != nil {
		title = strings.TrimSpace(m[1])
	}
	kind := "Web device"
	if isPtz {
		kind = "PTZOptics camera (likely)"
	}
	return &scanResult{
		IP: ip, Responds: true, Status: resp.StatusCode,
		Server: resp.Header.Get("Server"), Title: title,
		LikelyPtzOptics: isPtz, Kind: kind, Ms: time.Since(started).Milliseconds(),
	}
}

// ---------- individual protocol probes (each cheap, short timeout) ----------

// viscaPortsToProbe: the standard 52381 plus the port in the current
// settings when it differs (the settings global may be unset in tests).
func viscaPortsToProbe() []int {
	ports := []int{52381}
	func() {
		defer func() { _ = recover() }()
		if settings != nil && settings.Camera.Port != 0 && settings.Camera.Port != 52381 && settings.Camera.Port != 80 {
			ports = append(ports, settings.Camera.Port)
		}
	}()
	return ports
}

// probeViscaIP sends a read-only VISCA power inquiry; any reply means
// a VISCA-over-IP device is listening on that port.
func probeViscaIP(ip string, port int) bool {
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP(ip), Port: port})
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := conn.Write(viscaInquiryPacket(1)); err != nil {
		return false
	}
	buf := make([]byte, 64)
	_, err = conn.Read(buf)
	return err == nil
}

const wsDiscoveryProbe = `<?xml version="1.0" encoding="UTF-8"?><e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope" xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:dn="http://www.onvif.org/ver10/network/wsdl"><e:Header><w:MessageID>uuid:ptzdecklite-scan</w:MessageID><w:To>urn:schemas-xmlsoap-org:ws:2005:04:discovery</w:To><w:Action>http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</w:Action></e:Header><e:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></e:Body></e:Envelope>`

// probeOnvifDiscovery sends a WS-Discovery Probe directly to the host
// (unicast probes are part of the spec) and parses any ProbeMatch for
// a device name in its scopes.
func probeOnvifDiscovery(ip string) (found bool, name string) {
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP(ip), Port: 3702})
	if err != nil {
		return false, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(350 * time.Millisecond))
	if _, err := conn.Write([]byte(wsDiscoveryProbe)); err != nil {
		return false, ""
	}
	buf := make([]byte, 8192)
	n, err := conn.Read(buf)
	if err != nil || n == 0 {
		return false, ""
	}
	body := string(buf[:n])
	if !strings.Contains(body, "ProbeMatch") && !strings.Contains(strings.ToLower(body), "onvif") {
		return false, ""
	}
	// Scopes carry name/hardware entries like onvif://.../name/<Name>.
	if i := strings.Index(body, "name/"); i >= 0 {
		rest := body[i+5:]
		end := strings.IndexAny(rest, " <\"")
		if end > 0 {
			name = strings.ReplaceAll(rest[:end], "%20", " ")
		}
	}
	return true, name
}

// probeOnvifPort does a direct ONVIF GetDeviceInformation on a port.
// A SOAP answer — or even a 401 auth challenge — proves ONVIF lives
// there. Returns (present, model).
func probeOnvifPort(ip string, port int) (bool, string) {
	dialer := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := dialer.Dial("tcp", net.JoinHostPort(ip, fmt.Sprint(port)))
	if err != nil {
		return false, ""
	}
	conn.Close()
	cl := newOnvifClient(models.Camera{IP: ip, Port: port})
	cl.http.Timeout = 1200 * time.Millisecond
	info, err := cl.getDeviceInformation()
	if err == nil {
		m := strings.TrimSpace(info["manufacturer"] + " " + info["model"])
		return true, m
	}
	if strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "403") {
		return true, ""
	}
	return false, ""
}

// probeRTSP tries OPTIONS then DESCRIBE on the known stream paths.
// Returns the stream URLs that answered.
func probeRTSP(ip string) []string {
	dialer := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := dialer.Dial("tcp", ip+":554")
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(1200 * time.Millisecond))
	br := bufio.NewReader(conn)
	send := func(method, path string, cseq int) int {
		uri := fmt.Sprintf("rtsp://%s:554%s", ip, path)
		fmt.Fprintf(conn, "%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: PTZDeckLite-Scan\r\nAccept: application/sdp\r\n\r\n", method, uri, cseq)
		statusLine, err := br.ReadString('\n')
		if err != nil {
			return 0
		}
		code := 0
		fmt.Sscanf(statusLine, "RTSP/1.0 %d", &code)
		// Drain headers (+body if DESCRIBE gave one).
		cl := 0
		for {
			line, err := br.ReadString('\n')
			if err != nil || strings.TrimSpace(line) == "" {
				break
			}
			if i := strings.Index(strings.ToLower(line), "content-length:"); i >= 0 {
				fmt.Sscanf(line[i+15:], "%d", &cl)
			}
		}
		if cl > 0 {
			_, _ = io.CopyN(io.Discard, br, int64(cl))
		}
		return code
	}
	if send("OPTIONS", "/", 1) == 0 {
		return nil
	}
	var out []string
	cseq := 2
	for _, p := range []string{"/live/av0", "/live/av1", "/"} {
		if code := send("DESCRIBE", p, cseq); code == 200 || code == 401 {
			out = append(out, fmt.Sprintf("rtsp://%s:554%s", ip, p))
		}
		cseq++
	}
	return out
}

// probeAtem sends the ATEM connection hello over UDP 9910; a real
// ATEM completes the handshake and reports its product name in the
// state dump that follows. Read-only: a hello cannot switch
// anything. (v2.1.0 — the switcher counterpart of the camera probes.)
func probeAtem(ip string) (found bool, name string) {
	st, err := atemProbeState(fmt.Sprintf("%s:%d", ip, atemDefaultPort), 700*time.Millisecond)
	if err != nil {
		return false, ""
	}
	return true, st.ProductName
}

// ---------- result assembly (unit-tested) ----------

type probeFindings struct {
	http       *scanResult
	viscaPort  int
	onvif      bool
	onvifPort  int
	onvifName  string
	onvifModel string
	rtspURLs   []string
	atem       bool
	atemName   string
}

// assembleScanResult merges per-protocol findings into one result
// row, or nil when nothing at all answered.
func assembleScanResult(ip string, f probeFindings, started time.Time) *scanResult {
	var protocols []string
	if f.http != nil {
		protocols = append(protocols, "http")
	}
	if f.viscaPort > 0 {
		protocols = append(protocols, "visca-ip")
	}
	if f.onvif {
		protocols = append(protocols, "onvif")
	}
	if len(f.rtspURLs) > 0 {
		protocols = append(protocols, "rtsp")
	}
	if f.atem {
		protocols = append(protocols, "atem")
	}
	if len(protocols) == 0 {
		return nil
	}
	r := &scanResult{IP: ip, Responds: true, Protocols: protocols, Ms: time.Since(started).Milliseconds()}
	if f.http != nil {
		r.Status, r.Server, r.Title = f.http.Status, f.http.Server, f.http.Title
		r.LikelyPtzOptics = f.http.LikelyPtzOptics
		r.WebURL = "http://" + ip + "/"
	}
	r.ViscaPort = f.viscaPort
	if f.onvif {
		r.OnvifPort = f.onvifPort
		r.CameraName = f.onvifName
		r.Model = f.onvifModel
	}
	r.StreamURLs = f.rtspURLs
	if r.StreamURLs == nil {
		r.StreamURLs = []string{}
	}
	r.Atem = f.atem
	r.SwitcherName = f.atemName
	switch {
	case f.atem && f.viscaPort == 0 && !f.onvif && len(f.rtspURLs) == 0 && f.http == nil:
		r.Kind = "ATEM switcher (Blackmagic)"
	case r.LikelyPtzOptics:
		r.Kind = "PTZOptics camera (likely)"
	case f.onvif && f.viscaPort > 0:
		r.Kind = "PTZ camera (ONVIF + VISCA over IP)"
	case f.onvif:
		r.Kind = "ONVIF camera"
	case f.viscaPort > 0:
		r.Kind = "VISCA-over-IP camera"
	case len(f.rtspURLs) > 0:
		r.Kind = "RTSP camera / streamer"
	default:
		r.Kind = "Web device"
	}
	if r.CameraName == "" && r.Title != "" {
		r.CameraName = r.Title
	}
	return r
}

// scanProbe runs every protocol probe against one host. The HTTP
// probe keeps the original rule: a host whose port 80 is open but
// never speaks HTTP is not listed for HTTP alone (proxy artefacts),
// but VISCA/ONVIF/RTSP findings still count on their own.
//
// Finding 10: the probes run CONCURRENTLY (bounded: this fixed set
// of 6 goroutines per host, on top of scanSubnet's 64 host workers).
// Run sequentially they stacked their timeouts and a dead subnet
// took ~21 s; in parallel a host costs only its slowest probe.
var scanProbe = func(ip string) *scanResult {
	started := time.Now()
	var f probeFindings
	var discFound bool
	var discName string
	var portFound bool
	var portPort int
	var portModel string
	var wg sync.WaitGroup
	// Cheap TCP gate for HTTP, as before.
	wg.Add(1)
	go func() {
		defer wg.Done()
		if conn, err := net.DialTimeout("tcp", ip+":80", 300*time.Millisecond); err == nil {
			conn.Close()
			f.http = scanIdentify(ip)
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, p := range viscaPortsToProbe() {
			if probeViscaIP(ip, p) {
				f.viscaPort = p
				break
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		discFound, discName = probeOnvifDiscovery(ip)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, p := range []int{2000, 80} {
			if ok, model := probeOnvifPort(ip, p); ok {
				portFound, portPort = true, p
				if model != "" {
					portModel = model
				}
				break
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		f.rtspURLs = probeRTSP(ip)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		f.atem, f.atemName = probeAtem(ip)
	}()
	wg.Wait()
	// Merge the two ONVIF probes (each wrote only its own locals).
	if discFound {
		f.onvif, f.onvifName = true, discName
	}
	if portFound {
		f.onvif, f.onvifPort = true, portPort
		if portModel != "" {
			f.onvifModel = portModel
		}
	}
	return assembleScanResult(ip, f, started)
}

// scanSubnet probes base.1 … base.254 and returns what answered,
// camera-likely devices first, then by address.
func scanSubnet(base string) []scanResult {
	var mu sync.Mutex
	var results []scanResult
	jobs := make(chan string, 254)
	var wg sync.WaitGroup
	for w := 0; w < 64; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				if r := scanProbe(ip); r != nil {
					mu.Lock()
					results = append(results, *r)
					mu.Unlock()
				}
			}
		}()
	}
	for i := 1; i <= 254; i++ {
		jobs <- fmt.Sprintf("%s.%d", base, i)
	}
	close(jobs)
	wg.Wait()
	sort.Slice(results, func(i, j int) bool {
		if results[i].LikelyPtzOptics != results[j].LikelyPtzOptics {
			return results[i].LikelyPtzOptics
		}
		return ipLess(results[i].IP, results[j].IP)
	})
	if results == nil {
		results = []scanResult{}
	}
	return results
}

func ipLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 4 && i < len(pa) && i < len(pb); i++ {
		var na, nb int
		fmt.Sscanf(pa[i], "%d", &na)
		fmt.Sscanf(pb[i], "%d", &nb)
		if na != nb {
			return na < nb
		}
	}
	return a < b
}
