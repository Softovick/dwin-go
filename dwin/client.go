package dwin

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// ErrTimeout means the panel did not answer in time.
var ErrTimeout = errors.New("dwin: timeout waiting for reply")

// ErrProtocol means the panel answered with something malformed.
var ErrProtocol = errors.New("dwin: protocol error")

// Event is an unsolicited frame pushed by the panel (variable auto-upload).
type Event struct {
	VP    uint16
	Words []uint16
	Raw   []byte
}

func (e Event) String() string { return fmt.Sprintf("VP 0x%04X = %v", e.VP, e.Words) }

// IsTouch reports whether the event carries raw touch data (VP 0x0016).
func (e Event) IsTouch() bool { return e.VP == VPTPStatus }

// TouchState decodes a touch event into (state, x, y).
func (e Event) TouchState() (state byte, x, y uint16, ok bool) {
	if !e.IsTouch() || len(e.Words) < 3 {
		return 0, 0, 0, false
	}
	return byte(e.Words[0] & 0xFF), e.Words[1], e.Words[2], true
}

// Display is a client for one panel.
type Display struct {
	t       Transport
	Timeout time.Duration
	CRC     bool
	Retries int
	buf     []byte
	inbox   []Event

	mu        sync.Mutex // one frame at a time: callers and the clock ticker share the UART
	clockStop chan struct{}
	bgICL     atomic.Uint32 // background library selected by ShowPage; 0 = unknown/power-on
}

// New wraps an arbitrary transport.
func New(t Transport) *Display {
	return &Display{t: t, Timeout: 500 * time.Millisecond, Retries: 2}
}

// Close releases the transport when it supports it.
func (d *Display) Close() error {
	if c, ok := d.t.(Closer); ok {
		return c.Close()
	}
	return nil
}

func (d *Display) send(cmd byte, payload []byte) error {
	_, err := d.t.Write(BuildFrame(cmd, payload, d.CRC))
	return err
}

func (d *Display) nextFrame(deadline time.Time) (byte, []byte, bool, error) {
	scratch := make([]byte, 256)
	for {
		if cmd, payload, used, ok := DecodeFrame(d.buf); ok {
			d.buf = d.buf[used:]
			return cmd, payload, true, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return 0, nil, false, nil
		}
		n, err := d.t.Read(scratch)
		if err != nil {
			return 0, nil, false, err
		}
		if n > 0 {
			d.buf = append(d.buf, scratch[:n]...)
		}
	}
}

func (d *Display) dispatch(cmd byte, payload []byte) {
	if cmd != CmdReadVP || len(payload) < 3 {
		return
	}
	vp := uint16(payload[0])<<8 | uint16(payload[1])
	d.inbox = append(d.inbox, Event{VP: vp, Words: BytesToWords(payload[3:]), Raw: payload})
}

// Transact sends one command and returns the matching reply payload. Auto-upload
// frames that arrive while waiting are queued as events.
func (d *Display) Transact(cmd byte, payload []byte, wantVP *uint16) ([]byte, error) {
	attempts := d.Retries + 1
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := 0; i < attempts; i++ {
		out, err := d.transactOnce(cmd, payload, wantVP)
		if err == nil {
			return out, nil
		}
		if !errors.Is(err, ErrTimeout) || i == attempts-1 {
			return nil, err
		}
		d.buf = nil
	}
	return nil, ErrTimeout
}

func (d *Display) transactOnce(cmd byte, payload []byte, wantVP *uint16) ([]byte, error) {
	deadline := time.Now().Add(d.Timeout)
	if err := d.send(cmd, payload); err != nil {
		return nil, err
	}
	for {
		got, body, ok, err := d.nextFrame(deadline)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w (cmd 0x%02X)", ErrTimeout, cmd)
		}
		if got != cmd {
			d.dispatch(got, body)
			continue
		}
		if wantVP != nil {
			if len(body) < 2 || (uint16(body[0])<<8|uint16(body[1])) != *wantVP {
				d.dispatch(got, body)
				continue
			}
		}
		return body, nil
	}
}

// ReadVP reads `words` 16-bit values starting at vp (auto-split above 120 words).
func (d *Display) ReadVP(vp uint16, words int) ([]uint16, error) {
	if words < 1 {
		return nil, fmt.Errorf("dwin: word count must be positive")
	}
	out := make([]uint16, 0, words)
	for words > 0 {
		n := words
		if n > MaxReadWords {
			n = MaxReadWords
		}
		got, err := d.readChunk(vp, n)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
		vp += uint16(n)
		words -= n
	}
	return out, nil
}

