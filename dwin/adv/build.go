package adv

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/softovick/dwin-go/dwin"
)

// Slot numbers of the special files.
const (
	FileTouch   = 13
	FileDisplay = 14
	FileInit    = 22
)

// InitSize is 128 KiB of VP RAM as words plus the 4 trailing bytes vendor files carry.
const InitSize = 0x20000 + 4

// BuildTouch13 renders 13.bin.
func BuildTouch13(p *Project) ([]byte, error) {
	pages := append([]Page{}, p.Pages...)
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].ID < pages[j].ID })
	var recs [][]byte
	for _, page := range pages {
		for _, w := range page.Touch {
			r, err := touchRecord(page, w)
			if err != nil {
				return nil, fmt.Errorf("page %d: %w", page.ID, err)
			}
			recs = append(recs, r)
		}
	}
	return Build13(recs), nil
}

func touchRecord(page Page, w map[string]any) ([]byte, error) {
	if err := ValidateTouch(w); err != nil {
		return nil, err
	}
	kind := Str(w, "type", "")
	a, err := Area(w, "area", [4]uint16{})
	if err != nil {
		return nil, err
	}
	vp, err := NumOr(w, "vp", 0)
	if err != nil {
		return nil, err
	}
	next := -1
	if _, ok := w["page"]; ok {
		n, err := Num(w["page"])
		if err != nil {
			return nil, err
		}
		next = n
	}
	up := Bool(w, "auto_upload", true)
	switch kind {
	case "key":
		key, err := NumOr(w, "key", 0x30)
		if err != nil {
			return nil, err
		}
		return TouchKey(uint16(page.ID), a, uint16(key), next), nil
	case "return_key":
		key, _ := NumOr(w, "key", 0x30)
		mode, _ := NumOr(w, "vp_mode", 0)
		hold, _ := NumOr(w, "hold", 0)
		return TouchReturnKey(uint16(page.ID), a, uint16(vp), uint16(key), byte(mode),
			byte(hold), up, next), nil
	case "text_input":
		words, _ := NumOr(w, "words", 16)
		size, _ := NumOr(w, "size", 16)
		kb, _ := NumOr(w, "kb_page", page.ID)
		lib, _ := NumOr(w, "lib", 0)
		fontVer, _ := NumOr(w, "size_y", 0)
		col, _ := ColorOr(w, "color", 0xFFFF)
		return TouchTextInput{
			PicID:       uint16(page.ID),
			Area:        a,
			VP:          uint16(vp),
			MaxWords:    byte(words),
			Lib:         byte(lib),
			Font:        byte(size),
			FontVer:     byte(fontVer),
			CursorColor: 0x01, // any non-zero means white, 0x01 matches the Python build
			Color:       col,
			KBPage:      uint16(kb),
			KBArea:      [4]uint16{0, 0, 0xFFFF, 0xFFFF},
			ReturnLen:   true,
			AutoUpload:  up,
			PicNext:     next,
		}.Record(), nil
	case "keyboard":
		// several 16-byte records come out of one widget
		recs := keyboardRecords(uint16(page.ID), a)
		out := make([]byte, 0, len(recs)*16)
		for _, r := range recs {
			out = append(out, r...)
		}
		return out, nil
	case "input":
		limitRaw, _ := w["limit"].([]any)
		var vmin, vmax int32
		if len(limitRaw) == 2 {
			a, _ := Num(limitRaw[0])
			b, _ := Num(limitRaw[1])
			vmin, vmax = int32(a), int32(b)
		}
		kb := [4]uint16{0, 0, 0xFFFF, 0xFFFF}
		in := TouchInput{
			PicID:       uint16(page.ID),
			Area:        a,
			VP:          uint16(vp),
			KBPage:      uint16(page.ID),
			KBArea:      kb,
			Limit:       len(limitRaw) == 2,
			AutoUpload:  up,
			PicNext:     next,
			CursorColor: 0x01, // any non-zero means white, 0x01 matches the Python build
		}
		in.VarType = byte(mustNum(w, "var_type", 0))
		in.NInt = byte(mustNum(w, "digits", 5))
		in.NDot = byte(mustNum(w, "decimals", 0))
		in.Font = byte(mustNum(w, "size", 32))
		in.CursorX = uint16(mustNum(w, "cursor_x", mustNum(w, "x", 0)))
		in.CursorY = uint16(mustNum(w, "cursor_y", mustNum(w, "y", 0)))
		if c, err := ColorOr(w, "color", 0xFFFF); err == nil {
			in.Color = c
		}
		in.VMin, in.VMax = vmin, vmax
		return in.Record(), nil
	case "inc":
		step, _ := NumOr(w, "step", 1)
		lo, _ := NumOr(w, "min", 0)
		hi, _ := NumOr(w, "max", 0xFFFF)
		mode, _ := NumOr(w, "vp_mode", 0)
		delay, _ := NumOr(w, "key_delay", 0)
		return TouchIncremental(uint16(page.ID), a, uint16(vp), uint16(step),
			uint16(lo), uint16(hi), Bool(w, "decrease", false), Bool(w, "wrap", false),
			Bool(w, "once", true), byte(mode), byte(delay), up, next), nil
	case "bit":
		bit, _ := NumOr(w, "bit", 0)
		modes := map[string]byte{"clear": 0, "set": 1, "toggle": 2, "momentary": 3}
		mode, ok := modes[Str(w, "mode", "toggle")]
		if !ok {
			mode = 2
		}
		return TouchBit(uint16(page.ID), a, uint16(vp), byte(bit), mode, up, next), nil
	case "slide":
		prev, _ := NumOr(w, "prev", page.ID)
		nxt, _ := NumOr(w, "next", page.ID)
		speed, _ := NumOr(w, "speed", 0)
		dist, _ := NumOr(w, "distance", 0)
		return TouchPageSlide(uint16(page.ID), a, uint16(prev), uint16(nxt),
			Bool(w, "vertical", false), byte(speed), uint16(dist)), nil
	}
	// every other documented control is packed from the widget tables
	return PackTouch(w["type"], w)
}

