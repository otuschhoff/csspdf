package templating

import (
	"math"
	"strconv"
	"strings"
)

const (
	pointsPerInch = 72.0
	cmPerInch     = 2.54
	mmPerInch     = 25.4
)

// ParseLengthValue parses a CSS length into PDF points. Unitless numbers and
// px map 1:1 to points for historical compatibility; pt, in, cm, and mm are
// converted using CSS Values & Units Level 3 physical ratios (1in = 72pt).
// Non-finite values (NaN, ±Inf) are rejected.
func ParseLengthValue(raw string) (float64, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	scale := 1.0
	switch {
	case strings.HasSuffix(v, "pt"):
		v = strings.TrimSuffix(v, "pt")
	case strings.HasSuffix(v, "px"):
		v = strings.TrimSuffix(v, "px")
	case strings.HasSuffix(v, "in"):
		v = strings.TrimSuffix(v, "in")
		scale = pointsPerInch
	case strings.HasSuffix(v, "cm"):
		v = strings.TrimSuffix(v, "cm")
		scale = pointsPerInch / cmPerInch
	case strings.HasSuffix(v, "mm"):
		v = strings.TrimSuffix(v, "mm")
		scale = pointsPerInch / mmPerInch
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	scaled := f * scale
	if math.IsNaN(scaled) || math.IsInf(scaled, 0) {
		return 0, false
	}
	return scaled, true
}

// ParseBorderShorthand splits a CSS border shorthand (e.g. "0.8pt solid #333")
// into its width in points, style keyword, and color token.
func ParseBorderShorthand(value string) (float64, string, string) {
	width, _, style, color := ParseBorderShorthandWithWidth(value)
	return width, style, color
}

// ParseBorderShorthandWithWidth splits a CSS border shorthand and additionally
// reports whether an explicit width token was present, allowing callers to
// distinguish omitted width ("solid #333" -> default width) from explicit zero
// width ("0 solid #333" -> no border).
func ParseBorderShorthandWithWidth(value string) (float64, bool, string, string) {
	var width float64
	var widthSet bool
	var style, color string
	for part := range strings.FieldsSeq(strings.ToLower(strings.TrimSpace(value))) {
		switch part {
		case "none", "solid", "dashed", "dotted", "double":
			style = part
		default:
			if f, ok := ParseLengthValue(part); ok {
				width = f
				widthSet = true
				continue
			}
			color = part
		}
	}
	return width, widthSet, style, color
}
