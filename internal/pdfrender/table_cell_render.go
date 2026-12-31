package pdfrender

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	defaultBadgePaddingX     = 8.0
	defaultBadgePaddingY     = 4.0
	defaultSubTextLineHeight = 1.2
	minSubTextFontSize       = 7.0
	defaultRowBorderGray     = 153
	defaultRowBorderWidth    = 0.5
)

func (tr *TableRenderer) renderCell(cell *CellDef, x, y, width, height, padding float64) {
	if cell == nil {
		return
	}
	tr.drawCellBackgroundAndBorder(cell, x, y, width, height)

	fontSize, lineHeightMul := tr.applyCellStyle(cell)

	align := resolvedCellTextAlign(cell)
	text := cell.Text
	if cell.Value != nil {
		text = tr.formatCellValue(cell)
	}
	text = applyTextTransform(text, cell.TextTransform)
	topP, rightP, bottomP, leftP := tr.resolvedCellPadding(cell, padding)
	contentWidth := math.Max(width-leftP-rightP, 1)
	mainLines := tr.wrapTextLines(text, contentWidth, cell.NoWrap)
	mainHeight := float64(len(mainLines)) * fontSize * lineHeightMul
	subHeight := tr.measureSubTextHeight(cell, contentWidth, fontSize)
	totalContentHeight := mainHeight + subHeight

	startY := y + topP
	innerHeight := math.Max(height-topP-bottomP, 0)
	switch cell.VAlign {
	case "middle":
		if innerHeight > totalContentHeight {
			startY = y + topP + (innerHeight-totalContentHeight)/2
		}
	case "bottom":
		if innerHeight > totalContentHeight {
			startY = y + height - bottomP - totalContentHeight
		}
	}

	hasBadge := strings.TrimSpace(cell.BadgeBackground) != "" && len(mainLines) > 0
	var badgeX, badgeW float64
	if hasBadge {
		badgeX, badgeW = tr.drawCellBadge(cell, mainLines, align, x, width, leftP, rightP, contentWidth, startY, fontSize, lineHeightMul)
		tr.applyCellStyle(cell)
	}

	baseline := startY + fontSize
	for _, line := range mainLines {
		lw := tr.measureCellLineWidth(line, cell.LetterSpacing)
		textX := tr.alignedCellLineX(lw, align, x, width, leftP, rightP, contentWidth)
		if hasBadge {
			textX = badgeX + (badgeW-lw)/2
		}
		tr.drawCellTextLine(textX, baseline, line, lw, fontSize, cell)
		baseline += fontSize * lineHeightMul
	}
	if cell.SubText != "" {
		tr.renderCellSubText(cell, align, x, width, leftP, rightP, contentWidth, baseline, fontSize)
	}
}

func (tr *TableRenderer) measureSubTextHeight(cell *CellDef, contentWidth, mainSize float64) float64 {
	if cell.SubText == "" {
		return 0
	}
	size := cell.SubFontSize
	if size <= 0 {
		size = math.Max(minSubTextFontSize, mainSize-3)
	}
	face := firstNonEmpty(cell.SubFontFace, cell.FontFace, defaultTableFontFace)
	tr.pdf.SetFont(normalizeTableFontFace(face), normalizeTableFontStyle(cell.SubFontStyle), size)
	lines := tr.wrapTextLines(cell.SubText, contentWidth, cell.NoWrap)
	tr.applyCellStyle(cell)
	return float64(len(lines)) * size * defaultSubTextLineHeight
}

