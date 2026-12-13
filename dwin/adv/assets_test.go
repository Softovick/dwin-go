package adv

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func demoTTF(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "demo", "assets", "LiberationSans-Regular.ttf")
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	return path
}

func TestCP1251FontGeneration(t *testing.T) {
	ttf := demoTTF(t)
	lib, err := buildCP1251Font(ttf, 14, 16)
	if err != nil {
		t.Fatal(err)
	}
	if want := 256 * glyphBytes(14, 16); len(lib) != want {
		t.Fatalf("library is %d bytes, want %d", len(lib), want)
	}
	ink := 0
	for _, b := range lib {
		if b != 0 {
			ink++
		}
	}
	if ink == 0 {
		t.Fatal("library has no ink")
	}
	if got := TextWidth(lib, CP1251("ПРИВЕТ"), 14, 16, 0); got <= 30 {
		t.Fatalf("text width = %d, want > 30", got)
	}
	// every CP1251 letter must have a glyph; a blank А means the table is misaligned
	first, last := glyphCols(lib, 0xC0, 14, 16)
	if first < 0 || last < first {
		t.Fatal("code 0xC0 (А) has no glyph")
	}
}

func TestGB2312FontGeneration(t *testing.T) {
	ttf := demoTTF(t)
	lib, err := buildGB2312Font(ttf, 14, 16)
	if err != nil {
		t.Fatal(err)
	}
	cell := glyphBytes(14, 16)
	if len(lib) < 565*cell {
		t.Fatalf("library is %d bytes, want at least %d", len(lib), 565*cell)
	}
	glyph := lib[564*cell : 565*cell]
	if bytes.Equal(glyph, make([]byte, cell)) {
		t.Fatal("GB2312 index 564 (А) is blank")
	}
}

func TestUnknownWidgetRejectedAtLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.yaml")
	src := "project: {name: t}\npages:\n  - id: 0\n    display:\n" +
		"      - {type: no_such_widget}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProject(path); err == nil || !strings.Contains(err.Error(),
		"unknown display type") {
		t.Fatalf("err = %v, want an unknown-type error", err)
	}
}

func TestFAT32ImageStructure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fw.img")
	files := map[string][]byte{
		"13_touch.bin":      []byte("hello"),
		"32_background.icl": bytes.Repeat([]byte{0xAB}, 9000),
	}
	if err := MakeImage(path, files, 16, "DWIN"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 16*1024*1024 {
		t.Fatalf("image is %d bytes", len(data))
	}
	if data[510] != 0x55 || data[511] != 0xAA || data[446+4] != 0x0C {
		t.Fatal("missing MBR signature or FAT32 partition type")
	}
	base := DiskPartStart * DiskSector
	if !bytes.Equal(data[base:base+3], []byte{0xEB, 0x58, 0x90}) ||
		string(data[base+82:base+90]) != "FAT32   " {
		t.Fatal("missing FAT32 boot sector")
	}
	part := data[base:]
	fatSectors := int(binary.LittleEndian.Uint32(part[36:]))
	firstData := (DiskReserved + DiskFATs*fatSectors) * DiskSector
	root := part[firstData : firstData+4096]
	if root[0+11]&0x3F != 0x08 {
		t.Fatal("root entry 0 is not a volume label")
	}
	if string(root[32:43]) != "DWIN_SET   " || root[32+11] != diskAttrDir {
		t.Fatalf("root entry 1 = %q attr %#x", root[32:43], root[43])
	}
	dirCluster := int(binary.LittleEndian.Uint16(root[32+26:]))
	dir := part[firstData+(dirCluster-2)*4096:]
	names := map[string]int{}
	for i := 0; i < 3; i++ {
		e := dir[i*32:]
		if e[0] == 0 {
			break
		}
		names[string(e[0:11])] = i
	}
	idx, ok := names["13_TOUCHBIN"]
	if !ok {
		t.Fatalf("DWIN_SET entries = %v", names)
	}
	entry := dir[idx*32:]
	cluster := int(binary.LittleEndian.Uint16(entry[26:]))
	fat := part[DiskReserved*DiskSector:]
	file := readClusterChain(t, part, fat, firstData, cluster)
	if string(file[:5]) != "hello" {
		t.Fatalf("13_TOUCH.BIN = %q", file[:5])
	}
	if !bytes.Equal(file[:5], files["13_touch.bin"]) {
		t.Fatal("file contents differ")
	}
}

func readClusterChain(t *testing.T, part, fat []byte, firstData, cluster int) []byte {
	t.Helper()
	var out []byte
	for hops := 0; cluster >= 2 && hops < 100; hops++ {
		off := firstData + (cluster-2)*DiskSPC*DiskSector
		out = append(out, part[off:off+DiskSPC*DiskSector]...)
		cluster = int(binary.LittleEndian.Uint32(fat[cluster*4:]) & 0x0FFFFFFF)
		if cluster >= 0x0FFFFFF8 {
			break
		}
	}
	return out
}

// A noisy canvas makes the background art overflow one 256 KiB slot; auto_split has to
// choose a cut that keeps both libraries inside it and duplicate page 0 into the second.
func TestAutoSplitKeepsBothLibrariesInsideSlot(t *testing.T) {
	dir := t.TempDir()
	rng := rand.New(rand.NewPCG(1, 2))
	backgrounds := map[int]string{}
	var pages []Page
	for i := 0; i < 6; i++ {
		img := image.NewRGBA(image.Rect(0, 0, 320, 240))
		for y := range 240 {
			for x := range 320 {
				img.Set(x, y, color.RGBA{uint8(rng.IntN(256)), uint8(rng.IntN(256)),
					uint8(rng.IntN(256)), 0xFF})
			}
		}
		path := filepath.Join(dir, string(rune('a'+i))+".png")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		backgrounds[i] = path
		pages = append(pages, Page{ID: i})
	}
	p := &Project{
		Width: 320, Height: 240, BackgroundICL: 32, BackgroundICL2: 33,
		AutoSplit: true, JPEGQuality: 80, JPEGMinQuality: 50, ImageLimit: "t5l1",
		Backgrounds: backgrounds, Pages: pages,
	}
	libs, err := BuildBackgroundICLs(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 2 {
		t.Fatalf("auto split produced %d libraries", len(libs))
	}
	if p.BackgroundSplit == 0 {
		t.Fatal("auto split did not set background_split")
	}
	for id, blob := range libs {
		if len(blob) > 256*1024 {
			t.Fatalf("library %d is %d bytes", id, len(blob))
		}
	}
	second, err := ParseICL(libs[33])
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := second[0]; !ok {
		t.Fatal("page 0 must be duplicated into the second library")
	}
	icls := PageICLs(p)
	for id := 0; id < 6; id++ {
		want := 32
		if id >= p.BackgroundSplit {
			want = 33
		}
		if icls[id] != want {
			t.Errorf("page %d lives in ICL %d, want %d", id, icls[id], want)
		}
	}
}
