// Package dwin implements the DWIN DGUS II variable-memory serial protocol.
//
// A frame is `5A A5 | length | cmd | data... [| crc16]`, where length counts
// cmd + data + crc and the optional CRC-16/MODBUS covers cmd + data, sent
// little-endian. All multi-byte fields are big-endian.
package dwin

import "encoding/binary"

// Commands.
const (
	CmdWriteReg   = 0x80 // page, addr, data      -> "OK"
	CmdReadReg    = 0x81 // page, addr, nbytes    -> data
	CmdWriteVP    = 0x82 // vp, words             -> "OK"
	CmdReadVP     = 0x83 // vp, word count        -> words
	CmdWriteCurve = 0x84 // channel mask, words   -> "OK"
	CmdWriteVD    = 0x86 // 24-bit addr, dwords   -> "OK"
	CmdReadVD     = 0x87 // 24-bit addr, count    -> dwords
)

// MaxReadWords is the largest read the panel answers in one frame. The manual
// says 125, but the kernel's reply buffer is 240 bytes, so more times out.
const MaxReadWords = 120

// MaxWriteWords is the largest write that fits in one frame: 240 data bytes.
const MaxWriteWords = 120

// MaxCurveWords is the largest curve block that fits in one frame: the channel
// mask takes one byte of the 240-byte payload.
const MaxCurveWords = 119

// System variables (see docs/protocol.md).
const (
	VPReset       = 0x0004
	VPOSUpdate    = 0x0006
	VPNorFlash    = 0x0008
	VPUartConfig  = 0x000C
	VPCTPVersion  = 0x000E
	VPVersion     = 0x000F
	VPRTC         = 0x0010
	VPPageNow     = 0x0014
	VPGUIStatus   = 0x0015
	VPTPStatus    = 0x0016
	VPLedNow      = 0x0031
	VPADValues    = 0x0032
	VPLcdHor      = 0x007A
	VPLcdVer      = 0x007B
	VPSystemCfg   = 0x0080
	VPLedCfg      = 0x0082
	VPPageSet     = 0x0084
	VPWaePlay     = 0x00A0
	VPExternalFl  = 0x00AA
	VPRTCSet      = 0x009C
	VPTPAccess    = 0x00B0
	VPBGICLSwitch = 0x00DE
	VPStopRefresh = 0x00FC
	VPVarChange   = 0x0F00
)

// Control values.
const (
	ResetMagic   = 0x55AA // followed by 0x5AA5
	PageSetMagic = 0x5A01
	TouchUpdated = 0x5A
)

// Touch states reported in VP 0x0016 low byte.
const (
	TouchRelease    = 0
	TouchFirstPress = 1
	TouchLift       = 2
	TouchPressing   = 3
)

// ACK is the 2-byte payload of a successful write.
var ACK = []byte{'O', 'K'}

// CRC16 computes CRC-16/MODBUS (reflected 0x8005, init 0xFFFF).
func CRC16(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// BuildFrame assembles a frame; crc enables the trailing checksum.
func BuildFrame(cmd byte, payload []byte, crc bool) []byte {
	n := 1 + len(payload)
	if crc {
		n += 2
	}
	out := make([]byte, 0, 3+n)
	out = append(out, 0x5A, 0xA5, byte(n), cmd)
	out = append(out, payload...)
	if crc {
		sum := CRC16(out[3:])
		out = append(out, byte(sum), byte(sum>>8))
	}
	return out
}

// DecodeFrame returns the first complete frame in buf as (cmd, payload, consumed).
// ok is false when no complete frame is present yet.
func DecodeFrame(buf []byte) (cmd byte, payload []byte, consumed int, ok bool) {
	start := -1
	for i := 0; i+1 < len(buf); i++ {
		if buf[i] == 0x5A && buf[i+1] == 0xA5 {
			start = i
			break
		}
	}
	if start < 0 || len(buf) < start+3 {
		return 0, nil, 0, false
	}
	total := 3 + int(buf[start+2])
	if len(buf) < start+total {
		return 0, nil, 0, false
	}
	return buf[start+3], buf[start+4 : start+total], start + total, true
}

// WordsToBytes encodes words big-endian.
func WordsToBytes(words []uint16) []byte {
	out := make([]byte, 2*len(words))
	for i, w := range words {
		binary.BigEndian.PutUint16(out[2*i:], w)
	}
	return out
}

// BytesToWords decodes big-endian words; a trailing odd byte is ignored.
func BytesToWords(data []byte) []uint16 {
	out := make([]uint16, len(data)/2)
	for i := range out {
		out[i] = binary.BigEndian.Uint16(data[2*i:])
	}
	return out
}