func (tr *TableRenderer) drawCellBadge(cell *CellDef, lines []string, align string, x, width, leftP, rightP, contentWidth, startY, fontSize, lineHeightMul float64) (float64, float64) {
	maxLineW := 0.0
	for _, line := range lines {
		if lw := tr.pdf.GetStringWidth(line); lw > maxLineW {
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
	badgeH := float64(len(lines))*fontSize*lineHeightMul + 2*padY
	badgeX := x + leftP - padX
	switch align {
	case "R":
		badgeX = x + width - rightP - badgeW
	case "C":
		badgeX = x + leftP + (contentWidth-badgeW)/2
	}
	badgeY := startY - padY + (fontSize*(lineHeightMul-1))/2
	drawBoxFill(tr.pdf, tr.tableColor, badgeX, badgeY, badgeW, badgeH, cell.BadgeBackground, cell.BadgeRadius)
	return badgeX, badgeW
}

func resolvedCellTextAlign(cell *CellDef) string {
	if cell.Align == "" && cell.Text != "" {
		return "L"
	}
	return cell.Align
}

func (tr *TableRenderer) renderCellTextLines(text, align string, noWrap bool, x, width, left, right, contentWidth, baseline, lineHeight float64) float64 {
	for _, line := range tr.wrapTextLines(text, contentWidth, noWrap) {
		tr.pdf.Text(tr.alignedCellTextX(line, align, x, width, left, right, contentWidth), baseline, line)
		baseline += lineHeight
	}
	return baseline
}

func (tr *TableRenderer) measureCellLineWidth(line string, letterSpacing float64) float64 {
	w := tr.pdf.GetStringWidth(line)
	if letterSpacing != 0 {
		n := len([]rune(line))
		if n > 1 {
			w += letterSpacing * float64(n-1)
		}
	}
	return w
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

func (tr *TableRenderer) drawCellTextLine(x, baselineY float64, line string, lineWidth, fontSize float64, cell *CellDef) {
	if line == "" {
		return
	}
	if cell.LetterSpacing != 0 {
		curX := x
		for _, r := range line {
			ch := string(r)
			tr.pdf.Text(curX, baselineY, ch)
			curX += tr.pdf.GetStringWidth(ch) + cell.LetterSpacing
		}
	} else {
		tr.pdf.Text(x, baselineY, line)
	}
	drawTextDecoration(tr.pdf, x, baselineY, lineWidth, fontSize, firstNonEmpty(cell.FontColor, "#000"), cell.TextDecoration)
}

func (tr *TableRenderer) alignedCellTextX(text, align string, x, width, left, right, contentWidth float64) float64 {
	switch align {
	case "R":
		return x + width - right - tr.pdf.GetStringWidth(text)
	case "C":
		return x + left + (contentWidth-tr.pdf.GetStringWidth(text))/2
	default:
		return x + left
	}
}

func (tr *TableRenderer) renderCellSubText(cell *CellDef, align string, x, width, left, right, contentWidth, baseline, mainSize float64) {
	face := firstNonEmpty(cell.SubFontFace, cell.FontFace, defaultTableFontFace)
	color := firstNonEmpty(cell.SubFontColor, cell.FontColor, "#666")
	size := cell.SubFontSize
	if size <= 0 {
		size = math.Max(minSubTextFontSize, mainSize-3)
	}
	tr.pdf.SetFont(normalizeTableFontFace(face), normalizeTableFontStyle(cell.SubFontStyle), size)
	if len(color) >= 4 && color[0] == '#' {
		red, green, blue := tr.tableColor(color)
		tr.pdf.SetTextColor(red, green, blue)
	}
	tr.renderCellTextLines(cell.SubText, align, cell.NoWrap, x, width, left, right, contentWidth, baseline, size*defaultSubTextLineHeight)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (tr *TableRenderer) applyCellStyle(cell *CellDef) (float64, float64) {
	resolved := resolveCellFontStyle(cell)
	tr.pdf.SetFont(normalizeTableFontFace(resolved.face), normalizeTableFontStyle(resolved.style), resolved.size)
	if len(resolved.color) >= 4 && resolved.color[0] == '#' {
		r, g, b := tr.tableColor(resolved.color)
		tr.pdf.SetTextColor(r, g, b)
	} else {
		tr.pdf.SetTextColor(0, 0, 0)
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
		color:         "#000",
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
		resolved.size = 7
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

func normalizeTableFontFace(face string) string {
	f := strings.TrimSpace(face)
	if f == "" {
		return defaultTableFontFace
	}
	if f == "Futura-Medium" || f == "Futura" {
		return "Helvetica"
	}
	return f
}

func normalizeTableFontStyle(style string) string {
	s := strings.TrimSpace(style)
	if s == "" {
		return ""
	}
	up := strings.ToUpper(s)
	if up == "NORMAL" {
		return ""
	}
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

func splitStyleFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ',' || r == ';' || r == '|'
	})
}

func tableFontStyleMarker(field string) string {
	switch field {
	case "B", "BOLD", "700", "800", "900":
		return "B"
	case "I", "ITALIC", "OBLIQUE":
		return "I"
	case "U", "UNDERLINE":
		return "U"
	default:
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
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0
	}
	return v
}

func (tr *TableRenderer) formatCellValue(cell *CellDef) string {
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

func (tr *TableRenderer) drawCellBackgroundAndBorder(cell *CellDef, x, y, width, height float64) {
	borders := resolvedBorders(cell.Borders, cell.BorderStyle, cell.BorderColor, cell.BorderWidth, cell.BorderWidthSet)
	drawBoxFill(tr.pdf, tr.tableColor, x, y, width, height, cell.Background, borders.Radius)
	drawBoxStroke(tr.pdf, tr.tableColor, x, y, width, height, borders)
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
	if style == "" || style == "none" {
		return false
	}
	if borderWidthSet && borderWidth <= 0 {
		return false
	}
	return true
}
