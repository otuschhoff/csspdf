package templating

import (
	"math"
	"strconv"
	"strings"
)

const (
	pointsPerInch     = 72.0
	cmPerInch         = 2.54
	mmPerInch         = 25.4
	qPerMm            = 4.0
	pointsPerPica     = 12.0
	defaultRootFontPt = 12.0

	boxShorthandTwoValues   = 2
	boxShorthandThreeValues = 3
	boxShorthandMaxValues   = 4

	minCSSFontWeight  = 1.0
	maxCSSFontWeight  = 1000.0
	boldCSSFontWeight = 600.0
)

// NormalizeCSSFontWeight normalizes a CSS Fonts Level 4 §2.2 & §5.2
// font-weight value ("normal", "bold", "lighter", "bolder", or <number [1,1000]>)
// to "bold" (>= 600, bold, bolder) or "normal" ([1, 600), normal, lighter) for
// two-weight PDF font families.
func NormalizeCSSFontWeight(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "bold", "bolder":
		return "bold", true
	case "normal", "lighter":
		return "normal", true
	case "":
		return "", false
	default:
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < minCSSFontWeight || v > maxCSSFontWeight {
			return "", false
		}
		if v >= boldCSSFontWeight {
			return "bold", true
		}
		return "normal", true
	}
}

// ParseLengthValue parses a CSS length into PDF points. Unitless numbers and
// px map 1:1 to points for historical compatibility; pt, pc, in, cm, mm, and Q
// are converted using CSS Values & Units Level 3 §5.2 physical ratios
// (1in = 72pt, 1pc = 12pt, 1Q = 0.25mm), and rem resolves against the 12pt
// default root font size. Non-finite values (NaN, ±Inf) are rejected.
func ParseLengthValue(raw string) (float64, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	scale := 1.0
	switch {
	case strings.HasSuffix(v, "rem"):
		v = strings.TrimSuffix(v, "rem")
		scale = defaultRootFontPt
	case strings.HasSuffix(v, "pt"):
		v = strings.TrimSuffix(v, "pt")
	case strings.HasSuffix(v, "px"):
		v = strings.TrimSuffix(v, "px")
	case strings.HasSuffix(v, "pc"):
		v = strings.TrimSuffix(v, "pc")
		scale = pointsPerPica
	case strings.HasSuffix(v, "in"):
		v = strings.TrimSuffix(v, "in")
		scale = pointsPerInch
	case strings.HasSuffix(v, "cm"):
		v = strings.TrimSuffix(v, "cm")
		scale = pointsPerInch / cmPerInch
	case strings.HasSuffix(v, "mm"):
		v = strings.TrimSuffix(v, "mm")
		scale = pointsPerInch / mmPerInch
	case strings.HasSuffix(v, "q"):
		v = strings.TrimSuffix(v, "q")
		scale = pointsPerInch / (mmPerInch * qPerMm)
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

// ParseBoxShorthand parses a 1-, 2-, 3-, or 4-value CSS non-negative length
// shorthand (such as padding) into top, right, bottom, and left values in PDF
// points per CSS Box Model Level 3 without heap allocations.
func ParseBoxShorthand(raw string) (float64, float64, float64, float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, 0, 0, 0, false
	}
	var vals [boxShorthandMaxValues]float64
	count := 0
	for part := range strings.FieldsSeq(trimmed) {
		if count >= boxShorthandMaxValues {
			return 0, 0, 0, 0, false
		}
		v, ok := ParseLengthValue(part)
		if !ok || v < 0 {
			return 0, 0, 0, 0, false
		}
		vals[count] = v
		count++
	}
	switch count {
	case 1:
		return vals[0], vals[0], vals[0], vals[0], true
	case boxShorthandTwoValues:
		return vals[0], vals[1], vals[0], vals[1], true
	case boxShorthandThreeValues:
		return vals[0], vals[1], vals[2], vals[1], true
	case boxShorthandMaxValues:
		return vals[0], vals[1], vals[2], vals[3], true
	default:
		return 0, 0, 0, 0, false
	}
}
