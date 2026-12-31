package pdfrender

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

const (
	defaultTextColorHex    = "#000"
	cssKeywordNone         = "none"
	cssAlignLeft           = "left"
	cssAlignCenter         = "center"
	cssAlignRight          = "right"
	defaultLineHeightRatio = 1.2
	percentScale           = 100.0
	defaultSmallFontSize   = 7.0
	shorthandThreeValues   = 3
	shorthandFourValues    = 4
)

func isDisplayNone(node PDFElementNode) bool {
	if node == nil {
		return false
	}
	return strings.EqualFold(firstElementAttribute(node, "display"), cssKeywordNone)
}

// normalizeCSSFontFamily resolves a CSS font-family declaration (including
// comma-separated fallback lists and quoted family names) to the primary font
// family name understood by gofpdf.
func normalizeCSSFontFamily(raw string) string {
	for part := range strings.SplitSeq(raw, ",") {
		cleaned := strings.Trim(strings.TrimSpace(part), `"'`)
		if cleaned == "" {
			continue
		}
		switch strings.ToLower(cleaned) {
		case "futura-medium", "futura", "sans-serif":
			return defaultTableFontFace
		case "serif":
			return "Times"
		case "monospace":
			return "Courier"
		default:
			return cleaned
		}
	}
	return defaultTableFontFace
}

func (e *PDFTextEngine) maximumTextWidth(lines []string) float64 {
	width := 0.0
	for _, line := range lines {
		width = pdfMax(width, e.pdf.GetStringWidth(line))
	}
	return width
}

func (e *PDFTextEngine) clipToWidth(text string, width, letterSpacing float64) (string, bool) {
	if width <= 0 || text == "" || measureSpacedLineWidth(e.pdf, text, letterSpacing) <= width {
		return text, false
	}
	if !e.pdf.CurrentFontIsUTF8() {
		for n := len(text) - 1; n > 0; n-- {
			if measureSpacedLineWidth(e.pdf, text[:n], letterSpacing) <= width {
				return text[:n], true
			}
		}
		return "", true
	}
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		candidate := string(runes)
		if measureSpacedLineWidth(e.pdf, candidate, letterSpacing) <= width {
			return candidate, true
		}
	}
	return "", true
}

// wrapSpacedSegment wraps a single newline-free text segment honoring CSS
// letter-spacing, which gofpdf's built-in SplitText/SplitLines cannot measure.
func (e *PDFTextEngine) wrapSpacedSegment(segment string, maxWidth, letterSpacing float64) []string {
	if measureSpacedLineWidth(e.pdf, segment, letterSpacing) <= maxWidth {
		return []string{segment}
	}
	words := strings.Fields(segment)
	if len(words) == 0 {
		return []string{""}
	}
	lines := make([]string, 0, 2)
	current := words[0]
	for _, word := range words[1:] {
		candidate := current + " " + word
		if measureSpacedLineWidth(e.pdf, candidate, letterSpacing) <= maxWidth {
			current = candidate
			continue
		}
		lines = append(lines, current)
		current = word
	}
	lines = append(lines, current)
	return lines
}

func (e *PDFTextEngine) resolveText(node *PDFTextNode) string {
	if node == nil {
		return ""
	}
	if node.I18nKey == "" {
		return node.Text
	}
	if e.i18n == nil {
		if node.Text != "" {
			return node.Text
		}
		return node.I18nKey
	}
	if len(node.I18nVars) > 0 {
		return e.i18n.TWithVars(node.I18nKey, node.I18nVars)
	}
	return e.i18n.T(node.I18nKey)
}

func (e *PDFTextEngine) applyStyle(style PDFTextStyle) {
	e.pdf.SetFont(normalizeCSSFontFamily(style.FontFace), style.FontStyle, style.FontSize)
	if style.FontColor != "" {
		red, green, blue := hexToRGB(style.FontColor)
		e.pdf.SetTextColor(red, green, blue)
	}
}

func alignedX(align TextAlign, x, width, lineWidth float64) float64 {
	if width <= 0 {
		return x
	}
	switch align {
	case TextAlignRight:
		return x + width - lineWidth
	case TextAlignCenter:
		return x + (width-lineWidth)/2
	case TextAlignLeft:
		return x
	default:
		return x
	}
}

func resolveBox(box *PDFTextBox) PDFTextBox {
	if box != nil {
		return ensureTextBoxDefaults(*box)
	}
	return ensureTextBoxDefaults(PDFTextBox{Fit: TextFitWrap})
}

