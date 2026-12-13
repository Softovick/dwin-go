package adv

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	widgetspec "github.com/softovick/dwin-go/spec"
)

// fieldSpec is one field of a widget record.
type fieldSpec struct {
	Name   string `json:"name"`
	Offset int    `json:"offset"`
	Len    int    `json:"len"`
	Kind   string `json:"kind"`
}

type widgetEntry struct {
	Code   int         `json:"code"`
	Size   int         `json:"size"`
	LenDsc int         `json:"len_dsc"`
	Fields []fieldSpec `json:"fields"`
}

type widgetTables struct {
	Display map[string]widgetEntry `json:"display"`
	Touch   map[string]widgetEntry `json:"touch"`
}

var (
	tableOnce sync.Once
	table     widgetTables
	tableErr  error
)

func widgetTablesData() (*widgetTables, error) {
	tableOnce.Do(func() {
		tableErr = json.Unmarshal(widgetspec.Widgets, &table)
	})
	return &table, tableErr
}

// displayAliases are the friendly YAML names accepted alongside the manual's names.
var displayAliases = map[string]string{
	"icon":            "variable_icon",
	"animation":       "animation_icon",
	"slider":          "slider_display",
	"artistic":        "artistic_variables",
	"rotation":        "icon_rotation",
	"page_transition": "icon_page_tran",
	"overlay":         "icon_overlay",
	"batch_icon":      "batch_variable_icon",
	"data":            "data_variables",
	"text":            "text_display",
	"rtc":             "rtc_display_text",
	"watch":           "rtc_display_watch",
	"hex":             "hex_data",
	"scroll":          "text_scroll",
	"window":          "data_window",
	"dgus_text":       "dgusii_text",
	"roll":            "roll_character",
	"gtf":             "gtf_icon_font",
	"curve":           "real_time_curves",
	"graphics":        "basic_graphics",
	"bar":             "process_bar",
	"zone":            "zone_scrolling",
	"qr":              "qr_code",
	"transmit":        "data_transmit",
	"video":           "video",
}

// touchAliases are the friendly YAML names accepted alongside the manual's names.
var touchAliases = map[string]string{
	"key":          "key",
	"basic":        "key",
	"return_key":   "return_key_code",
	"input":        "data_input",
	"text_input":   "ascii_text_input",
	"gbk":          "gbk_input",
	"inc":          "incremental_adjustment",
	"incremental":  "incremental_adjustment",
	"drag":         "drag_adjustment",
	"popup":        "popup_menu",
	"sync":         "synchrodata_return",
	"rotation":     "rotation_adjustment",
	"slide_adjust": "sliding_adjustment",
	"slide":        "page_sliding",
	"icon_select":  "slide_icon_sel",
	"bit":          "bit_button",
}

func resolveType(name any, aliases map[string]string, entries map[string]widgetEntry,
	what string) (string, widgetEntry, error) {
	if s, ok := name.(string); ok {
		if alias, ok := aliases[s]; ok {
			s = alias
		}
		if entry, ok := entries[s]; ok {
			return s, entry, nil
		}
		known := make([]string, 0, len(entries))
		for k := range entries {
			known = append(known, k)
		}
		sort.Strings(known)
		return "", widgetEntry{}, fmt.Errorf("unknown %s type %q; known: %s",
			what, s, strings.Join(known, ", "))
	}
	n, err := Num(name)
	if err != nil {
		return "", widgetEntry{}, fmt.Errorf("unknown %s type %v", what, name)
	}
	for key, entry := range entries {
		if entry.Code == n {
			return key, entry, nil
		}
	}
	return "", widgetEntry{}, fmt.Errorf("unknown %s type code 0x%X", what, n)
}

