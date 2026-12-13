package adv

import (
	"encoding/binary"
	"fmt"
)

// Cfg is the T5LCFG*.CFG byte map (docs/data-formats.md §6).
type Cfg struct{ Buf []byte }

// NewCfg starts from a vendor CFG (`base`) or from factory defaults.
func NewCfg(base []byte, size int) (*Cfg, error) {
	c := &Cfg{Buf: make([]byte, size)}
	if base != nil {
		if len(base) < 5 || string(base[:5]) != "T5LC1" {
			return nil, fmt.Errorf("not a T5L CFG")
		}
		c.Buf = append([]byte{}, base...)
		if len(c.Buf) < size {
			c.Buf = append(c.Buf, make([]byte, size-len(c.Buf))...)
		}
		return c, nil
	}
	copy(c.Buf[0:5], "T5LC1")
	c.Buf[0x24] = 0x00 // CKO off
	c.Buf[0x25] = 0x00
	c.Buf[0x27] = 0x5A // buzzer enable
	c.Buf[0x28] = 0x6E
	binary.BigEndian.PutUint16(c.Buf[0x29:], 0x0BB8)
	binary.BigEndian.PutUint16(c.Buf[0x2B:], 0x00F0)
	c.Buf[0x2D] = 0x0A
	return c, nil
}

// Flags builds byte 0x05.
func (c *Cfg) Flags(crc, music, load22, autoUpload, touchSound, standby bool, direction int) *Cfg {
	var v byte
	if crc {
		v |= 0x80
	}
	if music {
		v |= 0x40
	}
	if load22 {
		v |= 0x20
	}
	if autoUpload {
		v |= 0x10
	}
	if touchSound {
		v |= 0x08
	}
	if standby {
		v |= 0x04
	}
	v |= byte(DirectionCode(direction))
	c.Buf[0x05] = v
	return c
}

// DirectionCode maps degrees to the CFG encoding.
func DirectionCode(deg int) int {
	switch deg {
	case 90:
		return 1
	case 180:
		return 2
	case 270:
		return 3
	default:
		return 0
	}
}

// BackgroundICL sets byte 0x08 (default 0x20 = 32.icl).
func (c *Cfg) BackgroundICL(id int) *Cfg { c.Buf[0x08] = byte(id); return c }

// WaeFile sets the WAE animation file id at 0x07 (0 = none).
func (c *Cfg) WaeFile(id int) *Cfg { c.Buf[0x07] = byte(id & 0x3F); return c }

// Baud sets the divisor at 0x0A (115200 -> 0x001C).
func (c *Cfg) Baud(rate int) error {
	consts := map[int]uint16{9600: 0x0150, 19200: 0x00A8, 38400: 0x0054, 57600: 0x0038, 115200: 0x001C}
	v, ok := consts[rate]
	if !ok {
		return fmt.Errorf("unsupported baud rate %d", rate)
	}
	binary.BigEndian.PutUint16(c.Buf[0x0A:], v)
	return nil
}

// Backlight sets normal/standby brightness and the wake-up time.
func (c *Cfg) Backlight(on, off, wake10ms int) *Cfg {
	if on > 100 {
		on = 100
	}
	if off > 100 {
		off = 100
	}
	c.Buf[0x0C] = byte(on)
	c.Buf[0x0D] = byte(off)
	binary.BigEndian.PutUint16(c.Buf[0x0E:], uint16(wake10ms))
	return c
}

// InitFile sets which file is loaded into VP RAM at power-up (0x2E/0x2F).
func (c *Cfg) InitFile(id int) *Cfg {
	c.Buf[0x2E] = 0x5A
	c.Buf[0x2F] = byte(id)
	return c
}

// Bytes returns the file contents truncated to size.
func (c *Cfg) Bytes(size int) []byte {
	if size > len(c.Buf) {
		size = len(c.Buf)
	}
	return append([]byte{}, c.Buf[:size]...)
}
