package svgpdf

import (
	"math"
	"strconv"
	"strings"
)

// parsePaint parses an SVG fill/stroke attribute value.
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
	if refID, ok := parseURLRef(trimmed); ok {
		return Paint{Kind: PaintURL, RefID: refID}, true
	}
	if c, ok := parseColor(trimmed); ok {
		return Paint{Kind: PaintColor, Color: c}, true
	}
	return Paint{}, false
}

// parseURLRef extracts the fragment ID from "url(#id)", "url('#id')", or
// "url(\"#id\")". External URLs without '#' are rejected.
func parseURLRef(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 6 || !strings.EqualFold(trimmed[:4], "url(") {
		return "", false
	}
	end := strings.IndexByte(trimmed, ')')
	if end < 0 {
		return "", false
	}
	inner := strings.TrimSpace(trimmed[4:end])
	inner = strings.Trim(inner, `"'`)
	inner = strings.TrimSpace(inner)
	if !strings.HasPrefix(inner, "#") || len(inner) == 1 {
		return "", false
	}
	return inner[1:], true
}

// ParseColor parses hex (#RGB, #RGBA, #RRGGBB, #RRGGBBAA), rgb()/rgba()
// (including percentage channels), transparent, and standard CSS/SVG named
// colors into an sRGB Color.
func ParseColor(raw string) (Color, bool) {
	return parseColor(raw)
}

