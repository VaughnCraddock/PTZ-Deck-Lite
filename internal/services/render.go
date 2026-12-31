// render.go — draws a button's picture: photo (cover-cropped) or solid
// colour, a dim band behind the words over photos, a big symbol, bold label
// lines, and a gold border on the last-pressed key. It is a faithful port
// of the Node edition's render.js/SVG overlay, with two Go twists:
//   - The fonts (DejaVu Sans + Bold) are EMBEDDED in the .exe via the
//     //go:embed directive — no font files on disk (2-file rule again).
//   - bmpBytes() reproduces the original Stream Deck's oddball BMP format
//     byte-for-byte (BGR order, rotated, 54-byte header) because the 2017
//     hardware simply expects its pictures that way.
package services

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"ptzdecklite/internal/models"
)

// DejaVu fonts are embedded into the exe — the Go edition ships no loose
// font files (2-file rule: exe + settings.json only).
//
//go:embed fonts/DejaVuSans.ttf
var fontRegularTTF []byte

//go:embed fonts/DejaVuSans-Bold.ttf
var fontBoldTTF []byte

// The parsed fonts can be shared. Each render needs its own face because
// the face keeps mutable glyph buffers used while drawing.
var (
	regularFont, _ = opentype.Parse(fontRegularTTF)
	boldFont, _    = opentype.Parse(fontBoldTTF)
)

func faceFor(bold bool, size float64) font.Face {
	parsed := regularFont
	if bold {
		parsed = boldFont
	}
	if parsed == nil {
		return nil
	}
	f, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	return f
}

func encodeBase64(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }

func parseColor(hex string, fallback color.NRGBA) color.NRGBA {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return fallback
	}
	var v [3]int
	for i := 0; i < 3; i++ {
		n, ok := hexVal(h[2*i : 2*i+2])
		if !ok {
			return fallback
		}
		v[i] = n
	}
	return color.NRGBA{R: uint8(v[0]), G: uint8(v[1]), B: uint8(v[2]), A: 255}
}

func hexVal(s string) (int, bool) {
	n := 0
	for _, c := range []byte(s) {
		n *= 16
		switch {
		case c >= '0' && c <= '9':
			n += int(c - '0')
		case c >= 'a' && c <= 'f':
			n += int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			n += int(c-'A') + 10
		default:
			return 0, false
		}
	}
	return n, true
}

