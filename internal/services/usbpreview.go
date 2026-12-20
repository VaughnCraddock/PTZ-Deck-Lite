package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ptzdecklite/internal/api"
)

// All dashboards share one camera handle. Keep it briefly between snapshot
// requests, then release the device when the last viewer leaves.
var usbMonitor struct {
	sync.Mutex
	active *usbSession
}

type usbSession struct {
	device  string
	cancel  context.CancelFunc
	idle    *time.Timer
	viewers int
	mu      sync.Mutex
	changed chan struct{}
	frame   []byte
	frameAt time.Time
	seq     uint64
	err     error
}

type captureDiagnostic struct{ text strings.Builder }

func (d *captureDiagnostic) Write(p []byte) (int, error) {
	n := min(len(p), 2048-d.text.Len())
	d.text.Write(p[:n])
	return len(p), nil
}

func subscribeUSB(device string) (*usbSession, error) {
	usbMonitor.Lock()
	defer usbMonitor.Unlock()
	stateMu.Lock()
	enabled := settings.Camera.USBPreview && settings.Camera.Device == device
	stateMu.Unlock()
	if !enabled || device == "" {
		return nil, errors.New("select a USB camera in Settings")
	}
	s := usbMonitor.active
	if s == nil || s.device != device {
		if s != nil {
			s.cancel()
		}
		ctx, cancel := context.WithCancel(context.Background())
		s = &usbSession{device: device, cancel: cancel, changed: make(chan struct{})}
		usbMonitor.active = s
		go s.run(ctx)
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	s.viewers++
	return s, nil
}

func (s *usbSession) release() {
	usbMonitor.Lock()
	defer usbMonitor.Unlock()
	s.viewers--
	if s.viewers == 0 {
		s.idle = time.AfterFunc(1500*time.Millisecond, func() {
			usbMonitor.Lock()
			defer usbMonitor.Unlock()
			if usbMonitor.active == s && s.viewers == 0 {
				s.cancel()
				usbMonitor.active = nil
			}
		})
	}
}

func syncUSBPreview(shutdown bool) {
	usbMonitor.Lock()
	defer usbMonitor.Unlock()
	if s := usbMonitor.active; s != nil {
		stateMu.Lock()
		keep := !shutdown && settings.Camera.USBPreview && settings.Camera.Device == s.device
		stateMu.Unlock()
		if keep {
			return
		}
		s.cancel()
		usbMonitor.active = nil
	}
}

func (s *usbSession) run(ctx context.Context) {
	err := captureUSBFrames(ctx, s.device, func(frame []byte) {
		s.mu.Lock()
		s.frame = frame
		s.frameAt = time.Now()
		s.seq++
		close(s.changed)
		s.changed = make(chan struct{})
		s.mu.Unlock()
	})
	s.mu.Lock()
	s.err = err
	close(s.changed)
	s.mu.Unlock()
	usbMonitor.Lock()
	if usbMonitor.active == s {
		usbMonitor.active = nil
	}
	usbMonitor.Unlock()
}

func captureUSBFrames(ctx context.Context, device string, publish func([]byte)) error {
	devices, err := uvcListDevices()
	if err != nil {
		return err
	}
	found := false
	for _, d := range devices {
		if d.Path == device {
			found = true
			break
		}
	}
	if !found {
		return errors.New("selected USB camera is disconnected")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, err := usbCaptureCommand(ctx, device)
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var diagnostic captureDiagnostic
	cmd.Stderr = &diagnostic
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
		if msg := strings.TrimSpace(diagnostic.text.String()); msg != "" {
			logf("[preview] USB capture: %s", msg)
		}
	}()
	reader := multipart.NewReader(out, "ptz")
	for {
		part, err := reader.NextPart()
		if err != nil {
			return errors.New("USB video stopped. Check the camera connection, camera permissions, and other apps using it")
		}
		size, err := strconv.Atoi(strings.TrimSpace(part.Header.Get("Content-Length")))
		if err != nil || size <= 0 || size > 8<<20 {
			return errors.New("invalid USB video frame size")
		}
		frame := make([]byte, size)
		if _, err := io.ReadFull(part, frame); err != nil {
			return errors.New("incomplete USB video frame")
		}
		publish(frame)
	}
}

func (s *usbSession) next(ctx context.Context, after uint64) ([]byte, uint64, error) {
	for {
		s.mu.Lock()
		frame, seq, changed, err := s.frame, s.seq, s.changed, s.err
		fresh := time.Since(s.frameAt) < 2*time.Second
		s.mu.Unlock()
		if err != nil || (seq > after && fresh) {
			return frame, seq, err
		}
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-changed:
		}
	}
}

func serveUSBPreview(w http.ResponseWriter, r *http.Request, device string, stream bool) {
	s, err := subscribeUSB(device)
	if err != nil {
		api.WriteJSON(w, 409, map[string]any{"error": err.Error()})
		return
	}
	defer s.release()
	var seq uint64
	w.Header().Set("Cache-Control", "no-store")
	for {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		frame, next, err := s.next(ctx, seq)
		cancel()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil {
				s.cancel()
				err = errors.New("timed out waiting for video from the selected USB camera")
			}
			if seq == 0 {
				api.WriteJSON(w, 503, map[string]any{"error": err.Error()})
			}
			return
		}
		if !stream {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(frame)
			return
		}
		if seq == 0 {
			w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=ptz")
		}
		seq = next
		if _, err := fmt.Fprintf(w, "--ptz\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame)); err != nil {
			return
		}
		if _, err := w.Write(frame); err != nil {
			return
		}
		if _, err := io.WriteString(w, "\r\n"); err != nil {
			return
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
}
