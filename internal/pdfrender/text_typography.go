package pdfrender

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/otuschhoff/gofpdf"
)

const (
	defaultTextColorHex    = "#000"
	cssKeywordNone         = "none"
	cssFontWeightBold      = "bold"
	cssAlignLeft           = "left"
	cssAlignCenter         = "center"
	cssAlignRight          = "right"
	defaultLineHeightRatio = 1.2
	percentScale           = 100.0
	defaultSmallFontSize   = 7.0
	shorthandThreeValues   = 3
	shorthandFourValues    = 4
)

func resolvedLineHeight(style PDFTextStyle) float64 {
	if style.LineHeightPt > 0 {
		return style.LineHeightPt
	}
	return style.FontSize * style.LineHeight
}

func applyTextTransform(text, transform string) string {
	switch strings.ToLower(strings.TrimSpace(transform)) {
	case "uppercase":
		return strings.ToUpper(text)
	case "lowercase":
		return strings.ToLower(text)
	case "capitalize":
		return capitalizeWords(text)
	default:
		return text
	}
}

func capitalizeWords(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inWord := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				b.WriteRune(unicode.ToTitle(r))
				inWord = true
			} else {
				b.WriteRune(r)
			}
		} else {
			inWord = false
			b.WriteRune(r)
		}
	}
	return b.String()
}

// measureSpacedLineWidth measures a single already-encoded text line including
// CSS letter-spacing. Non-UTF8 PDF fonts use single-byte CP-1252 encoding, so
// glyph counting must use len(line) rather than UTF-8 rune decoding.
func measureSpacedLineWidth(pdf *gofpdf.Fpdf, line string, letterSpacing float64) float64 {
	w := pdf.GetStringWidth(line)
	if letterSpacing == 0 {
		return w
	}
	glyphCount := len(line)
	if pdf.CurrentFontIsUTF8() {
		glyphCount = utf8.RuneCountInString(line)
	}
	if glyphCount > 1 {
		w += letterSpacing * float64(glyphCount-1)
	}
	return w
}

// drawSpacedTextLine renders an already-encoded text line with optional CSS
// letter-spacing without heap-allocating per glyph. For non-UTF8 fonts, each
// byte is one CP-1252 glyph; for UTF-8 fonts, each UTF-8 rune slice is one glyph.
func drawSpacedTextLine(pdf *gofpdf.Fpdf, x, y float64, line string, letterSpacing float64) {
	if line == "" {
		return
	}
	if letterSpacing == 0 {
		pdf.Text(x, y, line)
		return
	}
	curX := x
	if pdf.CurrentFontIsUTF8() {
		for i := 0; i < len(line); {
			_, size := utf8.DecodeRuneInString(line[i:])
			ch := line[i : i+size]
			pdf.Text(curX, y, ch)
			curX += pdf.GetStringWidth(ch) + letterSpacing
			i += size
		}
		return
	}
	for i := range len(line) {
		ch := line[i : i+1]
		pdf.Text(curX, y, ch)
		curX += pdf.GetStringWidth(ch) + letterSpacing
	}
}

func (e *PDFTextEngine) measureLineWidth(line string, style PDFTextStyle) float64 {
	return measureSpacedLineWidth(e.pdf, line, style.LetterSpacing)
}

// normalizeCSSFontFamily resolves a CSS font-family declaration (including
// comma-separated fallback lists and quoted family names) to the primary font
// family name understood by gofpdf.
func normalizeCSSFontFamily(raw string) string {
	switch raw {
	case "", defaultTableFontFace:
		return defaultTableFontFace
	case "Times", "Courier", "Arial":
		return raw
	}
	for part := range strings.SplitSeq(raw, ",") {
		cleaned := strings.Trim(strings.TrimSpace(part), `"'`)
		if cleaned == "" {
			continue
		}
		switch strings.ToLower(cleaned) {
		case "futura-medium", "futura", "sans-serif", "system-ui", "ui-sans-serif":
			return defaultTableFontFace
		case "serif", "ui-serif":
			return "Times"
		case "monospace", "ui-monospace":
			return "Courier"
		default:
			return cleaned
		}
	}
	return defaultTableFontFace
}

//nolint:gochecknoglobals,mnd // read-only CP-1252 lookup table on hot text encoding path
var cp1252ByRune = map[rune]byte{
	'€': 0x80, '‚': 0x82, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E,
	'\u2018': 0x91, '\u2019': 0x92, '\u201C': 0x93, '\u201D': 0x94,
	'•': 0x95, '–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99,
	'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

func isPureASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func encodePDFTextLatin1(text string) string {
	if text == "" || isPureASCII(text) {
		return text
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

func (e *PDFTextEngine) maximumTextWidth(lines []string) float64 {
	width := 0.0
	for _, line := range lines {
		width = max(width, e.pdf.GetStringWidth(line))
	}
	return width
}

func (e *PDFTextEngine) clipToWidth(text string, width, letterSpacing float64) (string, bool) {
	if width <= 0 || text == "" || measureSpacedLineWidth(e.pdf, text, letterSpacing) <= width {
		return text, false
	}
	if !e.pdf.CurrentFontIsUTF8() {
		lo, hi := 0, len(text)-1
		best := 0
		for lo <= hi {
			mid := lo + (hi-lo)/2
			if mid == 0 || measureSpacedLineWidth(e.pdf, text[:mid], letterSpacing) <= width {
				best = mid
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		return text[:best], true
	}
	offsets := make([]int, 0, utf8.RuneCountInString(text)+1)
	for idx := range text {
		offsets = append(offsets, idx)
	}
	offsets = append(offsets, len(text))
	lo, hi := 0, len(offsets)-2
	best := 0
	for lo <= hi {
		mid := lo + (hi-lo)/2
		endByte := offsets[mid]
		if endByte == 0 || measureSpacedLineWidth(e.pdf, text[:endByte], letterSpacing) <= width {
			best = endByte
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return text[:best], true
}

// wrapSpacedTextSegment wraps a single newline-free text segment honoring CSS
// letter-spacing, which gofpdf's built-in SplitText/SplitLines cannot measure.
func wrapSpacedTextSegment(pdf *gofpdf.Fpdf, segment string, maxWidth, letterSpacing float64) []string {
	if measureSpacedLineWidth(pdf, segment, letterSpacing) <= maxWidth {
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
		if measureSpacedLineWidth(pdf, candidate, letterSpacing) <= maxWidth {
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

func (e *PDFTextEngine) applyFont(style PDFTextStyle) {
	face := normalizeCSSFontFamily(style.FontFace)
	normStyle := normalizeTableFontStyle(style.FontStyle)
	page := e.pdf.PageNo()
	if e.fontSet && e.fontPage == page && e.fontFace == face && e.fontStyle == normStyle && e.fontSize == style.FontSize {
		return
	}
	e.pdf.SetFont(face, normStyle, style.FontSize)
	e.fontSet = true
	e.fontPage = page
	e.fontFace = face
	e.fontStyle = normStyle
	e.fontSize = style.FontSize
}

func (e *PDFTextEngine) applyStyle(style PDFTextStyle) {
	e.applyFont(style)
	if style.FontColor != "" {
		red, green, blue := hexToRGB(style.FontColor)
		curR, curG, curB := e.pdf.GetTextColor()
		if curR != red || curG != green || curB != blue {
			e.pdf.SetTextColor(red, green, blue)
		}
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
