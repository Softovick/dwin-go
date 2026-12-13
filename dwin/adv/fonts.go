package adv

import (
	"fmt"
	"os"

	"github.com/softovick/dwin-go/dwin"
)

// CP1251 encodes text as bytes for the panel's generated 8-bit font. Unmappable runes
// become '?', like Python's str.encode("cp1251", errors="replace").
func CP1251(s string) []byte { return dwin.CP1251(s) }

// glyphCols returns the first and last column of a glyph that carry ink, or -1/-1.
func glyphCols(lib []byte, code byte, w, h int) (int, int) {
	rowBytes := (w + 7) / 8
	base := int(code) * rowBytes * h
	first, last := -1, -1
	for x := range w {
		for y := range h {
			i := base + y*rowBytes + x/8
			if i >= len(lib) {
				break
			}
			if lib[i]&(0x80>>(x%8)) != 0 {
				if first < 0 {
					first = x
				}
				last = x
				break
			}
		}
	}
	return first, last
}

// TextWidth is the pixel width of `data` as the kernel draws it. The kernel trims each
// glyph's blank columns even with the fixed-pitch bit set (measured on hardware), so the
// advance comes from the glyph ink, not the cell; a space advances about 5 px.
func TextWidth(lib, data []byte, w, h, textDis int) int {
	total := 0
	for i, code := range data {
		if code == 0x20 {
			total += 5
		} else {
			if a, b := glyphCols(lib, code, w, h); a >= 0 {
				total += b - a + 1
			}
			total++
		}
		if i > 0 {
			total += textDis
		}
	}
	return total
}

// BuildFonts returns the font slot files: `fonts:` entries rasterised from a TTF (or
// read from a prebuilt library), plus `libraries.fonts`.
func BuildFonts(p *Project) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, spec := range p.FontSpecs {
		var data []byte
		var err error
		if spec.TTF != "" {
			w, h := spec.Width, spec.Height
			if w == 0 {
				w = h
			}
			if h == 0 {
				h = w
			}
			if w == 0 {
				w, h = 16, 16
			}
			if spec.Table == "gb2312" {
				data, err = buildGB2312Font(spec.TTF, w, h)
			} else {
				data, err = buildCP1251Font(spec.TTF, w, h)
			}
		} else {
			data, err = os.ReadFile(spec.File)
		}
		if err != nil {
			return nil, fmt.Errorf("font %d: %w", spec.ID, err)
		}
		out[fmt.Sprintf("%02d_font.bin", spec.ID)] = data
	}
	for id, path := range p.Fonts {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("font %d: %w", id, err)
		}
		out[fmt.Sprintf("%02d_font.bin", id)] = data
	}
	return out, nil
}
