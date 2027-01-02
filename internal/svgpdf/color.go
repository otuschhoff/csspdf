package svgpdf

import (
	"math"
	"strconv"
	"strings"
)

// parsePaint parses an SVG fill/stroke attribute value, including SVG 1.1 §11.2
// <funciri> [ none | currentColor | <color> ] fallback paints.
func parsePaint(raw string) (Paint, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Paint{}, false
	}
	lower := strings.ToLower(trimmed)
	if lower == svgValueNone {
		return Paint{Kind: PaintNone}, true
	}
	if lower == "currentcolor" {
		return Paint{Kind: PaintCurrentColor}, true
	}
	if refID, rest, ok := parseURLRefWithRemainder(trimmed); ok {
		p := Paint{Kind: PaintURL, RefID: refID}
		if rest == "" {
			return p, true
		}
		fb, fbOK := parseNonURLPaint(rest)
		if !fbOK {
			return Paint{}, false
		}
		p.FallbackKind = fb.Kind
		p.FallbackColor = fb.Color
		return p, true
	}
	if c, ok := ParseColor(trimmed); ok {
		return Paint{Kind: PaintColor, Color: c}, true
	}
	return Paint{}, false
}

func parseNonURLPaint(raw string) (Paint, bool) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch lower {
	case svgValueNone:
		return Paint{Kind: PaintNone}, true
	case "currentcolor":
		return Paint{Kind: PaintCurrentColor}, true
	default:
		c, ok := ParseColor(raw)
		if !ok {
			return Paint{}, false
		}
		return Paint{Kind: PaintColor, Color: c}, true
	}
}

// parseURLRef extracts the fragment ID from "url(#id)", "url('#id')", or
// "url(\"#id\")" when no trailing tokens are present.
func parseURLRef(raw string) (string, bool) {
	id, rest, ok := parseURLRefWithRemainder(raw)
	if !ok || rest != "" {
		return "", false
	}
	return id, true
}

func parseURLRefWithRemainder(raw string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 6 || !strings.EqualFold(trimmed[:4], "url(") {
		return "", "", false
	}
	end := strings.IndexByte(trimmed, ')')
	if end < 0 {
		return "", "", false
	}
	inner := strings.TrimSpace(trimmed[4:end])
	inner = strings.Trim(inner, `"'`)
	inner = strings.TrimSpace(inner)
	if !strings.HasPrefix(inner, "#") || len(inner) == 1 {
		return "", "", false
	}
	return inner[1:], strings.TrimSpace(trimmed[end+1:]), true
}

// ParseColor parses hex (#RGB, #RGBA, #RRGGBB, #RRGGBBAA), rgb()/rgba(),
// hsl()/hsla(), transparent, and standard CSS/SVG named colors into an sRGB Color.
func ParseColor(raw string) (Color, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Color{}, false
	}
	lower := strings.ToLower(trimmed)
	if lower == "transparent" {
		return Color{R: 0, G: 0, B: 0, A: 0}, true
	}
	if strings.HasPrefix(lower, "#") {
		return parseHexColor(lower[1:])
	}
	if strings.HasPrefix(lower, "rgb(") || strings.HasPrefix(lower, "rgba(") {
		return parseRGBFuncColor(lower)
	}
	if strings.HasPrefix(lower, "hsl(") || strings.HasPrefix(lower, "hsla(") {
		return parseHSLFuncColor(lower)
	}
	if c, ok := namedSVGColors[lower]; ok {
		return c, true
	}
	return Color{}, false
}

const (
	hexLenRGB        = 3
	hexLenRGBA       = 4
	hexLenRRGGBB     = 6
	hexLenRRGGBBAA   = 8
	hexNibbleScale   = 17
	rgbArgCountAlpha = 4
	maxRGBChannel    = 255
	maxRGBChannelF   = 255.0
)

func parseHexColor(hex string) (Color, bool) {
	switch len(hex) {
	case hexLenRGB:
		return parseHexShort(hex, false)
	case hexLenRGBA:
		return parseHexShort(hex, true)
	case hexLenRRGGBB:
		return parseHex6(hex)
	case hexLenRRGGBBAA:
		c, ok := parseHex6(hex[:hexLenRRGGBB])
		if !ok {
			return Color{}, false
		}
		a, err := strconv.ParseUint(hex[hexLenRRGGBB:hexLenRRGGBBAA], 16, 8)
		if err != nil {
			return Color{}, false
		}
		c.A = float64(a) / maxRGBChannelF
		return c, true
	default:
		return Color{}, false
	}
}

func parseHexShort(hex string, withAlpha bool) (Color, bool) {
	var nibbles [hexLenRGBA]uint8
	for i := range len(hex) {
		n, ok := parseHexNibble(hex[i])
		if !ok {
			return Color{}, false
		}
		nibbles[i] = n * hexNibbleScale
	}
	alpha := 1.0
	if withAlpha {
		alpha = float64(nibbles[3]) / maxRGBChannelF
	}
	return Color{R: nibbles[0], G: nibbles[1], B: nibbles[2], A: alpha}, true
}

func parseHex6(hex string) (Color, bool) {
	r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
	g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
	b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return Color{}, false
	}
	return Color{R: uint8(r), G: uint8(g), B: uint8(b), A: 1}, true
}

func parseHexNibble(ch byte) (uint8, bool) {
	switch {
	case ch >= '0' && ch <= '9':
		return ch - '0', true
	case ch >= 'a' && ch <= 'f':
		return ch - 'a' + 10, true
	case ch >= 'A' && ch <= 'F':
		return ch - 'A' + 10, true
	default:
		return 0, false
	}
}