func mustNum(m map[string]any, key string, def int) int {
	n, err := NumOr(m, key, def)
	if err != nil {
		return def
	}
	return n
}

// BuildDisplay14 renders 14.bin.
// LanguageVPs assigns one VP block per translation key, in a stable order.
func LanguageVPs(p *Project) map[string]uint16 {
	keys := make([]string, 0, len(p.Languages[p.LangDefault]))
	seen := map[string]bool{}
	for _, texts := range p.Languages {
		for k := range texts {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	out := make(map[string]uint16, len(keys))
	for i, k := range keys {
		out[k] = p.LangVPBase + uint16(i*p.LangVPWords)
	}
	return out
}

// CheckReservedVPs refuses a version VP that would be overwritten.
func CheckReservedVPs(p *Project) error {
	vp := p.VersionVP
	if vp < 0x1000 {
		return fmt.Errorf("version_vp 0x%04X is inside the system area", vp)
	}
	if vp >= 0x1000 && vp <= 0x4FFF {
		return fmt.Errorf("version_vp 0x%04X is inside the curve buffers", vp)
	}
	for key, addr := range LanguageVPs(p) {
		if addr <= vp && vp < addr+uint16(p.LangVPWords) {
			return fmt.Errorf("version_vp 0x%04X overlaps language block %q (0x%04X)", vp, key, addr)
		}
	}
	if _, ok := p.Variables[vp]; ok {
		return fmt.Errorf("version_vp 0x%04X is also a variable", vp)
	}
	reserved := []uint16{p.NoticeProgressVP, p.NoticeTextVP, p.NoticeClearVP,
		p.NoticeUnitVP}
	for i := range p.NoticeLines {
		reserved = append(reserved, p.NoticeLineVP(i))
	}
	for _, addr := range reserved {
		if vp == addr {
			return fmt.Errorf("version_vp 0x%04X is used by the notice page", vp)
		}
	}
	shown := 0
	for _, page := range p.Pages {
		for _, w := range page.Display {
			wv, err := NumOr(w, "vp", -1)
			if err != nil || wv != int(vp) {
				continue
			}
			shown++
			if t := Str(w, "type", ""); t != "data" && t != "hex" {
				return fmt.Errorf("version_vp 0x%04X is displayed by a %q widget", vp, t)
			}
		}
		for _, w := range page.Touch {
			wv, err := NumOr(w, "vp", -1)
			if err == nil && wv == int(vp) {
				return fmt.Errorf("version_vp 0x%04X is written by a touch control", vp)
			}
		}
	}
	if shown > 1 {
		return fmt.Errorf("version_vp 0x%04X is shown by %d widgets", vp, shown)
	}
	return nil
}

// CheckTextFontCells rejects text widgets whose cell differs from the generated library
// they name: the kernel reads glyphs at a fixed stride, so the panel shows shifted
// fragments. Prebuilt libraries carry no cell metadata in the project.
func CheckTextFontCells(p *Project) error {
	cells := map[int][2]int{}
	for _, spec := range p.FontSpecs {
		// A prebuilt library carries no cell metadata: use it only when both dimensions
		// are declared, otherwise a 16x16 default would validate the wrong stride.
		if spec.File != "" && (spec.Width == 0 || spec.Height == 0) {
			continue
		}
		cell, _ := fontCell(p.FontSpecs, spec.ID)
		cells[spec.ID] = cell
	}
	if len(cells) == 0 {
		return nil
	}
	for _, page := range p.Pages {
		for _, w := range page.Display {
			kind, _ := w["type"].(string)
			if kind != "text" && kind != "text_display" {
				continue
			}
			lib, err := NumOr(w, "lib", 0)
			if err != nil {
				return fmt.Errorf("page %d: %w", page.ID, err)
			}
			cell, ok := cells[lib]
			if !ok {
				continue
			}
			size, err := NumOr(w, "size", 32)
			if err != nil {
				return fmt.Errorf("page %d: %w", page.ID, err)
			}
			sizeY, err := NumOr(w, "size_y", size)
			if err != nil {
				return fmt.Errorf("page %d: %w", page.ID, err)
			}
			if got := [2]int{size, sizeY}; got != cell {
				return fmt.Errorf("page %d: text uses font %d cell %v but size %v; "+
					"the kernel would read glyphs at the wrong stride", page.ID, lib, cell, got)
			}
		}
	}
	return nil
}

func BuildDisplay14(p *Project) ([]byte, error) {
	pages := map[int][][]byte{}
	if p.SplashPage != nil {
		recs, err := splashRecords(p)
		if err != nil {
			return nil, err
		}
		pages[0] = recs
	}
	langVPs := LanguageVPs(p)
	for _, page := range p.Pages {
		var recs [][]byte
		vps := langVPs
		for _, w := range page.Display {
			if key, ok := w["lang"]; ok {
				name, _ := key.(string)
				addr, ok := vps[name]
				if !ok {
					return nil, fmt.Errorf("page %d: lang %q is not in languages.table", page.ID, name)
				}
				cp := map[string]any{}
				for k, v := range w {
					cp[k] = v
				}
				cp["vp"] = int(addr)
				if _, ok := cp["type"]; !ok {
					cp["type"] = "text"
				}
				w = cp
			}
			r, err := displayRecord(w)
			if err != nil {
				return nil, fmt.Errorf("page %d: %w", page.ID, err)
			}
			recs = append(recs, r)
		}
		if len(recs) > 0 {
			pages[page.ID] = recs
		}
	}
	if p.NoticePage != nil {
		for _, pg := range p.Pages {
			if pg.ID == int(*p.NoticePage) {
				return nil, fmt.Errorf("notice_page %d collides with a project page", *p.NoticePage)
			}
		}
		recs, err := noticeRecords(p)
		if err != nil {
			return nil, err
		}
		pages[int(*p.NoticePage)] = recs
	}
	if len(pages) == 0 {
		pages[0] = [][]byte{}
	}
	return Build14(pages)
}

// BuildNotice14 renders a 14.bin containing only the notice page. Uploading it first
// makes the progress screen exist even on a panel that never ran this project.
func BuildNotice14(p *Project) ([]byte, error) {
	if p.NoticePage == nil {
		return nil, nil
	}
	recs, err := noticeRecords(p)
	if err != nil {
		return nil, err
	}
	return Build14(map[int][][]byte{int(*p.NoticePage): recs})
}

// NoticeClearWords is the basic-graphics command list that fills the whole screen.
// A graphics widget repaints when its VP changes, so the uploader rewrites this list
// after switching to the notice page.
func NoticeClearWords(p *Project) []uint16 {
	return []uint16{0x0004, 1, 0, 0, uint16(p.Width - 1), uint16(p.Height - 1),
		p.Theme.BG, 0xFF00}
}

// NoticeText is the default label of the generated "updating" page.
const NoticeText = "UPDATING - DO NOT POWER OFF"

// splashClearWords is the basic-graphics command list that fills page 0 with the splash
// background colour.
func splashClearWords(p *Project) []uint16 {
	return []uint16{0x0004, 1, 0, 0, uint16(p.Width - 1), uint16(p.Height - 1),
		p.SplashBG, 0xFF00}
}

// splashRecords builds the optional boot page: a solid background plus up to six text
// lines, no image needed. The kernel always boots page 0; the host leaves it with
// Screens.ShowWorkPage after its UART session is open.
func splashRecords(p *Project) ([][]byte, error) {
	w := p.Width
	clear, err := Graphics(p.SplashClearVP, [4]uint16{0, 0, uint16(w - 1),
		uint16(p.Height - 1)}, false)
	if err != nil {
		return nil, err
	}
	encode := byte(2)
	if p.SplashFont != 0 {
		encode = 0
	}
	recs := [][]byte{clear}
	for i, line := range p.SplashLines {
		y := p.SplashY + i*p.SplashLineGap
		data := CP1251(line)
		x := p.SplashX
		rec, err := Text(p.SplashLineVP(i), uint16(x), uint16(y), p.SplashColor,
			[4]uint16{uint16(x), uint16(y), uint16(w), uint16(y + p.SplashLineGap)},
			uint16(len(data)), byte(p.SplashSize[0]), byte(p.SplashSize[1]),
			byte(p.SplashFont), encode, 0, 0, true, 0)
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

// noticeRecords builds the "updating, do not touch" screen: text and a bar only (font 0#
// lives in the kernel), so it keeps rendering while the image library is rewritten.
// dataAlign maps the YAML align name to the data widget's flag bits (0 left, 1 right, 2 centre).
func dataAlign(name string) byte {
	switch name {
	case "right":
		return 1
	case "center":
		return 2
	}
	return 0
}

func noticeRecords(p *Project) ([][]byte, error) {
	w, h := p.Width, p.Height
	mid := h / 2
	pv, cv := p.NoticeProgressVP, p.NoticeClearVP
	// A page without a background image does not clear the framebuffer, so a filled
	// rectangle from the graphics widget clears it - and unlike an image it survives
	// while 32.icl is being rewritten.
	clear, err := Graphics(cv, [4]uint16{0, 0, uint16(w - 1), uint16(h - 1)}, false)
	if err != nil {
		return nil, err
	}
	cyr := p.NoticeFont != 0
	var lib []byte
	if cyr {
		// a project without font specs (tests) just gets x = 0
		if files, err := BuildFonts(p); err == nil {
			lib = files[fmt.Sprintf("%02d_font.bin", p.NoticeFont)]
		}
	}
	// spacing sets the fixed-pitch bit: with automatic spacing the kernel trims each
	// glyph's blank columns, which renders "UPDATING" as "UPDATI NG" (seen on hardware).
	// Mode 0 reads a generated CP1251 library through Font1_ID; mode 2 reads the kernel
	// ASCII font as Font_X/2 wide glyphs, which alone survives its library being replaced.
	encode := byte(2)
	if cyr {
		encode = 0
	}
	step := p.NoticeSize[1] + 6
	top := mid - 84
	var titles [][]byte
	for i, line := range p.NoticeLines {
		y := top + i*step
		data := CP1251(line)
		// The kernel's centre mode does not centre reliably and it trims blank columns,
		// so the offset comes from the real glyph widths of our library.
		x := 0
		if lib != nil {
			x = max(0, (w-TextWidth(lib, data, p.NoticeSize[0], p.NoticeSize[1], p.NoticeDis))/2)
		}
		rec, err := Text(p.NoticeLineVP(i), uint16(x), uint16(y), p.Theme.Ink,
			[4]uint16{uint16(x), uint16(y), uint16(w), uint16(y + step)},
			uint16(len(data)), byte(p.NoticeSize[0]), byte(p.NoticeSize[1]),
			byte(p.NoticeFont), encode, 0, 0, true, byte(p.NoticeDis))
		if err != nil {
			return nil, err
		}
		titles = append(titles, rec)
	}
	// the percentage and the bar sit below the last title line, whatever its count is
	pctY := max(top+len(titles)*step+4, mid-20)
	// The bar fills its box opaquely, so anything inside it disappears (seen on hardware
	// as "indicator shown, number missing"); 48 px of separation keeps the number visible,
	// and the bar is drawn first so it cannot cover the number.
	bar, err := Bar(pv, [4]uint16{uint16(w/2 - 60), uint16(pctY + 48), uint16(w/2 + 60),
		uint16(pctY + 72)}, p.Theme.Accent, p.Theme.Track, p.Theme.Ink, 0, 100, 0, false, 0)
	if err != nil {
		return nil, err
	}
	// The kernel font at size 24 advances a full 24 px per glyph. The unit is a separate
	// text widget: the data widget clips the last column of its own unit (a half "%").
	pctX := max(0, (w-4*24)/2)
	unitX := pctX + 3*24 + 6
	pct, err := Data(pv, uint16(pctX), uint16(pctY), p.Theme.Ink, 24, 3, 0, 0, 1, false, "", 0)
	if err != nil {
		return nil, err
	}
	// wide box so the glyph is not clipped at its cell edge
	unit, err := Text(p.NoticeUnitVP, uint16(unitX), uint16(pctY), p.Theme.Ink,
		[4]uint16{uint16(unitX), uint16(pctY), uint16(min(w, unitX+40)),
			uint16(pctY + 30)}, 1, 48, 24, 0, 2, 0, 0, false, 0)
	if err != nil {
		return nil, err
	}
	return append(append([][]byte{clear}, append(titles, bar)...), pct, unit), nil
}

func displayRecord(w map[string]any) ([]byte, error) {
	if err := ValidateDisplay(w); err != nil {
		return nil, err
	}
	kind := Str(w, "type", "")
	vp, _ := NumOr(w, "vp", 0)
	x, _ := NumOr(w, "x", 0)
	y, _ := NumOr(w, "y", 0)
	switch kind {
	case "icon":
		lo, hi, lib := 0, 0, 48
		if arr, ok := w["icon"].([]any); ok && len(arr) == 3 {
			lo, _ = Num(arr[0])
			hi, _ = Num(arr[1])
			lib, _ = Num(arr[2])
		}
		return Icon(uint16(vp), uint16(x), uint16(y), uint16(mustNum(w, "min", 0)),
			uint16(mustNum(w, "max", 100)), uint16(lo), uint16(hi), byte(lib),
			byte(mustNum(w, "mode", 0)), byte(mustNum(w, "layer", 0)),
			byte(mustNum(w, "icon_gamma", 0)), byte(mustNum(w, "pic_gamma", 0)),
			byte(mustNum(w, "filter", 0)))
	case "data":
		c, err := ColorOr(w, "color", 0xFFFF)
		if err != nil {
			return nil, err
		}
		align := Str(w, "align", "left")
		return Data(uint16(vp), uint16(x), uint16(y), c, byte(mustNum(w, "size", 32)),
			byte(mustNum(w, "digits", 5)), byte(mustNum(w, "decimals", 0)),
			byte(mustNum(w, "var_type", 0)), dataAlign(align),
			Bool(w, "zeros", false), Str(w, "unit", ""), byte(mustNum(w, "lib", 0)))
	case "text":
		c, err := ColorOr(w, "color", 0xFFFF)
		if err != nil {
			return nil, err
		}
		box, err := Area(w, "box", [4]uint16{uint16(x), uint16(y), 100, 40})
		if err != nil {
			return nil, err
		}
		size := mustNum(w, "size", 32)
		sy := mustNum(w, "size_y", size)
		// 0 = left/top, 1 = right/bottom, 2 = center/middle (measured)
		aligns := map[string]byte{"left": 0, "right": 1, "center": 2}
		vals := map[string]byte{"top": 0, "bottom": 1, "middle": 2}
		return Text(uint16(vp), uint16(x), uint16(y), c, box, uint16(mustNum(w, "length", 64)),
			byte(size), byte(sy), byte(mustNum(w, "lib", 0)), byte(mustNum(w, "encode", 2)),
			aligns[Str(w, "align", "left")], vals[Str(w, "valign", "top")],
			Bool(w, "spacing", false), byte(mustNum(w, "text_dis", 0)))
	case "rtc":
		c, err := ColorOr(w, "color", 0xFFFF)
		if err != nil {
			return nil, err
		}
		return RTC(uint16(x), uint16(y), c, byte(mustNum(w, "size", 32)),
			Str(w, "format", "Y-M-D H:Q:S"))
	case "hex":
		c, err := ColorOr(w, "color", 0xFFFF)
		if err != nil {
			return nil, err
		}
		return HexData(uint16(vp), uint16(x), uint16(y), c, byte(mustNum(w, "bytes", 4)),
			Bool(w, "bcd", false), byte(mustNum(w, "size", 16)), 0)
	case "bar":
		box, err := Area(w, "box", [4]uint16{uint16(x), uint16(y), 100, 20})
		if err != nil {
			return nil, err
		}
		fg, _ := ColorOr(w, "fg", 0x07E0)
		bg, _ := ColorOr(w, "bg", 0x2104)
		bd, _ := ColorOr(w, "border", 0xFFFF)
		dirs := map[string]byte{"right": 0, "left": 1, "up": 2, "down": 3}
		return Bar(uint16(vp), box, fg, bg, bd, uint16(mustNum(w, "min", 0)),
			uint16(mustNum(w, "max", 100)), dirs[Str(w, "direction", "right")],
			Bool(w, "report_percent", false), uint16(mustNum(w, "vp_rt", 0)))
	case "curve":
		box, err := Area(w, "box", [4]uint16{uint16(x), uint16(y), 100, 100})
		if err != nil {
			return nil, err
		}
		c, _ := ColorOr(w, "color", 0xFFE0)
		return Curve(box, byte(mustNum(w, "channel", 0)), c,
			uint16(mustNum(w, "y_central", 0)), uint16(mustNum(w, "vd_central", 0)),
			uint16(mustNum(w, "mul_y", 256)), byte(mustNum(w, "step", 1)),
			byte(mustNum(w, "width", 0)), byte(mustNum(w, "mode", 0)),
			Bool(w, "points_only", false))
	case "brightness":
		return Brightness(uint16(vp), byte(mustNum(w, "mode", 1)),
			byte(mustNum(w, "max_level", 64)))
	}
	// every other documented control is packed from the widget tables
	return PackDisplay(w["type"], w)
}

// BuildInit22 renders 22.bin: the word for VP n lives at byte offset n*2.
func BuildInit22(p *Project) ([]byte, error) {
	buf := make([]byte, InitSize)
	values := map[uint16]any{}
	for vp, v := range p.Variables {
		values[vp] = v
	}
	if _, ok := values[p.VersionVP]; !ok {
		values[p.VersionVP] = int(p.Version) // the host compares this word before flashing
	}
	// The default language is preloaded so the panel shows its labels right after a flash,
	// without waiting for the host to connect: init values apply at every power-up.
	for key, vp := range LanguageVPs(p) {
		if text := p.Languages[p.LangDefault][key]; text != "" {
			if _, exists := values[vp]; !exists {
				values[vp] = text
			}
		}
	}
	if p.NoticePage != nil {
		// one VP per line; 0x20 apart skips the graphics list at +0x10
		for i, line := range p.NoticeLines {
			if _, ok := values[p.NoticeLineVP(i)]; !ok {
				values[p.NoticeLineVP(i)] = line
			}
		}
		if _, ok := values[p.NoticeUnitVP]; !ok {
			values[p.NoticeUnitVP] = "%"
		}
	}
	if p.SplashPage != nil {
		for i, line := range p.SplashLines {
			if _, ok := values[p.SplashLineVP(i)]; !ok {
				values[p.SplashLineVP(i)] = line
			}
		}
	}
	for vp, value := range values {
		var data []byte
		switch v := value.(type) {
		case map[string]any:
			enc := Str(v, "encoding", "cp1251")
			if enc != "cp1251" {
				return nil, fmt.Errorf("variable 0x%04X: unsupported encoding %q (only cp1251)",
					vp, enc)
			}
			text, ok := v["text"].(string)
			if !ok {
				return nil, fmt.Errorf("variable 0x%04X: `text` must be a string", vp)
			}
			data = CP1251(text)
		case string:
			// the panel renders these with a generated 8-bit CP1251 font
			data = CP1251(v)
		default:
			n, err := Num(v)
			if err != nil {
				return nil, fmt.Errorf("variable 0x%04X: %w", vp, err)
			}
			data = []byte{byte(n >> 8), byte(n)}
		}
		at := int(vp) * 2
		copy(buf[at:], data)
	}
	if p.NoticePage != nil {
		writeWords(buf, p.NoticeClearVP, NoticeClearWords(p))
	}
	if p.SplashPage != nil {
		writeWords(buf, p.SplashClearVP, splashClearWords(p))
	}
	return buf, nil
}

// writeWords stores a big-endian word list at VP `vp` in the init buffer.
func writeWords(buf []byte, vp uint16, words []uint16) {
	at := int(vp) * 2
	for i, w := range words {
		buf[at+2*i] = byte(w >> 8)
		buf[at+2*i+1] = byte(w)
	}
}

// BuildBackgroundICL renders the primary background image library.
func BuildBackgroundICL(p *Project) ([]byte, error) {
	libs, err := BuildBackgroundICLs(p)
	if err != nil {
		return nil, err
	}
	return libs[p.BackgroundICL], nil
}

// BuildBackgroundICLs renders one or two background libraries. With
// background_icl2 unset the result is exactly the old single-library build.
func BuildBackgroundICLs(p *Project) (map[int][]byte, error) {
	files := map[int]string{}
	for id, path := range p.Backgrounds {
		files[id] = path
	}
	for _, page := range p.Pages {
		if page.Image != "" {
			files[page.ID] = page.Image
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	split := p.BackgroundSplit
	if p.AutoSplit {
		if one, err := buildBackgroundGroup(p, files); err == nil {
			p.BackgroundICL2, p.BackgroundSplit = 0, 0
			return map[int][]byte{p.BackgroundICL: one}, nil
		}
		cut, err := splitByCapacity(p, files)
		if err != nil {
			return nil, err
		}
		split, p.BackgroundSplit = cut, cut
	}
	if p.BackgroundICL2 == 0 || split == 0 {
		bg, err := buildBackgroundGroup(p, files)
		if err != nil {
			return nil, err
		}
		return map[int][]byte{p.BackgroundICL: bg}, nil
	}
	first, second := map[int]string{}, map[int]string{}
	for id, path := range files {
		if id < split {
			first[id] = path
		} else {
			second[id] = path
		}
	}
	// Page 0 is the transition page: 0x00DF redraws the *current* page from the new
	// library, so it must exist in both libraries while the ICL is switched.
	if path, ok := files[0]; ok {
		second[0] = path
	}
	bg1, err := buildBackgroundGroup(p, first)
	if err != nil {
		return nil, fmt.Errorf("background_icl %d: %w", p.BackgroundICL, err)
	}
	bg2, err := buildBackgroundGroup(p, second)
	if err != nil {
		return nil, fmt.Errorf("background_icl2 %d: %w", p.BackgroundICL2, err)
	}
	return map[int][]byte{p.BackgroundICL: bg1, p.BackgroundICL2: bg2}, nil
}

// buildBackgroundGroup encodes one background library, quality-laddered to fit the
// panel's per-image limit and then checked against one 256 KiB flash slot.
func buildBackgroundGroup(p *Project, files map[int]string) ([]byte, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("background split leaves an empty image library")
	}
	limit, err := ImageLimitFor(p.ImageLimit)
	if err != nil {
		return nil, err
	}
	encoded := map[int][]byte{}
	for id, path := range files {
		img, err := loadImage(path, image.Pt(p.Width, p.Height))
		if err != nil {
			return nil, err
		}
		jpg, err := encodeOptimised(img, p.JPEGQuality, limit, p.JPEGMinQuality, false)
		if err != nil {
			return nil, fmt.Errorf("image %d: %w", id, err)
		}
		encoded[id] = jpg
	}
	blob, err := BuildICL(encoded, limit)
	if err != nil {
		return nil, err
	}
	if len(blob) > dwin.FlashSlot {
		return nil, fmt.Errorf("background library is %d bytes, one flash slot is %d; "+
			"lower jpeg_quality or split the pages with background_icl2", len(blob), dwin.FlashSlot)
	}
	return blob, nil
}

// splitByCapacity picks the first page id for the second library so both groups fit a
// 256 KiB slot. Page 0 is always duplicated into the second group.
func splitByCapacity(p *Project, files map[int]string) (int, error) {
	ids := make([]int, 0, len(files))
	for id := range files {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	if len(ids) < 2 {
		return 0, fmt.Errorf("auto_split needs at least two page images")
	}
	for _, cut := range ids[1:] {
		first, second := map[int]string{}, map[int]string{}
		for _, id := range ids {
			if id < cut {
				first[id] = files[id]
			} else {
				second[id] = files[id]
			}
		}
		if path, ok := files[0]; ok {
			second[0] = path
		}
		if _, err := buildBackgroundGroup(p, first); err != nil {
			continue
		}
		if _, err := buildBackgroundGroup(p, second); err != nil {
			continue
		}
		return cut, nil
	}
	return 0, fmt.Errorf("background art does not fit two flash slots; reduce quality or pages")
}

// BuildIconICL renders the icon library (icons may shrink to fit).
func BuildIconICL(p *Project) ([]byte, error) {
	if len(p.Icons) == 0 {
		return nil, nil
	}
	limit, err := ImageLimitFor(p.ImageLimit)
	if err != nil {
		return nil, err
	}
	encoded := map[int][]byte{}
	for id, path := range p.Icons {
		img, err := loadImage(path, image.Point{})
		if err != nil {
			return nil, err
		}
		jpg, err := encodeOptimised(img, p.JPEGQualityIcons, limit, p.JPEGMinQuality, true)
		if err != nil {
			return nil, fmt.Errorf("icon %d: %w", id, err)
		}
		encoded[id] = jpg
	}
	return BuildICL(encoded, limit)
}

func loadImage(path string, size image.Point) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if b := img.Bounds(); size.X > 0 && (b.Dx() != size.X || b.Dy() != size.Y) {
		return resize(img, size), nil
	}
	return img, nil
}

// BuildCfg renders T5LCFG.CFG.
func BuildCfg(p *Project) ([]byte, error) {
	c, err := NewCfg(p.CfgBase, 0x30)
	if err != nil {
		return nil, err
	}
	baud := mustNum(p.Settings, "baud", 115200)
	c.Flags(Bool(p.Settings, "crc", false), Bool(p.Settings, "music", false),
		Bool(p.Settings, "load_22", true), Bool(p.Settings, "auto_upload", true),
		Bool(p.Settings, "touch_sound", false), Bool(p.Settings, "standby", false),
		p.Direction)
	c.BackgroundICL(p.BackgroundICL)
	c.WaeFile(mustNum(p.Settings, "wae", 0))
	c.Backlight(mustNum(p.Settings, "brightness", 100), mustNum(p.Settings, "standby_brightness", 10),
		mustNum(p.Settings, "wake_10ms", 3000))
	c.InitFile(FileInit)
	if err := c.Baud(baud); err != nil {
		return nil, err
	}
	return c.Bytes(0x30), nil
}

// Files returns the download files keyed by name.
func Files(p *Project) (map[string][]byte, error) {
	out := map[string][]byte{}
	t13, err := BuildTouch13(p)
	if err != nil {
		return nil, err
	}
	out["13_touch.bin"] = t13
	t14, err := BuildDisplay14(p)
	if err != nil {
		return nil, err
	}
	out["14_display.bin"] = t14
	t22, err := BuildInit22(p)
	if err != nil {
		return nil, err
	}
	out["22_init.bin"] = t22
	bgs, err := BuildBackgroundICLs(p)
	if err != nil {
		return nil, err
	}
	for id, bg := range bgs {
		if bg != nil {
			out[fmt.Sprintf("%02d_background.icl", id)] = bg
		}
	}
	if ic, err := BuildIconICL(p); err != nil {
		return nil, err
	} else if ic != nil {
		out[fmt.Sprintf("%02d_icons.icl", p.IconICL)] = ic
	}
	// one file id is one fixed 256 KB flash subspace: a bigger file would run into the
	// next slot instead of failing, so refuse it at build time
	for name, data := range out {
		if len(data) > dwin.FlashSlot {
			return nil, fmt.Errorf("%s: %d bytes does not fit one %d KB flash slot; "+
				"shrink the art, drop pages or split them into another project",
				name, len(data), dwin.FlashSlot/1024)
		}
	}
	cfg, err := BuildCfg(p)
	if err != nil {
		return nil, err
	}
	out["T5LCFG.CFG"] = cfg
	fonts, err := BuildFonts(p)
	if err != nil {
		return nil, err
	}
	for name, data := range fonts {
		out[name] = data
	}
	return out, nil
}

// WriteDWINSet writes every generated file into dir.
// LanguageJSON is the map the runtime needs: key -> VP plus every language's text.
func LanguageJSON(p *Project) ([]byte, error) {
	if p.Languages == nil {
		return nil, nil
	}
	payload := map[string]any{
		"default":   p.LangDefault,
		"vps":       LanguageVPs(p),
		"languages": p.Languages,
		// the runtime compares this with the panel before flashing, see dwin-demo
		"version":    int(p.Version),
		"version_vp": int(p.VersionVP),
		// the canvas the firmware draws: a runtime refuses a panel of another size
		"screen": []int{p.Width, p.Height},
	}
	if p.NoticePage != nil {
		payload["notice_page"] = int(*p.NoticePage)
		payload["notice_progress_vp"] = int(p.NoticeProgressVP)
		kept := make([]int, 0, len(p.KeepSlots))
		for slot := range p.KeepSlots {
			kept = append(kept, slot)
		}
		sort.Ints(kept)
		payload["keep_slots"] = kept
	}
	return json.MarshalIndent(payload, "", "  ")
}

// PageICLs maps every page to the background library that carries its image.
// Projects without background_icl2 keep the single old library for all pages.
func PageICLs(p *Project) map[int]int {
	out := make(map[int]int, len(p.Pages))
	for _, page := range p.Pages {
		out[page.ID] = p.BackgroundICL
		if p.BackgroundICL2 != 0 && page.ID >= p.BackgroundSplit {
			out[page.ID] = p.BackgroundICL2
		}
	}
	return out
}

// splashManifest is the `splash` block of ui.json, or nil when the boot page is disabled.
func splashManifest(p *Project) any {
	if p.SplashPage == nil {
		return nil
	}
	return map[string]any{"page": int(*p.SplashPage), "work_page": int(p.SplashWorkPage)}
}

// UIManifest is the runtime contract: page ID -> background ICL. The controller uses it
// to switch the library before SetPage; no app-side page/ICL table is needed.
func UIManifest(p *Project) ([]byte, error) {
	payload := map[string]any{
		"screen":           []int{p.Width, p.Height},
		"direction":        p.Direction,
		"primary_icl":      p.BackgroundICL,
		"background_icl2":  p.BackgroundICL2,
		"background_split": p.BackgroundSplit,
		"pages":            PageICLs(p),
		"splash":           splashManifest(p),
	}
	return json.MarshalIndent(payload, "", "  ")
}

func WriteDWINSet(p *Project, dir string) ([]string, error) {
	if err := CheckReservedVPs(p); err != nil {
		return nil, err
	}
	if err := CheckTextFontCells(p); err != nil {
		return nil, err
	}
	files, err := Files(p)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var written []string
	if blob, err := LanguageJSON(p); err != nil {
		return nil, err
	} else if blob != nil {
		path := filepath.Join(filepath.Dir(dir), "lang.json")
		if err := os.WriteFile(path, blob, 0o644); err != nil {
			return nil, err
		}
		written = append(written, path)
	}
	if blob, err := UIManifest(p); err != nil {
		return nil, err
	} else {
		path := filepath.Join(filepath.Dir(dir), "ui.json")
		if err := os.WriteFile(path, blob, 0o644); err != nil {
			return nil, err
		}
		written = append(written, path)
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return written, err
		}
		written = append(written, path)
	}
	// previews live next to DWIN_SET (like lang.json) so a build can be eyeballed
	previews, err := WritePreviews(p, filepath.Join(filepath.Dir(dir), "preview"))
	if err != nil {
		return written, err
	}
	return append(written, previews...), nil
}

// Upload pushes the generated files to a panel over UART, showing the notice page.
// It returns the slots listed in `keep_slots`: those are written after the 14.bin reboot
// and before that page comes up, because it draws its title with them.
func Upload(d *dwin.Display, p *Project, delayMS int) ([]int, error) {
	return UploadWithProgress(d, p, delayMS, nil)
}

// UploadWithProgress is Upload with a per-block progress callback. The order is the one
// that survived hardware testing: frozen GUI, the full 14.bin, reset and wait, keep_slots,
// notice page, then touch/init/fonts/images. Writing 14.bin while the GUI is running
// leaves VP 0x00AA stuck, so the full table is written once with the GUI frozen and a
// fresh boot. Progress is updated after every 32 KiB block.
func UploadWithProgress(d *dwin.Display, p *Project, delayMS int,
	progress func(done, total int)) ([]int, error) {
	if err := d.WaitIdle(); err != nil {
		return nil, err
	}
	delay := delayMS
	if delay <= 0 {
		delay = dwin.DefaultDelayMS
	}
	files, err := Files(p)
	if err != nil {
		return nil, err
	}
	bgs, err := BuildBackgroundICLs(p)
	if err != nil {
		return nil, err
	}
	slots := map[string]int{
		"13_touch.bin":                           FileTouch,
		"14_display.bin":                         FileDisplay,
		"22_init.bin":                            FileInit,
		fmt.Sprintf("%02d_icons.icl", p.IconICL): p.IconICL,
	}
	for id := range bgs {
		slots[fmt.Sprintf("%02d_background.icl", id)] = id
	}
	for name := range files {
		if id, ok := strings.CutSuffix(name, "_font.bin"); ok {
			if slot, err := strconv.Atoi(id); err == nil {
				slots[name] = slot
			}
		}
	}
	var items, keep []dwin.SlotData
	var fullDisplay []byte
	for name, data := range files {
		slot, ok := slots[name]
		if !ok {
			continue // the CFG cannot be written over UART
		}
		if slot == FileDisplay {
			fullDisplay = data
			continue // written on its own after the GUI is frozen
		}
		it := dwin.SlotData{Slot: slot, Data: data}
		if p.KeepSlots[slot] {
			// written before the notice page: it draws with these, and a panel that never
			// ran this project holds another project's font there (Cyrillic as boxes)
			keep = append(keep, it)
			continue
		}
		items = append(items, it)
	}
	if fullDisplay == nil {
		return nil, fmt.Errorf("project %q has no display table", p.Name)
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].Slot < keep[j].Slot })
	sort.SliceStable(items, func(i, j int) bool { return items[i].Slot < items[j].Slot })
	var progressVP *uint16
	if p.NoticePage != nil {
		vp := p.NoticeProgressVP
		progressVP = &vp
	}
	// The full 14.bin goes first, on a fresh boot with the GUI frozen; writing it while
	// the GUI draws from flash wedges VP 0x00AA. Python on hardware completed it in 6.3 s.
	if err := d.StopRefresh(); err != nil {
		return nil, err
	}
	if err := d.UploadSlot(FileDisplay, fullDisplay, delay); err != nil {
		return nil, err
	}
	// The full table is only valid after a reboot; commands sent during boot are lost.
	if err := d.Reset(); err != nil {
		return nil, err
	}
	if !d.WaitReady(15 * time.Second) {
		return nil, fmt.Errorf("panel did not answer version reads after the update")
	}
	var lines []dwin.NoticeLine
	if p.NoticePage != nil {
		lines = make([]dwin.NoticeLine, 0, len(p.NoticeLines))
		for i, line := range p.NoticeLines {
			lines = append(lines, dwin.NoticeLine{VP: p.NoticeLineVP(i), Text: CP1251(line)})
		}
		// The page is in the freshly written 14.bin: show it before the font so the blank
		// interval is just the 14.bin write, then redraw with the new font.
		if err := d.ShowNotice(uint16(*p.NoticePage), p.NoticeProgressVP,
			p.NoticeClearVP, NoticeClearWords(p), lines); err != nil {
			return nil, err
		}
	}
	for _, it := range keep {
		if err := d.UploadSlot(it.Slot, it.Data, delay); err != nil {
			return nil, err
		}
	}
	if p.NoticePage != nil {
		if err := d.ShowNotice(uint16(*p.NoticePage), p.NoticeProgressVP,
			p.NoticeClearVP, NoticeClearWords(p), lines); err != nil {
			return nil, err
		}
	}
	if _, err := d.UploadFiles(items, delay, nil, progressVP, progress); err != nil {
		return nil, err
	}
	if err := d.EndUpdate(); err != nil {
		return nil, err
	}
	kept := make([]int, 0, len(p.KeepSlots))
	for slot := range p.KeepSlots {
		kept = append(kept, slot)
	}
	sort.Ints(kept)
	return kept, nil
}

// resize is a nearest-neighbour scale: adequate for demo pages, no extra dependency.
func resize(src image.Image, size image.Point) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
	sb := src.Bounds()
	for y := 0; y < size.Y; y++ {
		sy := sb.Min.Y + y*sb.Dy()/size.Y
		for x := 0; x < size.X; x++ {
			sx := sb.Min.X + x*sb.Dx()/size.X
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// keyboardRows is the pad layout: digits, three letter rows, then the extra keys.
var keyboardRows = []string{"1234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm"}

// keyShift is the shifted pair of the top row; letters use their own upper case.
var keyShift = map[rune]rune{'1': '!', '2': '@', '3': '#', '4': '$', '5': '%',
	'6': '^', '7': '&', '8': '*', '9': '(', '0': ')'}

// keyCode builds the two-byte key code: low byte the normal character, high byte its
// shifted pair. The panel treats a zero high byte as a disabled key.
func keyCode(ch rune) uint16 {
	shifted, ok := keyShift[ch]
	if !ok {
		shifted = unicode.ToUpper(ch)
	}
	return uint16(shifted)<<8 | uint16(ch)
}

// keyboardRecords expands a `keyboard` widget into one basic touch key per character.
// The text input control reads the panel's exchange area, so the keys only carry the pair.
func keyboardRecords(picID uint16, a [4]uint16) [][]byte {
	extra := []struct {
		label string
		code  uint16
	}{{" ", 0x2020}, {"<-", 0x00F2}, {"OK", 0x00F1}}
	rows := len(keyboardRows) + 1
	kh := (a[3] - a[1]) / uint16(rows)
	var out [][]byte
	for r := 0; r < rows; r++ {
		y0 := a[1] + uint16(r)*kh
		y1 := a[1] + uint16(r+1)*kh - 2
		cells := len(extra)
		if r < len(keyboardRows) {
			cells = len(keyboardRows[r])
		}
		kw := (a[2] - a[0]) / uint16(cells)
		for i := 0; i < cells; i++ {
			x0 := a[0] + uint16(i)*kw
			x1 := a[0] + uint16(i+1)*kw - 2
			var code uint16
			if r < len(keyboardRows) {
				code = keyCode(rune(keyboardRows[r][i]))
			} else {
				code = extra[i].code
			}
			out = append(out, TouchKey(picID, [4]uint16{x0, y0, x1, y1}, code, -1))
		}
	}
	return out
}
