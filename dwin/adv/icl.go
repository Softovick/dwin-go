package adv

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"

	"github.com/softovick/dwin-go/dwin"
)

// ICL ("DGUS_3") image library layout, reverse-engineered and verified byte-exact
// against vendor files. See docs/data-formats.md §5.
var iclMagic = []byte("DGUS_3")

// JPEG limits per ASIC: T5L1 248 KiB, T5L2 760 KiB.
const (
	JPEGLimitT5L1 = 253942
	JPEGLimitT5L2 = 778230
)

func findMarker(buf []byte, marker byte, start int) int {
	i := start
	for i+4 <= len(buf) {
		if buf[i] != 0xFF {
			return -1
		}
		m := buf[i+1]
		if m == 0xFF {
			i++
			continue
		}
		if m == marker {
			return i
		}
		if m == 0xD8 || m == 0x01 || (m >= 0xD0 && m <= 0xD7) {
			i += 2
			continue
		}
		i += 2 + int(binary.BigEndian.Uint16(buf[i+2:]))
	}
	return -1
}

// PrepareJPEG applies the two panel-specific transformations and returns the
// dimensions, the header length and the padded JPEG.
func PrepareJPEG(src []byte, limit int) (w, h, headerLen int, out []byte, err error) {
	if len(src) < 2 || src[0] != 0xFF || src[1] != 0xD8 {
		return 0, 0, 0, nil, fmt.Errorf("not a JPEG")
	}
	data := append([]byte{}, src...)
	sof := findMarker(data, 0xC0, 2)
	if sof < 0 {
		return 0, 0, 0, nil, fmt.Errorf("baseline SOF0 required")
	}
	h = int(binary.BigEndian.Uint16(data[sof+5:]))
	w = int(binary.BigEndian.Uint16(data[sof+7:]))
	if com := findMarker(data, 0xFE, 2); com >= 0 {
		n := int(binary.BigEndian.Uint16(data[com+2:]))
		data = append(data[:com], data[com+2+n:]...)
	}
	if limit > 0 && len(data) > limit {
		return 0, 0, 0, nil, fmt.Errorf("JPEG is %d bytes, limit %d", len(data), limit)
	}
	sos := findMarker(data, 0xDA, 2)
	if sos < 0 {
		return 0, 0, 0, nil, fmt.Errorf("no SOS marker")
	}
	segLen := int(binary.BigEndian.Uint16(data[sos+2:]))
	if r := (sos + 2 + segLen + 10) % 4; r != 0 {
		// filler is 0xFF: the panel's decoder expects JPEG fill bytes here
		pad := bytes.Repeat([]byte{0xFF}, 4-r)
		end := sos + 2 + segLen
		data = append(data[:end], append(pad, data[end:]...)...)
		segLen += 4 - r
		binary.BigEndian.PutUint16(data[sos+2:], uint16(segLen))
	}
	if r := (len(data) + 10) % 4; r != 0 {
		data = append(data, make([]byte, 4-r)...)
	}
	data = append(data, make([]byte, 8)...)
	return w, h, sos + 2 + segLen, data, nil
}

// EncodeJPEG encodes a Go image as baseline JPEG.
func EncodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildICL packs images (id -> JPEG bytes) into a .icl.
func BuildICL(images map[int][]byte, limit int) ([]byte, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("empty image library")
	}
	maxID := 0
	for id := range images {
		if id > maxID {
			maxID = id
		}
	}
	start := 16 + 4*(maxID+1)
	index := make([]byte, 4*(maxID+1))
	var body []byte
	for id := 0; id <= maxID; id++ {
		jpg, ok := images[id]
		if !ok {
			continue
		}
		w, h, hl, padded, err := PrepareJPEG(jpg, limit)
		if err != nil {
			return nil, fmt.Errorf("image %d: %w", id, err)
		}
		binary.BigEndian.PutUint32(index[4*id:], uint32(start+len(body)))
		var hdr [10]byte
		binary.BigEndian.PutUint16(hdr[0:], uint16(w))
		binary.BigEndian.PutUint16(hdr[2:], uint16(h))
		binary.BigEndian.PutUint16(hdr[4:], uint16(hl))
		binary.BigEndian.PutUint32(hdr[6:], uint32(len(padded)-hl))
		body = append(body, hdr[:]...)
		body = append(body, padded...)
	}
	total := start + len(body)
	out := append([]byte{}, iclMagic...)
	out = append(out, 0, 0)
	var sz [4]byte
	binary.BigEndian.PutUint32(sz[:], uint32(total-8))
	out = append(out, sz[:]...)
	out = append(out, 4, byte(maxID>>8), byte(maxID), 0)
	out = append(out, index...)
	out = append(out, body...)
	sum := dwin.CRC16(out[8:])
	out[6] = byte(sum)
	out[7] = byte(sum >> 8)
	return out, nil
}

// ParseICL restores {id: jpeg} from a .icl.
func ParseICL(data []byte) (map[int][]byte, error) {
	if len(data) < 16 || string(data[:6]) != string(iclMagic) {
		return nil, fmt.Errorf("not a DGUS_3 ICL")
	}
	// Vendor files disagree on whether this field is a max id or a count, so walk
	// the index until an entry stops looking like a valid image.
	declared := int(binary.BigEndian.Uint16(data[13:]))
	out := make(map[int][]byte, declared+2)
	for id := 0; id < declared+2 && 16+4*id+4 <= len(data); id++ {
		off := int(binary.BigEndian.Uint32(data[16+4*id:]))
		if off == 0 || off+10 > len(data) {
			continue
		}
		hl := int(binary.BigEndian.Uint16(data[off+4:]))
		dl := int(binary.BigEndian.Uint32(data[off+6:]))
		if off+10+hl+dl > len(data) {
			continue
		}
		out[id] = restoreJPEG(data[off+10:off+10+hl], data[off+10+hl:off+10+hl+dl])
	}
	return out, nil
}

func restoreJPEG(header, data []byte) []byte {
	h := append([]byte{}, header...)
	if sos := bytes.LastIndex(h, []byte{0xFF, 0xDA}); sos >= 0 {
		stored := int(binary.BigEndian.Uint16(h[sos+2:]))
		real := 6 + 2*int(h[sos+4])
		if stored > real {
			h = append(h[:sos+2+real], h[sos+2+stored:]...)
			binary.BigEndian.PutUint16(h[sos+2:], uint16(real))
		}
	}
	out := append(h, data...)
	if end := bytes.LastIndex(out, []byte{0xFF, 0xD9}); end >= 0 {
		out = out[:end+2]
	}
	return out
}
