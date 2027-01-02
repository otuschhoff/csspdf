package svgpdf

import "strings"

// renderStyle holds the resolved, inheritable SVG presentation state for a node.
type renderStyle struct {
	fill          Paint
	fillOpacity   float64
	fillRule      string // "nonzero" or "evenodd"
	stroke        Paint
	strokeOpacity float64
	strokeWidth   float64
	lineCap       string // "butt", "round", "square"
	lineJoin      string // "miter", "round", "bevel"
	dashArray     []float64
	dashOffset    float64
	opacity       float64 // non-inherited per-element, multiplied on render
	color         Color   // currentColor
	fontFamily    string
	fontSize      float64
	fontWeight    string
	fontStyle     string
	textAnchor    string // "start", "middle", "end"
	markerStart   string
	markerMid     string
	markerEnd     string
	displayNone   bool
	hidden        bool
}

func defaultRenderStyle() renderStyle {
	return renderStyle{
		fill:          Paint{Kind: PaintColor, Color: Color{R: 0, G: 0, B: 0, A: 1}},
		fillOpacity:   1.0,
		fillRule:      "nonzero",
		stroke:        Paint{Kind: PaintNone},
		strokeOpacity: 1.0,
		strokeWidth:   1.0,
		lineCap:       "butt",
		lineJoin:      "miter",
		opacity:       1.0,
		color:         Color{R: 0, G: 0, B: 0, A: 1},
		fontSize:      defaultFontSizePt,
		textAnchor:    textAnchorStart,
	}
}

func inheritStyle(parent *renderStyle, node *Node, refSize float64) renderStyle {
	s := *parent
	s.opacity = parent.opacity
	if raw := node.prop("opacity"); raw != "" {
		if a, ok := parseAlphaValue(raw); ok {
			s.opacity = clampUnit(parent.opacity * a)
		}
	}
	if strings.EqualFold(node.prop("display"), svgValueNone) {
		s.displayNone = true
	}
	if raw := strings.ToLower(node.prop("visibility")); raw != "" {
		s.hidden = raw == "hidden" || raw == "collapse"
	}
	applyColorAndPaint(&s, node)
	applyTextStyle(&s, node)
	applyStrokeStyle(&s, node, refSize)
	applyMarkerStyle(&s, node)
	return s
}

func applyMarkerStyle(s *renderStyle, node *Node) {
	if raw := node.prop("marker"); raw != "" {
		id := parseMarkerRef(raw)
		s.markerStart, s.markerMid, s.markerEnd = id, id, id
	}
	if raw := node.prop("marker-start"); raw != "" {
		s.markerStart = parseMarkerRef(raw)
	}
	if raw := node.prop("marker-mid"); raw != "" {
		s.markerMid = parseMarkerRef(raw)
	}
	if raw := node.prop("marker-end"); raw != "" {
		s.markerEnd = parseMarkerRef(raw)
	}
}

func parseMarkerRef(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), svgValueNone) {
		return ""
	}
	id, _ := parseURLRef(raw)
	return id
}

func applyColorAndPaint(s *renderStyle, node *Node) {
	if raw := node.prop("color"); raw != "" {
		if c, ok := ParseColor(raw); ok {
			s.color = c
		}
	}
	applyFillStyle(s, node)
	applyStrokePaint(s, node)
}

func applyFillStyle(s *renderStyle, node *Node) {
	if raw := node.prop("fill"); raw != "" {
		if p, ok := parsePaint(raw); ok {
			s.fill = p
		}
	}
	if raw := node.prop("fill-opacity"); raw != "" {
		if a, ok := parseAlphaValue(raw); ok {
			s.fillOpacity = a
		}
	}
	if raw := strings.ToLower(node.prop("fill-rule")); raw == "evenodd" || raw == "nonzero" {
		s.fillRule = raw
	}
}

func applyStrokePaint(s *renderStyle, node *Node) {
	if raw := node.prop("stroke"); raw != "" {
		if p, ok := parsePaint(raw); ok {
			s.stroke = p
		}
	}
	if raw := node.prop("stroke-opacity"); raw != "" {
		if a, ok := parseAlphaValue(raw); ok {
			s.strokeOpacity = a
		}
	}
}

