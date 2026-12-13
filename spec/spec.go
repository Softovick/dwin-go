// Package spec embeds the widget tables generated from the T5L DGUS II manual.
//
// The YAML compiler reads every display and touch control from this file, so adding a
// widget is a data change rather than a new constructor in each language.
package spec

import _ "embed"

// Widgets is spec/widgets.json, the field map of all documented widgets.
//
//go:embed widgets.json
var Widgets []byte
