package adv

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"unicode"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/softovick/dwin-go/dwin"
)

// glyphBytes is the packed size of one w x h cell: ceil(w/8) rows of bytes per scanline.
func glyphBytes(w, h int) int { return ((w + 7) / 8) * h }

// loadFace parses a TTF and returns a face at `size` pixels (72 DPI).
func loadFace(data []byte, size float64) (font.Face, *opentype.Font, error) {
	f, err := opentype.Parse(data)
	if err != nil {
		return nil, nil, err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size: size, DPI: 72, Hinting: font.HintingNone,
	})
	if err != nil {
		return nil, nil, err
	}
	return face, f, nil
}

// fitSize returns the largest pixel size whose ascent+descent fits `h`, so descenders are
// not clipped. It mirrors the Python runner's fit_size().
func fitSize(data []byte, h int) (float64, error) {
	for size := h; size > 5; size-- {
		face, _, err := loadFace(data, float64(size))
		if err != nil {
			return 0, err
		}
		m := face.Metrics()
		if m.Ascent+m.Descent <= fixed.Int26_6(h)<<6 {
			face.Close()
			return float64(size), nil
		}
		face.Close()
	}
	return math.Max(6, float64(h-3)), nil
}

// cellDraw rasterises one glyph into a w x h cell on a shared baseline, centred by its
// advance. A glyph wider than the cell is squeezed, never cropped.
func cellDraw(data []byte, ch rune, w, h int, size float64, baseline int) (*image.Alpha, error) {
	face, _, err := loadFace(data, size)
	if err != nil {
		return nil, err
	}
	defer face.Close()
	advFix, _ := face.GlyphAdvance(ch)
	adv := float64(advFix) / 64
	drawAt := func(dst *image.Alpha, x int) {
		d := font.Drawer{
			Dst:  dst,
			Src:  image.NewUniform(color.White),
			Face: face,
			Dot:  fixed.Point26_6{X: fixed.Int26_6(x << 6), Y: fixed.Int26_6(baseline << 6)},
		}
		d.DrawString(string(ch))
	}
	if int(adv)+2 <= w {
		img := image.NewAlpha(image.Rect(0, 0, w, h))
		drawAt(img, int(math.Round((float64(w)-adv)/2)))
		return img, nil
	}
	wide := image.NewAlpha(image.Rect(0, 0, int(adv)+2, h))
	drawAt(wide, 0)
	small := image.NewAlpha(image.Rect(0, 0, w, h))
	xdraw.BiLinear.Scale(small, small.Bounds(), wide, wide.Bounds(), xdraw.Over, nil)
	// the library keeps any pixel >= 1 as ink; quantise at the midpoint so a squeezed
	// glyph keeps the weight of an unsqueezed one rather than turning into a blur
	for i, v := range small.Pix {
		if v >= 128 {
			small.Pix[i] = 255
		} else {
			small.Pix[i] = 0
		}
	}
	return small, nil
}

func packGlyph(img *image.Alpha, w, h int) []byte {
	rowBytes := (w + 7) / 8
	out := make([]byte, rowBytes*h)
	for y := range h {
		for x := range w {
			if img.AlphaAt(x, y).A != 0 {
				out[y*rowBytes+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return out
}

// buildCP1251Font rasterises codes 0x20..0xFF into a flat 256-glyph w x h library.
func buildCP1251Font(ttfPath string, w, h int) ([]byte, error) {
	if w < 8 || h < 8 {
		return nil, fmt.Errorf("font cell must be at least 8x8")
	}
	data, err := os.ReadFile(ttfPath)
	if err != nil {
		return nil, err
	}
	size, err := fitSize(data, h)
	if err != nil {
		return nil, err
	}
	face, _, err := loadFace(data, size)
	if err != nil {
		return nil, err
	}
	m := face.Metrics()
	ascent, descent := m.Ascent.Round(), m.Descent.Round()
	face.Close()
	baseline := (h + ascent - descent) / 2
	cell := glyphBytes(w, h)
	lib := make([]byte, cell*256)
	for code := 0x20; code <= 0xFF; code++ {
		ch, ok := dwin.CP1251Rune(byte(code))
		if !ok || unicode.IsSpace(ch) {
			continue
		}
		img, err := cellDraw(data, ch, w, h, size, baseline)
		if err != nil {
			return nil, fmt.Errorf("glyph 0x%02X: %w", code, err)
		}
		copy(lib[code*cell:], packGlyph(img, w, h))
	}
	return lib, nil
}

// cyrillicChars is the GB2312 Cyrillic block (row 0xA7) plus the few shared symbols.
const cyrillicChars = "АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ" +
	"абвгдеёжзийклмнопрстуфхцчшщъыьэюя" + "№…"

// gb2312Index returns the dense glyph index of a two-byte GB2312 character, -1 otherwise.
func gb2312Index(r rune) int {
	switch {
	case r >= 0x410 && r <= 0x415:
		return 564 + int(r-0x410)
	case r == 0x401:
		return 570
	case r >= 0x416 && r <= 0x42F:
		return 571 + int(r-0x416)
	case r >= 0x430 && r <= 0x435:
		return 612 + int(r-0x430)
	case r == 0x451:
		return 618
	case r >= 0x436 && r <= 0x44F:
		return 619 + int(r-0x436)
	case r == 0x2116: // №
		return 76
	case r == 0x2026: // …
		return 12
	}
	return -1
}

// buildGB2312Font rasterises two-byte GB2312 glyphs into a sparse library. Single-byte
// characters are omitted: in GB2312 mode the panel reads them from its kernel font.
func buildGB2312Font(ttfPath string, w, h int) ([]byte, error) {
	if w < 8 || h < 8 {
		return nil, fmt.Errorf("font cell must be at least 8x8")
	}
	data, err := os.ReadFile(ttfPath)
	if err != nil {
		return nil, err
	}
	size, err := fitSize(data, h)
	if err != nil {
		return nil, err
	}
	face, _, err := loadFace(data, size)
	if err != nil {
		return nil, err
	}
	m := face.Metrics()
	ascent, descent := m.Ascent.Round(), m.Descent.Round()
	face.Close()
	baseline := (h + ascent - descent) / 2
	cell := glyphBytes(w, h)
	entries := map[int][]byte{}
	maxIdx := -1
	for _, ch := range cyrillicChars {
		idx := gb2312Index(ch)
		if idx < 0 || unicode.IsSpace(ch) {
			continue
		}
		img, err := cellDraw(data, ch, w, h, size, baseline)
		if err != nil {
			return nil, err
		}
		entries[idx] = packGlyph(img, w, h)
		if idx > maxIdx {
			maxIdx = idx
		}
	}
	if maxIdx < 0 {
		return nil, fmt.Errorf("no glyphs rasterised")
	}
	lib := make([]byte, cell*(maxIdx+1))
	for idx, glyph := range entries {
		copy(lib[idx*cell:], glyph)
	}
	return lib, nil
}
