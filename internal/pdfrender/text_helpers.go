package pdfrender

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func (e *PDFTextEngine) maximumTextWidth(lines []string) float64 {
	width := 0.0
	for _, line := range lines {
		width = pdfMax(width, e.pdf.GetStringWidth(line))
	}
	return width
}

func (e *PDFTextEngine) clipToWidth(text string, width float64) (string, bool) {
	if width <= 0 || text == "" || e.pdf.GetStringWidth(text) <= width {
		return text, false
	}
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		candidate := string(runes)
		if e.pdf.GetStringWidth(candidate) <= width {
			return candidate, true
		}
	}
	return "", true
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
	e.pdf.SetFont(style.FontFace, style.FontStyle, style.FontSize)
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
		style.FontFace = "Helvetica"
	}
	if style.FontSize <= 0 {
		style.FontSize = 10
	}
	if style.FontColor == "" {
		style.FontColor = "#000"
	}
	if style.Align == "" {
		style.Align = TextAlignLeft
	}
	if style.LineHeight <= 0 {
		style.LineHeight = 1.2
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
		value := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), "px"), "pt")
		if number, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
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
	if width <= 0 || height <= 0 {
		return "", 0, 0, 0, 0, fmt.Errorf("img %q requires width/height or a positive fallback width", source)
	}
	return path, width, height, htmlLengthToFloat(node, "marginTop", "margin-top"), htmlLengthToFloat(node, "marginBottom", "margin-bottom"), nil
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

//nolint:gochecknoglobals // read-only CP-1252 lookup table on hot text encoding path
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
	case "left", "l":
		return TextAlignLeft
	case "center", "c":
		return TextAlignCenter
	case "right", "r":
		return TextAlignRight
	default:
		return TextAlign(value)
	}
}

func htmlParseBorderShorthand(value string) (float64, string, string) {
	return templateload.ParseBorderShorthand(value)
}

type elementSpacing struct {
	marginTop, marginBottom                              float64
	paddingTop, paddingRight, paddingBottom, paddingLeft float64
}

func elementSpacingFor(node PDFElementNode, style PDFTextStyle) elementSpacing {
	switch node.ElementType() {
	case "div":
		return divElementSpacing(node)
	case "h1":
		return elementSpacing{
			marginTop:    elementMargin(node, "marginTop", "margin-top", style.FontSize*headingDefaultMarginRatio),
			marginBottom: elementMargin(node, "marginBottom", "margin-bottom", style.FontSize*headingDefaultMarginRatio),
		}
	default:
		return elementSpacing{}
	}
}

func divElementSpacing(node PDFElementNode) elementSpacing {
	padding := htmlLengthToFloat(node, "padding")
	spacing := elementSpacing{
		marginTop:     htmlLengthToFloat(node, "marginTop", "margin-top"),
		marginBottom:  htmlLengthToFloat(node, "marginBottom", "margin-bottom"),
		paddingTop:    padding,
		paddingRight:  padding,
		paddingBottom: padding,
		paddingLeft:   padding,
	}
	if value := htmlLengthToFloat(node, "paddingTop", "padding-top"); value > 0 {
		spacing.paddingTop = value
	}
	if value := htmlLengthToFloat(node, "paddingRight", "padding-right"); value > 0 {
		spacing.paddingRight = value
	}
	if value := htmlLengthToFloat(node, "paddingBottom", "padding-bottom"); value > 0 {
		spacing.paddingBottom = value
	}
	if value := htmlLengthToFloat(node, "paddingLeft", "padding-left"); value > 0 {
		spacing.paddingLeft = value
	}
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
