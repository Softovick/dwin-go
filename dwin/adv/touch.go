// Package adv compiles a declarative YAML project into DGUS download files.
package adv

import "encoding/binary"

const (
	noPage   = 0xFF00
	noEffect = 0xFF00
)

func u16(vs ...uint16) []byte {
	out := make([]byte, 2*len(vs))
	for i, v := range vs {
		binary.BigEndian.PutUint16(out[2*i:], v)
	}
	return out
}

func area(xs, ys, xe, ye uint16) []byte { return u16(xs, ys, xe, ye) }

// rec builds a fixed-size touch record and copies `chunks` in order.
func rec(size int, chunks ...[]byte) []byte {
	out := make([]byte, size)
	off := 0
	for _, c := range chunks {
		off += copy(out[off:], c)
	}
	return out
}

func fill(b []byte, off int, data []byte) { copy(b[off:], data) }

// TouchBase is the 16-byte header shared by every touch record.
func TouchBase(picID uint16, a [4]uint16, tpCode, picNext, picOn uint16) []byte {
	head := make([]byte, 16)
	binary.BigEndian.PutUint16(head[0:], picID&0x03FF)
	copy(head[2:10], area(a[0], a[1], a[2], a[3]))
	binary.BigEndian.PutUint16(head[10:], picNext)
	binary.BigEndian.PutUint16(head[12:], picOn)
	binary.BigEndian.PutUint16(head[14:], tpCode)
	return head
}

// TouchKey is a basic touch: the key code is the TP_Code. picNext 0 = no switch.
func TouchKey(picID uint16, a [4]uint16, key uint16, picNext int) []byte {
	nxt := uint16(noPage)
	if picNext >= 0 {
		nxt = uint16(picNext)
	}
	return TouchBase(picID, a, key, nxt, noEffect)
}

// TouchReturnKey is TP_Code 0xFE05/FD05 (32 B): writes the key code to VP.
func TouchReturnKey(picID uint16, a [4]uint16, vp, key uint16, vpMode, hold10ms byte,
	autoUpload bool, picNext int) []byte {
	code := uint16(0xFE05)
	if !autoUpload {
		code = 0xFD05
	}
	nxt := uint16(noPage)
	if picNext >= 0 {
		nxt = uint16(picNext)
	}
	b := rec(32, TouchBase(picID, a, code, nxt, noEffect))
	b[0x10] = 0xFE
	fill(b, 0x11, u16(vp))
	b[0x13] = vpMode
	fill(b, 0x14, u16(key))
	b[0x16] = hold10ms
	return b
}

// TouchInput is TP_Code 0xFE00/FD00 (64 B): numeric keyboard writing to VP.
type TouchInput struct {
	PicID            uint16
	Area             [4]uint16
	VP               uint16
	VarType          byte
	NInt, NDot       byte
	CursorX, CursorY uint16
	Color            uint16
	Lib, Font        byte
	CursorColor      byte
	Hide             bool
	KBPage           uint16
	KBArea           [4]uint16
	KBX, KBY         uint16
	VMin, VMax       int32
	Limit            bool
	AutoUpload       bool
	PicNext          int
}

// Record renders the 64-byte data-input record.
func (t TouchInput) Record() []byte {
	code := uint16(0xFE00)
	if !t.AutoUpload {
		code = 0xFD00
	}
	nxt := uint16(noPage)
	if t.PicNext >= 0 {
		nxt = uint16(t.PicNext)
	}
	b := rec(64, TouchBase(t.PicID, t.Area, code, nxt, noEffect))
	b[0x10] = 0xFE
	fill(b, 0x11, u16(t.VP))
	b[0x13] = t.VarType
	b[0x14] = t.NInt
	b[0x15] = t.NDot
	fill(b, 0x16, u16(t.CursorX, t.CursorY))
	fill(b, 0x1A, u16(t.Color))
	b[0x1C] = t.Lib
	b[0x1D] = t.Font
	b[0x1E] = t.CursorColor
	if !t.Hide {
		b[0x1F] = 1
	}
	b[0x20] = 0xFE
	if t.KBPage != t.PicID {
		b[0x21] = 1
	}
	fill(b, 0x22, u16(t.KBPage))
	fill(b, 0x24, area(t.KBArea[0], t.KBArea[1], t.KBArea[2], t.KBArea[3]))
	fill(b, 0x2C, u16(t.KBX, t.KBY))
	b[0x30] = 0xFE
	if t.Limit {
		b[0x31] = 0xFF
	}
	binary.BigEndian.PutUint32(b[0x32:], uint32(t.VMin))
	binary.BigEndian.PutUint32(b[0x36:], uint32(t.VMax))
	b[0x3F] = 0xFF
	return b
}

