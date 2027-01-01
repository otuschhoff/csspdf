package pdfrender

import "strings"

const (
	hexShortLen    = 3
	hexFullLen     = 6
	hexNibbleScale = 17
)

// tableHexToRGB parses a CSS hex color string and returns r, g, b in [0,255].
func tableHexToRGB(hex string) (int, int, int) {
	hex = strings.ToLower(strings.TrimSpace(hex))
	if hex == "" {
		return 0, 0, 0
	}
	if value, ok := tableNamedColors[hex]; ok {
		return value.red, value.green, value.blue
	}
	if hex[0] == '#' {
		hex = hex[1:]
	}
	if len(hex) == hexShortLen {
		red, okRed := tableHexNibble(hex[0])
		green, okGreen := tableHexNibble(hex[1])
		blue, okBlue := tableHexNibble(hex[2])
		if okRed && okGreen && okBlue {
			return red * hexNibbleScale, green * hexNibbleScale, blue * hexNibbleScale
		}
	}
	if len(hex) == hexFullLen {
		red, okRed := tableHexByte(hex[0], hex[1])
		green, okGreen := tableHexByte(hex[2], hex[3])
		blue, okBlue := tableHexByte(hex[4], hex[5])
		if okRed && okGreen && okBlue {
			return red, green, blue
		}
	}
	return 0, 0, 0
}

func (tr *TableRenderer) tableColor(color string) (int, int, int) {
	key := strings.ToLower(strings.TrimSpace(color))
	if cached, ok := tr.colorCache[key]; ok {
		return cached.red, cached.green, cached.blue
	}
	red, green, blue := tableHexToRGB(key)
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
	}
	return 0, false
}

//nolint:gochecknoglobals // read-only CSS named color lookup table on hot rendering path
var tableNamedColors = map[string]tableRGB{
	"black": {0, 0, 0}, "white": {255, 255, 255}, "gray": {128, 128, 128}, "grey": {128, 128, 128},
	"lightgray": {211, 211, 211}, "lightgrey": {211, 211, 211}, "darkgray": {169, 169, 169}, "darkgrey": {169, 169, 169},
	"red": {255, 0, 0}, "green": {0, 128, 0}, "blue": {0, 0, 255},
	"yellow": {255, 255, 0}, "orange": {255, 165, 0},
}
