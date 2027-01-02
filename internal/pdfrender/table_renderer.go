package pdfrender

import (
	"context"
	"errors"
	"fmt"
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
	BorderCollapse  string
	BorderSpacing   float64
	Padding         float64
	PaddingSet      bool
	RowHeightMin    float64
	MarginTop       float64
	MarginBottom    float64
	MarginLeft      float64
	MarginRight     float64
	MarginTopSet    bool
	MarginBottomSet bool
	Background      string
	BorderColor     string
	BorderStyle     string
	BorderWidth     float64
	BorderWidthSet  bool
	Borders         boxBorders
	Columns         []ColumnDef
	Rows            []RowDef
}

// ColumnDef defines a column.
type ColumnDef struct {
	Width    float64
	WidthPct float64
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
	Text             string
	SubText          string
	FontFace         string
	FontStyle        string
	FontSize         float64
	FontColor        string
	Background       string
	BorderColor      string
	BorderStyle      string
	BorderWidth      float64
	BorderWidthSet   bool
	Borders          boxBorders
	LineHeight       float64
	LineHeightPt     float64
	TextDecoration   string
	TextTransform    string
	LetterSpacing    float64
	Value            any
	Type             string
	Align            string
	VAlign           string
	PaddingTop       float64
	PaddingRight     float64
	PaddingBottom    float64
	PaddingLeft      float64
	PaddingTopSet    bool
	PaddingRightSet  bool
	PaddingBottomSet bool
	PaddingLeftSet   bool
	Bold             bool
	Small            bool
	SubFontFace      string
	SubFontStyle     string
	SubFontColor     string
	SubFontSize      float64
	BadgeBackground  string
	BadgeRadius      float64
	BadgePaddingX    float64
	BadgePaddingY    float64
	NoWrap           bool
	Colspan          int
}

const (
	defaultTableFontFace      = "Helvetica"
	defaultTableFontSize      = 10.0
	defaultTableLineHeightMul = 1.2
)

func tableCellSpacing(table *TableDef) float64 {
	if table == nil || table.BorderCollapse == "collapse" || table.BorderSpacing <= 0 {
		return 0
	}
	return table.BorderSpacing
}

func tableRowsHeightWithSpacing(rowHeights []float64, cellSpacing float64) float64 {
	total := 0.0
	for _, rowHeight := range rowHeights {
		total += rowHeight + cellSpacing
	}
	if len(rowHeights) > 0 && cellSpacing > 0 {
		total += cellSpacing
	}
	return total
}

// RenderTable renders a table at the current PDF cursor position.
func (tr *TableRenderer) RenderTable(ctx context.Context, table *TableDef) error {
	if tr == nil || tr.pdf == nil {
		return errors.New("table renderer is not initialized")
	}
	layout, rowHeights, err := tr.resolvedTableLayoutAndHeights(table)
	if err != nil {
		return err
	}
	return tr.renderTableWithLayout(ctx, table, layout, rowHeights)
}

type tablePassTracker struct {
	hasFont             bool
	fontFace, fontStyle string
	fontSize            float64
	hasTextColor        bool
	textR, textG, textB int
	hasStroke           bool
	drawR, drawG, drawB int
	lineWidth           float64
}

func (t *tablePassTracker) setFont(pdf *gofpdf.Fpdf, face, style string, size float64) {
	if t != nil && t.hasFont && t.fontFace == face && t.fontStyle == style && t.fontSize == size {
		return
	}
	pdf.SetFont(face, style, size)
	if t != nil {
		t.hasFont = true
		t.fontFace, t.fontStyle, t.fontSize = face, style, size
	}
}

func (t *tablePassTracker) setTextColor(pdf *gofpdf.Fpdf, r, g, b int) {
	if t != nil && t.hasTextColor && t.textR == r && t.textG == g && t.textB == b {
		return
	}
	pdf.SetTextColor(r, g, b)
	if t != nil {
		t.hasTextColor = true
		t.textR, t.textG, t.textB = r, g, b
	}
}

