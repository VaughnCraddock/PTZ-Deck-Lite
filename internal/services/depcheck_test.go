// depcheck_test.go — the dependency check (shipped in v3.4.0): every
// serial state, the deck-software conflict detection, the
// camera status passthrough, the endpoint shapes, and the
// hard safety property — a check sends ZERO bytes to the
// serial port, proven against the real serial manager with a
// recording fake port.
package services

import (
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.bug.st/serial"

	"ptzdecklite/internal/models"
)

// fakeDepDeps returns deps in a quiet baseline state (no
// ports, no processes, no camera test); each test overrides
// the pieces it exercises.
func fakeDepDeps() depCheckDeps {
	return depCheckDeps{
		listPorts:        func() []string { return nil },
		portHeldBaud:     func(string) (int, bool) { return 0, false },
		probeOpenPort:    func(string, int) error { return nil },
		scanProcesses:    func() ([]procInfo, error) { return nil, nil },
		processScanWorks: true,
		lastCameraTest:   func() *cameraTestResult { return nil },
		cameraStatus:     func(models.Camera) (bool, string) { return true, "driver status ok" },
	}
}

func settingsWithSerial(dev models.SerialDevice) *models.Settings {
	return &models.Settings{SerialDevice: dev, Camera: models.CameraDefaults()}
}

// TestDependencyCheckEndpointNeverRun asserts the
// never-run shape. It isolates itself from test order by
// clearing the stored report first and restoring it after.
func TestDependencyCheckEndpointNeverRun(t *testing.T) {
	depMu.Lock()
	saved := depLast
	depLast = nil
	depMu.Unlock()
	defer func() {
		depMu.Lock()
		depLast = saved
		depMu.Unlock()
	}()
	rec := httptest.NewRecorder()
	controller{}.DependencyCheck(rec, httptest.NewRequest("GET", "/api/dependency-check", nil))
	if rec.Code != 200 {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	var body struct {
		Ran   bool           `json:"ran"`
		RanAt string         `json:"ranAt"`
		Items []depCheckItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Ran {
		t.Fatal("ran = true before any run has completed")
	}
	if len(body.Items) != 0 {
		t.Fatalf("items = %d, want 0 before any run", len(body.Items))
	}
}

// ---- serial states ----

func TestDepCheckSerialNotConfigured(t *testing.T) {
	it := depCheckSerial(fakeDepDeps(), settingsWithSerial(models.SerialDevice{Name: "Mic Stand"}))
	if it.State != depNotUsed {
		t.Fatalf("state = %q, want %q", it.State, depNotUsed)
	}
	if it.Steps != nil || it.Link != "" {
		t.Error("not-used item must carry no steps or link")
	}
}

func TestDepCheckSerialPortAbsent(t *testing.T) {
	d := fakeDepDeps()
	d.listPorts = func() []string { return []string{"COM1"} }
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	it := depCheckSerial(d, settingsWithSerial(models.SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM3", Baud: 9600}))
	if it.State != depNeedsAttention {
		t.Fatalf("state = %q, want %q", it.State, depNeedsAttention)
	}
	if probed {
		t.Error("an absent port must not be probed")
	}
	if len(it.Steps) == 0 {
		t.Error("absent port must carry the Uno R4 setup steps")
	}
	if it.Link != "https://www.arduino.cc/en/software" {
		t.Errorf("link = %q, want the official Arduino software page", it.Link)
	}
	joined := strings.Join(it.Steps, " ")
	for _, want := range []string{"Arduino UNO R4 Boards", "Device Manager", "9600"} {
		if !strings.Contains(joined, want) {
			t.Errorf("steps are missing %q", want)
		}
	}
}

func TestDepCheckSerialPortBusy(t *testing.T) {
	d := fakeDepDeps()
	d.listPorts = func() []string { return []string{"COM3"} }
	d.probeOpenPort = func(string, int) error { return errors.New("access denied") }
	it := depCheckSerial(d, settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 9600}))
	if it.State != depNeedsAttention {
		t.Fatalf("state = %q, want %q", it.State, depNeedsAttention)
	}
	if len(it.Steps) == 0 || it.Link == "" {
		t.Error("busy port must carry the setup steps and link (a broken driver lands here too)")
	}
	if !strings.Contains(it.Detail, "could not open") {
		t.Errorf("detail should say the port could not open: %q", it.Detail)
	}
}

func TestDepCheckSerialOpens(t *testing.T) {
	d := fakeDepDeps()
	d.listPorts = func() []string { return []string{"COM3"} }
	var probedPath string
	var probedBaud int
	d.probeOpenPort = func(path string, baud int) error { probedPath, probedBaud = path, baud; return nil }
	it := depCheckSerial(d, settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 19200}))
	if it.State != depReady {
		t.Fatalf("state = %q, want %q", it.State, depReady)
	}
	if probedPath != "COM3" || probedBaud != 19200 {
		t.Errorf("probe = %s@%d, want COM3@19200 (the configured baud)", probedPath, probedBaud)
	}
	// Baud 0 in settings means the app-wide default, 9600.
	it = depCheckSerial(d, settingsWithSerial(models.SerialDevice{ComPort: "COM3"}))
	if it.State != depReady || probedBaud != 9600 {
		t.Errorf("baud-0 probe = %d, want 9600", probedBaud)
	}
}

