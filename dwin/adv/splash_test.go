package adv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/softovick/dwin-go/dwin"
)

func splashProject(t *testing.T) *Project {
	t.Helper()
	dir := t.TempDir()
	font, err := filepath.Abs(filepath.Join("..", "..", "demo", "assets", "font30_14x16.bin"))
	if err != nil {
		t.Fatal(err)
	}
	src := "project:\n" +
		"  name: splash\n" +
		"  screen: {width: 100, height: 80}\n" +
		"  splash:\n" +
		"    work_page: 1\n" +
		"    title: DWIN\n" +
		"    text: Waiting\n" +
		"    font: 30\n" +
		"    size: [14, 16]\n" +
		"pages:\n" +
		"  - id: 1\n" +
		"    display:\n" +
		"      - {type: text, vp: 0x5000, x: 1, y: 1, color: '#ffffff', box: [1, 1, 90, 30], length: 4, size: 14, size_y: 16, lib: 30}\n" +
		"fonts:\n" +
		"  - {id: 30, file: '" + font + "', width: 14, height: 16}\n"
	path := filepath.Join(dir, "p.yaml")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := LoadProject(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSplashIsPageZeroAndManifestPointsToWorkPage(t *testing.T) {
	p := splashProject(t)
	if p.SplashPage == nil || *p.SplashPage != 0 || p.SplashWorkPage != 1 {
		t.Fatalf("splash page/work = %v/%d", p.SplashPage, p.SplashWorkPage)
	}
	b14, err := BuildDisplay14(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b14) < 17 || b14[16] == 0 {
		t.Fatalf("14.bin has no page 0 records")
	}
	init, err := BuildInit22(p)
	if err != nil {
		t.Fatal(err)
	}
	// the title is preloaded, so page 0 is not blank before the host connects
	if !strings.Contains(string(init), "DWIN") {
		t.Fatal("22_init.bin does not carry the splash title")
	}
	// the clear command list sits at clear_vp*2, big-endian
	want := splashClearWords(p)
	at := int(p.SplashClearVP) * 2
	for i, w := range want {
		got := uint16(init[at+2*i])<<8 | uint16(init[at+2*i+1])
		if got != w {
			t.Fatalf("clear word %d = %#04x, want %#04x", i, got, w)
		}
	}
	manifest, err := UIManifest(p)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Splash struct {
			Page     int `json:"page"`
			WorkPage int `json:"work_page"`
		} `json:"splash"`
	}
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Splash.Page != 0 || decoded.Splash.WorkPage != 1 {
		t.Fatalf("ui.json splash = %+v", decoded.Splash)
	}
	screens, err := dwin.ParseScreens(manifest)
	if err != nil {
		t.Fatal(err)
	}
	d := dwin.New(dwin.NewFakeDisplay(0x4000))
	if err := screens.ShowWorkPage(d); err != nil {
		t.Fatal(err)
	}
	page, err := d.ReadVP(0x0085, 1)
	if err != nil {
		t.Fatal(err)
	}
	icl, err := d.ReadVP(0x00DF, 1)
	if err != nil {
		t.Fatal(err)
	}
	if page[0] != 1 || icl[0] != 32 {
		t.Fatalf("page=%d icl=%d, want 1/32", page[0], icl[0])
	}
}

func TestSplashLimits(t *testing.T) {
	cases := []struct {
		name, splash, want string
	}{
		{"too many lines", "  splash:\n    text: \"one\\ntwo\\nthree\\nfour\"", "at most 4"},
		{"line too long", "  splash:\n    title: " + strings.Repeat("A", 31), "fit 30"},
		{"non-ascii kernel font", "  splash:\n    text: ЖДЁМ", "non-ASCII"},
		{"text VPs overlap languages", "  splash:\n    text_vp: 0x5FF0\n    text: \"a\\nb\"",
			"languages.vp_base"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, "p.yaml")
		src := "project:\n  name: t\n  screen: {width: 100, height: 80}\n" +
			c.splash + "\npages:\n  - {id: 1}\n"
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadProject(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestNoticeLineFitsOneSlot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.yaml")
	src := "project:\n  name: t\n  notice_text: " + strings.Repeat("A", 31) +
		"\npages:\n  - {id: 1}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProject(path); err == nil || !strings.Contains(err.Error(), "fit 30") {
		t.Fatalf("got %v, want a 30-byte line error", err)
	}
}

func TestSplashRejectsPageZeroCollision(t *testing.T) {
	p := splashProject(t)
	path := filepath.Join(p.BaseDir, "q.yaml")
	blob, err := os.ReadFile(filepath.Join(p.BaseDir, "p.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(blob), "id: 1", "id: 0", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = LoadProject(path)
	if err == nil || !strings.Contains(err.Error(), "page 0") {
		t.Fatalf("got %v, want a page 0 collision error", err)
	}
}