func (d *Display) readChunk(vp uint16, words int) ([]uint16, error) {
	req := []byte{byte(vp >> 8), byte(vp), byte(words)}
	reply, err := d.Transact(CmdReadVP, req, &vp)
	if err != nil {
		return nil, err
	}
	return BytesToWords(reply[3:]), nil
}

// WriteVP writes 16-bit values starting at vp, splitting long blocks into
// several frames.
func (d *Display) WriteVP(vp uint16, words []uint16) error {
	for i := 0; i < len(words); i += MaxWriteWords {
		end := i + MaxWriteWords
		if end > len(words) {
			end = len(words)
		}
		addr := vp + uint16(i)
		payload := append([]byte{byte(addr >> 8), byte(addr)}, WordsToBytes(words[i:end])...)
		reply, err := d.Transact(CmdWriteVP, payload, nil)
		if err != nil {
			return err
		}
		if len(reply) < 2 || reply[0] != 'O' || reply[1] != 'K' {
			return fmt.Errorf("%w: write not acknowledged: % x", ErrProtocol, reply)
		}
	}
	return nil
}

// ReadBytes reads n bytes from variable memory.
func (d *Display) ReadBytes(vp uint16, n int) ([]byte, error) {
	words, err := d.ReadVP(vp, (n+1)/2)
	if err != nil {
		return nil, err
	}
	return WordsToBytes(words)[:n], nil
}

// WriteBytes writes raw bytes from variable memory (odd length is padded).
func (d *Display) WriteBytes(vp uint16, data []byte) error {
	if len(data)%2 == 1 {
		data = append(append([]byte{}, data...), 0)
	}
	return d.WriteVP(vp, BytesToWords(data))
}

// WriteText writes a CP1251 string into a width-word string VP: it truncates to
// width*2-1 bytes and NUL-pads to width*2, so a UTF-8 string cannot spill into the
// next variable.
func (d *Display) WriteText(vp uint16, text string, width int) error {
	if width <= 0 {
		return fmt.Errorf("dwin: text width must be positive")
	}
	data := CP1251(text)
	if limit := width*2 - 1; len(data) > limit {
		data = data[:limit]
	}
	buf := make([]byte, width*2)
	copy(buf, data)
	return d.WriteBytes(vp, buf)
}

// WriteCurve pushes samples into the curve buffers (VP 0x1000-0x4FFF).
//
// chMask is a bitmask of channels, not an index: 0x01 is channel 0, 0x83 sends
// channels 0, 1 and 7 interleaved. Mask 0 sends nothing. The buffer advances by
// itself, so a long run is just several frames.
func (d *Display) WriteCurve(chMask byte, values []uint16) error {
	for i := 0; i < len(values); i += MaxCurveWords {
		end := i + MaxCurveWords
		if end > len(values) {
			end = len(values)
		}
		payload := append([]byte{chMask}, WordsToBytes(values[i:end])...)
		reply, err := d.Transact(CmdWriteCurve, payload, nil)
		if err != nil {
			return err
		}
		if len(reply) < 2 || reply[0] != 'O' || reply[1] != 'K' {
			return fmt.Errorf("%w: curve write not acknowledged", ErrProtocol)
		}
	}
	return nil
}

// Version returns the CTP/GUI/OS versions read from VP 0x000E.
type Version struct {
	CTP uint8
	GUI uint8
	OS  uint8
}

func (d *Display) Version() (Version, error) {
	w, err := d.ReadVP(VPCTPVersion, 2)
	if err != nil {
		return Version{}, err
	}
	return Version{CTP: uint8(w[0] & 0xFF), GUI: uint8(w[1] >> 8), OS: uint8(w[1] & 0xFF)}, nil
}

// Resolution returns the panel size from VP 0x007A/0x007B.
func (d *Display) Resolution() (width, height uint16, err error) {
	w, err := d.ReadVP(VPLcdHor, 2)
	if err != nil {
		return 0, 0, err
	}
	return w[0], w[1], nil
}

// Page returns the page currently displayed.
func (d *Display) Page() (uint16, error) {
	w, err := d.ReadVP(VPPageNow, 1)
	if err != nil {
		return 0, err
	}
	return w[0], nil
}

// SetPage switches to `page`. The runtime command carries the id in one byte, so only
// 0..255 can be displayed.
func (d *Display) SetPage(page uint16) error {
	if page > 255 {
		return fmt.Errorf("dwin: page id must be 0..255")
	}
	return d.WriteVP(VPPageSet, []uint16{PageSetMagic, page})
}