func TestDepCheckSerialAlreadyHeldOpen(t *testing.T) {
	d := fakeDepDeps()
	d.portHeldBaud = func(path string) (int, bool) {
		if path == "COM3" {
			return 9600, true
		}
		return 0, false
	}
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	d.listPorts = func() []string { t.Error("listPorts must not be needed when the app holds the port"); return nil }
	it := depCheckSerial(d, settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 9600}))
	if it.State != depReady {
		t.Fatalf("state = %q, want %q", it.State, depReady)
	}
	if probed {
		t.Error("a port the app already holds open must not be probed again")
	}
}

func TestDepCheckSerialHeldAtOtherBaud(t *testing.T) {
	// The app holds COM3 at 38400 for a VISCA-serial camera;
	// the stand is set to the same port at 9600. The check
	// must NOT open a second handle to the physical port, and
	// must not send the user down the Uno R4 install path —
	// the port is busy by the app's own other device.
	d := fakeDepDeps()
	d.portHeldBaud = func(path string) (int, bool) {
		if path == "COM3" {
			return 38400, true
		}
		return 0, false
	}
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	d.listPorts = func() []string { t.Error("listPorts must not be needed when the app holds the port"); return nil }
	it := depCheckSerial(d, settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 9600}))
	if it.State != depNeedsAttention {
		t.Fatalf("state = %q, want %q", it.State, depNeedsAttention)
	}
	if probed {
		t.Error("a port held at another baud must not be probed")
	}
	if !strings.Contains(it.Detail, "38400") {
		t.Errorf("detail should name the baud the port is held at: %q", it.Detail)
	}
	if len(it.Steps) != 0 {
		t.Error("a port shared with the app's own device must not carry the Uno R4 install steps")
	}
}

func TestDepCheckSerialSharedWithCamera(t *testing.T) {
	// Camera and stand configured on the same port: presence
	// proves nothing about the stand, even before any handle
	// exists. The check must say so and probe nothing.
	d := fakeDepDeps()
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	s := settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 9600})
	s.Camera = models.Camera{Type: "visca-serial", ComPort: "COM3", Baud: 9600}
	it := depCheckSerial(d, s)
	if it.State != depNeedsAttention {
		t.Fatalf("state = %q, want %q", it.State, depNeedsAttention)
	}
	if probed {
		t.Error("a port shared with the camera must not be probed for the stand")
	}
	if !strings.Contains(it.Detail, "both set to COM3") {
		t.Errorf("detail should name the sharing plainly: %q", it.Detail)
	}
}

