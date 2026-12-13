package dwin

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Flash geometry of the external SPI NOR: 32 KiB blocks, 256 KiB slots.
const (
	FlashBlock     = 32 * 1024
	FlashSlot      = 256 * 1024
	StagingVP      = 0x8000
	DefaultDelayMS = 20 // 1 ms units; a frozen GUI survives a block with this delay
	// FlashWriteTimeout is how long one 32 KiB block may take. A panel whose GUI is
	// frozen can hold the busy flag for several seconds while it erases/writes.
	FlashWriteTimeout = 20 * time.Second
)

// WaitIdle refuses to start an update while VP 0x00AA still reports a write in flight.
// A half-finished flash operation cannot be resumed safely; power-cycle the panel.
func (d *Display) WaitIdle() error {
	w, err := d.ReadVP(VPExternalFl, 1)
	if err != nil {
		return fmt.Errorf("dwin: read flash status: %w", err)
	}
	if byte(w[0]>>8) == 0x5A {
		return fmt.Errorf("dwin: panel is still writing flash (VP 0x00AA = %#04X); "+
			"power-cycle it before updating", w[0])
	}
	return nil
}

// WaitReady polls the version register until the panel answers again after a reboot.
// Commands sent while the kernel boots are lost, so the caller must not write yet.
func (d *Display) WaitReady(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := d.ReadVP(VPVersion, 1); err == nil {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// StopRefresh freezes the GUI (VP 0x00FC) before touching flash it is drawing from.
func (d *Display) StopRefresh() error {
	return d.WriteVP(VPStopRefresh, []uint16{0x55AA, 0x5AA5})
}

func (d *Display) flashBusy() (bool, error) {
	w, err := d.ReadVP(VPExternalFl, 1)
	if err != nil {
		return false, err
	}
	return byte(w[0]>>8) == 0x5A, nil
}

func (d *Display) waitFlash(timeout time.Duration, what string) error {
	deadline := time.Now().Add(timeout)
	time.Sleep(20 * time.Millisecond)
	for {
		busy, err := d.flashBusy()
		if err != nil {
			return err
		}
		if !busy {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("dwin: %s did not finish", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Stage copies data into variable memory in frame-sized chunks.
func (d *Display) Stage(vp uint16, data []byte) error {
	const step = 240
	for off := 0; off < len(data); off += step {
		end := off + step
		if end > len(data) {
			end = len(data)
		}
		chunk := append([]byte{}, data[off:end]...)
		if len(chunk)%2 == 1 {
			chunk = append(chunk, 0)
		}
		for len(chunk) > 0 {
			n := len(chunk)
			if n > 240 {
				n = 240
			}
			if err := d.WriteVP(vp+uint16(off/2), BytesToWords(chunk[:n])); err != nil {
				return err
			}
			chunk = chunk[n:]
		}
	}
	return nil
}

// FlashWriteBlock writes up to 32 KiB into external flash block `block`.
func (d *Display) FlashWriteBlock(block int, data []byte, delayMS int) error {
	if len(data) > FlashBlock {
		return fmt.Errorf("dwin: block is %d bytes", FlashBlock)
	}
	padded := make([]byte, FlashBlock)
	for i := range padded {
		padded[i] = 0xFF
	}
	copy(padded, data)
	if err := d.Stage(StagingVP, padded); err != nil {
		return err
	}
	cmd := []uint16{0x5A02, uint16(block), StagingVP, uint16(delayMS), 0, 0}
	if err := d.WriteVP(VPExternalFl, cmd); err != nil {
		return err
	}
	return d.waitFlash(FlashWriteTimeout, fmt.Sprintf("flash block 0x%04X write", block))
}

// UploadSlot writes a file into its 256 KiB slot (13 touch, 14 display, 22 init, ICL ids).
func (d *Display) UploadSlot(slot int, data []byte, delayMS int) error {
	return d.UploadSlotProgress(slot, data, delayMS, nil)
}

// UploadSlotProgress is UploadSlot with a callback after every 32 KiB block, so the
// caller can drive the on-screen percentage while the GUI is paused between blocks.
func (d *Display) UploadSlotProgress(slot int, data []byte, delayMS int,
	progress func(done, total int)) error {
	blocks := (len(data) + FlashBlock - 1) / FlashBlock
	for i := 0; i < blocks; i++ {
		end := (i + 1) * FlashBlock
		if end > len(data) {
			end = len(data)
		}
		if err := d.FlashWriteBlock(slot*8+i, data[i*FlashBlock:end], delayMS); err != nil {
			return err
		}
		if progress != nil {
			progress(min(end, len(data)), len(data))
		}
	}
	return nil
}

// FlashRead reads external flash back over UART (slots >= 16 only).
func (d *Display) FlashRead(slot, offset, nbytes int) ([]byte, error) {
	if slot < 16 {
		return nil, fmt.Errorf("dwin: only slots >= 16 can be read back")
	}
	if offset%2 != 0 || nbytes%2 != 0 {
		return nil, fmt.Errorf("dwin: offset and length must be even")
	}
	out := make([]byte, 0, nbytes)
	const step = 0x2000 * 2
	for off := offset; off < offset+nbytes; off += step {
		n := step
		if off+n > offset+nbytes {
			n = offset + nbytes - off
		}
		n /= 2
		w := off / 2
		cmd := []uint16{0x5A01, uint16(slot<<8) | uint16((w>>16)&0xFF),
			uint16(w & 0xFFFF), StagingVP, uint16(n), 0}
		if err := d.WriteVP(VPExternalFl, cmd); err != nil {
			return nil, err
		}
		// Readback reports no busy flag; give the kernel time to copy ~4 KB/ms.
		time.Sleep(20*time.Millisecond + time.Duration(n*2/1024)*4*time.Millisecond)
		words, err := d.ReadVP(StagingVP, n)
		if err != nil {
			return nil, err
		}
		out = append(out, WordsToBytes(words)...)
	}
	return out, nil
}

// BackupFlash dumps every non-blank slot in [lo, hi) to dir/slot_XX.bin.
func (d *Display) BackupFlash(dir string, lo, hi int) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var written []string
	for slot := lo; slot < hi; slot++ {
		data, err := d.FlashRead(slot, 0, FlashSlot)
		if err != nil {
			return written, err
		}
		blank := true
		for _, b := range data {
			if b != 0x00 && b != 0xFF {
				blank = false
				break
			}
		}
		if blank {
			continue
		}
		path := filepath.Join(dir, fmt.Sprintf("slot_%02x.bin", slot))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return written, err
		}
		written = append(written, path)
	}
	return written, nil
}
