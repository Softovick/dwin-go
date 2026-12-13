package adv

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/softovick/dwin-go/dwin"
)

func eventIndex(t *testing.T, events []string, want string) int {
	t.Helper()
	for i, event := range events {
		if event == want {
			return i
		}
	}
	t.Fatalf("event %q not found in %v", want, events)
	return -1
}

// Hardware-safe order: frozen GUI, full 14.bin, reset and version poll, keep_slots,
// notice page, then the rest. A notice-only 14.bin is not written.
func TestUploadOrderAndProgress(t *testing.T) {
	project := filepath.Join("..", "..", "demo", "project.yaml")
	p, err := LoadProject(project)
	if err != nil {
		t.Skip(err)
	}
	fake := dwin.NewFakeDisplay(0x10000)
	d := dwin.New(fake)
	var calls int
	kept, err := UploadWithProgress(d, p, 0, func(done, total int) {
		calls++
		if done < 0 || done > total {
			t.Errorf("progress %d/%d", done, total)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0] != 30 {
		t.Fatalf("keep_slots = %v, want [30]", kept)
	}

	// full display table first, then the keep font, once each.
	if len(fake.FlashOrder) < 2 || fake.FlashOrder[0] != FileDisplay*8 {
		t.Fatalf("first flash write = %v, want the full 14.bin", fake.FlashOrder)
	}
	if fake.FlashOrder[1] != 30*8 {
		t.Fatalf("second flash write = %d, want the keep_slots font", fake.FlashOrder[1])
	}
	full14 := 0
	for _, block := range fake.FlashOrder {
		if block == FileDisplay*8 {
			full14++
		}
	}
	if full14 != 1 {
		t.Fatalf("slot 14 was written %d times, want once", full14)
	}

	// reset and the version poll sit between 14.bin and keep_slots.
	events := fake.Events
	reset := eventIndex(t, events, "write:0x0004")
	ready := eventIndex(t, events, "read:0x000f")
	keepFont := eventIndex(t, events, "flash:240")
	touch := eventIndex(t, events, "flash:104")
	init := eventIndex(t, events, "flash:176")
	if !(eventIndex(t, events, "flash:112") < reset) {
		t.Fatalf("14.bin must be written before the reset: %v", events)
	}
	if !(reset < ready) {
		t.Fatalf("the version poll must follow the reset: %v", events)
	}
	if !(ready < keepFont) {
		t.Fatalf("keep_slots must be written after the panel is ready: %v", events)
	}
	noticePage := eventIndex(t, events, "write:0x0084")
	if !(ready < noticePage && noticePage < keepFont) {
		t.Fatalf("the notice page must appear after reset and before keep_slots: %v", events)
	}
	if !(keepFont < touch && ready < init) {
		t.Fatalf("touch/init must be written after keep_slots: %v", events)
	}
	if !(touch < init) {
		t.Fatalf("touch table must be written before init: %v", events)
	}

	var progress []uint16
	noticeShown := false
	for _, write := range fake.Writes {
		switch write.VP {
		case p.NoticeProgressVP:
			if len(write.Words) > 0 {
				progress = append(progress, write.Words[0])
			}
		case dwin.VPPageSet:
			if len(write.Words) > 1 && int(write.Words[1]) == int(*p.NoticePage) {
				noticeShown = true
			}
		}
	}
	if !noticeShown {
		t.Fatal("the notice page was never selected")
	}
	if len(progress) == 0 || progress[0] != 0 {
		t.Fatalf("progress history = %v, want to start at 0", progress)
	}
	seen100 := false
	for _, v := range progress {
		if v == 100 {
			seen100 = true
		}
	}
	if !seen100 {
		t.Fatalf("progress never reached 100: %v", progress)
	}
	if calls == 0 {
		t.Fatal("the per-block callback was never called")
	}

	// slot 14 holds the complete display table, notice page included.
	files, err := Files(p)
	if err != nil {
		t.Fatal(err)
	}
	full := files["14_display.bin"]
	block := fake.Flash[FileDisplay*8]
	if len(block) < len(full) {
		t.Fatalf("slot 14 block is %d bytes, display table is %d", len(block), len(full))
	}
	if !bytes.Equal(block[:len(full)], full) {
		t.Fatal("slot 14 does not hold the full display table after the update")
	}
	notice, err := BuildNotice14(p)
	if err != nil {
		t.Fatal(err)
	}
	if notice == nil || len(notice) >= len(full) {
		t.Fatalf("notice-only 14.bin is %d bytes, full is %d", len(notice), len(full))
	}
}

// A stale flash operation must be refused before anything is written.
func TestUploadRefusesBusyFlash(t *testing.T) {
	p := &Project{
		Width: 8, Height: 8, BackgroundICL: 32, JPEGQuality: 90, JPEGMinQuality: 60,
		ImageLimit: "t5l1", Pages: []Page{{ID: 0}}, Variables: map[uint16]any{},
	}
	fake := dwin.NewFakeDisplay(0x10000)
	d := dwin.New(fake)
	if err := d.WriteVP(dwin.VPExternalFl, []uint16{0x5A02}); err != nil {
		t.Fatal(err)
	}
	if _, err := UploadWithProgress(d, p, 0, nil); err == nil ||
		!strings.Contains(err.Error(), "still writing flash") {
		t.Fatalf("err = %v, want a busy-flash refusal", err)
	}
	if len(fake.FlashOrder) != 0 {
		t.Fatalf("a busy panel was written: %v", fake.FlashOrder)
	}
}

// A project without a notice page still freezes the GUI, writes 14.bin, reboots and then
// writes the rest; it must not touch the progress VP.
func TestUploadWithoutNotice(t *testing.T) {
	p := &Project{
		Width: 8, Height: 8, BackgroundICL: 32, JPEGQuality: 90, JPEGMinQuality: 60,
		ImageLimit: "t5l1", Pages: []Page{{ID: 0}}, Variables: map[uint16]any{},
	}
	fake := dwin.NewFakeDisplay(0x10000)
	d := dwin.New(fake)
	if _, err := UploadWithProgress(d, p, 0, nil); err != nil {
		t.Fatal(err)
	}
	if len(fake.FlashOrder) == 0 || fake.FlashOrder[0] != FileDisplay*8 {
		t.Fatalf("first flash write = %v, want the full 14.bin", fake.FlashOrder)
	}
	events := fake.Events
	reset := eventIndex(t, events, "write:0x0004")
	if !(eventIndex(t, events, "flash:112") < reset) {
		t.Fatalf("14.bin must be written before the reset: %v", events)
	}
	if !(reset < eventIndex(t, events, "read:0x000f")) {
		t.Fatalf("the version poll must follow the reset: %v", events)
	}
	if !(eventIndex(t, events, "read:0x000f") < eventIndex(t, events, "flash:104")) {
		t.Fatalf("touch table must be written after the panel is ready: %v", events)
	}
	for _, write := range fake.Writes {
		if write.VP == p.NoticeProgressVP {
			t.Fatal("a project without notice_page wrote the progress VP")
		}
	}
}

// The panel needs a short block delay; the old 6 s value was for an unfrozen GUI.
func TestDefaultDelayIsShort(t *testing.T) {
	if dwin.DefaultDelayMS != 20 {
		t.Fatalf("DefaultDelayMS = %d, want 20", dwin.DefaultDelayMS)
	}
}
