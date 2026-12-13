package adv

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTouchRecordSizes(t *testing.T) {
	area := [4]uint16{10, 10, 100, 60}
	cases := []struct {
		name string
		got  []byte
		want int
	}{
		{"key", TouchKey(0, area, 0x31, -1), 16},
		{"return_key", TouchReturnKey(0, area, 0x1000, 0x31, 0, 0, true, -1), 32},
		{"inc", TouchIncremental(0, area, 0x1000, 1, 0, 100, false, false, true, 0, 0, true, -1), 32},
		{"bit", TouchBit(0, area, 0x1000, 0, 2, true, -1), 32},
		{"slide", TouchPageSlide(0, area, 0, 1, false, 0, 0), 32},
	}
	for _, c := range cases {
		if len(c.got) != c.want {
			t.Errorf("%s: %d bytes, want %d", c.name, len(c.got), c.want)
		}
	}
	in := TouchInput{Area: area}
	if got := len(in.Record()); got != 64 {
		t.Errorf("input: %d bytes, want 64", got)
	}
}

func TestBuild13Terminator(t *testing.T) {
	f := Build13([][]byte{TouchKey(0, [4]uint16{}, 0x31, -1)})
	if len(f) != 18 || !bytes.Equal(f[16:], []byte{0xFF, 0xFF}) {
		t.Fatalf("file = % x", f)
	}
}

func TestDisplayRecordHeader(t *testing.T) {
	rec, err := Data(0x1000, 10, 20, 0xFFFF, 32, 5, 0, 0, 0, false, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec) != 32 || rec[0] != 0x5A || rec[1] != 0x10 {
		t.Fatalf("record = % x", rec)
	}
	if rec[2] != 0xFF || rec[3] != 0xFF {
		t.Fatalf("SP should be 0xFFFF, got % x", rec[2:4])
	}
	if rec[4] != 0x00 || rec[5] != 0x0D {
		t.Fatalf("Len_Dsc should be 0x0D, got % x", rec[4:6])
	}
	if rec[6] != 0x10 || rec[7] != 0x00 {
		t.Fatalf("VP should be 0x1000, got % x", rec[6:8])
	}
}