// wrapLabel mirrors render.js: split paragraphs, greedy word wrap, max 3 lines.
func wrapLabel(label string, maxChars int) []string {
	var out []string
	for _, seg := range strings.Split(label, "\n") {
		words := strings.Fields(seg)
		line := ""
		for _, w := range words {
			cand := w
			if line != "" {
				cand = line + " " + w
			}
			if len([]rune(cand)) > maxChars && line != "" {
				out = append(out, line)
				line = w
			} else {
				line = cand
			}
		}
		if line != "" || len(words) == 0 {
			out = append(out, line)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func buttonImage(b *models.Button) image.Image {
	if b.ImageData == "" {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b.ImageData))
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	return img
}

// renderButton draws a button exactly like the Node edition's render.js:
// cover-fit photo or solid colour, dim band behind the label over photos,
// a big centred symbol, bold centred label lines at the bottom, and a gold
// border when highlighted (last pressed).
// renderButton draws one key image at the deck's native pixel size.
// The identical pixels feed the browser preview AND the physical deck,
// so what you see in the editor is what the key shows.
func renderButton(b *models.Button, size int, highlighted bool) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := parseColor(b.Color, color.NRGBA{0x22, 0x22, 0x22, 255})
	src := buttonImage(b)
	hasImage := src != nil
	if hasImage {
		coverInto(dst, src)
		dst = rotateLayer(dst, b.ImageRotation)
	} else {
		draw.Draw(dst, dst.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	}
	background := dst
	if b.TextRotation != 0 {
		dst = image.NewNRGBA(dst.Bounds())
	}
	textColor := parseColor(b.TextColor, color.NRGBA{255, 255, 255, 255})

	fontSize := int(math.Max(11, math.Round(float64(size)*0.17)))
	maxChars := 8
	if size >= 96 {
		maxChars = 10
	}
	lines := wrapLabel(b.Label, maxChars)
	lineH := fontSize + 3
	hasText := false
	for _, l := range lines {
		if l != "" {
			hasText = true
		}
	}
	// dim band
	if hasImage && hasText {
		bandH := len(lines)*lineH + 8
		draw.Draw(dst, image.Rect(0, size-bandH, size, size), &image.Uniform{color.NRGBA{0, 0, 0, 140}}, image.Point{}, draw.Over)
	}
	// big symbol
	if b.Symbol != "" {
		symSize := float64(size) * 0.5
		f := faceFor(false, symSize)
		if f != nil {
			symY := int(math.Round(float64(size) * 0.62))
			if hasImage || hasText {
				symY = int(math.Round(float64(size) * 0.48))
			}
			drawCentered(dst, f, b.Symbol, symY, textColor)
		}
	}
	// label lines (baseline anchored like SVG y)
	if f := faceFor(true, float64(fontSize)); f != nil {
		for i, line := range lines {
			if line == "" {
				continue
			}
			y := size - (len(lines)-1-i)*lineH - 6
			drawCentered(dst, f, line, y, textColor)
		}
	}
	if b.TextRotation != 0 {
		draw.Draw(background, background.Bounds(), rotateLayer(dst, b.TextRotation), image.Point{}, draw.Over)
		dst = background
	}
	if highlighted {
		paintHeldRing(dst)
	}

	return dst
}

// Blend a feathered lavender-to-gold ring over the key artwork.
func paintHeldRing(dst *image.NRGBA) {
	size := float64(dst.Bounds().Dx())
	center := size / 2
	radius := size * .42
	width := math.Max(1.5, size*.026)
	layer := image.NewNRGBA(dst.Bounds())
	for y := 0; y < int(size); y++ {
		for x := 0; x < int(size); x++ {
			dx, dy := float64(x)+.5-center, float64(y)+.5-center
			edge := math.Abs(math.Hypot(dx, dy)-radius) / width
			if edge >= 1 {
				continue
			}
			t := math.Max(0, math.Min(1, .5+(dx+dy)/(2.8*radius)))
			layer.SetNRGBA(x, y, color.NRGBA{uint8(182 + 56*t), uint8(149 + 53*t), uint8(234 - 88*t), uint8(215 * (1 - edge*edge))})
		}
	}
	draw.Draw(dst, dst.Bounds(), layer, image.Point{}, draw.Over)
}

// drawCentered draws text centred horizontally with its baseline at y.
// A glyph the embedded font cannot load (e.g. an exotic symbol) makes the
// font library panic — recover here so one bad button can never kill the
// whole app; the button just renders without that text.
func drawCentered(dst *image.NRGBA, f font.Face, text string, y int, col color.Color) {
	defer func() { _ = recover() }()
	d := &font.Drawer{Dst: dst, Src: &image.Uniform{col}, Face: f}
	w := d.MeasureString(text)
	x := (fixed.I(dst.Bounds().Dx()) - w) / 2
	d.Dot = fixed.Point26_6{X: x, Y: fixed.I(y)}
	d.DrawString(text)
}

func coverInto(dst *image.NRGBA, src image.Image) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	size := dst.Bounds().Dx()
	scale := math.Max(float64(size)/float64(sw), float64(size)/float64(sh))
	nw, nh := int(math.Round(float64(sw)*scale)), int(math.Round(float64(sh)*scale))
	scaled := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, sb, draw.Src, nil)
	ox := (nw - size) / 2
	oy := (nh - size) / 2
	draw.Draw(dst, dst.Bounds(), scaled, image.Pt(ox, oy), draw.Src)
}

func renderPNG(b *models.Button, size int, highlighted bool) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, renderButton(b, size, highlighted))
	return buf.Bytes()
}

