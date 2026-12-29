package services

import (
	"context"
	"image"
	"image/color"
	"math"
	"ptzdecklite/internal/models"
	"time"
)

const heldFrameInterval = 120 * time.Millisecond

// The indicator sits inside the tally border, clear of the label.
func paintHeldPulse(img *image.NRGBA, now time.Time) {
	size := img.Bounds().Dx()
	phase := float64(now.UnixMilli()%500) / 500
	radius := max(3, int(float64(size)*(.065-.022*math.Cos(2*math.Pi*phase))))
	inset := size / 6
	for y := -radius; y <= radius; y++ {
		for x := -radius; x <= radius; x++ {
			distance := x*x + y*y
			if distance > radius*radius {
				continue
			}
			c := color.NRGBA{50, 158, 255, 255}
			if distance > (radius-2)*(radius-2) {
				c = color.NRGBA{20, 65, 124, 255}
			}
			img.SetNRGBA(size-inset+x, inset+y, c)
		}
	}
}

// displayHeld combines independent input sources for graphics only.
func (d *deckT) displayHeld(key int, now time.Time) bool {
	if key >= 0 && key < len(d.keyStates) && d.keyStates[key] {
		return true
	}
	return d.uiHolds.active(key, now)
}

type uiHoldTimes map[int]map[string]time.Time

func (holds uiHoldTimes) active(key int, now time.Time) bool {
	for _, until := range holds[key] {
		if now.Before(until) {
			return true
		}
	}
	return false
}

func heldVideoFrame(base *image.NRGBA, now time.Time) *image.NRGBA {
	frame := image.NewNRGBA(base.Bounds())
	copy(frame.Pix, base.Pix)
	paintHeldRing(frame)
	paintHeldPulse(frame, now)
	return frame
}

func (d *deckT) markPulse(key int) {
	if d.pulsePainted == nil {
		d.pulsePainted = make(map[int]bool)
	}
	d.pulsePainted[key] = true
}

func (d *deckT) drawHold(s *models.Settings, key int, now time.Time) {
	held := d.displayHeld(key, now)
	if !held && !d.pulsePainted[key] {
		return
	}
	var img *image.NRGBA
	if base := d.videoBase[key]; base != nil {
		img = base
		if held {
			img = heldVideoFrame(base, now)
		}
	} else {
		img = renderKeyImage(s.Button(key), d.hw.IconSize, held)
		if held {
			paintHeldPulse(img, now)
		}
	}
	if d.fillKey(key, img) == nil {
		if held {
			d.markPulse(key)
		} else {
			delete(d.pulsePainted, key)
		}
	}
}

func (d *deckT) uiHold(s *models.Settings, key int, source, phase string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.transport == nil || key < 0 || key >= len(d.keyStates) {
		return
	}
	now := time.Now()
	if d.uiHolds == nil {
		d.uiHolds = make(uiHoldTimes)
	}
	d.uiHolds.update(key, source, phase, now)
	if phase != "heartbeat" {
		d.drawHold(s, key, now)
	}
}

func (holds uiHoldTimes) update(key int, source, phase string, now time.Time) {
	switch phase {
	case "down":
		if holds[key] == nil {
			holds[key] = make(map[string]time.Time)
		}
		holds[key][source] = now.Add(watchdogTimeout)
	case "heartbeat":
		if _, ok := holds[key][source]; ok {
			holds[key][source] = now.Add(watchdogTimeout)
		}
	case "up":
		delete(holds[key], source)
	}
}

func (d *deckT) animateHeldKeys(ctx context.Context) {
	ticker := time.NewTicker(heldFrameInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			stateMu.Lock()
			s := settings
			stateMu.Unlock()
			d.mu.Lock()
			for key := range d.keyStates {
				d.drawHold(s, key, now)
			}
			d.mu.Unlock()
		}
	}
}