// displayMeta lists the friendly keys a project may carry that are not schema fields;
// the normaliser consumes them into schema fields before packing.
var displayMeta = map[string]bool{
	"type": true, "comment": true, "note": true, "lang": true, "raw": true, "box": true,
	"area": true, "text": true, "value": true, "size": true, "size_y": true, "lib": true,
	"min": true, "max": true, "digits": true, "decimals": true, "align": true,
	"zeros": true, "unit": true, "spacing": true, "encode": true, "channel": true,
	"step": true, "width": true, "points_only": true, "dashed": true, "format": true,
	"bytes": true, "bcd": true, "direction": true, "report_percent": true, "icon": true,
	"layer": true, "filter": true, "x": true, "y": true, "xe": true, "ye": true,
	"h_align": true, "v_align": true, "fg": true, "bg": true, "border": true,
	"sub_type": true, "scale": true, "animation": true, "start": true, "end": true,
	"file": true, "vid": true, "rate": true, "content": true, "var_type": true,
	"vp_rt": true, "line_height": true, "speed": true, "font": true, "text_dis": true,
	"reserved": true, "length": true, "valign": true, "max_level": true,
}

var touchMeta = map[string]bool{
	"type": true, "comment": true, "note": true, "area": true, "box": true, "page": true,
	"page_id": true, "pic_id": true, "key": true, "vp": true, "auto_upload": true,
	"words": true, "lib": true, "size": true, "size_y": true, "color": true,
	"cursor_x": true, "cursor_y": true, "cursor_color": true, "kb_page": true,
	"kb_area": true, "kb_x": true, "kb_y": true, "x": true, "y": true, "limit": true,
	"v_min": true, "v_max": true, "min": true, "max": true, "decrease": true,
	"wrap": true, "once": true, "bit": true, "mode": true, "prev": true, "next": true,
	"vertical": true, "step": true, "hold": true, "digits": true, "decimals": true,
	"var_type": true, "report_length": true, "hidden": true, "layer": true, "font": true,
	"font_ver": true, "speed": true, "distance": true, "ivr": true, "scan_mode": true,
	"extra": true, "key_delay": true, "pic_on": true, "pic_next": true,
}

func fieldNames(entry widgetEntry) map[string]bool {
	out := make(map[string]bool, len(entry.Fields))
	for _, f := range entry.Fields {
		if f.Name != "" {
			out[f.Name] = true
		}
	}
	return out
}

// ValidateDisplay rejects unknown properties before the typed constructors run.
func ValidateDisplay(props map[string]any) error {
	tables, err := widgetTablesData()
	if err != nil {
		return err
	}
	key, entry, err := resolveType(props["type"], displayAliases, tables.Display, "display")
	if err != nil {
		return err
	}
	return validateKeys("display", key, entry, displayMeta, props)
}

// ValidateTouch rejects unknown properties before the typed constructors run.
func ValidateTouch(props map[string]any) error {
	tables, err := widgetTablesData()
	if err != nil {
		return err
	}
	name := props["type"]
	if s, ok := name.(string); ok && (s == "keyboard" || s == "key" || s == "basic") {
		return validateKeys("touch", s, widgetEntry{}, touchMeta, props)
	}
	key, entry, err := resolveType(name, touchAliases, tables.Touch, "touch")
	if err != nil {
		return err
	}
	return validateKeys("touch", key, entry, touchMeta, props)
}

