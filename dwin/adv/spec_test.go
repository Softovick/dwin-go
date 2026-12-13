package adv

import (
	"bytes"
	"testing"
)

// Every widget in the embedded tables must pack from YAML, without a per-type Go
// constructor, into a correctly sized record.
func TestEveryDocumentedWidgetPacks(t *testing.T) {
	tables, err := widgetTablesData()
	if err != nil {
		t.Fatal(err)
	}
	for name, entry := range tables.Display {
		rec, err := PackDisplay(name, map[string]any{
			"type": name, "vp": 0x5000, "x": 1, "y": 2,
			"box": []any{0, 0, 10, 10}, "text": "x",
		})
		if err != nil {
			t.Errorf("display %s: %v", name, err)
			continue
		}
		if len(rec) != entry.Size || rec[0] != 0x5A || int(rec[1]) != entry.Code {
			t.Errorf("display %s: % x", name, rec[:6])
		}
	}
	for name, entry := range tables.Touch {
		rec, err := PackTouch(name, map[string]any{
			"type": name, "vp": 0x5000, "area": []any{0, 0, 10, 10},
		})
		if err != nil {
			t.Errorf("touch %s: %v", name, err)
			continue
		}
		if len(rec) != entry.Size {
			t.Errorf("touch %s: %d bytes, want %d", name, len(rec), entry.Size)
		}
	}
}

// The friendly constructors are shortcuts over the same tables; both must write the
// same bytes for every control they share.
func TestGenericAndTypedRecordsMatch(t *testing.T) {
	colour, err := Color("#ffffff")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		props map[string]any
		typed func() ([]byte, error)
	}{
		{
			"data",
			map[string]any{"type": "data", "vp": 0x5000, "x": 10, "y": 20,
				"color": "#ffffff", "size": 24, "digits": 5, "decimals": 2,
				"var_type": 1, "align": "right", "zeros": true, "unit": "kg", "lib": 30},
			func() ([]byte, error) {
				return Data(0x5000, 10, 20, colour, 24, 5, 2, 1, 1, true, "kg", 30)
			},
		},
		{
			"text",
			map[string]any{"type": "text", "vp": 0x5000, "x": 10, "y": 20,
				"color": "#ffffff", "box": []any{0, 0, 100, 30}, "length": 20,
				"size": 14, "size_y": 16, "lib": 30, "encode": 0, "spacing": true},
			func() ([]byte, error) {
				return Text(0x5000, 10, 20, colour, [4]uint16{0, 0, 100, 30}, 20,
					14, 16, 30, 0, 0, 0, true, 0)
			},
		},
		{
			"bar",
			map[string]any{"type": "bar", "vp": 0x5000, "box": []any{1, 2, 30, 40},
				"fg": "#00ff00", "bg": "#202020", "border": "#ffffff",
				"min": 0, "max": 100, "direction": "right", "report_percent": true},
			func() ([]byte, error) {
				fg, _ := Color("#00ff00")
				bg, _ := Color("#202020")
				bd, _ := Color("#ffffff")
				return Bar(0x5000, [4]uint16{1, 2, 30, 40}, fg, bg, bd, 0, 100, 0, true, 0)
			},
		},
		{
			"curve",
			map[string]any{"type": "curve", "box": []any{0, 0, 100, 100},
				"channel": 1, "color": "#ffff00", "y_central": 5, "vd_central": 6,
				"mul_y": 20, "step": 2, "width": 1, "points_only": true},
			func() ([]byte, error) {
				c, _ := Color("#ffff00")
				return Curve([4]uint16{0, 0, 100, 100}, 1, c, 5, 6, 20, 2, 1, 0, true)
			},
		},
		{
			"icon",
			map[string]any{"type": "variable_icon", "vp": 0x5000, "x": 10, "y": 20,
				"v_min": 0, "v_max": 100, "icon": []any{2, 7, 48},
				"mode": 1, "layer": 2, "filter": 3},
			func() ([]byte, error) {
				return Icon(0x5000, 10, 20, 0, 100, 2, 7, 48, 1, 2, 0, 0, 3)
			},
		},
	}
	for _, c := range cases {
		generic, err := PackDisplay(c.name, c.props)
		if err != nil {
			t.Errorf("%s generic: %v", c.name, err)
			continue
		}
		typed, err := c.typed()
		if err != nil {
			t.Errorf("%s typed: %v", c.name, err)
			continue
		}
		if !bytes.Equal(generic, typed) {
			t.Errorf("%s differs:\n generic % x\n typed   % x", c.name, generic, typed)
		}
	}
	touch := map[string]any{"type": "return_key_code", "area": []any{1, 2, 3, 4},
		"vp": 0x5000, "key": 0x31, "vp_mode": 1, "hold": 5, "auto_upload": true, "page": 7}
	generic, err := PackTouch("return_key", touch)
	if err != nil {
		t.Fatal(err)
	}
	typed := TouchReturnKey(0, [4]uint16{1, 2, 3, 4}, 0x5000, 0x31, 1, 5, true, 7)
	if !bytes.Equal(generic, typed) {
		t.Errorf("return_key differs:\n generic % x\n typed   % x", generic, typed)
	}
}

func TestTypedConstructorRejectsUnknownProperty(t *testing.T) {
	if _, err := displayRecord(map[string]any{
		"type": "data", "vp": 0x5000, "typo": 1,
	}); err == nil {
		t.Fatal("a typed display widget must reject unknown properties too")
	}
	if _, err := touchRecord(Page{}, map[string]any{
		"type": "key", "area": []any{0, 0, 1, 1}, "typo": 1,
	}); err == nil {
		t.Fatal("a typed touch widget must reject unknown properties too")
	}
}

func TestUnknownPropertyIsRejected(t *testing.T) {
	if _, err := PackDisplay("data", map[string]any{
		"type": "data", "vp": 0x5000, "typo": 1,
	}); err == nil {
		t.Fatal("unknown display property must be refused")
	}
	if _, err := PackTouch("data_input", map[string]any{
		"type": "data_input", "area": []any{0, 0, 1, 1}, "typo": 1,
	}); err == nil {
		t.Fatal("unknown touch property must be refused")
	}
}

// Text library slot selection follows Encode_Mode: modes 0 and 5 read the whole
// library through Font1_ID and require Font0_ID = 0.
func TestTextFontSlotsFollowEncodeMode(t *testing.T) {
	rec, err := PackDisplay("text", map[string]any{
		"type": "text", "vp": 1, "lib": 30, "encode": 0, "box": []any{0, 0, 10, 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec[0x18] != 0 || rec[0x19] != 30 {
		t.Fatalf("mode 0 font slots = %d/%d, want 0/30", rec[0x18], rec[0x19])
	}
	rec, err = PackDisplay("text", map[string]any{
		"type": "text", "vp": 1, "lib": 30, "encode": 2, "box": []any{0, 0, 10, 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec[0x18] != 30 || rec[0x19] != 30 {
		t.Fatalf("mode 2 font slots = %d/%d, want 30/30", rec[0x18], rec[0x19])
	}
}

// Type names may also be numeric codes, as accepted by the Python compiler.
func TestNumericWidgetCode(t *testing.T) {
	rec, err := PackDisplay(16, map[string]any{"vp": 0x5000})
	if err != nil {
		t.Fatal(err)
	}
	if rec[1] != 0x10 {
		t.Fatalf("code = %#x", rec[1])
	}
}