// TouchTextInput is TP_Code 0xFE06/FD06 (64 B): ASCII text field with a pop-up keypad.
// The layout follows T5L DGUS II 6.7.1, which differs from the numeric input record.
type TouchTextInput struct {
	PicID       uint16
	Area        [4]uint16
	VP          uint16
	MaxWords    byte // VP_Len_Max in words; the panel appends a 0xFFFF terminator
	ScanMode    byte
	Lib, Font   byte
	FontVer     byte // 0 = the kernel rule (height = 2 x width)
	Color       uint16
	CursorColor byte
	ReturnLen   bool // Scan_Return_Mode 0x55: length lands in the word below VP
	KBPage      uint16
	KBArea      [4]uint16
	Hidden      bool
	Layer       byte
	AutoUpload  bool
	PicNext     int
}

// Record renders the 64-byte ASCII text input record.
func (t TouchTextInput) Record() []byte {
	code := uint16(0xFE06)
	if !t.AutoUpload {
		code = 0xFD06
	}
	nxt := uint16(noPage)
	if t.PicNext >= 0 {
		nxt = uint16(t.PicNext)
	}
	b := rec(64, TouchBase(t.PicID, t.Area, code, nxt, noEffect))
	b[0x10] = 0xFE
	fill(b, 0x11, u16(t.VP))
	b[0x13] = t.MaxWords
	b[0x14] = t.ScanMode
	b[0x15] = t.Lib
	b[0x16] = t.Font
	// Lib 0 is the kernel font and forces height = 2 x width; a real ASCII font
	// library carries its own cell, so its height is used as given.
	b[0x17] = t.FontVer
	if b[0x17] == 0 {
		b[0x17] = t.Font * 2
		if t.Lib != 0 {
			b[0x17] = t.Font
		}
	}
	b[0x18] = t.CursorColor
	fill(b, 0x19, u16(t.Color))
	fill(b, 0x1B, u16(t.Area[0], t.Area[1]))
	if t.ReturnLen {
		b[0x1F] = 0x55
	}
	b[0x20] = 0xFE
	fill(b, 0x21, u16(t.Area[2], t.Area[3]))
	if t.KBPage != t.PicID {
		b[0x25] = 1
	}
	fill(b, 0x26, u16(t.KBPage))
	fill(b, 0x28, area(t.KBArea[0], t.KBArea[1], t.KBArea[2], t.KBArea[3]))
	b[0x30] = 0xFE
	if t.Hidden {
		b[0x35] = 1
	}
	b[0x36] = t.Layer
	b[0x3F] = 0x02 // ASCII (as opposed to GBK) input mode
	return b
}

// TouchIncremental is TP_Code 0xFE02/FD02 (32 B): +/- button.
func TouchIncremental(picID uint16, a [4]uint16, vp, step, vMin, vMax uint16, decrease, wrap,
	once bool, vpMode, keyDelay byte, autoUpload bool, picNext int) []byte {
	code := uint16(0xFE02)
	if !autoUpload {
		code = 0xFD02
	}
	nxt := uint16(noPage)
	if picNext >= 0 {
		nxt = uint16(picNext)
	}
	b := rec(32, TouchBase(picID, a, code, nxt, noEffect))
	b[0x10] = 0xFE
	fill(b, 0x11, u16(vp))
	b[0x13] = vpMode
	if !decrease {
		b[0x14] = 1
	}
	if wrap {
		b[0x15] = 1
	}
	fill(b, 0x16, u16(step, vMin, vMax))
	if once {
		b[0x1C] = 1
	}
	b[0x1D] = keyDelay
	return b
}

// TouchBit is TP_Code 0xFE0D/FD0D (32 B): set/clear/toggle one bit of VP.
func TouchBit(picID uint16, a [4]uint16, vp uint16, bitPos byte, mode byte, autoUpload bool,
	picNext int) []byte {
	code := uint16(0xFE0D)
	if !autoUpload {
		code = 0xFD0D
	}
	nxt := uint16(noPage)
	if picNext >= 0 {
		nxt = uint16(picNext)
	}
	b := rec(32, TouchBase(picID, a, code, nxt, noEffect))
	b[0x10] = 0xFE
	fill(b, 0x11, u16(vp))
	b[0x13] = bitPos
	b[0x14] = mode
	return b
}

// TouchPageSlide is TP_Code 0xFE0B (32 B): swipe to switch pages.
func TouchPageSlide(picID uint16, a [4]uint16, prev, next uint16, vertical bool, speed byte,
	distance uint16) []byte {
	b := rec(32, TouchBase(picID, a, 0xFE0B, noPage, noEffect))
	b[0x10] = 0xFE
	b[0x11] = byte(prev)
	b[0x13] = byte(next)
	b[0x19] = speed
	fill(b, 0x1A, u16(distance))
	if vertical {
		b[0x1C] = 0x80
	}
	return b
}

// Build13 concatenates records and appends the 0xFFFF terminator.
func Build13(records [][]byte) []byte {
	var out []byte
	for _, r := range records {
		out = append(out, r...)
	}
	return append(out, 0xFF, 0xFF)
}
