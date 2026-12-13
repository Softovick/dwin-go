package dwin

import (
	"bytes"
	"testing"
)

func TestCRCMatchesTheManual(t *testing.T) {
	if got := CRC16([]byte{0x83, 0x00, 0x0F, 0x01}); got != 0x90ED {
		t.Fatalf("crc = %#04x, want 0x90ed", got)
	}
	if got := CRC16([]byte{0x82, 0x10, 0x00, 0x31, 0x32}); got != 0x9BCC {
		t.Fatalf("crc = %#04x, want 0x9bcc", got)
	}
}

func TestBuildFrameRead(t *testing.T) {
	got := BuildFrame(0x83, []byte{0x00, 0x0F, 0x01}, false)
	want := []byte{0x5A, 0xA5, 0x04, 0x83, 0x00, 0x0F, 0x01}
	if !bytes.Equal(got, want) {
		t.Fatalf("frame = % x, want % x", got, want)
	}
}

func TestBuildFrameWithCRC(t *testing.T) {
	got := BuildFrame(0x83, []byte{0x00, 0x0F, 0x01}, true)
	want := []byte{0x5A, 0xA5, 0x06, 0x83, 0x00, 0x0F, 0x01, 0xED, 0x90}
	if !bytes.Equal(got, want) {
		t.Fatalf("frame = % x, want % x", got, want)
	}
}

func TestDecodeSkipsGarbage(t *testing.T) {
	buf := append([]byte{0x00, 0x13}, BuildFrame(0x82, ACK, false)...)
	cmd, payload, used, ok := DecodeFrame(buf)
	if !ok || cmd != 0x82 || !bytes.Equal(payload, ACK) || used != 8 {
		t.Fatalf("decode = %v % x %d %v", cmd, payload, used, ok)
	}
	if _, _, _, ok := DecodeFrame([]byte{0x5A, 0xA5, 0x06, 0x83, 0x00}); ok {
		t.Fatal("incomplete frame decoded")
	}
}

func TestReadWriteVariables(t *testing.T) {
	d := New(NewFakeDisplay(0x3000))
	if got, err := d.ReadVP(0x1000, 1); err != nil || got[0] != 0 {
		t.Fatalf("initial read = %v %v", got, err)
	}
	if err := d.WriteVP(0x1000, []uint16{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	got, err := d.ReadVP(0x1000, 3)
	if err != nil || got[0] != 1 || got[2] != 3 {
		t.Fatalf("read back = %v %v", got, err)
	}
	if err := d.WriteBytes(0x2000, []byte{0xde, 0xad, 0xbe, 0xef}); err != nil {
		t.Fatal(err)
	}
	raw, err := d.ReadBytes(0x2000, 4)
	if err != nil || !bytes.Equal(raw, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Fatalf("bytes = % x %v", raw, err)
	}
}

func TestLongReadIsSplit(t *testing.T) {
	d := New(NewFakeDisplay(0x4000))
	for i := 0; i < 300; i += 119 {
		end := i + 119
		if end > 300 {
			end = 300
		}
		words := make([]uint16, end-i)
		for j := range words {
			words[j] = uint16(i + j)
		}
		if err := d.WriteVP(uint16(0x100+i), words); err != nil {
			t.Fatal(err)
		}
	}
	got, err := d.ReadVP(0x100, 300)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range got {
		if w != uint16(i) {
			t.Fatalf("word %d = %d", i, w)
		}
	}
}

func TestDecodeResyncsAfterSplitHeader(t *testing.T) {
	// A UART read can end right after 0x5A; the tail must not swallow the next frame.
	reply := []byte{0x5A, 0xA5, 0x03, 0x84, 0x4F, 0x4B}
	if _, _, _, ok := DecodeFrame(reply[:1]); ok {
		t.Fatal("half a header must not decode")
	}
	if _, payload, consumed, ok := DecodeFrame(reply[1:]); ok {
		t.Fatalf("a frame split after 0x5A must wait, got %x (consumed %d)", payload, consumed)
	}
	// Garbage, then a complete frame: the stray 0x5A must not be mistaken for a header.
	buf := append([]byte{0x00, 0x5A}, reply...)
	cmd, payload, consumed, ok := DecodeFrame(buf)
	if !ok || cmd != 0x84 || string(payload) != "OK" || consumed != len(buf) {
		t.Fatalf("resync failed: cmd=%#x payload=%q consumed=%d ok=%v", cmd, payload, consumed, ok)
	}
}

func TestShowPageSwitchesBackgroundBeforePage(t *testing.T) {
	f := NewFakeDisplay(0x4000)
	d := New(f)
	if err := d.ShowPage(7, 35); err != nil {
		t.Fatal(err)
	}
	want := map[uint16]uint16{0x00DE: 0x5A00, 0x00DF: 35, 0x0084: 0x5A01, 0x0085: 7}
	for vp, word := range want {
		if f.mem[vp] != word {
			t.Errorf("VP %#04x = %#04x, want %#04x", vp, f.mem[vp], word)
		}
	}
	// same library: only the page changes, no second enable write
	f.mem[0x00DE] = 0
	if err := d.ShowPage(8, 35); err != nil {
		t.Fatal(err)
	}
	if f.mem[0x00DE] != 0 {
		t.Fatalf("same-library page switch rewrote 0x00DE: %#04x", f.mem[0x00DE])
	}
}

// A string VP is bounded: UTF-8 never reaches the panel and the value cannot spill into
// the next variable.
func TestWriteTextEncodesCP1251AndPads(t *testing.T) {
	f := NewFakeDisplay(0x6000)
	d := New(f)
	if err := d.WriteText(0x5000, "Привет", 4); err != nil {
		t.Fatal(err)
	}
	got, err := d.ReadBytes(0x5000, 8)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("text = % x, want % x", got, want)
	}
	if err := d.WriteText(0x5010, "Привет", 2); err != nil {
		t.Fatal(err)
	}
	got, err = d.ReadBytes(0x5010, 4)
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0xCF, 0xF0, 0xE8, 0}; !bytes.Equal(got, want) {
		t.Fatalf("truncated text = % x, want % x", got, want)
	}
}