func ensureTextStyleDefaults(style PDFTextStyle) PDFTextStyle {
	if style.FontFace == "" {
		style.FontFace = defaultTableFontFace
	}
	if style.FontSize <= 0 {
		style.FontSize = defaultTableFontSize
	}
	if style.FontColor == "" {
		style.FontColor = defaultTextColorHex
	}
	if style.Align == "" {
		style.Align = TextAlignLeft
	}
	if style.LineHeight <= 0 {
		style.LineHeight = defaultLineHeightRatio
	}
	return style
}

func ensureTextBoxDefaults(box PDFTextBox) PDFTextBox {
	if box.Fit == "" {
		box.Fit = TextFitWrap
	}
	return box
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

func resolveImageElement(node PDFElementNode, fallbackWidth float64, searchDirs []string, deferResolution bool) (string, float64, float64, float64, float64, error) {
	if node == nil {
		return "", 0, 0, 0, 0, errors.New("image node cannot be nil")
	}
	source, ok := node.Attribute("src")
	if !ok || strings.TrimSpace(source) == "" {
		return "", 0, 0, 0, 0, errors.New("img missing src attribute")
	}
	var path string
	if deferResolution {
		path = strings.TrimSpace(source)
	} else if path, ok = resolveImagePath(source, searchDirs); !ok {
		return "", 0, 0, 0, 0, fmt.Errorf("image not found: %s", source)
	}
	width := htmlLengthToFloat(node, "width")
	if width <= 0 {
		width = fallbackWidth
	}
	height := htmlLengthToFloat(node, "height")
	if height <= 0 {
		height = width
	}
	width, height = clampDimensionsProportional(
		width, height,
		htmlLengthToFloat(node, "maxWidth", "max-width"),
		htmlLengthToFloat(node, "maxHeight", "max-height"),
	)
	if width <= 0 || height <= 0 {
		return "", 0, 0, 0, 0, fmt.Errorf("img %q requires width/height or a positive fallback width", source)
	}
	return path, width, height, htmlLengthToFloat(node, "marginTop", "margin-top"), htmlLengthToFloat(node, "marginBottom", "margin-bottom"), nil
}

func clampDimensionsProportional(width, height, maxW, maxH float64) (float64, float64) {
	if width <= 0 || height <= 0 {
		return width, height
	}
	if maxW > 0 && width > maxW {
		scale := maxW / width
		width = maxW
		height *= scale
	}
	if maxH > 0 && height > maxH {
		scale := maxH / height
		height = maxH
		width *= scale
	}
	return width, height
}

func resolveImagePath(source string, searchDirs []string) (string, bool) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return "", false
	}
	candidates := imagePathCandidates(trimmed, searchDirs)
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		if _, err := os.Stat(candidate); err == nil {
			return candidate, true
		}
	}
	return "", false
}

func imagePathCandidates(source string, searchDirs []string) []string {
	candidates := []string{source}
	if filepath.IsAbs(source) {
		return candidates
	}
	base := filepath.Base(source)
	for _, directory := range searchDirs {
		if directory = strings.TrimSpace(directory); directory != "" {
			candidates = append(candidates, filepath.Join(directory, source), filepath.Join(directory, base))
		}
	}
	for _, prefix := range []string{"resources", "..", "../resources", "../..", "../../resources"} {
		candidates = append(candidates, filepath.Join(prefix, source), filepath.Join(prefix, base))
	}
	return candidates
}

func imageTypeFromPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "JPG"
	case ".gif":
		return "GIF"
	default:
		return "PNG"
	}
}

//nolint:gochecknoglobals,mnd // read-only CP-1252 lookup table on hot text encoding path
var cp1252ByRune = map[rune]byte{
	'€': 0x80, '‚': 0x82, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E,
	'\u2018': 0x91, '\u2019': 0x92, '\u201C': 0x93, '\u201D': 0x94,
	'•': 0x95, '–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99,
	'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

func encodePDFTextLatin1(text string) string {
	if text == "" {
		return ""
	}
	var builder strings.Builder
	builder.Grow(len(text))
	for _, character := range text {
		switch {
		case character == '\n' || character == '\r' || character == '\t':
			builder.WriteRune(character)
		case character >= 0 && character <= 0xFF:
			builder.WriteByte(byte(character))
		case cp1252ByRune[character] != 0:
			builder.WriteByte(cp1252ByRune[character])
		default:
			builder.WriteByte('?')
		}
	}
	return builder.String()
}

func hexToRGB(value string) (int, int, int) {
	return tableHexToRGB(value)
}

func htmlNormaliseTextAlign(value string) TextAlign {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case cssAlignLeft, "l":
		return TextAlignLeft
	case cssAlignCenter, "c":
		return TextAlignCenter
	case cssAlignRight, "r":
		return TextAlignRight
	default:
		return TextAlign(value)
	}
}

func htmlParseBorderShorthand(value string) (float64, string, string) {
	return templateload.ParseBorderShorthand(value)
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
