package services

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"ptzdecklite/internal/models"
)

// All uploads share the dock's writeMu so a key animation cannot split a JPEG.
func writeDockImage(tr hidTransport, layout *sdLayout, slot int, data []byte) error {
	packets, err := sdImagePacketsFor(layout.LCDCount, layout.outSize(), slot, data)
	if err != nil {
		return err
	}
	for _, packet := range packets {
		if err := tr.Write(packet); err != nil {
			return err
		}
	}
	return nil
}

// Each N4 display slot accepts one 176x112 JPEG. Composite wide content
// before splitting it so text and artwork line up across panel boundaries.
const panelW, panelH = 176, 112

func writeN4Strip(tr hidTransport, layout *sdLayout, s *models.Settings, video image.Image, force bool) error {
	n := s.Strip.N4Display()
	var wide, labels *image.NRGBA
	for i, p := range n.Sections {
		if n.Mode == "full" {
			p = n.Full
		}
		if !force {
			if video != nil && p.Kind != "camera" {
				continue
			}
			if video == nil {
				switch p.Kind {
				case "clock", "date", "page", "program", "preview", "status", "zoom":
				default:
					continue
				}
			}
		}
		var panel image.Image
		switch {
		case p.Kind == "labels":
			if labels == nil {
				labels = renderStripImage(s, dialEngineProd.fineSnapshot())
			}
			panel = fitPanel(labels.SubImage(image.Rect(i*stripSegW, 0, (i+1)*stripSegW, stripHeight)), panelW, 0)
		case n.Mode == "full":
			if wide == nil {
				wide = renderN4Panel(p, panelW*models.DialCount, video, n.Rotation, s)
			}
			panel = wide.SubImage(image.Rect(i*panelW, 0, (i+1)*panelW, panelH))
		default:
			panel = renderN4Panel(p, panelW, video, n.Rotation, s)
		}
		if err := writeDockImage(tr, layout, i+1, encodeJPEG(rotate180(panel), 85)); err != nil {
			return fmt.Errorf("N4 strip panel %d: %w", i+1, err)
		}
	}
	return nil
}

func fitPanel(src image.Image, w, rotation int) *image.NRGBA {
	h := panelH
	if rotation == 90 || rotation == 270 {
		w, h = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	b := src.Bounds()
	dw, dh := w, h
	if w*b.Dy() > h*b.Dx() {
		dw = max(1, h*b.Dx()/b.Dy())
	} else {
		dh = max(1, w*b.Dy()/b.Dx())
	}
	rect := image.Rect(0, 0, dw, dh).Add(image.Pt((w-dw)/2, (h-dh)/2))
	draw.ApproxBiLinear.Scale(dst, rect, src, b, draw.Src, nil)
	return rotateLayer(dst, rotation)
}

func renderN4Panel(p models.N4Panel, w int, video image.Image, rotation int, s *models.Settings) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, panelH))
	title, value := "", p.Text
	accent := color.NRGBA{90, 210, 227, 255}
	switch p.Kind {
	case "blank":
		return img
	case "camera":
		if video != nil {
			return fitPanel(video, w, rotation)
		}
		value = "Waiting for video"
	case "image":
		raw, err := base64.StdEncoding.DecodeString(p.Image)
		if err == nil {
			cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
			if err == nil && cfg.Width <= 1408 && cfg.Height <= 224 {
				if pic, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
					return fitPanel(pic, w, 0)
				}
			}
		}
		value = "Image unavailable"
	case "clock":
		value = time.Now().Format("15:04")
	case "date":
		value = time.Now().Format("Mon Jan 2")
	case "page":
		title, value = "PAGE", "Home"
		if i := s.PageIndex(s.ActivePage); i >= 0 {
			value = s.DeckPages[i].Name
		}
	case "zoom":
		title, value = "ZOOM SPEED", fmt.Sprint(moveSpeedSnapshot()["zoom"])
	case "status":
		title, value = "CAMERA TEST", "Pending"
		if t := lastCameraTest(); t != nil && t.Type == cameraTypeOf(s.Camera) {
			if t.OK {
				value = "Passed"
			} else {
				value = "Failed"
				accent = color.NRGBA{255, 118, 99, 255}
			}
		}
	case "program", "preview":
		title, value = "PROGRAM", "Offline"
		accent = color.NRGBA{255, 101, 105, 255}
		if p.Kind == "preview" {
			title = "PREVIEW"
			accent = color.NRGBA{88, 227, 154, 255}
		}
		if st, ok := switcherClient.currentState(); ok && st.Connected {
			input := st.Program
			if p.Kind == "preview" {
				input = st.Preview
			}
			value = fmt.Sprintf("Input %d", input)
		}
	}
	draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{20, 24, 36, 255}), image.Point{}, draw.Src)
	line := func(text string, y, size int, c color.Color) {
		for ; size >= 6; size -= 2 {
			f := faceFor(true, float64(size))
			if f == nil {
				return
			}
			if font.MeasureString(f, text).Ceil() <= w-10 || size == 6 {
				drawCenteredAt(img, f, text, w/2, y+size/3, c)
				f.Close()
				return
			}
			f.Close()
		}
	}
	if title != "" {
		line(title, 27, 18, accent)
		line(value, 70, 34, color.White)
	} else {
		line(value, 56, 44, color.White)
	}
	return img
}

func repaintDialStrips() {
	deck.repaintStrip()
	streamDock.refreshN4(true)
}

func (d *streamDockT) refreshN4(force bool) {
	if !d.hasStripDisplay() {
		return
	}
	if err := d.displayStrip(nil, force); err != nil {
		logf("[streamdock] Strip repaint failed: %v", err)
	}
}

func (d *streamDockT) hasStripDisplay() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.info.Connected && d.info.StripDisplay
}

func (d *streamDockT) displayStrip(frame image.Image, force bool) error {
	stateMu.Lock()
	s := settings
	stateMu.Unlock()
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	d.mu.Lock()
	tr, layout, enabled := d.transport, d.layout, d.info.StripDisplay
	d.mu.Unlock()
	if !enabled || tr == nil || layout == nil || s == nil {
		return nil
	}
	return writeN4Strip(tr, layout, s, frame, force)
}