func TestDepCheckSerialSharedWithCameraDevicePathSpelling(t *testing.T) {
	// Regression (v3.4.0 merge review): the camera's port is
	// spelled as a device path (\\.\COM3) and the stand's as
	// COM3 — the same physical port. The share guard must
	// compare NORMALIZED keys (serialPortKey), like the rest
	// of the app: with a raw string comparison the guard
	// missed, the held-port shortcut below it hit at equal
	// baud, and the stand item reported a false "ready" for a
	// port that belongs to the camera.
	d := fakeDepDeps()
	d.portHeldBaud = func(path string) (int, bool) { return 9600, true }
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	s := settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 9600})
	s.Camera = models.Camera{Type: "visca-serial", ComPort: `\\.\COM3`, Baud: 9600}
	it := depCheckSerial(d, s)
	if it.State != depNeedsAttention {
		t.Fatalf("state = %q (%s), want %q — a camera-shared port proves nothing about the stand", it.State, it.Detail, depNeedsAttention)
	}
	if probed {
		t.Error("a port shared with the camera must not be probed for the stand")
	}
	if !strings.Contains(it.Detail, "both set to COM3") {
		t.Errorf("detail should name the sharing plainly: %q", it.Detail)
	}
}

func TestDepCheckSerialSharedWithCameraLeadingZero(t *testing.T) {
	// Same regression, leading-zero spelling: COM03 is COM3.
	d := fakeDepDeps()
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	s := settingsWithSerial(models.SerialDevice{ComPort: "COM3", Baud: 9600})
	s.Camera = models.Camera{Type: "visca-serial", ComPort: "COM03", Baud: 9600}
	it := depCheckSerial(d, s)
	if it.State != depNeedsAttention {
		t.Fatalf("state = %q (%s), want %q", it.State, it.Detail, depNeedsAttention)
	}
	if probed {
		t.Error("a port shared with the camera must not be probed for the stand")
	}
}

func TestDepCheckSerialDevicePathSpellingProbed(t *testing.T) {
	// The stand's port is spelled \\.\COM9 in Settings; the OS
	// enumerates COM9. The presence check must match the
	// normalized keys and probe — not report a working stand
	// "not found" and send the user to install drivers.
	d := fakeDepDeps()
	d.listPorts = func() []string { return []string{"COM9"} }
	probed := false
	d.probeOpenPort = func(string, int) error { probed = true; return nil }
	it := depCheckSerial(d, settingsWithSerial(models.SerialDevice{ComPort: `\\.\COM9`, Baud: 9600}))
	if it.State != depReady {
		t.Fatalf("state = %q (%s), want %q", it.State, it.Detail, depReady)
	}
	if !probed {
		t.Error("a present port under a device-path spelling must be probed")
	}
}

// ---- deck software ----

func TestDepCheckDeckElgato(t *testing.T) {
	d := fakeDepDeps()
	d.scanProcesses = func() ([]procInfo, error) { return []procInfo{{PID: 10, Name: "StreamDeck.exe"}}, nil }
	it := depCheckDeckSoftware(d)
	if it.State != depNeedsAttention || !strings.Contains(it.Detail, "Elgato Stream Deck software") {
		t.Fatalf("got %q / %q, want needs-attention naming the Elgato software", it.State, it.Detail)
	}
}

func TestDepCheckDeckCompanion(t *testing.T) {
	d := fakeDepDeps()
	d.scanProcesses = func() ([]procInfo, error) { return []procInfo{{PID: 11, Name: "Companion.exe"}}, nil }
	it := depCheckDeckSoftware(d)
	if it.State != depNeedsAttention || !strings.Contains(it.Detail, "Bitfocus Companion") {
		t.Fatalf("got %q / %q, want needs-attention naming Bitfocus Companion", it.State, it.Detail)
	}
}

