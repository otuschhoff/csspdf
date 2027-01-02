package pdfrender

import (
	"fmt"
	"math"
	"strings"

	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

const (
	defaultBadgePaddingX     = 8.0
	defaultBadgePaddingY     = 4.0
	defaultSubTextLineHeight = 1.2
	minSubTextFontSize       = 7.0
	defaultSubTextColorHex   = "#666666"
	defaultRowBorderGray     = 153
	defaultRowBorderWidth    = 0.5
)

func (tr *TableRenderer) renderCell(cell *CellDef, x, y, width, height, padding float64, tracker *tablePassTracker) {
	if cell == nil {
		return
	}
	tr.drawCellBackgroundAndBorderTracked(cell, x, y, width, height, tracker)

	fontSize, lineHeightMul := tr.applyCellStyleTracked(cell, tracker, true)
	lineHeight := resolvedCellLineHeight(cell, fontSize, lineHeightMul)

	align := resolvedCellTextAlign(cell)
	text := cell.Text
	if cell.Value != nil {
		text = tr.formatCellValue(cell)
	}
	text = applyTextTransform(text, cell.TextTransform)
	topP, rightP, bottomP, leftP := tr.resolvedCellPadding(cell, padding)
	contentWidth := math.Max(width-leftP-rightP, 1)
	var singleBuf [1]string
	mainLines := tr.wrapSpacedTextLinesInto(text, contentWidth, cell.LetterSpacing, cell.NoWrap, &singleBuf)
	mainHeight := float64(len(mainLines)) * lineHeight
	subHeight := tr.measureSubTextHeightTracked(cell, contentWidth, fontSize, tracker)
	totalContentHeight := mainHeight + subHeight

	startY := alignedCellStartY(cell.VAlign, y, height, topP, bottomP, totalContentHeight)

	hasBadge := strings.TrimSpace(cell.BadgeBackground) != "" && len(mainLines) > 0
	var badgeX, badgeW float64
	if hasBadge {
		badgeX, badgeW = tr.drawCellBadge(cell, mainLines, align, x, width, leftP, rightP, contentWidth, startY, fontSize, lineHeight)
		tr.applyCellStyleTracked(cell, tracker, true)
	}

	baseline := startY + fontSize
	needMainWidth := cellNeedsLineWidth(cell, align, hasBadge)
	for _, line := range mainLines {
		lw := 0.0
		if needMainWidth {
			lw = measureSpacedLineWidth(tr.pdf, line, cell.LetterSpacing)
		}
		textX := tr.alignedCellLineX(lw, align, x, width, leftP, rightP, contentWidth)
		if hasBadge {
			textX = badgeX + (badgeW-lw)/2
		}
		tr.drawCellTextLineTracked(textX, baseline, line, lw, fontSize, cell, tracker)
		baseline += lineHeight
	}
	if cell.SubText != "" {
		tr.renderCellSubTextTracked(cell, align, x, width, leftP, rightP, contentWidth, baseline, fontSize, tracker)
	}
}

func alignedCellStartY(vAlign string, y, height, topP, bottomP, contentHeight float64) float64 {
	innerHeight := math.Max(height-topP-bottomP, 0)
	if innerHeight <= contentHeight {
		return y + topP
	}
	switch vAlign {
	case "middle":
		return y + topP + (innerHeight-contentHeight)/2
	case "bottom":
		return y + height - bottomP - contentHeight
	default:
		return y + topP
	}
}

func cellNeedsLineWidth(cell *CellDef, align string, hasBadge bool) bool {
	return hasBadge || (align != "" && align != "L") ||
		(cell.TextDecoration != "" && cell.TextDecoration != cssKeywordNone)
}

func resolvedCellLineHeight(cell *CellDef, fontSize, lineHeightMul float64) float64 {
	if cell != nil && cell.LineHeightPt > 0 {
		return cell.LineHeightPt
	}
	return fontSize * lineHeightMul
}

func resolveSubTextFont(cell *CellDef, mainSize float64) (string, string, float64) {
	face := firstNonEmpty(cell.SubFontFace, cell.FontFace, defaultTableFontFace)
	size := cell.SubFontSize
	if size <= 0 {
		size = math.Max(minSubTextFontSize, mainSize-3)
	}
	return normalizeCSSFontFamily(face), normalizeTableFontStyle(cell.SubFontStyle), size
}

func (tr *TableRenderer) measureSubTextHeightTracked(cell *CellDef, contentWidth, mainSize float64, tracker *tablePassTracker) float64 {
	if cell.SubText == "" {
		return 0
	}
	face, style, size := resolveSubTextFont(cell, mainSize)
	tracker.setFont(tr.pdf, face, style, size)
	subText := applyTextTransform(cell.SubText, cell.TextTransform)
	nLines := tr.countWrappedSpacedLines(subText, contentWidth, cell.LetterSpacing, cell.NoWrap)
	tr.applyCellStyleTracked(cell, tracker, true)
	return float64(nLines) * size * defaultSubTextLineHeight
}

func (tr *TableRenderer) drawCellBadge(cell *CellDef, lines []string, align string, x, width, leftP, rightP, contentWidth, startY, fontSize, lineHeight float64) (float64, float64) {
	maxLineW := 0.0
	for _, line := range lines {
		if lw := measureSpacedLineWidth(tr.pdf, line, cell.LetterSpacing); lw > maxLineW {
			maxLineW = lw
		}
	}
	padX := cell.BadgePaddingX
	if padX <= 0 {
		padX = defaultBadgePaddingX
	}
	padY := cell.BadgePaddingY
	if padY <= 0 {
		padY = defaultBadgePaddingY
	}
	badgeW := math.Min(maxLineW+2*padX, width)
	badgeH := float64(len(lines))*lineHeight + 2*padY
	badgeX := x + leftP - padX
	switch align {
	case "R":
		badgeX = x + width - rightP - badgeW
	case "C":
		badgeX = x + leftP + (contentWidth-badgeW)/2
	}
	badgeY := startY - padY + (lineHeight-fontSize)/2
	drawBoxFill(tr.pdf, tr.tableColor, badgeX, badgeY, badgeW, badgeH, cell.BadgeBackground, cell.BadgeRadius)
	return badgeX, badgeW
}

func resolvedCellTextAlign(cell *CellDef) string {
	if cell.Align == "" && cell.Text != "" {
		return "L"
	}
	return cell.Align
}

func (tr *TableRenderer) renderCellSpacedLines(text, align string, letterSpacing float64, noWrap bool, x, width, left, right, contentWidth, baseline, lineHeight float64) float64 {
	var singleBuf [1]string
	needWidth := align != "" && align != "L"
	for _, line := range tr.wrapSpacedTextLinesInto(text, contentWidth, letterSpacing, noWrap, &singleBuf) {
		lw := 0.0
		if needWidth {
			lw = measureSpacedLineWidth(tr.pdf, line, letterSpacing)
		}
		drawSpacedTextLine(tr.pdf, tr.alignedCellLineX(lw, align, x, width, left, right, contentWidth), baseline, line, letterSpacing)
		baseline += lineHeight
	}
	return baseline
}

func (tr *TableRenderer) alignedCellLineX(lineWidth float64, align string, x, width, left, right, contentWidth float64) float64 {
	switch align {
	case "R":
		return x + width - right - lineWidth
	case "C":
		return x + left + (contentWidth-lineWidth)/2
	default:
		return x + left
	}
}

func (tr *TableRenderer) drawCellTextLineTracked(x, baselineY float64, line string, lineWidth, fontSize float64, cell *CellDef, tracker *tablePassTracker) {
	if line == "" {
		return
	}
	drawSpacedTextLine(tr.pdf, x, baselineY, line, cell.LetterSpacing)
	if cell.TextDecoration != "" && cell.TextDecoration != cssKeywordNone && lineWidth > 0 {
		drawTextDecoration(tr.pdf, x, baselineY, lineWidth, fontSize, firstNonEmpty(cell.FontColor, defaultTextColorHex), cell.TextDecoration)
		tracker.invalidateStroke()
	}
}

func (tr *TableRenderer) renderCellSubTextTracked(cell *CellDef, align string, x, width, left, right, contentWidth, baseline, mainSize float64, tracker *tablePassTracker) {
	face, style, size := resolveSubTextFont(cell, mainSize)
	color := firstNonEmpty(cell.SubFontColor, cell.FontColor, defaultSubTextColorHex)
	tracker.setFont(tr.pdf, face, style, size)
	red, green, blue := tr.tableColor(color)
	tracker.setTextColor(tr.pdf, red, green, blue)
	subText := applyTextTransform(cell.SubText, cell.TextTransform)
	tr.renderCellSpacedLines(subText, align, cell.LetterSpacing, cell.NoWrap, x, width, left, right, contentWidth, baseline, size*defaultSubTextLineHeight)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (tr *TableRenderer) applyCellStyleTracked(cell *CellDef, tracker *tablePassTracker, applyColor bool) (float64, float64) {
	resolved := resolveCellFontStyle(cell)
	tracker.setFont(tr.pdf, normalizeCSSFontFamily(resolved.face), normalizeTableFontStyle(resolved.style), resolved.size)
	if applyColor {
		r, g, b := tr.tableColor(resolved.color)
		tracker.setTextColor(tr.pdf, r, g, b)
	}
	return resolved.size, resolved.lineHeightMul
}

type resolvedCellStyle struct {
	face          string
	style         string
	size          float64
	color         string
	lineHeightMul float64
}

func resolveCellFontStyle(cell *CellDef) resolvedCellStyle {
	resolved := resolvedCellStyle{
		face:          defaultTableFontFace,
		size:          defaultTableFontSize,
		color:         defaultTextColorHex,
		lineHeightMul: defaultTableLineHeightMul,
	}
	if cell == nil {
		return resolved
	}
	if strings.TrimSpace(cell.FontFace) != "" {
		resolved.face = cell.FontFace
	}
	if strings.TrimSpace(cell.FontStyle) != "" {
		resolved.style = cell.FontStyle
	}
	if cell.FontSize > 0 {
		resolved.size = cell.FontSize
	} else if cell.Small {
		resolved.size = defaultSmallFontSize
	}
	if strings.TrimSpace(cell.FontColor) != "" {
		resolved.color = cell.FontColor
	}
	if cell.LineHeight > 0 {
		resolved.lineHeightMul = cell.LineHeight
	}
	if cell.Bold {
		resolved.style = mergeTableBoldFontStyle(resolved.style)
	}
	return resolved
}

func mergeTableBoldFontStyle(style string) string {
	n := normalizeTableFontStyle(style)
	if strings.Contains(n, "B") {
		return n
	}
	return n + "B"
}

func normalizeTableFontStyle(style string) string {
	if fast, ok := fastTableFontStyle(style); ok {
		return fast
	}
	s := strings.TrimSpace(style)
	if fast, ok := fastTableFontStyle(s); ok {
		return fast
	}
	up := strings.ToUpper(s)
	var markers strings.Builder
	for _, field := range splitStyleFields(up) {
		if marker := tableFontStyleMarker(field); marker != "" {
			markers.WriteString(marker)
		} else if strings.Trim(field, "BIU") == "" {
			markers.WriteString(field)
		}
	}
	return orderedTableFontStyle(markers.String())
}

func fastTableFontStyle(s string) (string, bool) {
	switch s {
	case "", "normal", "NORMAL":
		return "", true
	case "B", "b", cssFontWeightBold, "BOLD":
		return "B", true
	case "I", "i", "italic", "ITALIC", "oblique", "OBLIQUE":
		return "I", true
	case "U", "u", "underline", "UNDERLINE":
		return "U", true
	case "BI", "IB", "bi", "ib":
		return "BI", true
	default:
		return "", false
	}
}

func splitStyleFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ',' || r == ';' || r == '|'
	})
}