// The 0x11 descriptor ends with Font0_ID, Font1_ID, Font_X, Font_Y, Encode_Mode.
func TestTextFontSlots(t *testing.T) {
	cases := []struct {
		name   string
		fontID byte
		encode byte
		want   string // record bytes: the two library slots are at 24, 25
	}{
		// mode 2 keeps every caller that passes fontID 0 on the same bytes as before
		{"mode 2 font 0", 0, 2, "5a11ffff000d5000000a0014ffff000100020003000400110000202002000000"},
		{"mode 0 font 30", 30, 0, "5a11ffff000d5000000a0014ffff00010002000300040011001e202000000000"},
	}
	for _, c := range cases {
		rec, err := Text(0x5000, 10, 20, 0xFFFF, [4]uint16{1, 2, 3, 4}, 17, 32, 32, c.fontID,
			c.encode, 0, 0, false, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(rec); got != c.want {
			t.Errorf("%s: record = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestNoticeLines(t *testing.T) {
	p := &Project{
		Width: 480, Height: 320,
		NoticeProgressVP: 0x5F00, NoticeTextVP: 0x5F10, NoticeClearVP: 0x5E00,
		NoticeUnitVP: 0x5E80,
		NoticeSize:   [2]int{24, 24},
		// one text record per line
		NoticeLines: []string{"ИДЁТ ОБНОВЛЕНИЕ", "НЕ ВЫКЛЮЧАЙТЕ ПИТАНИЕ"},
	}
	page := uint16(250)
	p.NoticePage = &page
	recs, err := noticeRecords(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 6 {
		t.Fatalf("%d records, want 6", len(recs))
	}
	for i, want := range []byte{0x21, 0x11, 0x11, 0x23, 0x10, 0x11} {
		if recs[i][1] != want {
			t.Fatalf("record %d type = %#02x, want %#02x", i, recs[i][1], want)
		}
	}
	// the number is right-aligned with an empty unit; a separate text widget draws "%"
	if x := int(recs[4][8])<<8 | int(recs[4][9]); x != 192 {
		t.Errorf("percent x = %d, want 192", x)
	}
	if recs[4][16] != 1 || recs[4][20] != 0 {
		t.Errorf("percent align/unit = %d/%d, want right and empty", recs[4][16], recs[4][20])
	}
	if vp := int(recs[5][6])<<8 | int(recs[5][7]); vp != 0x5E80 {
		t.Errorf("unit vp = %#04x, want 0x5E80", vp)
	}
	if recs[5][22] != 0 || recs[5][23] != 1 || recs[5][26] != 48 || recs[5][27] != 24 {
		t.Errorf("unit text = length %d, font %dx%d",
			int(recs[5][22])<<8|int(recs[5][23]), recs[5][26], recs[5][27])
	}
	init, err := BuildInit22(p)
	if err != nil {
		t.Fatal(err)
	}
	at := int(p.NoticeUnitVP) * 2
	if init[at] != '%' || init[at+1] != 0 {
		t.Errorf("unit preload = % x, want %% 00", init[at:at+2])
	}
	// step = 24+6, top = 160-84
	for i, want := range []struct{ y, length int }{{76, 15}, {106, 21}} {
		rec := recs[1+i]
		if y := int(rec[10])<<8 | int(rec[11]); y != want.y {
			t.Errorf("line %d y = %d, want %d", i, y, want.y)
		}
		if n := int(rec[22])<<8 | int(rec[23]); n != want.length {
			t.Errorf("line %d length = %d, want %d", i, n, want.length)
		}
		if vp := int(rec[6])<<8 | int(rec[7]); vp != 0x5F10+i*0x20 {
			t.Errorf("line %d vp = %#04x", i, vp)
		}
	}
}

// TextWidth must match fonts.text_width() of the Python tool.
func TestTextWidth(t *testing.T) {
	lib, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "adv", "assets",
		"cyr_14x16.bin"))
	if err != nil {
		t.Skip(err)
	}
	text := CP1251("НЕ ВЫКЛЮЧАЙТЕ ПИТАНИЕ")
	if got := TextWidth(lib, text, 14, 16, 2); got != 236 {
		t.Errorf("width = %d, want 236", got)
	}
}

func TestNoticeTooManyLines(t *testing.T) {
	dir := t.TempDir()
	yaml := filepath.Join(dir, "p.yaml")
	src := "project: {name: t, screen: {width: 320, height: 480}, " +
		"notice_text: \"a\\nb\\nc\\nd\"}\npages:\n  - {id: 0}\n"
	if err := os.WriteFile(yaml, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(yaml)
	if err == nil || !strings.Contains(err.Error(), "at most 3 lines") {
		t.Fatalf("err = %v, want a 3-line limit error", err)
	}
}

func TestCP1251(t *testing.T) {
	want := "cff0e8e2e5f22120c4e8f1efebe5e920f0e0e1eef2e0e5f22e"
	if got := hex.EncodeToString(CP1251("Привет! Дисплей работает.")); got != want {
		t.Fatalf("cp1251 = %s, want %s", got, want)
	}
	if got := CP1251("Ё№—\x80"); string(got) != "\xa8\xb9\x97?" {
		t.Fatalf("cp1251 high table = % x", got)
	}
}

func TestFontNeedsFile(t *testing.T) {
	dir := t.TempDir()
	yaml := filepath.Join(dir, "p.yaml")
	src := "project: {name: t, screen: {width: 320, height: 480}}\n" +
		"fonts:\n  - {id: 30, ttf: font.ttf, width: 14, height: 16}\n" +
		"pages:\n  - {id: 0}\n"
	if err := os.WriteFile(yaml, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(yaml)
	if err == nil || !strings.Contains(err.Error(), "font 30") {
		t.Fatalf("err = %v, want a missing-TTF error", err)
	}
}

func TestContainerLayout(t *testing.T) {
	a, _ := Data(0x1000, 0, 0, 0xFFFF, 32, 5, 0, 0, 0, false, "", 0)
	centre, _ := Data(0x1000, 0, 0, 0xFFFF, 32, 5, 0, 0, 2, false, "", 0)
	if centre[16] != 2 {
		t.Fatalf("centre align must set flag 2, got %d", centre[16])
	}
	b, _ := Icon(0x1000, 0, 0, 0, 100, 0, 10, 48, 0, 0, 0, 0, 0)
	blob, err := Build14(map[int][][]byte{0: {a, b}, 1: {a}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(blob[:8], headerMagic) {
		t.Fatalf("magic = % x", blob[:8])
	}
	if blob[16] != 2 {
		t.Fatalf("page 0 count = %d", blob[16])
	}
	off := int(blob[17])<<16 | int(blob[18])<<8 | int(blob[19])
	if off != dataBase || !bytes.Equal(blob[off:off+32], a) {
		t.Fatalf("page 0 offset %d", off)
	}
	if len(blob) != dataBase+96+32 {
		t.Fatalf("size = %d", len(blob))
	}
}

func TestVersionParsing(t *testing.T) {
	cases := []struct {
		in   any
		want uint16
	}{
		{11109, 11109},
		{"1.11.9", 11109}, // parts are padded, so Nov build 9 sorts above build 1
		{"1.11.09", 11109},
		{"1.2.3", 10203},
		{"1.11", 11100},
		{nil, 0},
	}
	for _, c := range cases {
		got, err := parseVersion(c.in)
		if err != nil {
			t.Fatalf("%v: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("%v -> %d, want %d", c.in, got, c.want)
		}
	}
	if _, err := parseVersion("1.2.3.4"); err == nil {
		t.Error("four-part version must be rejected")
	}
}

func TestVersionVPCannotBeOverwritten(t *testing.T) {
	p := &Project{LangVPBase: 0x6000, LangVPWords: 40, VersionVP: 0x1000}
	if err := CheckReservedVPs(p); err == nil {
		t.Error("a version VP inside the curve buffers must be refused")
	}
	p.Languages = map[string]map[string]string{"en": {"a": "x"}}
	p.LangDefault = "en"
	p.VersionVP = 0x6005 // inside the first language block
	if err := CheckReservedVPs(p); err == nil {
		t.Error("a version VP on a language block must be refused")
	}
	p.VersionVP = 0x6500
	p.Variables = map[uint16]any{0x6500: 1}
	if err := CheckReservedVPs(p); err == nil {
		t.Error("a version VP declared as a variable must be refused")
	}
}

func TestTextInputRecordLayout(t *testing.T) {
	r := TouchTextInput{
		PicID: 2, Area: [4]uint16{24, 64, 456, 92}, VP: 0x6540, MaxWords: 24,
		Font: 16, KBPage: 2, ReturnLen: true, AutoUpload: true, PicNext: -1,
	}.Record()
	if len(r) != 64 {
		t.Fatalf("text input record is %d bytes, want 64", len(r))
	}
	if code := binary.BigEndian.Uint16(r[0x0E:]); code != 0xFE06 {
		t.Errorf("TP code 0x%04X, want 0xFE06", code)
	}
	if r[0x13] != 24 {
		t.Errorf("VP_Len_Max = %d, want the word count 24", r[0x13])
	}
	if r[0x17] != 32 {
		t.Errorf("Font_Ver = %d, want 2*Font_Hor for the kernel font", r[0x17])
	}
	if r[0x1F] != 0x55 {
		t.Errorf("Scan_Return_Mode = 0x%02X, want 0x55", r[0x1F])
	}
	if r[0x3F] != 0x02 {
		t.Errorf("ASCII flag at 0x3F = 0x%02X, want 0x02", r[0x3F])
	}
	// The kernel font (Lib 0) draws nothing on T5L panels, so the field must be able to
	// name a real library and its own cell: only the kernel forces height = 2 x width.
	lib := TouchTextInput{
		PicID: 2, Area: [4]uint16{24, 64, 456, 92}, VP: 0x6540, MaxWords: 24,
		Lib: 30, Font: 14, FontVer: 16, KBPage: 2, ReturnLen: true, AutoUpload: true, PicNext: -1,
	}.Record()
	if lib[0x15] != 30 || lib[0x16] != 14 || lib[0x17] != 16 {
		t.Errorf("Lib/Font_Hor/Font_Ver = %d/%d/%d, want 30/14/16",
			lib[0x15], lib[0x16], lib[0x17])
	}
}

func TestKeyboardExpandsToKeyRecords(t *testing.T) {
	recs := keyboardRecords(2, [4]uint16{8, 176, 472, 256})
	if want := 10 + 10 + 9 + 7 + 3; len(recs) != want {
		t.Fatalf("%d key records, want %d", len(recs), want)
	}
	first := recs[0]
	if code := binary.BigEndian.Uint16(first[0x0E:]); code != 0x2131 {
		t.Errorf("first key code = %#04X, want '1'", code)
	}
	// the last row carries space, backspace and enter - losing one of them breaks the pad
	codes := map[uint16]bool{}
	for _, r := range recs {
		codes[binary.BigEndian.Uint16(r[0x0E:])] = true
	}
	// two-byte pair: low byte the character, high byte its shifted/capital form
	for _, want := range []uint16{0x2020, 0x00F2, 0x00F1, 0x4161, 0x5A7A, 0x2930, 0x2839} {
		if !codes[want] {
			t.Errorf("keyboard is missing key code 0x%02X", want)
		}
	}
	if len(recs) != 10+10+9+7+3 {
		t.Errorf("unexpected pad size %d, want 39", len(recs))
	}
}

// A project theme repaints every screen the compiler itself draws; the keys an app uses
// for its own asset scripts (logo, font ...) are ignored rather than rejected.
func TestThemeRepaintsNotice(t *testing.T) {
	dir := t.TempDir()
	yaml := filepath.Join(dir, "p.yaml")
	src := "project: {name: t, screen: {width: 480, height: 320},\n" +
		"  theme: {bg: '#000000', accent: '#FFCD00', track: '#161616', ink: '#FFFFFF',\n" +
		"          logo: assets/logo.png}}\npages:\n  - {id: 0}\n"
	if err := os.WriteFile(yaml, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := LoadProject(yaml)
	if err != nil {
		t.Fatal(err)
	}
	want := Theme{BG: 0x0000, Accent: 0xFE60, Track: 0x10A2, Ink: 0xFFFF}
	if p.Theme != want {
		t.Fatalf("theme = %+v, want %+v", p.Theme, want)
	}
	init, err := BuildInit22(p)
	if err != nil {
		t.Fatal(err)
	}
	at := int(p.NoticeClearVP)*2 + 12 // the fill colour sits after the rectangle header
	if got := uint16(init[at])<<8 | uint16(init[at+1]); got != 0x0000 {
		t.Fatalf("clear colour = %#04x, want black", got)
	}
	d := DefaultTheme()
	if d.BG != 0x0841 || d.Accent != 0x07E0 {
		t.Fatalf("default theme changed: %+v", d)
	}
}

// One project builds for any panel: the YAML coordinates are the design canvas and
// `-screen` scales x/y/area/box with the rounding the other ports use, leaving font
// cells, digit counts and curve scaling alone.
func TestScalePagesForAnotherPanel(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "p.yaml")
	src := "project: {name: t, screen: {width: 480, height: 320}}\n" +
		"pages:\n" +
		"  - id: 0\n" +
		"    touch:\n" +
		"      - {type: key, area: [388, 4, 430, 24], page: 1}\n" +
		"    display:\n" +
		"      - {type: data, vp: 0x1000, x: 290, y: 42, size: 32, digits: 4}\n"
	if err := os.WriteFile(yamlPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := LoadProjectScreen(yamlPath, 800, 480)
	if err != nil {
		t.Fatal(err)
	}
	want := [4]uint16{647, 6, 717, 36}
	got, err := Area(p.Pages[0].Touch[0], "area", [4]uint16{})
	if err != nil || got != want {
		t.Fatalf("area = %v (%v), want %v", got, err, want)
	}
	if got := p.Pages[0].Display[0]["x"]; got != 483 {
		t.Fatalf("x = %v, want 483", got)
	}
	if got := p.Pages[0].Display[0]["size"]; got != 32 {
		t.Fatalf("font cell must not scale, got %v", got)
	}
	if p.Width != 800 || p.Height != 480 {
		t.Fatalf("canvas = %dx%d", p.Width, p.Height)
	}
}

// A build keeps page previews: the packed background with the text widgets on top, so the
// result can be eyeballed without flashing. Values are runtime data and stay out.
func TestWritePreviews(t *testing.T) {
	project := filepath.Join("..", "..", "..", "examples", "rbtk", "demo_rbtk.yaml")
	if _, err := os.Stat(project); err != nil {
		t.Skip(err)
	}
	p, err := LoadProject(project)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	paths, err := WritePreviews(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 4 {
		t.Fatalf("%d previews, want one per page", len(paths))
	}
	st, err := os.Stat(paths[0])
	if err != nil || st.Size() < 1000 {
		t.Fatalf("preview %s: %v, %d bytes", paths[0], err, st.Size())
	}
}

func writeTestPNG(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 30), B: 0xAA, A: 0xFF})
		}
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBackgroundICLsSplitAndLegacy(t *testing.T) {
	dir := t.TempDir()
	p := &Project{
		Width: 8, Height: 8, BackgroundICL: 32, JPEGQuality: 90,
		Backgrounds: map[int]string{
			0: writeTestPNG(t, dir, "a.png"),
			1: writeTestPNG(t, dir, "b.png"),
		},
		Pages: []Page{{ID: 0}, {ID: 1}},
	}
	libs, err := BuildBackgroundICLs(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 1 || len(libs[32]) == 0 {
		t.Fatalf("legacy split = %d libraries, want the single 32 one", len(libs))
	}
	p.BackgroundICL2, p.BackgroundSplit = 35, 1
	libs, err = BuildBackgroundICLs(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 2 || len(libs[32]) == 0 || len(libs[35]) == 0 {
		t.Fatalf("split = %d libraries, want 32 and 35", len(libs))
	}
	first, _ := ParseICL(libs[32])
	second, _ := ParseICL(libs[35])
	if _, ok := first[0]; !ok || len(first) != 1 {
		t.Fatalf("first library pages = %v", first)
	}
	if _, ok := second[0]; !ok {
		t.Fatalf("page 0 must be in the second library too, pages = %v", second)
	}
	if got := PageICLs(p); got[0] != 32 || got[1] != 35 {
		t.Fatalf("page map = %v", got)
	}
}

func TestBarVpRTUsesSpecOffset(t *testing.T) {
	rec, err := Bar(0x5001, [4]uint16{2, 3, 90, 40}, 0x07E0, 0x2104, 0xFFFF,
		0, 100, 0, true, 0x5002)
	if err != nil {
		t.Fatal(err)
	}
	if rec[0x1D] != 0 {
		t.Fatalf("reserved byte at 0x1D = %#x, want 0", rec[0x1D])
	}
	if got := binary.BigEndian.Uint16(rec[0x1E:]); got != 0x5002 {
		t.Fatalf("vp_rt at 0x1E = %#x, want 0x5002", got)
	}
}

// A text widget must use the rasterised cell of the library it names, or the kernel reads
// glyphs at the wrong stride.
func TestTextFontCellMismatch(t *testing.T) {
	p := &Project{
		FontSpecs: []FontSpec{{ID: 30, Width: 14, Height: 16}},
		Pages: []Page{{ID: 1, Display: []map[string]any{{
			"type": "text", "lib": 30, "size": 16, "size_y": 16,
		}}}},
	}
	err := CheckTextFontCells(p)
	if err == nil || !strings.Contains(err.Error(), "wrong stride") {
		t.Fatalf("got %v, want a wrong-stride error", err)
	}
	p.Pages[0].Display[0]["size"] = 14
	if err := CheckTextFontCells(p); err != nil {
		t.Fatalf("matching cell: %v", err)
	}
}
