package dwin

// cp1251High is the CP1251 mapping of codes 0x80..0xBF; 0 marks the hole at 0x98.
var cp1251High = [64]rune{
	'\u0402', '\u0403', '\u201A', '\u0453', '\u201E', '\u2026', '\u2020', '\u2021',
	'\u20AC', '\u2030', '\u0409', '\u2039', '\u040A', '\u040C', '\u040B', '\u040F',
	'\u0452', '\u2018', '\u2019', '\u201C', '\u201D', '\u2022', '\u2013', '\u2014',
	0, '\u2122', '\u0459', '\u203A', '\u045A', '\u045C', '\u045B', '\u045F',
	'\u00A0', '\u040E', '\u045E', '\u0408', '\u00A4', '\u0490', '\u00A6', '\u00A7',
	'\u0401', '\u00A9', '\u0404', '\u00AB', '\u00AC', '\u00AD', '\u00AE', '\u0407',
	'\u00B0', '\u00B1', '\u0406', '\u0456', '\u0491', '\u00B5', '\u00B6', '\u00B7',
	'\u0451', '\u2116', '\u0454', '\u00BB', '\u0458', '\u0405', '\u0455', '\u0457',
}

// CP1251 encodes text as bytes for the panel's generated 8-bit font. Unmappable runes
// become '?', like Python's str.encode("cp1251", errors="replace").
func CP1251(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r >= 0x410 && r <= 0x44F: // А..я sits at 0xC0..0xFF
			out = append(out, byte(r-0x410+0xC0))
		default:
			b := byte('?')
			for i, c := range cp1251High {
				if c == r && c != 0 {
					b = byte(0x80 + i)
					break
				}
			}
			out = append(out, b)
		}
	}
	return out
}

// CP1251Rune decodes one CP1251 byte; undefined codes report false.
func CP1251Rune(code byte) (rune, bool) {
	if code < 0x80 {
		return rune(code), true
	}
	if code >= 0xC0 {
		return rune(0x410 + int(code) - 0xC0), true
	}
	r := cp1251High[code-0x80]
	return r, r != 0
}
