package adv

import "github.com/softovick/dwin-go/dwin"

// Charts are plain protocol traffic on top of the panel's own widgets: real-time curves
// (display type 0x20) are fed through command 0x84, and bar charts are drawn by the
// basic-graphics widget (type 0x21), whose command list lives at a VP.

// Clear fills `box` with a solid rectangle (graphics command 4). The bare terminator is
// written first so a repeated identical list still repaints the widget.
func Clear(d *dwin.Display, vp uint16, box [4]uint16, colour uint16) error {
	if err := d.WriteVP(vp, []uint16{0xFF00}); err != nil {
		return err
	}
	cmd := []uint16{0x0004, 1, box[0], box[1], box[2], box[3], colour, 0xFF00}
	return d.WriteVP(vp, cmd)
}

// Bars draws a vertical bar chart inside `box` (xs, ys, xe, ye). Each bar is one
// rectangle command; the list is rewritten in groups that fit one 0x82 frame. Values
// outside 0..vmax are clamped. A non-nil background clears the box first.
func Bars(d *dwin.Display, vp uint16, values []int, box [4]uint16, vmax int,
	colour uint16, background *uint16, gap int) error {
	if background != nil {
		if err := Clear(d, vp, box, *background); err != nil {
			return err
		}
	}
	if len(values) == 0 {
		return nil
	}
	xs, ys, xe, ye := int(box[0]), int(box[1]), int(box[2]), int(box[3])
	width := xe - xs
	slot := width / len(values)
	if slot < 1 {
		slot = 1
	}
	height := ye - ys
	var chunk []uint16
	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		if err := d.WriteVP(vp, append(chunk, 0xFF00)); err != nil {
			return err
		}
		chunk = nil
		return nil
	}
	for i, value := range values {
		h := 0
		if vmax != 0 {
			h = int(max(0, min(vmax, value)) * height / vmax)
		}
		x0 := xs + i*slot + gap/2
		x1 := min(xe, xs+(i+1)*slot-gap/2) - 1
		y0 := ye - h
		rect := []uint16{0x0004, 1, uint16(x0), uint16(y0), uint16(x1),
			uint16(ye - 1), colour}
		if len(chunk)+len(rect)+1 > 100 {
			if err := flush(); err != nil {
				return err
			}
		}
		chunk = append(chunk, rect...)
	}
	return flush()
}

// Push sends one sample (or a run) to a curve channel; channels are 0..7. The panel
// keeps a ring buffer per channel, so the host only pushes samples.
func Push(d *dwin.Display, channel int, values []uint16) error {
	return d.WriteCurve(1<<(channel&7), values)
}
