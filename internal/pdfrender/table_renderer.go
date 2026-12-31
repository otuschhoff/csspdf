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
	ctx              context.Context
	colorCache       map[string]tableRGB
	encodedTextCache map[string]string
}

type tableRGB struct{ red, green, blue int }

// NewTableRenderer creates a new table renderer.
func NewTableRenderer(pdf *gofpdf.Fpdf, formatter CellFormatter) *TableRenderer {
	return &TableRenderer{pdf: pdf, formatter: formatter, colorCache: make(map[string]tableRGB), encodedTextCache: make(map[string]string)}
}

// SetContext attaches a cancellation context checked between rendered rows.
func (tr *TableRenderer) SetContext(ctx context.Context) {
	if tr == nil {
		return
	}
	tr.ctx = ctx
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
	Text            string
	SubText         string
	FontFace        string
	FontStyle       string
	FontSize        float64
	FontColor       string
	Background      string
	BorderColor     string
	BorderStyle     string
	BorderWidth     float64
	BorderWidthSet  bool
	Borders         boxBorders
	LineHeight      float64
	TextDecoration  string
	TextTransform   string
	LetterSpacing   float64
	Value           any
	Type            string
	Align           string
	VAlign          string
	PaddingTop      float64
	PaddingRight    float64
	PaddingBottom   float64
	PaddingLeft     float64
	Bold            bool
	Small           bool
	SubFontFace     string
	SubFontStyle    string
	SubFontColor    string
	SubFontSize     float64
	BadgeBackground string
	BadgeRadius     float64
	BadgePaddingX   float64
	BadgePaddingY   float64
	NoWrap          bool
	Colspan         int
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

	startX := tr.pdf.GetX() + table.MarginLeft
	startY := tr.pdf.GetY()
	layout := tr.resolveTableLayout(table)
	if err := validateTableSpans(table, len(layout.colWidths)); err != nil {
		return err
	}

	cellSpacing := 0.0
	if table.BorderCollapse != "collapse" && table.BorderSpacing > 0 {
		cellSpacing = table.BorderSpacing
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
		totalTableHeight += rowHeight + cellSpacing
	}
	if len(rowHeights) > 0 && cellSpacing > 0 {
		totalTableHeight += cellSpacing
	}

	tr.drawTableBackgroundAndBorder(startX, startY, layout.tableWidth, totalTableHeight, table)

	currentY := startY + cellSpacing
	for rowIdx, row := range table.Rows {
		if err := tr.checkContext(rowIdx); err != nil {
			return err
		}
		rh := rowHeights[rowIdx]
		bgColor, drawStroke := tableRowDecoration(row)
		if bgColor != "" || drawStroke {
			tr.drawRowBackground(startX, currentY, layout.tableWidth, rh, bgColor, drawStroke)
		}
		for _, placement := range tableCellPlacements(&row, layout.colWidths) {
			cell := &row.Cells[placement.cellIndex]
			cx := startX + placement.offset + cellSpacing/2
			cw := placement.width - cellSpacing
			if cw < 1 {
				cw = 1
			}
			tr.renderCell(cell, cx, currentY, cw, rh, layout.padding)
		}
		currentY += rh + cellSpacing
	}
	tr.pdf.SetY(currentY + 5)
	return nil
}

func (tr *TableRenderer) checkContext(rowIdx int) error {
	if tr.ctx == nil {
		return nil
	}
	if ctxErr := tr.ctx.Err(); ctxErr != nil {
		return fmt.Errorf("table render canceled at row %d: %w", rowIdx, ctxErr)
	}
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
	var lines []string
	if tr.pdf.CurrentFontIsUTF8() {
		lines = tr.pdf.SplitText(seg, width)
	} else {
		wrapped := tr.pdf.SplitLines([]byte(seg), width)
		lines = make([]string, 0, len(wrapped))
		for _, line := range wrapped {
			lines = append(lines, string(line))
		}
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return tr.breakOverflowingLines(lines, width)
}

func (tr *TableRenderer) breakOverflowingLines(lines []string, width float64) []string {
	if width <= 0 {
		return lines
	}
	var result []string
	for idx, line := range lines {
		if tr.pdf.GetStringWidth(line) <= width {
			if result != nil {
				result = append(result, line)
			}
			continue
		}
		if result == nil {
			result = make([]string, 0, len(lines)+1)
			result = append(result, lines[:idx]...)
		}
		result = append(result, tr.hardBreakLine(line, width)...)
	}
	if result == nil {
		return lines
	}
	return result
}

func (tr *TableRenderer) hardBreakLine(line string, width float64) []string {
	runes := []rune(line)
	if len(runes) <= 1 {
		return []string{line}
	}
	out := make([]string, 0, 2)
	start := 0
	for start < len(runes) {
		end := start + 1
		for end < len(runes) && tr.pdf.GetStringWidth(string(runes[start:end+1])) <= width {
			end++
		}
		out = append(out, string(runes[start:end]))
		start = end
	}
	return out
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
