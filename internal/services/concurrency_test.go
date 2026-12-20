package services

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ptzdecklite/internal/models"
)

func receiveWithin[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for concurrent operation")
		var zero T
		return zero
	}
}

// The desktop/web key endpoint can handle a camera while a boom request
// waits for its separate serial adapter to boot.
func TestAppCameraAndBoomOperateDuringSerialBoot(t *testing.T) {
	boot, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	ports := map[string]*recordingSerialPort{
		"COM3": {writes: make(chan string, 8)},
		"COM4": {writes: make(chan string, 8)},
	}
	oldManager, oldSettings, oldHolds := serialManager, settings, webHolds
	serialManager = &serialManagerT{
		open: func(path string, _ int) (io.Writer, error) { return ports[path], nil },
		wait: func(time.Duration) { close(boot); <-release },
	}
	settings = &models.Settings{
		Camera:       models.Camera{Type: "visca-serial", ComPort: "COM4", Baud: 9600},
		SerialDevice: models.SerialDevice{ComPort: "COM3", Baud: 9600},
		Buttons: []*models.Button{
			{Key: 0, Action: &models.Action{Type: "move-up"}},
			{Key: 1, Action: &models.Action{Type: "serial-send", SerialDown: "FWD", SerialUp: "STOP"}},
		},
	}
	webHolds = make(map[int]*webHold)
	var wg sync.WaitGroup
	defer func() {
		releaseOnce.Do(func() { close(release) })
		wg.Wait()
		serialManager, settings, webHolds = oldManager, oldSettings, oldHolds
	}()
	key := func(index int, down bool) <-chan ActionResult {
		result := make(chan ActionResult, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", "/api/key", strings.NewReader(fmt.Sprintf(`{"index":%d,"down":%t}`, index, down)))
			res := httptest.NewRecorder()
			controller{}.Key(res, req)
			var body struct {
				Camera ActionResult `json:"camera"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
				result <- ActionResult{Error: err.Error()}
				return
			}
			result <- body.Camera
		}()
		return result
	}
	boomDown := key(1, true)
	receiveWithin(t, boot)
	for _, down := range []bool{true, false} {
		if r := receiveWithin(t, key(0, down)); !r.OK || r.Skipped {
			t.Fatalf("camera request failed during boom boot: %+v", r)
		}
	}
	releaseOnce.Do(func() { close(release) })
	if r := receiveWithin(t, boomDown); !r.OK {
		t.Fatalf("boom start failed: %+v", r)
	}
	if r := receiveWithin(t, key(1, false)); !r.OK {
		t.Fatalf("boom stop failed: %+v", r)
	}
	if len(ports["COM4"].writes) != 2 || len(ports["COM3"].writes) != 2 {
		t.Fatal("camera and boom did not both receive start and stop")
	}
}

type recordingSerialPort struct{ writes chan string }

func (p *recordingSerialPort) Write(data []byte) (int, error) {
	p.writes <- string(data)
	return len(data), nil
}

// Exercise the real dispatcher, serial manager and physical key queues with
// the boom's boot wait held open. The camera must still move and stop.
func TestDeckCameraAndBoomOperateDuringSerialBoot(t *testing.T) {
	boot, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	ports := map[string]*recordingSerialPort{
		"COM3": {writes: make(chan string, 8)},
		"COM4": {writes: make(chan string, 8)},
	}
	oldManager := serialManager
	serialManager = &serialManagerT{
		open: func(path string, _ int) (io.Writer, error) { return ports[path], nil },
		wait: func(time.Duration) { close(boot); <-release },
	}
	cam := models.Camera{Type: "visca-serial", ComPort: "COM4", Baud: 9600}
	ctx := &actionCtx{serialDevice: models.SerialDevice{ComPort: "COM3", Baud: 9600}}
	boom := &models.Action{Type: "serial-send", SerialDown: "FWD", SerialUp: "STOP"}
	move := &models.Action{Type: "move-up"}
	results := make(chan ActionResult, 8)
	d := &deckT{
		keyIsSerial: func(key int) bool { return key == 1 },
		onKey: func(key int, phase string) {
			a := move
			if key == 1 {
				a = boom
			}
			results <- runCameraAction(cam, a, phase, ctx)
		},
	}
	defer func() {
		releaseOnce.Do(func() { close(release) })
		for _, q := range d.keyQueues {
			if q != nil {
				q.close()
			}
		}
		serialManager = oldManager
	}()

	d.dispatch(1, "down")
	receiveWithin(t, boot)
	d.dispatch(0, "down")
	d.dispatch(0, "up")
	for range 2 {
		if r := receiveWithin(t, results); !r.OK || r.Skipped {
			t.Fatalf("camera action failed while boom booted: %+v", r)
		}
	}
	if len(ports["COM4"].writes) != 2 {
		t.Fatal("camera move and stop did not reach its serial port")
	}
	d.dispatch(1, "up")
	releaseOnce.Do(func() { close(release) })
	for range 2 {
		if r := receiveWithin(t, results); !r.OK || r.Skipped {
			t.Fatalf("boom action failed: %+v", r)
		}
	}
	if down, up := <-ports["COM3"].writes, <-ports["COM3"].writes; down != "FWD\n" || up != "STOP\n" {
		t.Fatalf("boom commands out of order: %q, %q", down, up)
	}
}

func TestBoomKeysAndDialsContinueDuringSlowCamera(t *testing.T) {
	for _, kind := range []string{"keys", "dials"} {
		t.Run(kind, func(t *testing.T) {
			started, release, boomDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			d := &deckT{keyIsSerial: func(key int) bool { return key == 1 }}
			if kind == "keys" {
				d.onKey = func(key int, _ string) {
					if key == 0 {
						close(started)
						<-release
					} else {
						close(boomDone)
					}
				}
			} else {
				d.onDial = func(ev dialEvent) {
					if ev.Dial == 0 {
						close(started)
						<-release
					} else {
						close(boomDone)
					}
				}
			}
			defer func() {
				once.Do(func() { close(release) })
				for _, q := range d.keyQueues {
					if q != nil {
						q.close()
					}
				}
				for _, q := range d.dialQueues {
					if q != nil {
						q.close()
					}
				}
			}()
			if kind == "keys" {
				d.dispatch(0, "down")
			} else {
				d.dispatchDial(dialEvent{Kind: dialEvRotate, Dial: 0, Delta: 1})
			}
			receiveWithin(t, started)
			if kind == "keys" {
				d.dispatch(1, "down")
			} else {
				d.dispatchDial(dialEvent{Kind: dialEvRotate, Dial: 1, Delta: 1})
			}
			receiveWithin(t, boomDone)
		})
	}
}

func TestDialDeadManStopsAreIndependent(t *testing.T) {
	for _, slow := range []string{"camera", "boom"} {
		t.Run(slow, func(t *testing.T) {
			started, release, otherStopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			now := time.Now()
			e := newDialEngine(time.Now, func(_ *models.Action, _ string) ActionResult {
				if slow == "camera" {
					close(started)
					<-release
				} else {
					close(otherStopped)
				}
				return ActionResult{OK: true}
			}, func(_ string) error {
				if slow == "boom" {
					close(started)
					<-release
				} else {
					close(otherStopped)
				}
				return nil
			}, func() (models.SerialDevice, []models.DialConfig, models.StripGestures) {
				return models.SerialDevice{}, nil, models.StripGestures{}
			}, nil)
			e.states[0] = dialState{active: true, fn: models.DialPan, dir: 1, lastEvent: now.Add(-time.Second)}
			e.states[1] = dialState{active: true, fn: models.DialPodium, motorOn: true, lastEvent: now.Add(-time.Second)}
			var wg sync.WaitGroup
			defer func() { once.Do(func() { close(release) }); wg.Wait() }()
			for _, podium := range []bool{false, true} {
				wg.Add(1)
				go func(podium bool) { defer wg.Done(); e.tick(now, podium) }(podium)
			}
			receiveWithin(t, started)
			receiveWithin(t, otherStopped)
		})
	}
}

func TestStopAllDoesNotWaitForOtherDevice(t *testing.T) {
	for _, slow := range []string{"camera", "boom"} {
		t.Run(slow, func(t *testing.T) {
			started, release, otherStopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			e := newDialEngine(time.Now, func(_ *models.Action, _ string) ActionResult {
				if slow == "camera" {
					close(started)
					<-release
				} else {
					close(otherStopped)
				}
				return ActionResult{OK: true}
			}, func(_ string) error {
				if slow == "boom" {
					close(started)
					<-release
				} else {
					close(otherStopped)
				}
				return nil
			}, func() (models.SerialDevice, []models.DialConfig, models.StripGestures) {
				return models.SerialDevice{}, nil, models.StripGestures{}
			}, nil)
			e.states[0] = dialState{active: true, fn: models.DialPan, dir: 1}
			e.states[1] = dialState{active: true, fn: models.DialPodium, motorOn: true}
			done := make(chan struct{})
			go func() { e.StopAll("test"); close(done) }()
			defer func() { once.Do(func() { close(release) }); <-done }()
			receiveWithin(t, started)
			receiveWithin(t, otherStopped)
		})
	}
}

func TestDialStopFollowsInflightStart(t *testing.T) {
	for _, stop := range []string{"watchdog", "stop-all"} {
		t.Run(stop, func(t *testing.T) {
			started, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			now := time.Now()
			e := newDialEngine(func() time.Time { return now }, func(_ *models.Action, phase string) ActionResult {
				if phase == "down" {
					close(started)
					<-release
				} else {
					close(stopped)
				}
				return ActionResult{OK: true}
			}, func(string) error { return nil }, func() (models.SerialDevice, []models.DialConfig, models.StripGestures) {
				dials := models.UnassignedDials()
				dials[0].Function = models.DialPan
				return models.SerialDevice{}, dials, models.StripGestures{}
			}, nil)
			var wg sync.WaitGroup
			wg.Add(1)
			go func() { defer wg.Done(); e.handleEvent(dialEvent{Kind: dialEvRotate, Dial: 0, Delta: 1}) }()
			defer func() { once.Do(func() { close(release) }); wg.Wait() }()
			receiveWithin(t, started)
			wg.Add(1)
			go func() {
				defer wg.Done()
				if stop == "watchdog" {
					e.tick(now.Add(time.Second), false)
				} else {
					e.StopAll("test")
				}
			}()
			select {
			case <-stopped:
				t.Fatal("stop overtook the in-flight start")
			case <-time.After(30 * time.Millisecond):
			}
			once.Do(func() { close(release) })
			receiveWithin(t, stopped)
		})
	}
}

func TestSerialPortConflictAndBaud(t *testing.T) {
	cam := models.Camera{Type: "visca-serial", ComPort: "COM3"}
	dev := models.SerialDevice{ComPort: `\\.\com3`, Baud: 9600}
	if err := serialDevicePortConflict(cam, dev); err == nil {
		t.Fatal("shared COM port should be rejected")
	}
	r := runCameraAction(cam, &models.Action{Type: "serial-send", SerialDown: "FWD"}, "down", &actionCtx{serialDevice: dev})
	if r.OK || !strings.Contains(r.Error, "separate ports") {
		t.Fatalf("shared port was not reported: %+v", r)
	}
	m := &serialManagerT{open: func(string, int) (io.Writer, error) {
		return &recordingSerialPort{writes: make(chan string, 2)}, nil
	}}
	if err := m.write("COM3", 9600, []byte("a"), false); err != nil {
		t.Fatal(err)
	}
	if err := m.write("com3", 115200, []byte("b"), false); err == nil {
		t.Fatal("a second baud rate must not open the same port")
	}
}

func TestWebBoomReleaseWatchdog(t *testing.T) {
	oldUp, oldHeld := synthesizeKeyUp, deckKeyHeld
	oldHolds := webHolds
	defer func() { synthesizeKeyUp, deckKeyHeld, webHolds = oldUp, oldHeld, oldHolds }()
	webHolds = make(map[int]*webHold)
	deckKeyHeld = func(int) bool { return false }
	var released []int
	synthesizeKeyUp = func(key int) { released = append(released, key) }
	now := time.Now()
	webKeyDown(1, "serial-send", now)
	watchdogCheck(now.Add(watchdogTimeout + time.Millisecond))
	if len(released) != 1 || released[0] != 1 {
		t.Fatalf("boom release not synthesized: %v", released)
	}
}