func validateKeys(what, key string, entry widgetEntry, meta map[string]bool,
	props map[string]any) error {
	allowed := fieldNames(entry)
	for k := range meta {
		allowed[k] = true
	}
	var unknown []string
	for k := range props {
		if !allowed[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("%s %s: unknown properties %v", what, key, unknown)
	}
	return nil
}

// PackDisplay packs any documented display control from its YAML properties.
func PackDisplay(name any, props map[string]any) ([]byte, error) {
	tables, err := widgetTablesData()
	if err != nil {
		return nil, err
	}
	key, entry, err := resolveType(name, displayAliases, tables.Display, "display")
	if err != nil {
		return nil, err
	}
	p := cloneProps(props)
	normaliseDisplay(key, entry, p)
	buf := make([]byte, entry.Size)
	buf[0] = 0x5A
	buf[1] = byte(entry.Code)
	buf[2], buf[3] = 0xFF, 0xFF
	binary.BigEndian.PutUint16(buf[4:], uint16(entry.LenDsc))
	allowed := fieldNames(entry)
	for k := range displayMeta {
		allowed[k] = true
	}
	var unknown []string
	for k := range p {
		if !allowed[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("display %s: unknown properties %v", key, unknown)
	}
	for _, f := range entry.Fields {
		if f.Name == "" {
			continue
		}
		value, ok := p[f.Name]
		if !ok || value == nil {
			if f.Kind == "area" {
				value = aliasArea(p, f.Name)
				ok = value != nil
			}
			if !ok {
				continue
			}
		}
		if colourField(f.Name, f.Len) {
			value = colourValue(value)
		}
		if err := putField(buf, f.Offset, f.Len, f.Kind, value); err != nil {
			return nil, fmt.Errorf("display %s.%s: %w", key, f.Name, err)
		}
	}
	return buf, nil
}

// PackTouch packs any documented touch control from its YAML properties.
func PackTouch(name any, props map[string]any) ([]byte, error) {
	if s, ok := name.(string); ok && (s == "key" || s == "basic") {
		if err := validateKeys("touch", s, widgetEntry{}, touchMeta, props); err != nil {
			return nil, err
		}
		return basicTouch(props)
	}
	if s, ok := name.(string); ok && s == "keyboard" {
		return nil, fmt.Errorf("keyboard is expanded into key records by the compiler")
	}
	tables, err := widgetTablesData()
	if err != nil {
		return nil, err
	}
	key, entry, err := resolveType(name, touchAliases, tables.Touch, "touch")
	if err != nil {
		return nil, err
	}
	p := cloneProps(props)
	normaliseTouch(key, entry, p)
	buf := make([]byte, entry.Size)
	allowed := fieldNames(entry)
	for k := range touchMeta {
		allowed[k] = true
	}
	var unknown []string
	for k := range p {
		if !allowed[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("touch %s: unknown properties %v", key, unknown)
	}
	for _, f := range entry.Fields {
		var value any
		ok := false
		switch f.Name {
		case "":
			continue
		case "marker_fe":
			value, ok = 0xFE, true
		case "zero", "null", "reserved", "undefined":
			if v, has := p[f.Name]; has {
				value, ok = v, true
			} else {
				value, ok = 0, true
			}
		default:
			value, ok = p[f.Name]
		}
		if !ok || value == nil {
			if f.Kind == "area" {
				value = aliasArea(p, f.Name)
				ok = value != nil
			}
			if !ok {
				continue
			}
		}
		if colourField(f.Name, f.Len) {
			value = colourValue(value)
		}
		if err := putField(buf, f.Offset, f.Len, f.Kind, value); err != nil {
			return nil, fmt.Errorf("touch %s.%s: %w", key, f.Name, err)
		}
	}
	return buf, nil
}

func cloneProps(p map[string]any) map[string]any {
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = v
	}
	return out
}

func colourField(name string, size int) bool {
	return size == 2 && (name == "color" || strings.HasSuffix(name, "_color") ||
		name == "color0" || name == "color1")
}

// colourValue keeps ints as they are (already RGB565) and folds "#RRGGBB" strings.
func colourValue(v any) any {
	if _, ok := v.(string); !ok {
		return v
	}
	c, err := Color(v)
	if err != nil {
		return v
	}
	return int(c)
}

func aliasArea(p map[string]any, name string) any {
	if name == "area" || name == "tp_area" {
		if v, ok := p["area"]; ok && isBox(v) {
			return v
		}
		if v, ok := p["box"]; ok && isBox(v) {
			return v
		}
	}
	if name == "area" {
		x, xok := p["x"]
		y, yok := p["y"]
		xe, xeok := p["xe"]
		ye, yeok := p["ye"]
		if xok && yok && xeok && yeok {
			return []any{x, y, xe, ye}
		}
	}
	return nil
}

func isBox(v any) bool {
	switch b := v.(type) {
	case []any:
		return len(b) == 4
	case []int:
		return len(b) == 4
	case [4]uint16:
		return true
	}
	return false
}

func putField(buf []byte, off, size int, kind string, value any) error {
	if off < 0 || size < 0 || off+size > len(buf) {
		return fmt.Errorf("field at %d+%d exceeds record", off, size)
	}
	switch kind {
	case "area":
		box, err := areaOf(value)
		if err != nil {
			return err
		}
		for i, v := range box {
			binary.BigEndian.PutUint16(buf[off+2*i:], v)
		}
	case "text":
		var data []byte
		switch v := value.(type) {
		case []byte:
			data = v
		case string:
			data = CP1251(v)
		default:
			data = CP1251(fmt.Sprint(value))
		}
		copy(buf[off:off+size], data)
	case "raw":
		data, err := rawBytes(value)
		if err != nil {
			return err
		}
		copy(buf[off:off+size], data)
	default:
		n, err := Num(value)
		if err != nil {
			return err
		}
		switch size {
		case 1:
			buf[off] = byte(n)
		case 2:
			binary.BigEndian.PutUint16(buf[off:], uint16(n))
		case 4:
			binary.BigEndian.PutUint32(buf[off:], uint32(n))
		default:
			for i := size - 1; i >= 0; i-- {
				buf[off+i] = byte(n)
				n >>= 8
			}
		}
	}
	return nil
}

func areaOf(v any) ([4]uint16, error) {
	var out [4]uint16
	switch b := v.(type) {
	case [4]uint16:
		return b, nil
	case []int:
		if len(b) != 4 {
			return out, fmt.Errorf("area needs four values")
		}
		for i := range out {
			out[i] = uint16(b[i])
		}
		return out, nil
	case []any:
		if len(b) != 4 {
			return out, fmt.Errorf("area needs four values")
		}
		for i, x := range b {
			n, err := Num(x)
			if err != nil {
				return out, err
			}
			out[i] = uint16(n)
		}
		return out, nil
	}
	return out, fmt.Errorf("area needs four values")
}

func rawBytes(v any) ([]byte, error) {
	switch b := v.(type) {
	case []byte:
		return b, nil
	case string:
		data, err := hex.DecodeString(strings.ReplaceAll(b, " ", ""))
		if err != nil {
			return nil, err
		}
		return data, nil
	case int:
		return []byte{byte(b)}, nil
	case []any:
		out := make([]byte, len(b))
		for i, x := range b {
			n, err := Num(x)
			if err != nil {
				return nil, err
			}
			out[i] = byte(n)
		}
		return out, nil
	}
	return nil, fmt.Errorf("bad raw value %T", v)
}

// -- normalisation: friendly names -> schema fields ---------------------------

func normaliseDisplay(key string, entry widgetEntry, p map[string]any) {
	names := fieldNames(entry)
	box, hasBox := p["box"]
	if !hasBox {
		box, hasBox = p["area"]
	}
	if _, ok := p["vp"]; ok && !names["vp"] {
		if key == "image_animation" {
			p["fixed"] = p["vp"]
			delete(p, "vp")
		} else {
			delete(p, "vp")
		}
	}
	if hasBox && names["area"] {
		if _, ok := p["area"]; !ok {
			p["area"] = box
		}
	}
	if hasBox && names["x"] && names["y"] && names["xe"] && names["ye"] {
		if arr, ok := box.([]any); ok && len(arr) == 4 {
			setDefault(p, "x", arr[0])
			setDefault(p, "y", arr[1])
			setDefault(p, "xe", arr[2])
			setDefault(p, "ye", arr[3])
		}
	}
	if v, ok := p["layer"]; ok && names["layer_mode"] {
		p["layer_mode"] = v
		delete(p, "layer")
	}
	if v, ok := p["filter"]; ok && names["filter_set"] {
		p["filter_set"] = v
		delete(p, "filter")
	}
	if v, ok := p["lib"]; ok {
		for _, target := range []string{"lib_id", "icon_lib", "font0_id", "font_id",
			"file_id_icl", "icl_lib_id", "font_lib"} {
			if names[target] {
				p[target] = v
				delete(p, "lib")
				break
			}
		}
	}
	for _, target := range []string{"font_size", "font_x_dots", "font_width", "font_hor",
		"font0_x_dots", "wide_x"} {
		if v, ok := p["size"]; ok && names[target] {
			p[target] = v
			delete(p, "size")
			break
		}
	}
	for _, target := range []string{"font_y_dots", "font_ver", "font0_y_dots", "wide_y"} {
		if v, ok := p["size_y"]; ok && names[target] {
			p[target] = v
			delete(p, "size_y")
			break
		}
	}
	switch key {
	case "data_variables":
		if v, ok := p["var_type"]; ok {
			p["variable_data_type"] = v
			delete(p, "var_type")
		}
		if v, ok := p["digits"]; ok {
			p["integer_digits"] = v
			delete(p, "digits")
		}
		if v, ok := p["decimals"]; ok {
			p["decimal_places"] = v
			delete(p, "decimals")
		}
		flags := 0
		if v, ok := p["alignment"]; ok {
			flags, _ = Num(v)
		}
		if v, ok := p["align"]; ok {
			flags = alignValue(v)
			delete(p, "align")
		}
		if truthy(p["zeros"]) {
			flags |= 0x40
		}
		delete(p, "zeros")
		if truthy(p["spacing"]) {
			flags |= 0x80
		}
		delete(p, "spacing")
		p["alignment"] = flags
		if v, ok := p["unit"]; ok {
			unit := CP1251(fmt.Sprint(v))
			if len(unit) > 11 {
				unit = unit[:11]
			}
			p["len_unit"] = len(unit)
			p["string_unit"] = unit
			delete(p, "unit")
		}
	case "text_display":
		encode := 2
		if v, ok := p["encode"]; ok {
			encode, _ = Num(v)
			delete(p, "encode")
		}
		spacing := truthy(p["spacing"])
		delete(p, "spacing")
		h := "left"
		if v, ok := p["h_align"]; ok {
			h = fmt.Sprint(v)
			delete(p, "h_align")
		} else if v, ok := p["align"]; ok {
			h = fmt.Sprint(v)
			delete(p, "align")
		}
		v := "top"
		if x, ok := p["v_align"]; ok {
			v = fmt.Sprint(x)
			delete(p, "v_align")
		} else if x, ok := p["valign"]; ok {
			v = fmt.Sprint(x)
			delete(p, "valign")
		}
		mode := byte(encode & 0x7F)
		mode |= byte(hAlignValue(h) << 5)
		mode |= byte(vAlignValue(v) << 4)
		if spacing {
			mode |= 0x80
		}
		p["encode_mode"] = int(mode)
		lib := 0
		if x, ok := p["font0_id"]; ok {
			lib, _ = Num(x)
		}
		font0 := 0
		if encode != 0 && encode != 5 {
			font0 = lib
		}
		p["font0_id"], p["font1_id"] = font0, lib
		if x, ok := p["length"]; ok {
			p["text_length"] = x
			delete(p, "length")
		}
		if _, ok := p["text_length"]; !ok {
			p["text_length"] = 64
		}
		if x, ok := p["text_dis"]; ok && names["hor_dis"] {
			p["hor_dis"] = x
			delete(p, "text_dis")
		}
	case "process_bar":
		for _, k := range []string{"x", "y", "xe", "ye"} {
			if v, ok := p[k]; ok {
				if n, err := Num(v); err == nil {
					p[k] = n
				}
			}
		}
		if v, ok := p["fg"]; ok {
			p["fg_color"] = v
			delete(p, "fg")
		}
		if v, ok := p["bg"]; ok {
			p["bg_color"] = v
			delete(p, "bg")
		}
		if v, ok := p["border"]; ok {
			p["border_color"] = v
			delete(p, "border")
		}
		if v, ok := p["min"]; ok {
			p["v_min"] = v
			delete(p, "min")
		}
		if v, ok := p["max"]; ok {
			p["v_max"] = v
			delete(p, "max")
		}
		if v, ok := p["report_percent"]; ok {
			mode := 0
			if x, ok := p["mode"]; ok {
				mode, _ = Num(x)
			}
			if truthy(v) {
				mode |= 0x80
			}
			p["mode"] = mode
			delete(p, "report_percent")
		}
		if v, ok := p["direction"]; ok {
			if s, ok := v.(string); ok {
				p["direction"] = map[string]int{"right": 0, "left": 1, "up": 2, "down": 3}[s]
			}
		}
	case "real_time_curves":
		if v, ok := p["channel"]; ok {
			p["chanel"] = v
			delete(p, "channel")
		}
		if v, ok := p["step"]; ok {
			p["dis_hor"] = v
			delete(p, "step")
		}
		if v, ok := p["width"]; ok {
			p["pixel_scale"] = v
			delete(p, "width")
		}
		if v, ok := p["points_only"]; ok {
			flags := 0
			if x, ok := p["display_flags"]; ok {
				flags, _ = Num(x)
			}
			if truthy(v) {
				flags |= 0x80
			}
			p["display_flags"] = flags
			delete(p, "points_only")
		}
	case "basic_graphics":
		if truthy(p["dashed"]) {
			p["dashed_line_en"] = 0x5A
		}
		delete(p, "dashed")
	case "artistic_variables":
		if v, ok := p["var_type"]; ok {
			p["vp_mode"] = v
			delete(p, "var_type")
		}
		if v, ok := p["digits"]; ok {
			p["integer_digits"] = v
			delete(p, "digits")
		}
		if v, ok := p["decimals"]; ok {
			p["decimal_digits"] = v
			delete(p, "decimals")
		}
	case "hex_data":
		flags := 0
		if v, ok := p["bytes"]; ok {
			n, _ := Num(v)
			flags = n & 0x0F
			delete(p, "bytes")
		}
		if truthy(p["bcd"]) {
			flags |= 0x80
		}
		delete(p, "bcd")
		if flags != 0 || p["mode"] == nil {
			p["mode"] = flags
		}
	case "rtc_display_text", "rtc_display_watch":
		if v, ok := p["format"]; ok {
			p["string_code"] = v
			delete(p, "format")
		}
		if _, ok := p["sub_type"]; !ok {
			if key == "rtc_display_text" {
				p["sub_type"] = 0
			} else {
				p["sub_type"] = 1
			}
		}
	case "variable_icon":
		if v, ok := p["icon"]; ok {
			if arr, ok := v.([]any); ok && len(arr) == 3 {
				setDefault(p, "icon_min", arr[0])
				setDefault(p, "icon_max", arr[1])
				setDefault(p, "icon_lib", arr[2])
				delete(p, "icon")
			}
		}
	case "video":
		if v, ok := p["rate"]; ok {
			p["fps_video"] = v
			delete(p, "rate")
		}
	case "qr_code":
		if v, ok := p["content"]; ok {
			p["vp"] = v
			delete(p, "content")
		}
	}
}

func normaliseTouch(key string, entry widgetEntry, p map[string]any) {
	names := fieldNames(entry)
	area := p["area"]
	if area == nil {
		area = p["box"]
	}
	if area != nil {
		p["tp_area"] = area
	}
	pic := 0
	if v, ok := p["pic_id"]; ok {
		pic, _ = Num(v)
	} else if v, ok := p["page_id"]; ok {
		pic, _ = Num(v)
	}
	p["pic_id"] = pic
	p["tp_code"] = entry.Code
	if entry.Code>>8 == 0xFE || entry.Code>>8 == 0xFD {
		upload := true
		if v, ok := p["auto_upload"]; ok {
			upload = truthy(v)
			delete(p, "auto_upload")
		}
		if upload {
			p["tp_code"] = 0xFE<<8 | entry.Code&0xFF
		} else {
			p["tp_code"] = 0xFD<<8 | entry.Code&0xFF
		}
	}
	if v, ok := p["page"]; ok {
		p["pic_next"] = v
		delete(p, "page")
	}
	setDefault(p, "pic_next", 0xFF00)
	setDefault(p, "pic_on", 0xFF00)
	if v, ok := p["key"]; ok {
		p["key_code"] = v
		delete(p, "key")
	}
	if v, ok := p["words"]; ok {
		p["vp_len_max"] = v
		delete(p, "words")
	}
	if v, ok := p["lib"]; ok {
		for _, target := range []string{"lib_id", "lib_gbk1", "font_lib"} {
			if names[target] {
				p[target] = v
				delete(p, "lib")
				break
			}
		}
	}
	for _, target := range []string{"font_hor", "font_width", "font_scale1", "font0_x_dots"} {
		if v, ok := p["size"]; ok && names[target] {
			p[target] = v
			delete(p, "size")
			break
		}
	}
	for _, target := range []string{"font_ver", "font_scale2"} {
		if v, ok := p["size_y"]; ok && names[target] {
			p[target] = v
			delete(p, "size_y")
			break
		}
	}
	if v, ok := p["kb_page"]; ok {
		p["pic_kb"] = v
		delete(p, "kb_page")
	}
	if v, ok := p["kb_area"]; ok {
		p["area_kb"] = v
		delete(p, "kb_area")
	}
	if v, ok := p["kb_x"]; ok {
		p["area_kb_position_x"] = v
		delete(p, "kb_x")
	}
	if v, ok := p["kb_y"]; ok {
		p["area_kb_position_y"] = v
		delete(p, "kb_y")
	} else if _, ok := p["area_kb_position_x"]; ok {
		p["area_kb_position_y"] = 0
	}
	if v, ok := p["digits"]; ok {
		p["n_int"] = v
		delete(p, "digits")
	}
	if v, ok := p["decimals"]; ok {
		p["n_dot"] = v
		delete(p, "decimals")
	}
	if v, ok := p["min"]; ok {
		p["v_min"] = v
		delete(p, "min")
	}
	if v, ok := p["max"]; ok {
		p["v_max"] = v
		delete(p, "max")
	}
	switch key {
	case "data_input":
		if v, ok := p["font"]; ok {
			p["font_hor"] = v
			delete(p, "font")
		}
		if truthy(p["limit"]) {
			p["limite_en"] = 0xFF
		}
		if v, ok := p["hidden"]; ok {
			if truthy(v) {
				p["hide_en"] = 0
			} else {
				p["hide_en"] = 1
			}
			delete(p, "hidden")
		}
	case "ascii_text_input":
		font := 16
		if v, ok := p["font_hor"]; ok {
			font, _ = Num(v)
		}
		lib := 0
		if v, ok := p["lib_id"]; ok {
			lib, _ = Num(v)
		}
		if _, ok := p["font_ver"]; !ok {
			if lib == 0 {
				p["font_ver"] = font * 2
			} else {
				p["font_ver"] = font
			}
		}
		report := true
		if v, ok := p["report_length"]; ok {
			report = truthy(v)
			delete(p, "report_length")
		}
		if report {
			p["scan_return_mode"] = 0x55
		}
		if truthy(p["hidden"]) {
			p["display_en"] = 1
		}
		delete(p, "hidden")
	case "return_key_code":
		if v, ok := p["vp_mode"]; ok {
			p["tp_mode"] = v
			delete(p, "vp_mode")
		}
		if v, ok := p["hold"]; ok {
			p["hold_time"] = v
			delete(p, "hold")
		}
	case "incremental_adjustment":
		if v, ok := p["step"]; ok {
			p["adj_step"] = v
			delete(p, "step")
		}
		if truthy(p["decrease"]) {
			p["adj_mode"] = 0
		} else {
			p["adj_mode"] = 1
		}
		delete(p, "decrease")
		if truthy(p["wrap"]) {
			p["return_mode"] = 1
		} else {
			p["return_mode"] = 0
		}
		delete(p, "wrap")
		once := true
		if v, ok := p["once"]; ok {
			once = truthy(v)
		}
		delete(p, "once")
		if once {
			p["key_mode"] = 1
		} else {
			p["key_mode"] = 0
		}
	case "bit_button":
		mode := "toggle"
		if v, ok := p["mode"]; ok {
			mode = fmt.Sprint(v)
			delete(p, "mode")
		}
		if n, ok := map[string]int{"clear": 0, "set": 1, "toggle": 2, "momentary": 3}[mode]; ok {
			p["adj_mode"] = n
		} else if n, err := Num(mode); err == nil {
			p["adj_mode"] = n
		}
		if v, ok := p["bit"]; ok {
			p["bit_pos"] = v
			delete(p, "bit")
		}
	case "page_sliding":
		if v, ok := p["prev"]; ok {
			p["pic_front"] = v
			delete(p, "prev")
		}
		if v, ok := p["next"]; ok {
			p["gest_pic_next"] = v
			delete(p, "next")
		}
		if v, ok := p["speed"]; ok {
			p["push_speed_set"] = v
			delete(p, "speed")
		}
		if v, ok := p["distance"]; ok {
			p["push_dis_set"] = v
			delete(p, "distance")
		}
		if truthy(p["vertical"]) {
			flags := 0
			if v, ok := p["fb_en"]; ok {
				flags, _ = Num(v)
			}
			p["fb_en"] = flags | 0x80
		}
		delete(p, "vertical")
	case "sliding_adjustment":
		if v, ok := p["step"]; ok {
			p["step_dis"] = v
			delete(p, "step")
		}
	case "rotation_adjustment":
		if v, ok := p["min"]; ok {
			p["v_begin"] = v
			delete(p, "min")
		}
		if v, ok := p["max"]; ok {
			p["v_end"] = v
			delete(p, "max")
		}
	case "popup_menu":
		if v, ok := p["menu_page"]; ok {
			p["pic_menu"] = v
			delete(p, "menu_page")
		}
	}
}

func setDefault(p map[string]any, key string, value any) {
	if _, ok := p[key]; !ok {
		p[key] = value
	}
}

func alignValue(v any) int {
	if s, ok := v.(string); ok {
		switch s {
		case "right":
			return 1
		case "center", "centre":
			return 2
		}
		return 0
	}
	if n, err := Num(v); err == nil {
		return n
	}
	return 0
}

func hAlignValue(v string) int {
	switch v {
	case "right":
		return 1
	case "center", "centre":
		return 2
	}
	return 0
}

func vAlignValue(v string) int {
	switch v {
	case "bottom":
		return 1
	case "middle", "center":
		return 2
	}
	return 0
}

func truthy(v any) bool {
	if v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case int:
		return t != 0
	case int64:
		return t != 0
	case float64:
		return t != 0
	case string:
		return t != "" && t != "false" && t != "off" && t != "0"
	case []any:
		return len(t) > 0
	}
	return true
}

// basicTouch packs a plain key touch control (16 bytes, TP_Code carries the key).
func basicTouch(props map[string]any) ([]byte, error) {
	box, err := Area(props, "area", [4]uint16{})
	if err != nil {
		return nil, fmt.Errorf("touch key needs area [xs, ys, xe, ye]")
	}
	pic := 0
	for _, key := range []string{"page_id", "pic_id", "page"} {
		if v, ok := props[key]; ok {
			pic, _ = Num(v)
			break
		}
	}
	pic &= 0x3FF
	ivr := 0
	if v, ok := props["ivr"]; ok {
		ivr, _ = Num(v)
	}
	ivr &= 0x3F
	code := 0x30
	if v, ok := props["key"]; ok {
		code, _ = Num(v)
	}
	code &= 0xFFFF
	nxt := 0xFF00
	if v, ok := props["page"]; ok {
		nxt, _ = Num(v)
	} else if v, ok := props["pic_next"]; ok {
		nxt, _ = Num(v)
	}
	on := 0xFF00
	if v, ok := props["pic_on"]; ok {
		on, _ = Num(v)
	}
	rec := make([]byte, 16)
	rec[0] = byte((pic>>8)&0x03) | byte((ivr&0x3F)<<2)
	rec[1] = byte(pic)
	for i, x := range box {
		binary.BigEndian.PutUint16(rec[2+2*i:], x)
	}
	binary.BigEndian.PutUint16(rec[10:], uint16(nxt))
	binary.BigEndian.PutUint16(rec[12:], uint16(on))
	binary.BigEndian.PutUint16(rec[14:], uint16(code))
	return rec, nil
}
