package pdfrender

import (
	"math"
	"strconv"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func isDisplayNone(node PDFElementNode) bool {
	if node == nil {
		return false
	}
	return strings.EqualFold(firstElementAttribute(node, "display"), cssKeywordNone)
}

func htmlLengthToFloat(node PDFElementNode, keys ...string) float64 {
	for _, key := range keys {
		raw, ok := node.Attribute(key)
		if !ok {
			continue
		}
		if number, ok := templateload.ParseLengthValue(raw); ok {
			return number
		}
	}
	return 0
}

// floatAttributeOrDefault parses a numeric or CSS length attribute (e.g. "52",
// "22pt", "10mm") into PDF points, returning fallback when absent, non-finite,
// or non-positive (when positiveOnly is true).
func floatAttributeOrDefault(elem pdfdom.PDFElementNode, name string, fallback float64, positiveOnly bool) float64 {
	raw, ok := elem.Attribute(name)
	if !ok {
		return fallback
	}
	value, valid := templateload.ParseLengthValue(raw)
	if !valid || (positiveOnly && value <= 0) {
		return fallback
	}
	return value
}

func htmlNormaliseTextAlign(value string) TextAlign {
	return pdfdom.NormaliseTextAlign(value)
}

func htmlParseBorderShorthand(value string) (float64, string, string) {
	return templateload.ParseBorderShorthand(value)
}

func hexToRGB(value string) (int, int, int) {
	return tableHexToRGB(value)
}

// parsePositivePercent parses a CSS percentage token (e.g. "40%") into a
// positive finite float64 percentage value.
func parsePositivePercent(raw string) (float64, bool) {
	pctRaw, isPct := strings.CutSuffix(strings.TrimSpace(raw), "%")
	if !isPct {
		return 0, false
	}
	pct, err := strconv.ParseFloat(strings.TrimSpace(pctRaw), 64)
	if err != nil || math.IsNaN(pct) || math.IsInf(pct, 0) || pct <= 0 {
		return 0, false
	}
	return pct, true
}

func resolveElementWidth(node PDFElementNode, availableWidth float64) (float64, bool) {
	raw, ok := node.Attribute("width")
	if !ok {
		return 0, false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "auto") {
		return 0, false
	}
	if strings.HasSuffix(trimmed, "%") {
		if pct, valid := parsePositivePercent(trimmed); valid && availableWidth > 0 {
			return availableWidth * pct / percentScale, true
		}
		return 0, false
	}
	if v, ok := templateload.ParseLengthValue(trimmed); ok && v > 0 {
		return v, true
	}
	return 0, false
}

func applyHorizontalSpacing(node PDFElementNode, spacing elementSpacing, box PDFTextBox) PDFTextBox {
	avail := box.Width
	if avail > 0 {
		avail = pdfMax(0, avail-spacing.marginLeft-spacing.marginRight)
	}
	explicitW, hasExplicit := resolveElementWidth(node, avail)
	width := avail
	if hasExplicit {
		width = explicitW
	}
	if maxW := htmlLengthToFloat(node, "maxWidth", "max-width"); maxW > 0 && (width <= 0 || width > maxW) {
		width = maxW
		hasExplicit = true
	}

	x := box.X + spacing.marginLeft
	if hasExplicit && box.Width > 0 && width < box.Width {
		remaining := box.Width - width
		switch {
		case spacing.marginLeftAuto && spacing.marginRightAuto:
			x = box.X + remaining/2
		case spacing.marginLeftAuto:
			x = box.X + pdfMax(0, remaining-spacing.marginRight)
		}
	}
	box.X = x
	box.Width = width
	return box
}

type elementSpacing struct {
	marginTop, marginRight, marginBottom, marginLeft     float64
	marginLeftAuto, marginRightAuto                      bool
	paddingTop, paddingRight, paddingBottom, paddingLeft float64
}

func elementSpacingFor(node PDFElementNode, style PDFTextStyle) elementSpacing {
	switch node.ElementType() {
	case "div", "header", "footer":
		return divElementSpacing(node)
	case "h1":
		s := parseBlockMargins(node)
		s.marginTop = elementMargin(node, "marginTop", "margin-top", style.FontSize*headingDefaultMarginRatio)
		s.marginBottom = elementMargin(node, "marginBottom", "margin-bottom", style.FontSize*headingDefaultMarginRatio)
		return s
	default:
		return parseBlockMargins(node)
	}
}

func parseBlockMargins(node PDFElementNode) elementSpacing {
	var s elementSpacing
	if raw, ok := node.Attribute("margin"); ok {
		applyMarginShorthand(raw, &s)
	}
	applyMarginSide(node, "marginTop", "margin-top", &s.marginTop, nil)
	applyMarginSide(node, "marginRight", "margin-right", &s.marginRight, &s.marginRightAuto)
	applyMarginSide(node, "marginBottom", "margin-bottom", &s.marginBottom, nil)
	applyMarginSide(node, "marginLeft", "margin-left", &s.marginLeft, &s.marginLeftAuto)
	return s
}

func applyMarginShorthand(raw string, s *elementSpacing) {
	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) == 0 || len(parts) > shorthandFourValues {
		return
	}
	parseOne := func(tok string) (float64, bool) {
		if strings.EqualFold(tok, "auto") {
			return 0, true
		}
		if v, ok := templateload.ParseLengthValue(tok); ok {
			return v, false
		}
		return 0, false
	}
	switch len(parts) {
	case 1:
		v, a := parseOne(parts[0])
		s.marginTop, s.marginRight, s.marginBottom, s.marginLeft = v, v, v, v
		s.marginLeftAuto, s.marginRightAuto = a, a
	case 2:
		vTB, _ := parseOne(parts[0])
		vLR, aLR := parseOne(parts[1])
		s.marginTop, s.marginBottom = vTB, vTB
		s.marginLeft, s.marginRight = vLR, vLR
		s.marginLeftAuto, s.marginRightAuto = aLR, aLR
	case shorthandThreeValues:
		vT, _ := parseOne(parts[0])
		vLR, aLR := parseOne(parts[1])
		vB, _ := parseOne(parts[2])
		s.marginTop, s.marginBottom = vT, vB
		s.marginLeft, s.marginRight = vLR, vLR
		s.marginLeftAuto, s.marginRightAuto = aLR, aLR
	case shorthandFourValues:
		s.marginTop, _ = parseOne(parts[0])
		s.marginRight, s.marginRightAuto = parseOne(parts[1])
		s.marginBottom, _ = parseOne(parts[2])
		s.marginLeft, s.marginLeftAuto = parseOne(parts[3])
	}
}