// ShowPage selects the background library that carries the page, then switches to the
// page. A zero icl skips the selection (single-library projects and the notice page).
// The switch is two writes per the manual: 0x5A00 enables it, 0x00DF carries the ID.
func (d *Display) ShowPage(page, icl uint16) error {
	if icl != 0 && uint16(d.bgICL.Load()) != icl {
		if err := d.WriteVP(VPBGICLSwitch, []uint16{0x5A00}); err != nil {
			return fmt.Errorf("dwin: enable background ICL %d: %w", icl, err)
		}
		if err := d.WriteVP(VPBGICLSwitch+1, []uint16{icl}); err != nil {
			return fmt.Errorf("dwin: select background ICL %d: %w", icl, err)
		}
		d.bgICL.Store(uint32(icl))
		time.Sleep(20 * time.Millisecond)
	}
	if err := d.SetPage(page); err != nil {
		return err
	}
	// Re-issue once: the panel can acknowledge a page switch before its control layer
	// is redrawn, leaving the previous page's text over the new background.
	time.Sleep(30 * time.Millisecond)
	return d.SetPage(page)
}

// BeginUpdate shows the "updating" page before touching flash. With a progressVP the GUI
// keeps running so the page can display a percentage (each block already pauses it through
// the delay field); without one the GUI is frozen on the notice, the safest state while the
// image library is being replaced.
func (d *Display) BeginUpdate(page *uint16, progressVP *uint16) error {
	if page != nil {
		if err := d.SetPage(*page); err != nil {
			return err
		}
		time.Sleep(350 * time.Millisecond)
		if progressVP != nil {
			if err := d.WriteVP(*progressVP, []uint16{0}); err != nil {
				return err
			}
		}
	}
	if progressVP == nil {
		if err := d.StopRefresh(); err != nil {
			return err
		}
		time.Sleep(2 * time.Second)
	}
	return nil
}

// NoticeLine is one title line of the generated update page.
type NoticeLine struct {
	VP   uint16
	Text []byte
}

// ShowNotice shows the compiler's update page and fills its title and progress VPs.
// Call it after the full 14.bin was written and the panel reset. `clearWords` rewrites the graphics
// command list that fills the screen; a widget repaints only when its VP changes, so the
// list is preceded by a bare terminator to force a change even when it is identical.
func (d *Display) ShowNotice(page, progressVP, clearVP uint16, clearWords []uint16,
	lines []NoticeLine) error {
	if err := d.SetPage(page); err != nil {
		return err
	}
	time.Sleep(350 * time.Millisecond)
	// A command sent while the panel is still booting can be lost; one retry makes the
	// early notice reliable after reset.
	current, err := d.Page()
	if err != nil {
		return err
	}
	if current != page {
		if err := d.SetPage(page); err != nil {
			return err
		}
		time.Sleep(350 * time.Millisecond)
	}
	if clearVP != 0 && len(clearWords) > 0 {
		if err := d.WriteVP(clearVP, []uint16{0xFF00}); err != nil {
			return err
		}
		if err := d.WriteVP(clearVP, clearWords); err != nil {
			return err
		}
	}
	for _, line := range lines {
		data := line.Text
		if len(data)%2 == 1 {
			data = append(append([]byte{}, data...), 0)
		}
		if err := d.WriteVP(line.VP, BytesToWords(data)); err != nil {
			return err
		}
	}
	return d.WriteVP(progressVP, []uint16{0})
}

// EndUpdate reboots into the freshly written project.
func (d *Display) EndUpdate() error { return d.Reset() }

// SlotData is one file for UploadFiles.
type SlotData struct {
	Slot int
	Data []byte
}

