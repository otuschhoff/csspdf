package pdfrender

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

// CellFormatter formats typed cell values into locale-aware strings.
// Implemented by *invoice.Formatter; defined here to avoid an import cycle.
type CellFormatter interface {
	FormatCurrency(value float64) string
	FormatFloat(value float64, decimals int) string
	FormatDate(dateStr string, long bool) string
	FormatWorkWeek(dateStr string) string
	FormatDuration(hours float64) string
}

// TableRenderer handles rendering tables in PDF documents.
type TableRenderer struct {
	pdf              *gofpdf.Fpdf
	formatter        CellFormatter
	colorCache       map[string]tableRGB
	encodedTextCache map[string]string
}

type tableRGB struct{ red, green, blue int }

// NewTableRenderer creates a new table renderer.
func NewTableRenderer(pdf *gofpdf.Fpdf, formatter CellFormatter) *TableRenderer {
	return &TableRenderer{pdf: pdf, formatter: formatter, colorCache: make(map[string]tableRGB), encodedTextCache: make(map[string]string)}
}

// TableDef defines a table structure.
type TableDef struct {
	Title           string
	Width           float64
	TableLayout     string
	Padding         float64
	RowHeightMin    float64
	MarginTop       float64
	MarginBottom    float64
	MarginTopSet    bool
	MarginBottomSet bool
	Background      string
	BorderColor     string
	BorderStyle     string
	BorderWidth     float64
	Columns         []ColumnDef
	Rows            []RowDef
}

// ColumnDef defines a column.
type ColumnDef struct {
	Width    float64
	MinWidth float64
	MaxWidth float64
	Align    string
}

// RowDef defines a row.
type RowDef struct {
	Cells      []CellDef
	Height     float64
	Header     bool
	Background string
	Fill       string
	Border     bool
	Stroke     *bool
}

// CellDef defines a cell.
type CellDef struct {
	Text          string
	SubText       string
	FontFace      string
	FontStyle     string
	FontSize      float64
	FontColor     string
	Background    string
	LineHeight    float64
	Value         any
	Type          string
	Align         string
	PaddingTop    float64
	PaddingRight  float64
	PaddingBottom float64
	PaddingLeft   float64
	Bold          bool
	Small         bool
	SubFontFace   string
	SubFontColor  string
	SubFontSize   float64
	NoWrap        bool
	Colspan       int
}

const (
	defaultTableFontFace      = "Helvetica"
	defaultTableFontSize      = 10.0
	defaultTableLineHeightMul = 1.2
)

// RenderTable renders a table at the current PDF cursor position.
func (tr *TableRenderer) RenderTable(table *TableDef) error {
	if table == nil {
		return errors.New("table cannot be nil")
	}
	if len(table.Columns) == 0 {
		return errors.New("table must define at least one column")
	}

	startX := tr.pdf.GetX()
	startY := tr.pdf.GetY()
	layout := tr.resolveTableLayout(table)
	if err := validateTableSpans(table, len(layout.colWidths)); err != nil {
		return err
	}

	if table.Title != "" {
		tr.pdf.SetFont(defaultTableFontFace, "", defaultTableFontSize)
		tr.pdf.SetTextColor(0, 0, 0)
		tr.pdf.Text(startX, startY+defaultTableFontSize, table.Title)
		startY += defaultTableFontSize + 10
		tr.pdf.SetY(startY)
	}

	rowHeights, err := tr.resolvedRowHeights(table)
	if err != nil {
		return err
	}
	totalTableHeight := 0.0
	for _, rowHeight := range rowHeights {
		totalTableHeight += rowHeight
	}

	tr.drawTableBackgroundAndBorder(startX, startY, layout.tableWidth, totalTableHeight, table)

	currentY := startY
	for rowIdx, row := range table.Rows {
		rh := rowHeights[rowIdx]
		bgColor, drawStroke := tableRowDecoration(row)
		if bgColor != "" || drawStroke {
			tr.drawRowBackground(startX, currentY, layout.tableWidth, rh, bgColor, drawStroke)
		}
		for _, placement := range tableCellPlacements(&row, layout.colWidths) {
			cell := &row.Cells[placement.cellIndex]
			tr.renderCell(cell, startX+placement.offset, currentY, placement.width, rh, layout.padding)
		}
		currentY += rh
	}
	tr.pdf.SetY(currentY + 5)
	return nil
}

func tableRowDecoration(row RowDef) (string, bool) {
	background := row.Fill
	if background == "" {
		background = row.Background
	}
	stroke := row.Border
	if row.Stroke != nil {
		stroke = *row.Stroke
	}
	return background, stroke
}

// MeasureTableHeight returns the height that RenderTable would consume
// (excluding the trailing 5pt cursor gap).
func (tr *TableRenderer) MeasureTableHeight(table *TableDef) (float64, error) {
	if table == nil {
		return 0, errors.New("table cannot be nil")
	}
	if len(table.Columns) == 0 {
		return 0, errors.New("table must define at least one column")
	}
	rowHeights, err := tr.resolvedRowHeights(table)
	if err != nil {
		return 0, err
	}
	height := 0.0
	if table.Title != "" {
		height += defaultTableFontSize + 10
	}
	for _, rowHeight := range rowHeights {
		height += rowHeight
	}
	return height, nil
}

