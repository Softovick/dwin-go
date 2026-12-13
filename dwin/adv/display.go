package adv

import (
	"encoding/binary"
	"fmt"
	"sort"
)

const (
	indexSlots = 4092
	dataBase   = 16 + 4*indexSlots
	noSP       = 0xFFFF
)

var headerMagic = []byte("\x14DGUS_2\x10")

// RGB565 converts 0xRRGGBB to a 16-bit panel colour.
func RGB565(rgb uint32) uint16 {
	r := (rgb >> 16) & 0xFF
	g := (rgb >> 8) & 0xFF
	b := rgb & 0xFF
	return uint16((r>>3)<<11 | (g>>2)<<5 | b>>3)
}

// showRec builds a 32-byte display record; desc starts at offset 0x06.
func showRec(typeCode byte, desc []byte, lenDsc uint16) ([]byte, error) {
	if len(desc) > 26 {
		return nil, fmt.Errorf("description of type 0x%02X is %d bytes, max 26", typeCode, len(desc))
	}
	rec := make([]byte, 32)
	rec[0] = 0x5A
	rec[1] = typeCode
	binary.BigEndian.PutUint16(rec[2:], noSP)
	binary.BigEndian.PutUint16(rec[4:], lenDsc)
	copy(rec[6:], desc)
	return rec, nil
}

// Icon is display type 0x00: an icon chosen by a value range.
func Icon(vp, x, y, vMin, vMax, iconMin, iconMax uint16, iconLib, mode, layer, iconGamma,
	picGamma, filter byte) ([]byte, error) {
	desc := append(u16(vp, x, y, vMin, vMax, iconMin, iconMax),
		iconLib, mode, layer, iconGamma, picGamma, filter)
	return showRec(0x00, desc, 0x0A)
}

// Data is display type 0x10: a numeric value rendered as text.
func Data(vp, x, y, colour uint16, fontSize, digits, decimals, varType byte, align byte,
	zeros bool, unit string, lib byte) ([]byte, error) {
	flags := align & 3 // 0 left, 1 right, 2 centre (same order as Text)
	if zeros {
		flags |= 0x40
	}
	desc := append(u16(vp, x, y, colour), lib, fontSize, flags, digits, decimals, varType)
	u := []byte(unit)
	if len(u) > 11 {
		u = u[:11]
	}
	desc = append(desc, byte(len(u)))
	padded := make([]byte, 11)
	copy(padded, u)
	desc = append(desc, padded...)
	return showRec(0x10, desc, 0x0D)
}

// Text is display type 0x11: a string of `length` bytes read from VP.
// `textDis` is extra spacing in px between glyphs.
// Encode 2 (GBK) is the right default: it renders ASCII with the built-in 0# font,
// while mode 0 expects a custom single-byte font library.
func Text(vp, x, y, colour uint16, box [4]uint16, length uint16, fontX, fontY, fontID,
	encode, hAlign, vAlign byte, spacing bool, textDis byte) ([]byte, error) {
	mode := encode | (hAlign << 5) | (vAlign << 4)
	if spacing {
		mode |= 0x80
	}
	desc := u16(vp, x, y, colour, box[0], box[1], box[2], box[3], length)
	// Two library slots exist: in modes 0 (8-bit) and 5 (UNICODE) the whole library is read
	// through Font1_ID and Font0_ID must be 0; modes 1-4 take single-byte ASCII from
	// Font0_ID and the double-byte glyphs from Font1_ID (MAN:7639-7652).
	font0, font1 := fontID, fontID
	if encode == 0 || encode == 5 {
		font0, font1 = 0, fontID
	}
	desc = append(desc, font0, font1, fontX, fontY, mode, textDis, 0)
	return showRec(0x11, desc, 0x0D)
}

// RTC is display type 0x12 with VP 0: a text clock.
func RTC(x, y, colour uint16, fontX byte, format string) ([]byte, error) {
	desc := append(u16(0x0000, x, y, colour), 0, fontX)
	fmt16 := make([]byte, 16)
	copy(fmt16, format)
	desc = append(desc, fmt16...)
	return showRec(0x12, desc, 0x0D)
}