func tableFontStyleMarker(field string) string {
	switch field {
	case "B", "BOLD", "BOLDER":
		return "B"
	case "I", "ITALIC", "OBLIQUE":
		return "I"
	case "U", "UNDERLINE":
		return "U"
	default:
		if normalized, ok := templateload.NormalizeCSSFontWeight(field); ok && normalized == cssFontWeightBold {
			return "B"
		}
		return ""
	}
}

func orderedTableFontStyle(markers string) string {
	var b strings.Builder
	for _, marker := range "BIU" {
		if strings.ContainsRune(markers, marker) {
			b.WriteRune(marker)
		}
	}
	return b.String()
}

func parseTableFloat(raw string) float64 {
	v, ok := templateload.ParseLengthValue(raw)
	if !ok || v <= 0 {
		return 0
	}
	return v
}

func (tr *TableRenderer) formatCellValue(cell *CellDef) string {
	if tr.formatter == nil {
		return formatCellValueFallback(cell)
	}
	switch cell.Type {
	case "currency":
		if v, ok := cell.Value.(float64); ok {
			return tr.formatter.FormatCurrency(v)
		}
	case "float":
		if v, ok := cell.Value.(float64); ok {
			return tr.formatter.FormatFloat(v, 2)
		}
	case "date":
		if v, ok := cell.Value.(string); ok {
			return tr.formatter.FormatDate(v, false)
		}
	case "workweek":
		if v, ok := cell.Value.(string); ok {
			return tr.formatter.FormatWorkWeek(v)
		}
	case "duration":
		if v, ok := cell.Value.(float64); ok {
			return tr.formatter.FormatDuration(v)
		}
	}
	return fmt.Sprintf("%v", cell.Value)
}

