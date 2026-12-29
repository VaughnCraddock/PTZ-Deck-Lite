package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime"
	"mime/multipart"
	"time"

	"golang.org/x/image/draw"
	"ptzdecklite/internal/models"
)

const videoStripTarget = -1
const n4VideoTarget = -2

// Keep one camera reader for all always-on key displays.
func runVideoKeys(ctx context.Context) {
	for ctx.Err() == nil {
		deck.mu.Lock()
		hw := deck.hw
		deck.mu.Unlock()
		hasN4 := streamDock.hasStripDisplay()
		stateMu.Lock()
		cam := settings.Camera
		hasKeys := len(videoTargets(settings, hw.KeyCount, hw.LcdWidth > 0)) > 0 || (hasN4 && settings.Strip.N4Display().HasVideo())
		stateMu.Unlock()
		delay := 200 * time.Millisecond
		if hasKeys && (cam.USBPreview || previewKind(cam.PreviewURL) == "http") {
			if err := streamDeckCamera(ctx, cam, hw); err != nil && ctx.Err() == nil {
				logf("[deck] Key video unavailable: %v", err)
				delay = 3 * time.Second
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

type videoTarget struct{ key, rotation int }

func videoTargets(s *models.Settings, count int, hasStrip bool) []videoTarget {
	var targets []videoTarget
	for _, b := range s.Buttons {
		if b != nil && b.Key >= 0 && b.Key < count && b.Action != nil && b.Action.Type == "video-key" {
			targets = append(targets, videoTarget{b.Key, b.VideoRotation})
		}
	}
	if hasStrip && s.Strip.Video {
		targets = append(targets, videoTarget{videoStripTarget, s.Strip.VideoRotation})
	}
	return targets
}

func streamDeckCamera(ctx context.Context, cam models.Camera, hw models.HwModel) error {
	var session *usbSession
	var seq uint64
	if cam.USBPreview {
		var err error
		session, err = subscribeUSB(cam.Device)
		if err != nil {
			return err
		}
		defer session.release()
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		var data []byte
		var err error
		if session != nil {
			wait, cancel := context.WithTimeout(ctx, 15*time.Second)
			data, seq, err = session.next(wait, seq)
			cancel()
		} else {
			data, err = deckHTTPFrame(ctx, cam)
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hasDockStrip := streamDock.hasStripDisplay()
		stateMu.Lock()
		var targets []videoTarget
		if settings.Camera == cam {
			targets = videoTargets(settings, hw.KeyCount, hw.LcdWidth > 0)
			if hasDockStrip && settings.Strip.N4Display().HasVideo() {
				targets = append(targets, videoTarget{n4VideoTarget, 0})
			}
		}
		stateMu.Unlock()
		if len(targets) == 0 {
			return nil
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return err
		}
		if int64(cfg.Width)*int64(cfg.Height) > 32<<20 {
			return errors.New("camera frame too large")
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return err
		}
		for _, target := range targets {
			if target.key == n4VideoTarget {
				if err := streamDock.displayStrip(img, false); err != nil {
					return err
				}
				continue
			}
			rotation := target.rotation
			w, h := hw.IconSize, hw.IconSize
			if target.key == videoStripTarget {
				w, h = stripWidth, stripHeight
			}
			if rotation == 90 || rotation == 270 {
				w, h = h, w
			}
			frame := image.NewNRGBA(image.Rect(0, 0, w, h))
			dw, dh := w, h
			if w*cfg.Height > h*cfg.Width {
				dw = max(1, h*cfg.Width/cfg.Height)
			} else {
				dh = max(1, w*cfg.Height/cfg.Width)
			}
			dest := image.Rect(0, 0, dw, dh).Add(image.Pt((w-dw)/2, (h-dh)/2))
			draw.ApproxBiLinear.Scale(frame, dest, img, img.Bounds(), draw.Src, nil)
			frame = rotateLayer(frame, rotation)
			stateMu.Lock()
			assigned := settings.Strip.Video
			if target.key != videoStripTarget {
				b := settings.Button(target.key)
				assigned = b.Action != nil && b.Action.Type == "video-key"
			}
			stateMu.Unlock()
			deck.mu.Lock()
			if deck.hw != hw {
				deck.mu.Unlock()
				return nil
			}
			if deck.transport == nil || (target.key == videoStripTarget && hw.LcdWidth == 0) {
				deck.mu.Unlock()
				continue
			}
			if assigned {
				if target.key == videoStripTarget {
					err = deck.fillLcd(frame)
				} else {
					if deck.videoBase == nil {
						deck.videoBase = make(map[int]*image.NRGBA)
					}
					deck.videoBase[target.key] = frame
					if deck.displayHeld(target.key, time.Now()) {
						frame = heldVideoFrame(frame, time.Now())
						deck.markPulse(target.key)
					}
					err = deck.fillKey(target.key, frame)
				}
				if err == nil {
					if deck.videoFrames == nil {
						deck.videoFrames = make(map[int]bool)
					}
					deck.videoFrames[target.key] = true
				}
			}
			deck.mu.Unlock()
			if err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func deckHTTPFrame(ctx context.Context, cam models.Camera) ([]byte, error) {
	resp, err := fetchPreviewHTTP(ctx, cam, cam.PreviewURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("camera returned HTTP %d", resp.StatusCode)
	}
	var reader io.Reader = resp.Body
	_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if boundary := params["boundary"]; boundary != "" {
		part, err := multipart.NewReader(resp.Body, boundary).NextPart()
		if err != nil {
			return nil, err
		}
		reader = part
	}
	return io.ReadAll(io.LimitReader(reader, 8<<20))
}