func (tr *TableRenderer) wrapTextLines(text string, width float64, noWrap bool) []string {
	normalized := tr.normalizeTableTextForCurrentFont(text)
	if normalized == "" {
		return nil
	}
	if width <= 0 {
		return []string{normalized}
	}
	segments := strings.Split(normalized, "\n")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		out = append(out, tr.wrapSegmentLines(seg, width, noWrap)...)
	}
	return out
}

func (tr *TableRenderer) wrapSegmentLines(seg string, width float64, noWrap bool) []string {
	if seg == "" || noWrap {
		return []string{seg}
	}
	if tr.pdf.CurrentFontIsUTF8() {
		wrapped := tr.pdf.SplitText(seg, width)
		if len(wrapped) == 0 {
			return []string{""}
		}
		return wrapped
	}
	wrapped := tr.pdf.SplitLines([]byte(seg), width)
	if len(wrapped) == 0 {
		return []string{""}
	}
	lines := make([]string, 0, len(wrapped))
	for _, line := range wrapped {
		lines = append(lines, string(line))
	}
	return lines
}

func (tr *TableRenderer) normalizeTableTextForCurrentFont(text string) string {
	if text == "" {
		return ""
	}
	if tr.pdf.CurrentFontIsUTF8() {
		return text
	}
	if encoded, ok := tr.encodedTextCache[text]; ok {
		return encoded
	}
	encoded := encodePDFTextLatin1(text)
	tr.encodedTextCache[text] = encoded
	return encoded
}

func (tr *TableRenderer) renderCell(cell *CellDef, x, y, width, height, padding float64) {
	if cell == nil {
		return
	}
	if strings.TrimSpace(cell.Background) != "" {
		r, g, b := tr.tableColor(cell.Background)
		tr.pdf.SetFillColor(r, g, b)
		tr.pdf.Rect(x, y, width, height, "F")
	}

	fontSize, lineHeightMul := tr.applyCellStyle(cell)

	align := resolvedCellTextAlign(cell)
	text := cell.Text
	if cell.Value != nil {
		text = tr.formatCellValue(cell)
	}
	topP, rightP, _, leftP := tr.resolvedCellPadding(cell, padding)
	contentWidth := math.Max(width-leftP-rightP, 1)
	baseline := y + topP + fontSize
	baseline = tr.renderCellTextLines(text, align, cell.NoWrap, x, width, leftP, rightP, contentWidth, baseline, fontSize*lineHeightMul)
	if cell.SubText != "" {
		tr.renderCellSubText(cell, align, x, width, leftP, rightP, contentWidth, baseline, fontSize)
	}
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
		size = math.Max(7, mainSize-3)
	}
	tr.pdf.SetFont(normalizeTableFontFace(face), "", size)
	if len(color) >= 4 && color[0] == '#' {
		red, green, blue := tr.tableColor(color)
		tr.pdf.SetTextColor(red, green, blue)
	}
	tr.renderCellTextLines(cell.SubText, align, cell.NoWrap, x, width, left, right, contentWidth, baseline, size*1.2)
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
	fields := strings.Fields(strings.NewReplacer(",", " ", ";", " ", "|", " ").Replace(up))
	if len(fields) == 0 {
		fields = []string{up}
	}
	var markers strings.Builder
	markerByField := map[string]string{
		"B": "B", "BOLD": "B", "700": "B", "800": "B", "900": "B",
		"I": "I", "ITALIC": "I", "OBLIQUE": "I",
		"U": "U", "UNDERLINE": "U",
	}
	var markersSb414 strings.Builder
	for _, field := range fields {
		if marker := markerByField[field]; marker != "" {
			markersSb414.WriteString(marker)
		} else if strings.Trim(field, "BIU") == "" {
			markers.WriteString(field)
		}
	}
	markers.WriteString(markersSb414.String())
	return orderedTableFontStyle(markers.String())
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
		tr.pdf.SetDrawColor(153, 153, 153)
		tr.pdf.SetLineWidth(0.5)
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

func (tr *TableRenderer) drawTableBackgroundAndBorder(x, y, width, height float64, table *TableDef) {
	if table == nil || width <= 0 || height <= 0 {
		return
	}
	hasFill := strings.TrimSpace(table.Background) != ""
	hasBorder := strings.TrimSpace(table.BorderStyle) != "" &&
		strings.ToLower(strings.TrimSpace(table.BorderStyle)) != "none"
	if !hasFill && !hasBorder {
		return
	}
	style := ""
	if hasFill {
		r, g, b := tr.tableColor(table.Background)
		tr.pdf.SetFillColor(r, g, b)
		style = "F"
	}
	if hasBorder {
		tr.applyTableBorderStyle(table)
		style += "D"
	}
	tr.pdf.Rect(x, y, width, height, style)
}

func (tr *TableRenderer) applyTableBorderStyle(table *TableDef) {
	bc := table.BorderColor
	if strings.TrimSpace(bc) == "" {
		bc = "#000"
	}
	r, g, b := tr.tableColor(bc)
	tr.pdf.SetDrawColor(r, g, b)
	bw := table.BorderWidth
	if bw <= 0 {
		bw = 1
	}
	tr.pdf.SetLineWidth(bw)
}