func TestDepCheckDeckNeither(t *testing.T) {
	d := fakeDepDeps()
	// OBS is warn-tier for the startup gate, but it is NOT a
	// deck rival for this check and must not trip it.
	d.scanProcesses = func() ([]procInfo, error) {
		return []procInfo{{PID: 12, Name: "obs64.exe"}, {PID: 13, Name: "explorer.exe"}}, nil
	}
	it := depCheckDeckSoftware(d)
	if it.State != depReady {
		t.Fatalf("state = %q, want %q (OBS alone must not trip the deck check)", it.State, depReady)
	}
}

func TestDepCheckDeckNotCheckedOffWindows(t *testing.T) {
	d := fakeDepDeps()
	d.processScanWorks = false
	d.scanProcesses = func() ([]procInfo, error) { t.Error("scan must not run where it is unsupported"); return nil, nil }
	it := depCheckDeckSoftware(d)
	if it.State != depReady || !strings.Contains(it.Detail, "Not checked on this platform") {
		t.Fatalf("got %q / %q, want ready with the not-checked detail", it.State, it.Detail)
	}
}

func TestDepCheckDeckScanError(t *testing.T) {
	// Fail open, like the startup conflict gate: a scan error
	// must not cry wolf on every launch — but the item must
	// SAY the check could not run, never a bare silent ready.
	d := fakeDepDeps()
	d.scanProcesses = func() ([]procInfo, error) { return nil, errors.New("snapshot failed") }
	it := depCheckDeckSoftware(d)
	if it.State != depReady || !strings.Contains(it.Detail, "Could not check") {
		t.Fatalf("got %q / %q, want ready with an honest could-not-check detail", it.State, it.Detail)
	}
}

// ---- camera passthrough ----

func TestDepCheckCameraNotConfigured(t *testing.T) {
	it := depCheckCamera(fakeDepDeps(), settingsWithSerial(models.SerialDevice{}))
	if it.State != depNotUsed {
		t.Fatalf("state = %q, want %q", it.State, depNotUsed)
	}
}

func TestDepCheckCameraTestPassthrough(t *testing.T) {
	s := settingsWithSerial(models.SerialDevice{})
	s.Camera.IP = "192.168.1.50" // ptzoptics-http, configured

	d := fakeDepDeps()
	d.lastCameraTest = func() *cameraTestResult {
		return &cameraTestResult{OK: true, Type: "ptzoptics-http", Message: "Camera web server answered"}
	}
	it := depCheckCamera(d, s)
	if it.State != depReady || !strings.Contains(it.Detail, "Camera web server answered") {
		t.Fatalf("OK test: got %q / %q, want ready carrying the test message", it.State, it.Detail)
	}

	d.lastCameraTest = func() *cameraTestResult {
		return &cameraTestResult{OK: false, Type: "ptzoptics-http", Message: "No HTTP answer"}
	}
	it = depCheckCamera(d, s)
	if it.State != depNeedsAttention || !strings.Contains(it.Detail, "No HTTP answer") {
		t.Fatalf("failed test: got %q / %q, want needs-attention carrying the test message", it.State, it.Detail)
	}
}

func TestDepCheckCameraFallsBackToDriverStatus(t *testing.T) {
	s := settingsWithSerial(models.SerialDevice{})
	s.Camera.IP = "192.168.1.50"
	d := fakeDepDeps()
	// A test result for a DIFFERENT type is stale — ignore it.
	d.lastCameraTest = func() *cameraTestResult {
		return &cameraTestResult{OK: false, Type: "visca-ip", Message: "stale result"}
	}
	d.cameraStatus = func(models.Camera) (bool, string) { return false, "Set the camera IP" }
	it := depCheckCamera(d, s)
	if it.State != depNeedsAttention || it.Detail != "Saved-settings status: Set the camera IP" {
		t.Fatalf("got %q / %q, want the driver status line, labelled as the saved-settings status", it.State, it.Detail)
	}
}