// HexData is display type 0x13: a hexadecimal dump of `bytesN` bytes.
func HexData(vp, x, y, colour uint16, bytesN byte, bcd bool, fontX, lib byte) ([]byte, error) {
	flag := bytesN & 0x0F
	if bcd {
		flag |= 0x80
	}
	desc := append(u16(vp, x, y, colour), flag, lib, fontX, 0)
	desc = append(desc, make([]byte, 14)...)
	return showRec(0x13, desc, 0x0D)
}

// Bar is display type 0x23: a process bar.
func Bar(vp uint16, box [4]uint16, fg, bg, border, vMin, vMax uint16, direction byte,
	reportPercent bool, vpRT uint16) ([]byte, error) {
	mode := byte(0)
	if reportPercent {
		mode = 0x80
	}
	desc := u16(vp, box[0], box[1], box[2], box[3], border, fg, bg, vMax, vMin)
	desc = append(desc, mode, direction, 0, 0) // data_type, reserved (VP_RT at 0x1E)
	desc = append(desc, u16(vpRT)...)
	return showRec(0x23, desc, 0x0D)
}

// Curve is display type 0x20: a real-time curve fed through command 0x84.
func Curve(box [4]uint16, ch byte, colour, yCentral, vdCentral, mulY uint16, disHor,
	pixelScale, mode byte, pointsOnly bool) ([]byte, error) {
	flags := byte(0)
	if pointsOnly {
		flags = 0x80
	}
	desc := append([]byte{mode, flags}, u16(box[0], box[1], box[2], box[3], yCentral,
		vdCentral, colour, mulY)...)
	desc = append(desc, ch, disHor, pixelScale, 0)
	return showRec(0x20, desc, 0x0B)
}

// Graphics is display type 0x21: executes a drawing command list stored at vp.
//
// The list is `cmd(u16) count(u16) payload...`, terminated by 0xFF00. Used to clear the
// screen on a page that has no background image of its own.
func Graphics(vp uint16, box [4]uint16, dashed bool) ([]byte, error) {
	dash := byte(0)
	if dashed {
		dash = 0x5A
	}
	desc := u16(vp, box[0], box[1], box[2], box[3])
	desc = append(desc, dash, 0, 0, 0, 0, 0)
	return showRec(0x21, desc, 0x08)
}

// Brightness is display type 0x26: area brightness.
func Brightness(vp uint16, mode, maxLevel byte) ([]byte, error) {
	desc := append(u16(vp), mode, maxLevel)
	return showRec(0x26, desc, 0x05)
}

// Build14 assembles the indexed 14.bin container.
func Build14(pages map[int][][]byte) ([]byte, error) {
	ids := make([]int, 0, len(pages))
	for id := range pages {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	maxPage := 0
	if len(ids) > 0 {
		maxPage = ids[len(ids)-1]
	}
	if maxPage >= indexSlots {
		return nil, fmt.Errorf("page id must be < %d", indexSlots)
	}
	index := make([]byte, 4*indexSlots)
	var body []byte
	for _, page := range ids {
		recs := pages[page]
		if len(recs) > 255 {
			return nil, fmt.Errorf("page %d: at most 255 display controls", page)
		}
		offset := dataBase + len(body)
		index[4*page] = byte(len(recs))
		index[4*page+1] = byte(offset >> 16)
		index[4*page+2] = byte(offset >> 8)
		index[4*page+3] = byte(offset)
		for _, r := range recs {
			body = append(body, r...)
		}
	}
	out := append([]byte{}, headerMagic...)
	out = append(out, byte(maxPage>>8), byte(maxPage))
	out = append(out, make([]byte, 6)...)
	out = append(out, index...)
	out = append(out, body...)
	tail := make([]byte, 32)
	for i := range tail {
		tail[i] = 0xFF
	}
	return append(out, tail...), nil
}