func applyMarginSide(node PDFElementNode, camel, kebab string, dst *float64, autoDst *bool) {
	for _, key := range []string{camel, kebab} {
		raw, ok := node.Attribute(key)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if strings.EqualFold(trimmed, "auto") {
			*dst = 0
			if autoDst != nil {
				*autoDst = true
			}
			return
		}
		if v, ok := templateload.ParseLengthValue(trimmed); ok {
			*dst = v
			if autoDst != nil {
				*autoDst = false
			}
			return
		}
	}
}

// parsePaddingBox parses CSS 1/2/3/4-value padding shorthand and individual
// padding-{top,right,bottom,left} overrides (including explicit 0 overrides).
func parsePaddingBox(node PDFElementNode) (float64, float64, float64, float64) {
	var top, right, bottom, left float64
	if raw, ok := node.Attribute("padding"); ok {
		top, right, bottom, left = parseFourSideLengthShorthand(raw)
	}
	applyNonNegativeSideLength(node, "paddingTop", "padding-top", &top)
	applyNonNegativeSideLength(node, "paddingRight", "padding-right", &right)
	applyNonNegativeSideLength(node, "paddingBottom", "padding-bottom", &bottom)
	applyNonNegativeSideLength(node, "paddingLeft", "padding-left", &left)
	return top, right, bottom, left
}

func parseFourSideLengthShorthand(raw string) (float64, float64, float64, float64) {
	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) == 0 || len(parts) > shorthandFourValues {
		return 0, 0, 0, 0
	}
	vals := make([]float64, len(parts))
	for i, part := range parts {
		if v, ok := templateload.ParseLengthValue(part); ok && v >= 0 {
			vals[i] = v
		}
	}
	switch len(vals) {
	case 1:
		return vals[0], vals[0], vals[0], vals[0]
	case 2:
		return vals[0], vals[1], vals[0], vals[1]
	case shorthandThreeValues:
		return vals[0], vals[1], vals[2], vals[1]
	default:
		return vals[0], vals[1], vals[2], vals[3]
	}
}

func applyNonNegativeSideLength(node PDFElementNode, camel, kebab string, dst *float64) {
	for _, key := range []string{camel, kebab} {
		raw, ok := node.Attribute(key)
		if !ok {
			continue
		}
		if v, ok := templateload.ParseLengthValue(raw); ok && v >= 0 {
			*dst = v
			return
		}
	}
}

func divElementSpacing(node PDFElementNode) elementSpacing {
	spacing := parseBlockMargins(node)
	spacing.paddingTop, spacing.paddingRight, spacing.paddingBottom, spacing.paddingLeft = parsePaddingBox(node)
	return spacing
}

func elementMargin(node PDFElementNode, camel, kebab string, fallback float64) float64 {
	if _, ok := node.Attribute(camel); ok {
		return htmlLengthToFloat(node, camel, kebab)
	}
	if _, ok := node.Attribute(kebab); ok {
		return htmlLengthToFloat(node, camel, kebab)
	}
	return fallback
}

func (spacing elementSpacing) inset(box PDFTextBox) PDFTextBox {
	box.X, box.Y = box.X+spacing.paddingLeft, box.Y+spacing.paddingTop
	if box.Width > 0 {
		box.Width = pdfMax(0, box.Width-spacing.paddingLeft-spacing.paddingRight)
	}
	if box.Height > 0 {
		box.Height = pdfMax(0, box.Height-spacing.paddingTop-spacing.paddingBottom)
	}
	return box
}

func pdfMax(left, right float64) float64 {
	if left > right {
		return left
	}
	return right
}

func pdfMaxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