// renderButtonTally draws a button plus its ATEM tally frame
// (v2.1.0): tally 1 = this button's input is ON AIR (red frame),
// 2 = in preview (green frame), 0 = no frame. The frame is drawn
// over the gold last-pressed border so a live input stays obvious
// even on the button just pressed.
func renderButtonTally(b *models.Button, size int, highlighted bool, tally int) *image.NRGBA {
	img := renderButton(b, size, highlighted)
	if tally == 0 {
		return img
	}
	col := color.NRGBA{40, 200, 80, 255} // preview green
	if tally == 1 {
		col = color.NRGBA{255, 45, 45, 255} // on-air red
	}
	w := 5
	if size < 80 {
		w = 4
	}
	for t := 0; t < w; t++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, t, col)
			img.SetNRGBA(x, size-1-t, col)
		}
		for y := 0; y < size; y++ {
			img.SetNRGBA(t, y, col)
			img.SetNRGBA(size-1-t, y, col)
		}
	}
	return img
}

// renderKeyImage is the tally-aware render used for real key
// surfaces (the physical deck and the web previews): identical to
// renderButton when no switcher is live, so existing buttons render
// exactly as before.
func renderKeyImage(b *models.Button, size int, highlighted bool) *image.NRGBA {
	return renderButtonTally(lightButton(b), size, highlighted, buttonTally(b))
}

func renderKeyPNG(b *models.Button, size int, highlighted bool) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, renderKeyImage(b, size, highlighted))
	return buf.Bytes()
}

// rotate180 returns the image rotated 180 degrees (what Gen2 decks expect
// before JPEG encoding, and part of the Gen1 transform).
func rotate180(src image.Image) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out.Set(x, y, src.At(b.Min.X+w-1-x, b.Min.Y+h-1-y))
		}
	}
	return out
}

// rotateLayer rotates a rendered, zero-origin layer clockwise in quarter turns.
func rotateLayer(src *image.NRGBA, degrees int) *image.NRGBA {
	if degrees == 180 {
		return rotate180(src)
	}
	if degrees != 90 && degrees != 270 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if degrees == 90 {
				dst.SetNRGBA(h-1-y, x, src.NRGBAAt(x, y))
			} else {
				dst.SetNRGBA(y, w-1-x, src.NRGBAAt(x, y))
			}
		}
	}
	return dst
}

func encodeJPEG(img image.Image, quality int) []byte {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	return buf.Bytes()
}

// bmpBytes replicates the Node library's Gen1 bitmap packer byte-for-byte:
// 54-byte BITMAPINFOHEADER (2835 ppm), then 24-bit BGR pixels transformed
// with {rotate: true, yFlip: true} — target(x,y) takes source(H-1-y, x).
// bmpBytes converts a rendered key into the original deck's BMP wire
// format (see file header). The half-rotation looks wrong on paper and
// is exactly what the hardware expects.
func bmpBytes(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	imgBytes := w * h * 3
	out := make([]byte, 54+imgBytes)
	// file header
	out[0], out[1] = 0x42, 0x4d
	put32(out, 2, uint32(imgBytes+54))
	put32(out, 10, 54)
	// DIB header
	put32(out, 14, 40)
	put32(out, 18, uint32(w))
	put32(out, 22, uint32(h))
	put16(out, 26, 1)
	put16(out, 28, 24)
	put32(out, 34, uint32(imgBytes))
	put32(out, 38, 2835)
	put32(out, 42, 2835)
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			srcX := h - 1 - y
			srcY := x
			i := srcY*rgba.Stride + srcX*4
			o := 54 + (y*w+x)*3
			out[o] = rgba.Pix[i+2]   // B
			out[o+1] = rgba.Pix[i+1] // G
			out[o+2] = rgba.Pix[i]   // R
		}
	}
	return out
}

func put32(b []byte, off int, v uint32) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
	b[off+2] = byte(v >> 16)
	b[off+3] = byte(v >> 24)
}
func put16(b []byte, off int, v uint16) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
}
