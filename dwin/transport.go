package dwin

import (
	"fmt"
	"sync"
	"time"
)

// Transport is the byte pipe a Display talks over.
//
// It is deliberately just io.Reader + io.Writer, so a machine.UART, a TCP bridge or a
// test double works without an adapter.
type Transport interface {
	Write(p []byte) (int, error)
	Read(p []byte) (int, error)
}

// Closer is an optional transport capability; Display.Close uses it when available.
type Closer interface {
	Close() error
}

// VPCall is one 0x82 write observed by FakeDisplay.
type VPCall struct {
	VP    uint16
	Words []uint16
}

// FakeDisplay is an in-memory panel used by the tests: it answers 0x82/0x83
// against a word array and records enough flash traffic to check upload order.
type FakeDisplay struct {
	mu     sync.Mutex
	mem    []uint16
	out    []byte
	closed bool

	// Writes is every 0x82 write, in order.
	Writes []VPCall
	// FlashOrder lists the 32 KiB block numbers addressed by 0x5A02 commands.
	FlashOrder []int
	// Flash holds the staged bytes per block.
	Flash map[int][]byte
	// Events records the command order as "flash:N", "write:0xVP" and "read:0xVP".
	Events []string
}

// NewFakeDisplay returns a simulated panel with `words` of variable memory.
func NewFakeDisplay(words int) *FakeDisplay {
	return &FakeDisplay{mem: make([]uint16, words), Flash: map[int][]byte{}}
}

func (f *FakeDisplay) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		cmd, payload, used, ok := DecodeFrame(p)
		if !ok {
			return len(p), nil
		}
		p = p[used:]
		switch cmd {
		case CmdWriteVP:
			vp := int(payload[0])<<8 | int(payload[1])
			words := BytesToWords(payload[2:])
			f.Writes = append(f.Writes, VPCall{VP: uint16(vp), Words: append([]uint16{}, words...)})
			flash := vp == int(VPExternalFl) && len(words) >= 2 && words[0] == 0x5A02
			if flash {
				f.Events = append(f.Events, fmt.Sprintf("flash:%d", int(words[1])))
			} else {
				f.Events = append(f.Events, fmt.Sprintf("write:%#04x", vp))
			}
			copy(f.mem[vp:], words)
			if flash {
				block := int(words[1])
				f.FlashOrder = append(f.FlashOrder, block)
				n := FlashBlock / 2
				if int(StagingVP)+n > len(f.mem) {
					n = len(f.mem) - int(StagingVP)
				}
				if n > 0 {
					f.Flash[block] = append([]byte{}, WordsToBytes(f.mem[StagingVP:StagingVP+uint16(n)])...)
				}
				// the fake copy finishes at once, so the busy flag clears
				f.mem[VPExternalFl] = 0
			}
			f.out = append(f.out, BuildFrame(CmdWriteVP, ACK, false)...)
		case CmdReadVP:
			vp := int(payload[0])<<8 | int(payload[1])
			n := int(payload[2])
			f.Events = append(f.Events, fmt.Sprintf("read:%#04x", vp))
			body := []byte{payload[0], payload[1], byte(n)}
			body = append(body, WordsToBytes(f.mem[vp:vp+n])...)
			f.out = append(f.out, BuildFrame(CmdReadVP, body, false)...)
		default:
			f.out = append(f.out, BuildFrame(cmd, ACK, false)...)
		}
	}
}

func (f *FakeDisplay) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := copy(p, f.out)
	f.out = f.out[n:]
	return n, nil
}

func (f *FakeDisplay) ResetInput() error                    { f.mu.Lock(); f.out = nil; f.mu.Unlock(); return nil }
func (f *FakeDisplay) SetReadTimeout(_ time.Duration) error { return nil }
func (f *FakeDisplay) Close() error                         { f.closed = true; return nil }