func (t *tablePassTracker) setStroke(pdf *gofpdf.Fpdf, r, g, b int, lineW float64) {
	if t == nil {
		pdf.SetDrawColor(r, g, b)
		pdf.SetLineWidth(lineW)
		return
	}
	if !t.hasStroke || t.drawR != r || t.drawG != g || t.drawB != b {
		pdf.SetDrawColor(r, g, b)
		t.drawR, t.drawG, t.drawB = r, g, b
	}
	if !t.hasStroke || t.lineWidth != lineW {
		pdf.SetLineWidth(lineW)
		t.lineWidth = lineW
	}
	t.hasStroke = true
}

func (t *tablePassTracker) invalidateStroke() {
	if t != nil {
		t.hasStroke = false
	}
}

func (tr *TableRenderer) renderTableWithLayout(ctx context.Context, table *TableDef, layout resolvedTableLayout, rowHeights []float64) error {
	startX := tr.pdf.GetX() + table.MarginLeft
	startY := tr.pdf.GetY()
	cellSpacing := tableCellSpacing(table)
	if table.Title != "" {
		tr.pdf.SetFont(defaultTableFontFace, "", defaultTableFontSize)
		tr.pdf.SetTextColor(0, 0, 0)
		tr.pdf.Text(startX, startY+defaultTableFontSize, tr.normalizeTableTextForCurrentFont(table.Title))
		startY += defaultTableFontSize + defaultTableFontSize
		tr.pdf.SetY(startY)
	}

	totalTableHeight := tableRowsHeightWithSpacing(rowHeights, cellSpacing)
	tr.drawTableBackgroundAndBorder(startX, startY, layout.tableWidth, totalTableHeight, table)

	endY, err := tr.renderTableRows(ctx, table, layout, rowHeights, startX, startY+cellSpacing, cellSpacing)
	if err != nil {
		return err
	}
	tr.pdf.SetY(endY + tableCursorGap)
	return nil
}

func (tr *TableRenderer) renderTableRows(ctx context.Context, table *TableDef, layout resolvedTableLayout, rowHeights []float64, startX, currentY, cellSpacing float64) (float64, error) {
	var tracker tablePassTracker
	for rowIdx := range table.Rows {
		if err := checkTableContext(ctx, rowIdx); err != nil {
			return currentY, err
		}
		row := &table.Rows[rowIdx]
		rh := rowHeights[rowIdx]
		bgColor, drawStroke := tableRowDecoration(row)
		if bgColor != "" || drawStroke {
			tr.drawRowBackground(startX, currentY, layout.tableWidth, rh, bgColor, drawStroke)
			if drawStroke {
				tracker.invalidateStroke()
			}
		}
		for placement := range eachTableCellPlacement(row, layout.colWidths) {
			cell := &row.Cells[placement.cellIndex]
			cx := startX + placement.offset + cellSpacing/2
			cw := max(placement.width-cellSpacing, 1)
			tr.renderCell(cell, cx, currentY, cw, rh, layout.padding, &tracker)
		}
		currentY += rh + cellSpacing
	}
	return currentY, nil
}

func checkTableContext(ctx context.Context, rowIdx int) error {
	if ctx == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("table render canceled at row %d: %w", rowIdx, ctxErr)
	}
	return nil
}

func tableRowDecoration(row *RowDef) (string, bool) {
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
	if tr == nil || tr.pdf == nil {
		return 0, errors.New("table renderer is not initialized")
	}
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
		height += defaultTableFontSize + defaultTableFontSize
	}
	height += tableRowsHeightWithSpacing(rowHeights, tableCellSpacing(table))
	return height, nil
}

func (tr *TableRenderer) wrapSpacedTextLinesInto(text string, width, letterSpacing float64, noWrap bool, singleBuf *[1]string) []string {
	normalized := tr.normalizeTableTextForCurrentFont(text)
	if normalized == "" {
		return nil
	}
	if width <= 0 || (!strings.ContainsRune(normalized, '\n') && (noWrap || (letterSpacing == 0 && fitsSingleUnspacedLine(tr.pdf, normalized, width)))) {
		singleBuf[0] = normalized
		return singleBuf[:]
	}
	return tr.wrapSpacedNormalizedLines(normalized, width, letterSpacing, noWrap)
}