const (
	colorFuncMinArgs = 3
	hslSextantDiv    = 60.0
	hslHueWrap       = 360.0
	hslSectorTwo     = 2.0
	hslSectorThree   = 3.0
	hslSectorFour    = 4.0
	hslSectorFive    = 5.0
	hslSectorSix     = 6.0
)

func splitColorFuncArgs(lower string) ([rgbArgCountAlpha]string, int, bool) {
	var out [rgbArgCountAlpha]string
	open := strings.IndexByte(lower, '(')
	closeIdx := strings.LastIndexByte(lower, ')')
	if open < 0 || closeIdx <= open || strings.TrimSpace(lower[closeIdx+1:]) != "" {
		return out, 0, false
	}
	body := lower[open+1 : closeIdx]
	count := 0
	i := 0
	for i < len(body) {
		for i < len(body) && isColorArgSep(body[i]) {
			i++
		}
		if i >= len(body) {
			break
		}
		if count >= rgbArgCountAlpha {
			return out, 0, false
		}
		start := i
		for i < len(body) && !isColorArgSep(body[i]) {
			i++
		}
		out[count] = body[start:i]
		count++
	}
	return out, count, count == colorFuncMinArgs || count == rgbArgCountAlpha
}

func isColorArgSep(b byte) bool {
	return b == ',' || b == '/' || b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func parseRGBFuncColor(lower string) (Color, bool) {
	parts, count, ok := splitColorFuncArgs(lower)
	if !ok {
		return Color{}, false
	}
	r, ok1 := parseRGBChannel(parts[0])
	g, ok2 := parseRGBChannel(parts[1])
	b, ok3 := parseRGBChannel(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return Color{}, false
	}
	alpha := 1.0
	if count == rgbArgCountAlpha {
		a, okA := parseAlphaValue(parts[3])
		if !okA {
			return Color{}, false
		}
		alpha = a
	}
	return Color{R: r, G: g, B: b, A: alpha}, true
}

func parseHSLFuncColor(lower string) (Color, bool) {
	parts, count, ok := splitColorFuncArgs(lower)
	if !ok {
		return Color{}, false
	}
	hueDeg, okH := parseHueDegrees(parts[0])
	sat, okS := parsePercentUnit(parts[1])
	light, okL := parsePercentUnit(parts[2])
	if !okH || !okS || !okL {
		return Color{}, false
	}
	alpha := 1.0
	if count == rgbArgCountAlpha {
		a, okA := parseAlphaValue(parts[3])
		if !okA {
			return Color{}, false
		}
		alpha = a
	}
	r, g, b := hslToSRGB(hueDeg, sat, light)
	return Color{R: r, G: g, B: b, A: alpha}, true
}

func parseHueDegrees(raw string) (float64, bool) {
	scale := 1.0
	clean := strings.TrimSpace(raw)
	switch {
	case strings.HasSuffix(clean, "grad"):
		clean = strings.TrimSuffix(clean, "grad")
		scale = gradiansPerDeg
	case strings.HasSuffix(clean, "turn"):
		clean = strings.TrimSuffix(clean, "turn")
		scale = degreesPerTurn
	case strings.HasSuffix(clean, "deg"):
		clean = strings.TrimSuffix(clean, "deg")
	case strings.HasSuffix(clean, "rad"):
		clean = strings.TrimSuffix(clean, "rad")
		scale = degreesPerHalfTurn / math.Pi
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(clean), 64)
	if err != nil || !isFiniteFloat(v) {
		return 0, false
	}
	deg := math.Mod(v*scale, hslHueWrap)
	if !isFiniteFloat(deg) {
		return 0, false
	}
	if deg < 0 {
		deg += hslHueWrap
	}
	return deg, true
}

func parsePercentUnit(raw string) (float64, bool) {
	pctRaw, ok := strings.CutSuffix(strings.TrimSpace(raw), "%")
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(pctRaw), 64)
	if err != nil || !isFiniteFloat(v) {
		return 0, false
	}
	return clampUnit(v / percentDivisor), true
}

func hslToSRGB(hueDeg, sat, light float64) (uint8, uint8, uint8) {
	c := (1 - math.Abs(hslSectorTwo*light-1)) * sat
	hPrime := hueDeg / hslSextantDiv
	x := c * (1 - math.Abs(math.Mod(hPrime, hslSectorTwo)-1))
	var r1, g1, b1 float64
	switch {
	case hPrime < 1:
		r1, g1 = c, x
	case hPrime < hslSectorTwo:
		r1, g1 = x, c
	case hPrime < hslSectorThree:
		g1, b1 = c, x
	case hPrime < hslSectorFour:
		g1, b1 = x, c
	case hPrime < hslSectorFive:
		r1, b1 = x, c
	case hPrime <= hslSectorSix:
		r1, b1 = c, x
	}
	m := light - c/hslSectorTwo
	return clampByte((r1 + m) * maxRGBChannelF),
		clampByte((g1 + m) * maxRGBChannelF),
		clampByte((b1 + m) * maxRGBChannelF)
}

func parseRGBChannel(token string) (uint8, bool) {
	token = strings.TrimSpace(token)
	if strings.HasSuffix(token, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(token[:len(token)-1]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return clampByte(v * maxRGBChannelF / percentDivisor), true
	}
	v, err := strconv.ParseFloat(token, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return clampByte(v), true
}

func parseAlphaValue(token string) (float64, bool) {
	token = strings.TrimSpace(token)
	if strings.HasSuffix(token, "%") {
		v, err := strconv.ParseFloat(strings.TrimSpace(token[:len(token)-1]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return clampUnit(v / percentDivisor), true
	}
	v, err := strconv.ParseFloat(token, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return clampUnit(v), true
}

func clampByte(v float64) uint8 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= maxRGBChannel {
		return maxRGBChannel
	}
	return uint8(math.Round(v))
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