// ---- the zero-bytes proof, against the real serial manager ----

// recordingPort is a fake serial.Port that counts every write.
type recordingPort struct {
	writes       int
	bytesWritten int
	closed       bool
	writeErr     error
}

func (p *recordingPort) SetMode(*serial.Mode) error         { return nil }
func (p *recordingPort) Read([]byte) (int, error)           { return 0, nil }
func (p *recordingPort) Drain() error                       { return nil }
func (p *recordingPort) ResetInputBuffer() error            { return nil }
func (p *recordingPort) ResetOutputBuffer() error           { return nil }
func (p *recordingPort) SetDTR(bool) error                  { return nil }
func (p *recordingPort) SetRTS(bool) error                  { return nil }
func (p *recordingPort) SetReadTimeout(time.Duration) error { return nil }
func (p *recordingPort) Break(time.Duration) error          { return nil }
func (p *recordingPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return &serial.ModemStatusBits{}, nil
}
func (p *recordingPort) Write(b []byte) (int, error) {
	p.writes++
	p.bytesWritten += len(b)
	if p.writeErr != nil {
		return 0, p.writeErr
	}
	return len(b), nil
}
func (p *recordingPort) Close() error { p.closed = true; return nil }

func TestDependencyCheckSendsZeroBytes(t *testing.T) {
	fake := &recordingPort{}
	oldOpen := serialManager.open
	serialManager.open = func(path string, baud int) (io.Writer, error) { return fake, nil }
	defer func() { serialManager.open = oldOpen }()
	defer func() { // leave the shared manager as we found it
		serialManager.mu.Lock()
		delete(serialManager.ports, serialPortKey("COM9"))
		serialManager.mu.Unlock()
	}()

	old := settings
	cam := models.CameraDefaults()
	cam.IP = "192.168.1.99" // configured, so the camera item takes the driver-status fallback (no test result below)
	settings = &models.Settings{
		SerialDevice: models.SerialDevice{Name: "Mic Stand (Arduino)", ComPort: "COM9", Baud: 9600},
		Camera:       cam,
	}
	defer func() { settings = old }()
	before, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}

	d := prodDepCheckDeps()
	d.listPorts = func() []string { return []string{"COM9"} }
	d.processScanWorks = false
	d.lastCameraTest = func() *cameraTestResult { return nil }
	rep := runDependencyCheckWith(d)

	if len(rep.Items) != 3 {
		t.Fatalf("report has %d items, want 3", len(rep.Items))
	}
	if rep.Items[0].State != depReady {
		t.Fatalf("serial item = %q (%s), want ready", rep.Items[0].State, rep.Items[0].Detail)
	}
	// The camera item went through the driver-status fallback
	// (no test result exists): it must be labelled as the
	// saved-settings status, and reaching it must not have
	// touched the wire either (the byte count below covers
	// the whole run).
	if rep.Items[2].State != depReady || !strings.HasPrefix(rep.Items[2].Detail, "Saved-settings status:") {
		t.Fatalf("camera item = %q (%s), want ready via the labelled fallback", rep.Items[2].State, rep.Items[2].Detail)
	}
	if fake.writes != 0 || fake.bytesWritten != 0 {
		t.Fatalf("THE CHECK SENT BYTES: %d writes, %d bytes — a check must never move the stand", fake.writes, fake.bytesWritten)
	}
	if !serialManager.heldOpen("COM9", 9600) {
		t.Error("a successful probe should leave the port open in the manager (adopted, not closed)")
	}
	after, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("the check mutated the settings — results are runtime state only")
	}
}

// ---- endpoint shapes ----