// UploadFiles writes several files to flash, showing the notice and reporting progress.
// Image libraries (slot >= 32) are written last.
func (d *Display) UploadFiles(files []SlotData, delayMS int, noticePage, progressVP *uint16,
	progress func(done, total int)) ([]int, error) {
	// Insertion sort: no reflection, so this package also builds with TinyGo.
	items := append([]SlotData{}, files...)
	less := func(a, b SlotData) bool {
		if (a.Slot >= 32) != (b.Slot >= 32) {
			return a.Slot < 32
		}
		return a.Slot < b.Slot
	}
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && less(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	if err := d.BeginUpdate(noticePage, progressVP); err != nil {
		return nil, err
	}
	total := 0
	for _, it := range items {
		total += len(it.Data)
	}
	if total == 0 {
		total = 1
	}
	done, written := 0, make([]int, 0, len(items))
	for _, it := range items {
		base := done
		var progressErr error
		err := d.UploadSlotProgress(it.Slot, it.Data, delayMS,
			func(slotDone, slotTotal int) {
				if progressErr != nil {
					return
				}
				overall := base + slotDone
				if progressVP != nil {
					pct := uint16(100 * overall / total)
					if pct > 100 {
						pct = 100
					}
					if err := d.WriteVP(*progressVP, []uint16{pct}); err != nil {
						progressErr = err
						return
					}
				}
				if progress != nil {
					progress(overall, total)
				}
			})
		if err != nil {
			return written, err
		}
		if progressErr != nil {
			return written, progressErr
		}
		done += len(it.Data)
		written = append(written, it.Slot)
	}
	return written, nil
}

// Reset asks the panel to reboot (soft reset; it does not cut power and is ignored
// while a flash write is wedged).
func (d *Display) Reset() error {
	d.bgICL.Store(0)
	return d.WriteVP(VPReset, []uint16{ResetMagic, 0x5AA5})
}

// Brightness returns the current backlight percentage.
func (d *Display) Brightness() (uint8, error) {
	w, err := d.ReadVP(VPLedNow, 1)
	if err != nil {
		return 0, err
	}
	return uint8(w[0] & 0xFF), nil
}

// SetBrightness sets the backlight 0-100 %.
func (d *Display) SetBrightness(pct uint8) error {
	if pct > 100 {
		pct = 100
	}
	return d.WriteVP(VPLedCfg, []uint16{uint16(pct)<<8 | uint16(pct)})
}

// RTC mirrors VP 0x0010.
type RTC struct {
	Year, Month, Day, Week, Hour, Minute, Second int
}

// GetRTC reads the clock.
func (d *Display) GetRTC() (RTC, error) {
	w, err := d.ReadVP(VPRTC, 4)
	if err != nil {
		return RTC{}, err
	}
	return RTC{Year: 2000 + int(w[0]>>8), Month: int(w[0] & 0xFF),
		Day: int(w[1] >> 8), Week: int(w[1] & 0xFF),
		Hour: int(w[2] >> 8), Minute: int(w[2] & 0xFF), Second: int(w[3] >> 8)}, nil
}

// SetRTC writes the clock.
func (d *Display) SetRTC(t RTC) error {
	data := []byte{byte(t.Year % 100), byte(t.Month), byte(t.Day), byte(t.Week),
		byte(t.Hour), byte(t.Minute), byte(t.Second), 0}
	return d.WriteVP(VPRTC, BytesToWords(data))
}

// SyncRTC sets the panel clock from the host clock (local time).
func (d *Display) SyncRTC() (RTC, error) {
	now := time.Now()
	t := RTC{Year: now.Year(), Month: int(now.Month()), Day: now.Day(),
		Week: int(now.Weekday()), Hour: now.Hour(), Minute: now.Minute(), Second: now.Second()}
	return t, d.SetRTC(t)
}

// StartClock writes the host clock to the panel every interval, until StopClock.
//
// This panel keeps whatever time it is given and does not advance it, so a live
// clock on screen has to be pushed.
func (d *Display) StartClock(interval time.Duration) {
	if d.clockStop != nil {
		return
	}
	stop := make(chan struct{})
	d.clockStop = stop
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			if _, err := d.SyncRTC(); err != nil {
				// a dropped frame must not kill the clock
			}
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
}

// StopClock stops the ticker started by StartClock.
func (d *Display) StopClock() {
	if d.clockStop == nil {
		return
	}
	close(d.clockStop)
	d.clockStop = nil
}

// SetAutoUpload toggles the display's variable-change push (VP 0x0080 bit .4).
func (d *Display) SetAutoUpload(on bool) error {
	w, err := d.ReadVP(VPSystemCfg, 2)
	if err != nil {
		return err
	}
	d0 := byte(w[1] & 0xFF)
	if on {
		d0 |= 0x10
	} else {
		d0 &^= 0x10
	}
	// D3 = 0x5A arms the one-shot apply; D2 (sensitivity) is preserved.
	return d.WriteVP(VPSystemCfg, []uint16{0x5A00 | (w[0] & 0xFF), (w[1] & 0xFF00) | uint16(d0)})
}

// TouchStatus mirrors VP 0x0016.
type Touch struct {
	Updated bool
	State   byte
	X, Y    uint16
}

// TouchStatus polls the raw touch state.
func (d *Display) TouchStatus() (Touch, error) {
	w, err := d.ReadVP(VPTPStatus, 3)
	if err != nil {
		return Touch{}, err
	}
	return Touch{Updated: byte(w[0]>>8) == TouchUpdated, State: byte(w[0] & 0xFF),
		X: w[1], Y: w[2]}, nil
}

// PollEvents collects frames that arrived, waiting up to `wait` for the first.
func (d *Display) PollEvents(wait time.Duration) ([]Event, error) {
	deadline := time.Now().Add(wait)
	for {
		cmd, payload, ok, err := d.nextFrame(deadline)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		d.dispatch(cmd, payload)
	}
	out := d.inbox
	d.inbox = nil
	return out, nil
}