func (tr *TableRenderer) countWrappedSpacedLines(text string, width, letterSpacing float64, noWrap bool) int {
	normalized := tr.normalizeTableTextForCurrentFont(text)
	if normalized == "" {
		return 0
	}
	if width <= 0 || (!strings.ContainsRune(normalized, '\n') && (noWrap || (letterSpacing == 0 && fitsSingleUnspacedLine(tr.pdf, normalized, width)))) {
		return 1
	}
	return len(tr.wrapSpacedNormalizedLines(normalized, width, letterSpacing, noWrap))
}

func (tr *TableRenderer) wrapSpacedNormalizedLines(normalized string, width, letterSpacing float64, noWrap bool) []string {
	if width <= 0 {
		return []string{normalized}
	}
	if !strings.ContainsRune(normalized, '\n') {
		return tr.wrapSegmentLines(normalized, width, letterSpacing, noWrap)
	}
	segments := strings.Split(normalized, "\n")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		out = append(out, tr.wrapSegmentLines(seg, width, letterSpacing, noWrap)...)
	}
	return out
}

func fitsSingleUnspacedLine(pdf *gofpdf.Fpdf, seg string, width float64) bool {
	if strings.IndexByte(seg, '\r') >= 0 {
		return false
	}
	effectiveWidth := width - 2*pdf.GetCellMargin()
	return effectiveWidth > 0 && pdf.GetStringWidth(seg) < effectiveWidth
}

func (tr *TableRenderer) wrapSegmentLines(seg string, width, letterSpacing float64, noWrap bool) []string {
	if seg == "" || noWrap {
		return []string{seg}
	}
	if letterSpacing == 0 && fitsSingleUnspacedLine(tr.pdf, seg, width) {
		return []string{seg}
	}
	var lines []string
	switch {
	case letterSpacing != 0:
		lines = wrapSpacedTextSegment(tr.pdf, seg, width, letterSpacing)
	case tr.pdf.CurrentFontIsUTF8():
		lines = tr.pdf.SplitText(seg, width)
	default:
		wrapped := tr.pdf.SplitLines([]byte(seg), width)
		lines = make([]string, 0, len(wrapped))
		for _, line := range wrapped {
			lines = append(lines, string(line))
		}
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return tr.breakOverflowingLines(lines, width, letterSpacing)
}

func (tr *TableRenderer) breakOverflowingLines(lines []string, width, letterSpacing float64) []string {
	if width <= 0 {
		return lines
	}
	var result []string
	for idx, line := range lines {
		if measureSpacedLineWidth(tr.pdf, line, letterSpacing) <= width {
			if result != nil {
				result = append(result, line)
			}
			continue
		}
		if result == nil {
			result = make([]string, 0, len(lines)+1)
			result = append(result, lines[:idx]...)
		}
		result = append(result, tr.hardBreakLine(line, width, letterSpacing)...)
	}
	if result == nil {
		return lines
	}
	return result
}

func (tr *TableRenderer) hardBreakLine(line string, width, letterSpacing float64) []string {
	if !tr.pdf.CurrentFontIsUTF8() {
		if len(line) <= 1 {
			return []string{line}
		}
		out := make([]string, 0, 2)
		start := 0
		for start < len(line) {
			end := start + 1
			for end < len(line) && measureSpacedLineWidth(tr.pdf, line[start:end+1], letterSpacing) <= width {
				end++
			}
			out = append(out, line[start:end])
			start = end
		}
		return out
	}
	runes := []rune(line)
	if len(runes) <= 1 {
		return []string{line}
	}
	out := make([]string, 0, 2)
	start := 0
	for start < len(runes) {
		end := start + 1
		for end < len(runes) && measureSpacedLineWidth(tr.pdf, string(runes[start:end+1]), letterSpacing) <= width {
			end++
		}
		out = append(out, string(runes[start:end]))
		start = end
	}
	return out
}

func (tr *TableRenderer) normalizeTableTextForCurrentFont(text string) string {
	if text == "" || tr.pdf.CurrentFontIsUTF8() || isPureASCII(text) {
		return text
	}
	if encoded, ok := tr.encodedTextCache[text]; ok {
		return encoded
	}
	encoded := encodePDFTextLatin1(text)
	tr.encodedTextCache[text] = encoded
	return encoded
}