func TestDependencyCheckEndpointsRunAndRead(t *testing.T) {
	old := settings
	settings = &models.Settings{
		SerialDevice: models.SerialDevice{}, // not configured
		Camera:       models.CameraDefaults(),
	}
	defer func() { settings = old }()

	// POST runs the checks with the production wiring; with
	// nothing configured the outcome is deterministic on any
	// OS (serial not used, camera not used, deck not checked
	// off Windows / no rivals assumed on Windows CI either —
	// assert the shape, not the deck state).
	rec := httptest.NewRecorder()
	controller{}.DependencyCheckRun(rec, httptest.NewRequest("POST", "/api/dependency-check", nil))
	if rec.Code != 200 {
		t.Fatalf("POST status = %d, want 200", rec.Code)
	}
	var body struct {
		Ran   bool           `json:"ran"`
		RanAt string         `json:"ranAt"`
		Items []depCheckItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Ran || body.RanAt == "" {
		t.Fatalf("POST report: ran=%v ranAt=%q, want a completed run", body.Ran, body.RanAt)
	}
	if len(body.Items) != 3 {
		t.Fatalf("POST items = %d, want 3", len(body.Items))
	}
	wantIDs := []string{"serial", "deck-software", "camera"}
	for i, id := range wantIDs {
		if body.Items[i].ID != id {
			t.Errorf("item %d id = %q, want %q", i, body.Items[i].ID, id)
		}
		switch body.Items[i].State {
		case depReady, depNeedsAttention, depNotUsed:
		default:
			t.Errorf("item %d state = %q, not one of the three states", i, body.Items[i].State)
		}
	}
	if body.Items[0].State != depNotUsed || body.Items[2].State != depNotUsed {
		t.Errorf("unconfigured serial/camera = %q/%q, want both not-used", body.Items[0].State, body.Items[2].State)
	}

	// GET now returns the stored run.
	rec = httptest.NewRecorder()
	controller{}.DependencyCheck(rec, httptest.NewRequest("GET", "/api/dependency-check", nil))
	var got struct {
		Ran   bool           `json:"ran"`
		Items []depCheckItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Ran || len(got.Items) != 3 {
		t.Fatalf("GET after run: ran=%v items=%d, want the stored report", got.Ran, len(got.Items))
	}
}

// ---- adversarial-review regressions ----

func TestSerialWriteEvictsDeadHandle(t *testing.T) {
	// A handle whose Write fails is dead (device unplugged).
	// write() must evict and close it: otherwise every later
	// press fails on the same dead handle until restart, and
	// the dependency check keeps reporting the port as held.
	dead := &recordingPort{writeErr: errors.New("device gone")}
	oldOpen := serialManager.open
	serialManager.open = func(path string, baud int) (io.Writer, error) { return dead, nil }
	defer func() { serialManager.open = oldOpen }()

	if err := serialManager.write("COM7", 9600, []byte("FWD"), false); err == nil {
		t.Fatal("write to a dead port must return its error")
	}
	if serialManager.heldOpen("COM7", 9600) {
		t.Error("a handle whose write failed must be evicted from the cache")
	}
	if !dead.closed {
		t.Error("the dead handle must be closed on eviction")
	}
}

func TestDependencyCheckSettingsSnapshotNoRace(t *testing.T) {
	// Regression for the review's data-race finding: handlers
	// mutate the live settings struct IN PLACE under stateMu
	// (server.go's camera save writes settings.Camera). A
	// check running at the same time must read only its locked
	// snapshot. Meaningful under -race; harmless without it.
	old := settings
	settings = &models.Settings{
		SerialDevice: models.SerialDevice{ComPort: "COM3", Baud: 9600},
		Camera:       models.CameraDefaults(),
	}
	defer func() { settings = old }()
	d := fakeDepDeps()
	d.listPorts = func() []string { return []string{"COM3"} }

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			stateMu.Lock()
			settings.Camera = models.Camera{Type: "ptzoptics-http", IP: "192.168.1.50", Name: "Hall"}
			_ = i
			stateMu.Unlock()
		}
	}()
	for i := 0; i < 50; i++ {
		runDependencyCheckWith(d)
	}
	close(stop)
	<-done
}
