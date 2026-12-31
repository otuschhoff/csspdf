package pdfrender

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/otuschhoff/gofpdf"

	templateload "github.com/otuschhoff/csspdf/internal/templating"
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

func resolveElementWidth(node PDFElementNode, availableWidth float64) (float64, bool) {
	raw, ok := node.Attribute("width")
	if !ok {
		return 0, false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "auto") {
		return 0, false
	}
	if pctRaw, isPct := strings.CutSuffix(trimmed, "%"); isPct {
		if pct, err := strconv.ParseFloat(strings.TrimSpace(pctRaw), 64); err == nil && pct > 0 && availableWidth > 0 {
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

// layoutFlexContainer arranges direct element children horizontally in a single
// flex row, supporting gap, justify-content (flex-start, space-between,
// space-around, space-evenly, center, flex-end), align-items (flex-start,
// center, flex-end), and explicit child widths.
func (e *PDFTextEngine) layoutFlexContainer(
	node PDFElementNode,
	parentStyle PDFTextStyle,
	box PDFTextBox,
) (*textPlan, PDFTextMetrics, error) {
	style := parentStyle.Merge(node.ElementStyle())
	plan := &textPlan{
		style:      style,
		box:        box,
		lineHeight: resolvedLineHeight(style),
		children:   []*textPlan{},
	}

	items := visibleFlexItems(node.ElementChildren())
	if len(items) == 0 {
		return plan, PDFTextMetrics{}, nil
	}

	gap := pdfMax(0, htmlLengthToFloat(node, "gap"))
	totalGap := gap * float64(len(items)-1)
	colWidths := resolveFlexWidths(items, pdfMax(0, box.Width-totalGap))

	childPlans, childMetrics, maxH, totalItemW, err := e.measureFlexItems(items, colWidths, style, box)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}

	justify := strings.ToLower(firstElementAttribute(node, "justifyContent", "justify-content"))
	alignItems := strings.ToLower(firstElementAttribute(node, "alignItems", "align-items"))
	positionFlexItems(plan, childPlans, childMetrics, colWidths, box, maxH, totalItemW, gap, totalGap, justify, alignItems)

	totalW := box.Width
	if totalW <= 0 {
		totalW = totalItemW + totalGap
	}
	metrics := PDFTextMetrics{Width: totalW, Height: maxH, LineCount: 1}
	plan.metrics = metrics
	return plan, metrics, nil
}

func visibleFlexItems(children []PDFNode) []PDFNode {
	items := make([]PDFNode, 0, len(children))
	for _, ch := range children {
		if ch == nil {
			continue
		}
		if tn, ok := ch.(*PDFTextNode); ok && strings.TrimSpace(tn.Text) == "" && len(tn.Children) == 0 {
			continue
		}
		if el, ok := ch.(PDFElementNode); ok && isDisplayNone(el) {
			continue
		}
		items = append(items, ch)
	}
	return items
}

func resolveFlexWidths(items []PDFNode, availW float64) []float64 {
	colWidths := make([]float64, len(items))
	usedExplicit := 0.0
	flexCount := 0
	for i, ch := range items {
		if el, ok := ch.(PDFElementNode); ok {
			if w, hasW := resolveElementWidth(el, availW); hasW {
				colWidths[i] = w
				usedExplicit += w
				continue
			}
		}
		flexCount++
	}
	if flexCount > 0 && availW > usedExplicit {
		share := (availW - usedExplicit) / float64(flexCount)
		for i := range items {
			if colWidths[i] == 0 {
				colWidths[i] = share
			}
		}
	}
	return colWidths
}

func (e *PDFTextEngine) measureFlexItems(
	items []PDFNode,
	colWidths []float64,
	style PDFTextStyle,
	box PDFTextBox,
) ([]*textPlan, []PDFTextMetrics, float64, float64, error) {
	childPlans := make([]*textPlan, len(items))
	childMetrics := make([]PDFTextMetrics, len(items))
	maxH, totalItemW := 0.0, 0.0
	for i, ch := range items {
		cBox := PDFTextBox{X: box.X, Y: box.Y, Width: colWidths[i], Height: box.Height, Fit: box.Fit}
		cp, cm, err := e.layoutNode(ch, style, cBox)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		childPlans[i] = cp
		childMetrics[i] = cm
		if cm.Height > maxH {
			maxH = cm.Height
		}
		w := colWidths[i]
		if w <= 0 {
			w = cm.Width
		}
		totalItemW += w
	}
	return childPlans, childMetrics, maxH, totalItemW, nil
}

func flexStartAndGap(justify string, count int, boxX, gap, extraSpace float64) (float64, float64) {
	switch justify {
	case "flex-end", "end", cssAlignRight:
		return boxX + extraSpace, gap
	case cssAlignCenter:
		return boxX + extraSpace/2, gap
	case "space-between":
		if count > 1 {
			return boxX, gap + extraSpace/float64(count-1)
		}
	case "space-around":
		if count > 0 {
			slot := extraSpace / float64(count)
			return boxX + slot/2, gap + slot
		}
	case "space-evenly":
		if count > 0 {
			slot := extraSpace / float64(count+1)
			return boxX + slot, gap + slot
		}
	}
	return boxX, gap
}

func positionFlexItems(
	plan *textPlan,
	childPlans []*textPlan,
	childMetrics []PDFTextMetrics,
	colWidths []float64,
	box PDFTextBox,
	maxH, totalItemW, gap, totalGap float64,
	justify, alignItems string,
) {
	extraSpace := pdfMax(0, box.Width-totalItemW-totalGap)
	curX, stepGap := flexStartAndGap(justify, len(childPlans), box.X, gap, extraSpace)

	for i := range childPlans {
		w := colWidths[i]
		if w <= 0 {
			w = childMetrics[i].Width
		}
		dy := 0.0
		switch alignItems {
		case cssAlignCenter:
			dy = (maxH - childMetrics[i].Height) / 2
		case "flex-end", "end", "bottom":
			dy = maxH - childMetrics[i].Height
		}
		shiftTextPlan(childPlans[i], curX-box.X, dy)
		plan.children = append(plan.children, childPlans[i])
		curX += w + stepGap
	}
}

func shiftTextPlan(plan *textPlan, dx, dy float64) {
	if plan == nil || (dx == 0 && dy == 0) {
		return
	}
	plan.box.X += dx
	plan.box.Y += dy
	for _, ch := range plan.children {
		shiftTextPlan(ch, dx, dy)
	}
}