// parseColor parses hex, rgb()/rgba(), transparent, and standard SVG named colors.
func parseColor(raw string) (Color, bool) {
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

func parseRGBFuncColor(lower string) (Color, bool) {
	open := strings.IndexByte(lower, '(')
	closeIdx := strings.LastIndexByte(lower, ')')
	if open < 0 || closeIdx <= open {
		return Color{}, false
	}
	parts := strings.FieldsFunc(lower[open+1:closeIdx], func(r rune) bool {
		return r == ',' || r == '/' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	if len(parts) != 3 && len(parts) != 4 {
		return Color{}, false
	}
	r, ok1 := parseRGBChannel(parts[0])
	g, ok2 := parseRGBChannel(parts[1])
	b, ok3 := parseRGBChannel(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return Color{}, false
	}
	alpha := 1.0
	if len(parts) == rgbArgCountAlpha {
		a, ok := parseAlphaValue(parts[3])
		if !ok {
			return Color{}, false
		}
		alpha = a
	}
	return Color{R: r, G: g, B: b, A: alpha}, true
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

// namedSVGColors contains the standard SVG 1.1 / CSS named colors.
//
//nolint:gochecknoglobals // immutable SVG 1.1 named color lookup table
var namedSVGColors = map[string]Color{
	"aliceblue":            {0xF0, 0xF8, 0xFF, 1},
	"antiquewhite":         {0xFA, 0xEB, 0xD7, 1},
	"aqua":                 {0x00, 0xFF, 0xFF, 1},
	"aquamarine":           {0x7F, 0xFF, 0xD4, 1},
	"azure":                {0xF0, 0xFF, 0xFF, 1},
	"beige":                {0xF5, 0xF5, 0xDC, 1},
	"bisque":               {0xFF, 0xE4, 0xC4, 1},
	"black":                {0x00, 0x00, 0x00, 1},
	"blanchedalmond":       {0xFF, 0xEB, 0xCD, 1},
	"blue":                 {0x00, 0x00, 0xFF, 1},
	"blueviolet":           {0x8A, 0x2B, 0xE2, 1},
	"brown":                {0xA5, 0x2A, 0x2A, 1},
	"burlywood":            {0xDE, 0xB8, 0x87, 1},
	"cadetblue":            {0x5F, 0x9E, 0xA0, 1},
	"chartreuse":           {0x7F, 0xFF, 0x00, 1},
	"chocolate":            {0xD2, 0x69, 0x1E, 1},
	"coral":                {0xFF, 0x7F, 0x50, 1},
	"cornflowerblue":       {0x64, 0x95, 0xED, 1},
	"cornsilk":             {0xFF, 0xF8, 0xDC, 1},
	"crimson":              {0xDC, 0x14, 0x3C, 1},
	"cyan":                 {0x00, 0xFF, 0xFF, 1},
	"darkblue":             {0x00, 0x00, 0x8B, 1},
	"darkcyan":             {0x00, 0x8B, 0x8B, 1},
	"darkgoldenrod":        {0xB8, 0x86, 0x0B, 1},
	"darkgray":             {0xA9, 0xA9, 0xA9, 1},
	"darkgreen":            {0x00, 0x64, 0x00, 1},
	"darkgrey":             {0xA9, 0xA9, 0xA9, 1},
	"darkkhaki":            {0xBD, 0xB7, 0x6B, 1},
	"darkmagenta":          {0x8B, 0x00, 0x8B, 1},
	"darkolivegreen":       {0x55, 0x6B, 0x2F, 1},
	"darkorange":           {0xFF, 0x8C, 0x00, 1},
	"darkorchid":           {0x99, 0x32, 0xCC, 1},
	"darkred":              {0x8B, 0x00, 0x00, 1},
	"darksalmon":           {0xE9, 0x96, 0x7A, 1},
	"darkseagreen":         {0x8F, 0xBC, 0x8F, 1},
	"darkslateblue":        {0x48, 0x3D, 0x8B, 1},
	"darkslategray":        {0x2F, 0x4F, 0x4F, 1},
	"darkslategrey":        {0x2F, 0x4F, 0x4F, 1},
	"darkturquoise":        {0x00, 0xCE, 0xD1, 1},
	"darkviolet":           {0x94, 0x00, 0xD3, 1},
	"deeppink":             {0xFF, 0x14, 0x93, 1},
	"deepskyblue":          {0x00, 0xBF, 0xFF, 1},
	"dimgray":              {0x69, 0x69, 0x69, 1},
	"dimgrey":              {0x69, 0x69, 0x69, 1},
	"dodgerblue":           {0x1E, 0x90, 0xFF, 1},
	"firebrick":            {0xB2, 0x22, 0x22, 1},
	"floralwhite":          {0xFF, 0xFA, 0xF0, 1},
	"forestgreen":          {0x22, 0x8B, 0x22, 1},
	"fuchsia":              {0xFF, 0x00, 0xFF, 1},
	"gainsboro":            {0xDC, 0xDC, 0xDC, 1},
	"ghostwhite":           {0xF8, 0xF8, 0xFF, 1},
	"gold":                 {0xFF, 0xD7, 0x00, 1},
	"goldenrod":            {0xDA, 0xA5, 0x20, 1},
	"gray":                 {0x80, 0x80, 0x80, 1},
	"green":                {0x00, 0x80, 0x00, 1},
	"greenyellow":          {0xAD, 0xFF, 0x2F, 1},
	"grey":                 {0x80, 0x80, 0x80, 1},
	"honeydew":             {0xF0, 0xFF, 0xF0, 1},
	"hotpink":              {0xFF, 0x69, 0xB4, 1},
	"indianred":            {0xCD, 0x5C, 0x5C, 1},
	"indigo":               {0x4B, 0x00, 0x82, 1},
	"ivory":                {0xFF, 0xFF, 0xF0, 1},
	"khaki":                {0xF0, 0xE6, 0x8C, 1},
	"lavender":             {0xE6, 0xE6, 0xFA, 1},
	"lavenderblush":        {0xFF, 0xF0, 0xF5, 1},
	"lawngreen":            {0x7C, 0xFC, 0x00, 1},
	"lemonchiffon":         {0xFF, 0xFA, 0xCD, 1},
	"lightblue":            {0xAD, 0xD8, 0xE6, 1},
	"lightcoral":           {0xF0, 0x80, 0x80, 1},
	"lightcyan":            {0xE0, 0xFF, 0xFF, 1},
	"lightgoldenrodyellow": {0xFA, 0xFA, 0xD2, 1},
	"lightgray":            {0xD3, 0xD3, 0xD3, 1},
	"lightgreen":           {0x90, 0xEE, 0x90, 1},
	"lightgrey":            {0xD3, 0xD3, 0xD3, 1},
	"lightpink":            {0xFF, 0xB6, 0xC1, 1},
	"lightsalmon":          {0xFF, 0xA0, 0x7A, 1},
	"lightseagreen":        {0x20, 0xB2, 0xAA, 1},
	"lightskyblue":         {0x87, 0xCE, 0xFA, 1},
	"lightslategray":       {0x77, 0x88, 0x99, 1},
	"lightslategrey":       {0x77, 0x88, 0x99, 1},
	"lightsteelblue":       {0xB0, 0xC4, 0xDE, 1},
	"lightyellow":          {0xFF, 0xFF, 0xE0, 1},
	"lime":                 {0x00, 0xFF, 0x00, 1},
	"limegreen":            {0x32, 0xCD, 0x32, 1},
	"linen":                {0xFA, 0xF0, 0xE6, 1},
	"magenta":              {0xFF, 0x00, 0xFF, 1},
	"maroon":               {0x80, 0x00, 0x00, 1},
	"mediumaquamarine":     {0x66, 0xCD, 0xAA, 1},
	"mediumblue":           {0x00, 0x00, 0xCD, 1},
	"mediumorchid":         {0xBA, 0x55, 0xD3, 1},
	"mediumpurple":         {0x93, 0x70, 0xDB, 1},
	"mediumseagreen":       {0x3C, 0xB3, 0x71, 1},
	"mediumslateblue":      {0x7B, 0x68, 0xEE, 1},
	"mediumspringgreen":    {0x00, 0xFA, 0x9A, 1},
	"mediumturquoise":      {0x48, 0xD1, 0xCC, 1},
	"mediumvioletred":      {0xC7, 0x15, 0x85, 1},
	"midnightblue":         {0x19, 0x19, 0x70, 1},
	"mintcream":            {0xF5, 0xFF, 0xFA, 1},
	"mistyrose":            {0xFF, 0xE4, 0xE1, 1},
	"moccasin":             {0xFF, 0xE4, 0xB5, 1},
	"navajowhite":          {0xFF, 0xDE, 0xAD, 1},
	"navy":                 {0x00, 0x00, 0x80, 1},
	"oldlace":              {0xFD, 0xF5, 0xE6, 1},
	"olive":                {0x80, 0x80, 0x00, 1},
	"olivedrab":            {0x6B, 0x8E, 0x23, 1},
	"orange":               {0xFF, 0xA5, 0x00, 1},
	"orangered":            {0xFF, 0x45, 0x00, 1},
	"orchid":               {0xDA, 0x70, 0xD6, 1},
	"palegoldenrod":        {0xEE, 0xE8, 0xAA, 1},
	"palegreen":            {0x98, 0xFB, 0x98, 1},
	"paleturquoise":        {0xAF, 0xEE, 0xEE, 1},
	"palevioletred":        {0xDB, 0x70, 0x93, 1},
	"papayawhip":           {0xFF, 0xEF, 0xD5, 1},
	"peachpuff":            {0xFF, 0xDA, 0xB9, 1},
	"peru":                 {0xCD, 0x85, 0x3F, 1},
	"pink":                 {0xFF, 0xC0, 0xCB, 1},
	"plum":                 {0xDD, 0xA0, 0xDD, 1},
	"powderblue":           {0xB0, 0xE0, 0xE6, 1},
	"purple":               {0x80, 0x00, 0x80, 1},
	"rebeccapurple":        {0x66, 0x33, 0x99, 1},
	"red":                  {0xFF, 0x00, 0x00, 1},
	"rosybrown":            {0xBC, 0x8F, 0x8F, 1},
	"royalblue":            {0x41, 0x69, 0xE1, 1},
	"saddlebrown":          {0x8B, 0x45, 0x13, 1},
	"salmon":               {0xFA, 0x80, 0x72, 1},
	"sandybrown":           {0xF4, 0xA4, 0x60, 1},
	"seagreen":             {0x2E, 0x8B, 0x57, 1},
	"seashell":             {0xFF, 0xF5, 0xEE, 1},
	"sienna":               {0xA0, 0x52, 0x2D, 1},
	"silver":               {0xC0, 0xC0, 0xC0, 1},
	"skyblue":              {0x87, 0xCE, 0xEB, 1},
	"slateblue":            {0x6A, 0x5A, 0xCD, 1},
	"slategray":            {0x70, 0x80, 0x90, 1},
	"slategrey":            {0x70, 0x80, 0x90, 1},
	"snow":                 {0xFF, 0xFA, 0xFA, 1},
	"springgreen":          {0x00, 0xFF, 0x7F, 1},
	"steelblue":            {0x46, 0x82, 0xB4, 1},
	"tan":                  {0xD2, 0xB4, 0x8C, 1},
	"teal":                 {0x00, 0x80, 0x80, 1},
	"thistle":              {0xD8, 0xBF, 0xD8, 1},
	"tomato":               {0xFF, 0x63, 0x47, 1},
	"turquoise":            {0x40, 0xE0, 0xD0, 1},
	"violet":               {0xEE, 0x82, 0xEE, 1},
	"wheat":                {0xF5, 0xDE, 0xB3, 1},
	"white":                {0xFF, 0xFF, 0xFF, 1},
	"whitesmoke":           {0xF5, 0xF5, 0xF5, 1},
	"yellow":               {0xFF, 0xFF, 0x00, 1},
	"yellowgreen":          {0x9A, 0xCD, 0x32, 1},
}