func applyStrokeStyle(s *renderStyle, node *Node, refSize float64) {
	if raw := node.prop("stroke-width"); raw != "" {
		if w, ok := parseUserCoordWithFont(raw, refSize, s.fontSize); ok && w >= 0 {
			s.strokeWidth = w
		}
	}
	if raw := strings.ToLower(node.prop("stroke-linecap")); raw == "butt" || raw == "round" || raw == "square" {
		s.lineCap = raw
	}
	if raw := strings.ToLower(node.prop("stroke-linejoin")); raw == "miter" || raw == "round" || raw == "bevel" {
		s.lineJoin = raw
	}
	applyDashStyle(s, node, refSize)
}

const maxDashArrayEntries = 256

func applyDashStyle(s *renderStyle, node *Node, refSize float64) {
	if raw := node.prop("stroke-dasharray"); raw != "" {
		if strings.EqualFold(raw, svgValueNone) {
			s.dashArray = nil
		} else if dashes, ok := parseValidDashArrayWithFont(raw, refSize, s.fontSize); ok {
			s.dashArray = dashes
		}
	}
	if raw := node.prop("stroke-dashoffset"); raw != "" {
		if off, ok := parseUserCoordWithFont(raw, refSize, s.fontSize); ok {
			s.dashOffset = off
		}
	}
}

// parseValidDashArray parses an SVG stroke-dasharray list with refSize=0.
func parseValidDashArray(raw string) ([]float64, bool) {
	return parseValidDashArrayWithFont(raw, 0, defaultFontSizePt)
}

// parseValidDashArrayWithRef parses an SVG stroke-dasharray list resolving
// percentages against refSize and em/ex against defaultFontSizePt.
func parseValidDashArrayWithRef(raw string, refSize float64) ([]float64, bool) {
	return parseValidDashArrayWithFont(raw, refSize, defaultFontSizePt)
}

// parseValidDashArrayWithFont parses an SVG stroke-dasharray list of <length>
// or <percentage> tokens, rejecting negative or malformed tokens per SVG 1.1
// §11.4, normalizing all-zero lists to (nil, true) so they render as "none"
// without emitting invalid all-zero PDF dash arrays (ISO 32000-1 §8.4.3.6),
// and bounding entry count.
func parseValidDashArrayWithFont(raw string, refSize, fontSize float64) ([]float64, bool) {
	var dashes []float64
	nonZero := false
	for tok := range strings.FieldsFuncSeq(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	}) {
		if len(dashes) >= maxDashArrayEntries {
			return nil, false
		}
		d, ok := parseUserCoordWithFont(tok, refSize, fontSize)
		if !ok || d < 0 {
			return nil, false
		}
		if d > 0 {
			nonZero = true
		}
		if dashes == nil {
			dashes = make([]float64, 0, 4)
		}
		dashes = append(dashes, d)
	}
	if len(dashes) == 0 {
		return nil, false
	}
	if !nonZero {
		return nil, true
	}
	return dashes, true
}

func applyTextStyle(s *renderStyle, node *Node) {
	if raw := node.prop("font-family"); raw != "" {
		s.fontFamily = raw
	}
	if raw := node.prop("font-size"); raw != "" {
		// Per SVG 1.1 §10.10 & CSS Fonts Level 3 §3.5, both em/ex and percentage
		// font-size values resolve against the inherited parent font-size.
		parentFontSize := s.fontSize
		if parentFontSize <= 0 {
			parentFontSize = defaultFontSizePt
		}
		if sz, ok := parseUserCoordWithFont(raw, parentFontSize, parentFontSize); ok && sz > 0 {
			s.fontSize = sz
		}
	}
	if raw := node.prop("font-weight"); raw != "" {
		s.fontWeight = strings.ToLower(raw)
	}
	if raw := node.prop("font-style"); raw != "" {
		s.fontStyle = strings.ToLower(raw)
	}
	if raw := strings.ToLower(node.prop("text-anchor")); raw == textAnchorStart || raw == textAnchorMiddle || raw == textAnchorEnd {
		s.textAnchor = raw
	}
}

func resolvePaintColor(p Paint, currentColor Color) (Color, bool) {
	switch p.Kind {
	case PaintColor:
		return p.Color, true
	case PaintCurrentColor:
		return currentColor, true
	case PaintURL:
		return resolvePaintFallbackColor(p, currentColor)
	case PaintUnset, PaintNone:
		return Color{}, false
	default:
		return Color{}, false
	}
}

func resolvePaintFallbackColor(p Paint, currentColor Color) (Color, bool) {
	switch p.FallbackKind {
	case PaintColor:
		return p.FallbackColor, true
	case PaintCurrentColor:
		return currentColor, true
	case PaintUnset, PaintNone, PaintURL:
		return Color{}, false
	default:
		return Color{}, false
	}
}
