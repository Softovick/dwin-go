package dwin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadScreensAndShowPage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ui.json")
	if err := os.WriteFile(path, []byte(`{"pages":{"0":32,"7":35}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadScreens(path)
	if err != nil {
		t.Fatal(err)
	}
	f := NewFakeDisplay(0x4000)
	d := New(f)
	if err := s.ShowPage(d, 7); err != nil {
		t.Fatal(err)
	}
	if f.mem[0x00DF] != 35 || f.mem[0x0085] != 7 {
		t.Fatalf("VP 0xDF=%d page=%d, want 35/7", f.mem[0x00DF], f.mem[0x0085])
	}
}
