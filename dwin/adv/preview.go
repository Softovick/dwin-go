package adv

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
)

// WritePreviews renders one PNG per page into dir: the background that goes into the
// image library with the text widgets drawn on top, using the project's own font library
// and the default language. That is what the panel shows once the runtime has written the
// language block, so a build can be eyeballed without flashing anything.
//
// Values, bars and curves are runtime data and keep their frames only; widgets that use
// the kernel font (`lib: 0`, `encode: 2`) are skipped, since that font lives in the panel.
func WritePreviews(p *Project, dir string) ([]string, error) {
	files, err := Files(p)
	if err != nil {
		return nil, err
	}
	backgrounds, err := BuildBackgroundICLs(p)
	if err != nil {
		return nil, err
	}
	images := map[int][]byte{}
	for id := range backgrounds {
		bg := files[fmt.Sprintf("%02d_background.icl", id)]
		if len(bg) == 0 {
			continue
		}
		part, err := ParseICL(bg)
		if err != nil {
			return nil, err
		}
		for pageID, data := range part {
			images[pageID] = data
		}
	}
	if len(images) == 0 {
		return nil, nil // no image library: nothing to put a page preview on
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	texts := p.Languages[p.LangDefault]
	var written []string
	pages := append([]Page(nil), p.Pages...)
	sort.Slice(pages, func(i, j int) bool { return pages[i].ID < pages[j].ID })
	for _, page := range pages {
		jpegData, ok := images[page.ID]
		if !ok {
			continue
		}
		src, err := jpeg.Decode(bytes.NewReader(jpegData))
		if err != nil {
			return written, err
		}
		canvas := image.NewRGBA(image.Rect(0, 0, p.Width, p.Height))
		draw.Draw(canvas, canvas.Bounds(), src, src.Bounds().Min, draw.Src)
		if err := drawPageText(canvas, p, page, texts); err != nil {
			return written, err
		}
		path := filepath.Join(dir, fmt.Sprintf("page%d.png", page.ID))
		fh, err := os.Create(path)
		if err != nil {
			return written, err
		}
		err = png.Encode(fh, canvas)
		fh.Close()
		if err != nil {
			return written, err
		}
		written = append(written, path)
	}
	return written, nil
}

// drawPageText blits the text widgets of one page, advancing like the kernel: each glyph
// is trimmed to its ink columns, then one pixel and the glyph's own gap follow.
func drawPageText(canvas *image.RGBA, p *Project, page Page, texts map[string]string) error {
	for _, widget := range page.Display {
		if kind, _ := widget["type"].(string); kind != "text" {
			continue
		}
		text, err := widgetText(p, widget, texts)
		if err != nil {
			return err
		}
		if text == "" {
			continue
		}
		lib, cell, err := widgetFont(p, widget)
		if err != nil {
			return err
		}
		if lib == nil {
			continue // kernel font: not ours to draw
		}
		x, _ := Num(widget["x"])
		y, _ := Num(widget["y"])
		rgb, err := ColorOr(widget, "color", 0xFFFF)
		if err != nil {
			return err
		}
		drawGlyphs(canvas, lib, CP1251(text), x, y, cell[0], cell[1], rgbToColor(rgb))
	}
	return nil
}

// widgetText is the string the widget shows: its `lang:` entry in the default language,
// or the initial value of its `vp:` when the project seeds variables at build time.
func widgetText(p *Project, widget map[string]any, texts map[string]string) (string, error) {
	if key, ok := widget["lang"].(string); ok {
		return texts[key], nil
	}
	vp, ok := widget["vp"]
	if !ok {
		return "", nil
	}
	n, err := Num(vp)
	if err != nil {
		return "", err
	}
	if value, ok := p.Variables[uint16(n)]; ok {
		if s, ok := value.(string); ok {
			return s, nil
		}
	}
	return "", nil
}

// widgetFont returns the library bytes and cell of the widget's font, or nil for the
// kernel font (lib 0) and for 2-byte encodings that library does not carry.
func widgetFont(p *Project, widget map[string]any) ([]byte, [2]int, error) {
	lib := 0
	if v, ok := widget["lib"]; ok {
		n, err := Num(v)
		if err != nil {
			return nil, [2]int{}, err
		}
		lib = n
	}
	if lib == 0 {
		return nil, [2]int{}, nil
	}
	encode := 0
	if v, ok := widget["encode"]; ok {
		n, err := Num(v)
		if err != nil {
			return nil, [2]int{}, err
		}
		encode = n
	}
	if encode == 2 {
		return nil, [2]int{}, nil // kernel font again
	}
	cell := [2]int{16, 16}
	if v, ok := widget["size"]; ok {
		n, err := Num(v)
		if err != nil {
			return nil, cell, err
		}
		cell[0] = n
	}
	cell[1] = cell[0]
	if v, ok := widget["size_y"]; ok {
		n, err := Num(v)
		if err != nil {
			return nil, cell, err
		}
		cell[1] = n
	}
	for _, spec := range p.FontSpecs {
		if spec.ID != lib || spec.File == "" {
			continue
		}
		data, err := os.ReadFile(spec.File)
		if err != nil {
			return nil, cell, err
		}
		return data, cell, nil
	}
	return nil, cell, nil
}

// drawGlyphs paints `data` at x,y from an 8-bit library, mimicking the kernel's advance.
func drawGlyphs(dst *image.RGBA, lib, data []byte, x, y, w, h int, pen color.RGBA) {
	rowBytes := (w + 7) / 8
	cell := rowBytes * h
	at := x
	for _, code := range data {
		if code == 0x20 {
			at += 5
			continue
		}
		first, last := glyphCols(lib, code, w, h)
		if first < 0 {
			at++ // blank glyph: the kernel still advances one pixel
			continue
		}
		base := int(code) * cell
		for col := first; col <= last; col++ {
			for row := 0; row < h; row++ {
				i := base + row*rowBytes + col/8
				if i < len(lib) && lib[i]&(0x80>>(col%8)) != 0 {
					dst.Set(at+col-first, y+row, pen)
				}
			}
		}
		at += last - first + 2
	}
}

// rgbToColor expands an RGB565 word to a colour.
func rgbToColor(v uint16) color.RGBA {
	r := uint8((v >> 11) & 0x1F)
	g := uint8((v >> 5) & 0x3F)
	b := uint8(v & 0x1F)
	return color.RGBA{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2, 0xFF}
}