func formatCellValueFallback(cell *CellDef) string {
	switch cell.Type {
	case "currency", "float":
		if v, ok := cell.Value.(float64); ok {
			return fmt.Sprintf("%.2f", v)
		}
	case "date":
		if v, ok := cell.Value.(string); ok {
			return v
		}
	case "workweek":
		return ""
	case "duration":
		if v, ok := cell.Value.(float64); ok {
			return fmt.Sprintf("%g", v)
		}
	}
	return fmt.Sprintf("%v", cell.Value)
}

func (tr *TableRenderer) drawRowBackground(x, y, width, height float64, bgColor string, drawStroke bool) {
	style := ""
	if strings.TrimSpace(bgColor) != "" {
		r, g, b := tr.tableColor(bgColor)
		tr.pdf.SetFillColor(r, g, b)
		style = "F"
	}
	if drawStroke {
		tr.pdf.SetDrawColor(defaultRowBorderGray, defaultRowBorderGray, defaultRowBorderGray)
		tr.pdf.SetLineWidth(defaultRowBorderWidth)
		if style == "F" {
			style = "FD"
		} else {
			style = "D"
		}
	}
	if style != "" {
		tr.pdf.Rect(x, y, width, height, style)
	}
}

func (tr *TableRenderer) drawCellBackgroundAndBorderTracked(cell *CellDef, x, y, width, height float64, tracker *tablePassTracker) {
	borders := resolvedBorders(cell.Borders, cell.BorderStyle, cell.BorderColor, cell.BorderWidth, cell.BorderWidthSet)
	drawBoxFill(tr.pdf, tr.tableColor, x, y, width, height, cell.Background, borders.Radius)
	if width <= 0 || height <= 0 || !borders.anyActive() {
		return
	}
	if borders.hasSideOverride() || len(borderDashPattern(borders.All.Style, borders.All.resolvedWidth())) > 0 {
		drawBoxStroke(tr.pdf, tr.tableColor, x, y, width, height, borders)
		tracker.invalidateStroke()
		return
	}
	r, g, b := tr.tableColor(borders.All.resolvedColor())
	lineW := borders.All.resolvedWidth()
	tracker.setStroke(tr.pdf, r, g, b, lineW)
	if clamped := clampBorderRadius(borders.Radius, width, height); clamped > 0 {
		tr.pdf.RoundedRect(x, y, width, height, clamped, "1234", "D")
		return
	}
	tr.pdf.Rect(x, y, width, height, "D")
}

func (tr *TableRenderer) drawTableBackgroundAndBorder(x, y, width, height float64, table *TableDef) {
	if table == nil || width <= 0 || height <= 0 {
		return
	}
	borders := resolvedBorders(table.Borders, table.BorderStyle, table.BorderColor, table.BorderWidth, table.BorderWidthSet)
	drawBoxFill(tr.pdf, tr.tableColor, x, y, width, height, table.Background, borders.Radius)
	drawBoxStroke(tr.pdf, tr.tableColor, x, y, width, height, borders)
}

func resolvedBorders(borders boxBorders, style, color string, width float64, widthSet bool) boxBorders {
	if !borders.hasSideOverride() && borders.All.Style == "" && !borders.All.WidthSet {
		borders.All = borderSide{
			Style:    style,
			Color:    color,
			Width:    width,
			WidthSet: widthSet,
		}
	}
	return borders
}

func hasExplicitBorder(borderStyle string, borderWidth float64, borderWidthSet bool) bool {
	style := strings.ToLower(strings.TrimSpace(borderStyle))
	if style == "" || style == cssKeywordNone {
		return false
	}
	if borderWidthSet && borderWidth <= 0 {
		return false
	}
	return true
}
