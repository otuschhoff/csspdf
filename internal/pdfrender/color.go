package pdfrender

import (
	"strings"

	"github.com/otuschhoff/csspdf/internal/svgpdf"
)

const (
	hexShortLen    = 3
	hexFullLen     = 6
	hexNibbleScale = 17
)

// hexToRGB parses a CSS hex (#RGB, #RGBA, #RRGGBB, #RRGGBBAA), rgb()/rgba(),
// or standard CSS/SVG named color string and returns r, g, b in [0,255].
func hexToRGB(raw string) (int, int, int) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, 0, 0
	}
	if trimmed[0] == '#' {
		if r, g, b, ok := parseFastHexRGB(trimmed[1:]); ok {
			return r, g, b
		}
	}
	if parsed, ok := svgpdf.ParseColor(trimmed); ok {
		return int(parsed.R), int(parsed.G), int(parsed.B)
	}
	return 0, 0, 0
}

func parseFastHexRGB(hex string) (int, int, int, bool) {
	switch len(hex) {
	case hexFullLen:
		r, okR := tableHexByte(hex[0], hex[1])
		g, okG := tableHexByte(hex[2], hex[3])
		b, okB := tableHexByte(hex[4], hex[5])
		return r, g, b, okR && okG && okB
	case hexShortLen:
		r, okR := tableHexNibble(hex[0])
		g, okG := tableHexNibble(hex[1])
		b, okB := tableHexNibble(hex[2])
		return r * hexNibbleScale, g * hexNibbleScale, b * hexNibbleScale, okR && okG && okB
	default:
		return 0, 0, 0, false
	}
}

func (tr *TableRenderer) tableColor(color string) (int, int, int) {
	key := strings.ToLower(strings.TrimSpace(color))
	if cached, ok := tr.colorCache[key]; ok {
		return cached.red, cached.green, cached.blue
	}
	red, green, blue := hexToRGB(key)
	tr.colorCache[key] = tableRGB{red: red, green: green, blue: blue}
	return red, green, blue
}

func tableHexByte(high, low byte) (int, bool) {
	highValue, highOK := tableHexNibble(high)
	lowValue, lowOK := tableHexNibble(low)
	return highValue*16 + lowValue, highOK && lowOK
}

func tableHexNibble(value byte) (int, bool) {
	switch {
	case value >= '0' && value <= '9':
		return int(value - '0'), true
	case value >= 'a' && value <= 'f':
		return int(value-'a') + 10, true
	case value >= 'A' && value <= 'F':
		return int(value-'A') + 10, true
	}
	return 0, false
}
