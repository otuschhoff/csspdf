package pdfrender

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

func TestTableHexToRGB(t *testing.T) {
	tests := []struct {
		color            string
		red, green, blue int
	}{
		{color: "#123", red: 17, green: 34, blue: 51},
		{color: "#12AbEF", red: 18, green: 171, blue: 239},
		{color: " lightgrey ", red: 211, green: 211, blue: 211},
		{color: "yellow", red: 255, green: 255, blue: 0},
		{color: "Orange", red: 255, green: 165, blue: 0},
		{color: "invalid", red: 0, green: 0, blue: 0},
		{color: "#12g", red: 0, green: 0, blue: 0},
	}
	for _, test := range tests {
		red, green, blue := tableHexToRGB(test.color)
		if red != test.red || green != test.green || blue != test.blue {
			t.Fatalf("tableHexToRGB(%q) = (%d,%d,%d), want (%d,%d,%d)", test.color, red, green, blue, test.red, test.green, test.blue)
		}
		if r, g, b := hexToRGB(test.color); r != red || g != green || b != blue {
			t.Fatalf("hexToRGB(%q) = (%d,%d,%d), want table parser result (%d,%d,%d)", test.color, r, g, b, red, green, blue)
		}
	}
}

func TestScanAttributeHelpersKeepPreviousValueOnInvalidInput(t *testing.T) {
	floatValue := 7.5
	scanFloatAttribute("abc", &floatValue)
	if floatValue != 7.5 {
		t.Fatalf("invalid float input changed target to %v", floatValue)
	}
	// "pt" is not a unit here: %f treats 'p' as a hex exponent marker and fails.
	scanFloatAttribute("12.25pt", &floatValue)
	if floatValue != 7.5 {
		t.Fatalf("unit-suffixed float changed target to %v", floatValue)
	}
	scanFloatAttribute(" 12.25 ", &floatValue)
	if floatValue != 12.25 {
		t.Fatalf("leading float not parsed, got %v", floatValue)
	}

	intValue := 1
	scanIntAttribute("x", &intValue)
	if intValue != 1 {
		t.Fatalf("invalid int input changed target to %d", intValue)
	}
	scanIntAttribute("3", &intValue)
	if intValue != 3 {
		t.Fatalf("int not parsed, got %d", intValue)
	}
}

func TestTableEncodePDFTextLatin1(t *testing.T) {
	if got, want := encodePDFTextLatin1("Grüße € — 漢"), "Gr\xfc\xdfe \x80 \x97 ?"; got != want {
		t.Fatalf("encoded text = %q, want %q", got, want)
	}
}

func TestResolveTableLayout_AutoPrefersWiderDescriptionColumn(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	r := NewTableRenderer(pdf, nil)

	table := &TableDef{
		Width:       500,
		TableLayout: "auto",
		Padding:     4,
		Columns:     []ColumnDef{{}, {}, {}, {}, {}},
		Rows: []RowDef{
			{
				Cells: []CellDef{
					{Text: "Date", NoWrap: true},
					{Text: "WW", NoWrap: true},
					{Text: "Hours", NoWrap: true},
					{Text: "MD", NoWrap: true},
					{Text: "Description of Services"},
				},
			},
			{
				Cells: []CellDef{
					{Text: "2026-06-30", NoWrap: true},
					{Text: "27.2", NoWrap: true},
					{Text: "12:30", NoWrap: true},
					{Text: "1.56", NoWrap: true},
					{Text: "Long consulting entry that should receive most of the residual width to reduce line wraps."},
				},
			},
		},
	}

	layout := r.resolveTableLayout(table)
	if len(layout.colWidths) != 5 {
		t.Fatalf("expected 5 columns, got %d", len(layout.colWidths))
	}
	if layout.colWidths[4] <= layout.colWidths[0] {
		t.Fatalf("expected description column wider than date column: desc=%f date=%f", layout.colWidths[4], layout.colWidths[0])
	}
	if layout.colWidths[4] <= layout.colWidths[3] {
		t.Fatalf("expected description column wider than narrow metric columns: desc=%f days=%f", layout.colWidths[4], layout.colWidths[3])
	}
}

func TestTableCellPlacementsAdvanceAcrossColspan(t *testing.T) {
	row := RowDef{Cells: []CellDef{{Text: "wide", Colspan: 2}, {Text: "last"}}}
	placements := tableCellPlacements(&row, []float64{80, 120, 60})
	if len(placements) != 2 {
		t.Fatalf("placements = %d, want 2", len(placements))
	}
	if placements[0].column != 0 || placements[0].width != 200 || placements[0].offset != 0 {
		t.Fatalf("unexpected spanning placement: %+v", placements[0])
	}
	if placements[1].column != 2 || placements[1].width != 60 || placements[1].offset != 200 {
		t.Fatalf("unexpected following placement: %+v", placements[1])
	}
}

func TestCalculateRowHeightUsesSpannedWidth(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	renderer := NewTableRenderer(pdf, nil)
	row := RowDef{Cells: []CellDef{{Text: "one two three four five six seven eight", Colspan: 2}, {Text: "last"}}}
	widths := []float64{50, 150, 60}
	want := renderer.measureCellHeight(&row.Cells[0], 200, 4)
	if got := renderer.calculateRowHeight(&row, 0, 4, widths); got != want {
		t.Fatalf("row height = %f, want spanning-cell height %f", got, want)
	}
}

func TestResolveTableLayoutAutoKeepsSpanPlacementsConsistent(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	renderer := NewTableRenderer(pdf, nil)
	table := &TableDef{Width: 300, TableLayout: "auto", Columns: []ColumnDef{{}, {}, {}}, Rows: []RowDef{{Cells: []CellDef{{Text: "wide spanning heading", Colspan: 2}, {Text: "last"}}}}}
	layout := renderer.resolveTableLayout(table)
	placements := tableCellPlacements(&table.Rows[0], layout.colWidths)
	if len(placements) != 2 || math.Abs(placements[1].offset-placements[0].width) > 0.001 {
		t.Fatalf("inferred placements are inconsistent: %+v", placements)
	}
}

func TestMeasureTableHeightRejectsColspanBeyondColumns(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	renderer := NewTableRenderer(pdf, nil)
	_, err := renderer.MeasureTableHeight(&TableDef{Columns: []ColumnDef{{}, {}}, Rows: []RowDef{{Cells: []CellDef{{Colspan: 3}}}}})
	if err == nil || !strings.Contains(err.Error(), "colspan 3") {
		t.Fatalf("expected contextual colspan error, got %v", err)
	}
}

func TestResolveTableLayout_AutoHonorsNoWrapMinimums(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	r := NewTableRenderer(pdf, nil)

	table := &TableDef{
		Width:       220,
		TableLayout: "auto",
		Padding:     4,
		Columns:     []ColumnDef{{}, {}, {}},
		Rows: []RowDef{
			{
				Cells: []CellDef{
					{Text: "2026-06-30", NoWrap: true},
					{Text: "12:30", NoWrap: true},
					{Text: "desc"},
				},
			},
		},
	}

	requiredDate := r.measureNoWrapCellRequiredWidth(&table.Rows[0].Cells[0], table.Padding)
	requiredHours := r.measureNoWrapCellRequiredWidth(&table.Rows[0].Cells[1], table.Padding)

	layout := r.resolveTableLayout(table)
	if layout.colWidths[0] < requiredDate {
		t.Fatalf("date nowrap width not honored: got=%f required=%f", layout.colWidths[0], requiredDate)
	}
	if layout.colWidths[1] < requiredHours {
		t.Fatalf("hours nowrap width not honored: got=%f required=%f", layout.colWidths[1], requiredHours)
	}
}

func TestResolveTableLayout_DoesNotExceedExplicitWidth(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	r := NewTableRenderer(pdf, nil)

	table := &TableDef{
		Width:       220,
		TableLayout: "auto",
		Padding:     4,
		Columns:     []ColumnDef{{}, {}, {}},
		Rows: []RowDef{
			{
				Cells: []CellDef{
					{Text: "2026-06-30", NoWrap: true},
					{Text: "12:30", NoWrap: true},
					{Text: "Long description that should wrap and not force table overflow into right margin."},
				},
			},
		},
	}

	layout := r.resolveTableLayout(table)
	total := 0.0
	for _, w := range layout.colWidths {
		total += w
	}

	if total > table.Width+0.001 {
		t.Fatalf("resolved columns exceed explicit width: total=%f width=%f", total, table.Width)
	}
	if layout.tableWidth > table.Width+0.001 {
		t.Fatalf("resolved table width exceeds explicit width: got=%f width=%f", layout.tableWidth, table.Width)
	}
}

func TestWrapTextLinesHardBreaksLongUnspacedTokens(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Courier", "", 7)
	r := NewTableRenderer(pdf, nil)

	token := "FILESET_RESTORE_FILE_3c144cf2-46c4-460f-94bb-4ffd89f6974c_6730d71e:::0"
	const maxWidth = 100.0
	lines := r.wrapTextLines(token, maxWidth, false)
	if len(lines) < 2 {
		t.Fatalf("expected long token to wrap into multiple lines, got %v", lines)
	}
	var rebuilt strings.Builder
	for i, line := range lines {
		if w := pdf.GetStringWidth(line); w > maxWidth+0.01 {
			t.Errorf("line %d (%q) width %.2f exceeds maxWidth %.2f", i, line, w, maxWidth)
		}
		rebuilt.WriteString(line)
	}
	if rebuilt.String() != token {
		t.Fatalf("rebuilt token = %q, want %q", rebuilt.String(), token)
	}
}

func TestHasExplicitBorderRespectsZeroWidth(t *testing.T) {
	if hasExplicitBorder("solid", 0, true) {
		t.Fatalf("expected explicit border-width: 0 with border-style: solid to suppress border")
	}
	if hasExplicitBorder("none", 1, true) {
		t.Fatalf("expected border-style: none to suppress border")
	}
	if !hasExplicitBorder("solid", 0, false) {
		t.Fatalf("expected border-style: solid without explicit border-width to draw default border")
	}
	if !hasExplicitBorder("solid", 0.5, true) {
		t.Fatalf("expected border-style: solid with border-width: 0.5 to draw border")
	}
}

func TestTableDefOptionalPaddingAndUnitsAndCellBorders(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	layout := &LayoutPDF{PDF: pdf, tableRenderer: NewTableRenderer(pdf, nil)}

	// 1. Omitted padding and rowHeightMin use defaults; td border is parsed.
	table := pdfdom.NewElemTable()
	table.SetAttribute("width", "100%")
	tr := pdfdom.NewElemTr()
	td := pdfdom.NewElemTd()
	td.SetAttribute("border", "0.5pt solid #CBD5E1")
	mustAddNode(t, tr, td)
	mustAddNode(t, table, tr)

	def, err := layout.TableDefFromElement(table, 500)
	if err != nil {
		t.Fatalf("TableDefFromElement with default padding failed: %v", err)
	}
	if def.PaddingSet {
		t.Fatalf("expected PaddingSet=false when padding omitted")
	}
	cell := def.Rows[0].Cells[0]
	if cell.BorderStyle != "solid" || cell.BorderWidth != 0.5 || cell.BorderColor != "#cbd5e1" {
		t.Fatalf("unexpected cell border: style=%q width=%v color=%q", cell.BorderStyle, cell.BorderWidth, cell.BorderColor)
	}

	// 2. Explicit pt units on padding and zero padding are respected.
	table.SetAttribute("padding", "6pt")
	table.SetAttribute("rowHeightMin", "14pt")
	def, err = layout.TableDefFromElement(table, 500)
	if err != nil {
		t.Fatalf("TableDefFromElement with pt units failed: %v", err)
	}
	if !def.PaddingSet || def.Padding != 6 || def.RowHeightMin != 14 {
		t.Fatalf("unexpected parsed table padding/rowHeightMin: %+v", def)
	}

	table.SetAttribute("padding", "0pt")
	def, err = layout.TableDefFromElement(table, 500)
	if err != nil {
		t.Fatalf("TableDefFromElement with 0pt padding failed: %v", err)
	}
	resolved := layout.tableRenderer.resolveTableLayout(def)
	if resolved.padding != 0 {
		t.Fatalf("expected explicit 0pt padding to resolve to 0, got %v", resolved.padding)
	}

	// 3. Invalid padding still returns an error.
	table.SetAttribute("padding", "wide")
	if _, err := layout.TableDefFromElement(table, 500); err == nil {
		t.Fatalf("expected invalid padding attribute to fail")
	}
}

func TestMixedPercentageAndFixedColumnWidths(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	r := NewTableRenderer(pdf, nil)
	table := &TableDef{
		Width: 500,
		Columns: []ColumnDef{
			{WidthPct: 20}, // 100pt
			{Width: 150},   // 150pt
			{},             // flexible -> remaining 250pt
		},
		Rows: []RowDef{{Cells: []CellDef{{Text: "A"}, {Text: "B"}, {Text: "C"}}}},
	}
	layout := r.resolveTableLayout(table)
	want := []float64{100, 150, 250}
	for i, w := range want {
		if math.Abs(layout.colWidths[i]-w) > 0.01 {
			t.Fatalf("col[%d] width = %.2f, want %.2f (all=%v)", i, layout.colWidths[i], w, layout.colWidths)
		}
	}
}

func TestTableRowZebraPerSideBordersRadiusAndVAlign(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	layout := &LayoutPDF{PDF: pdf, tableRenderer: NewTableRenderer(pdf, nil)}

	table := pdfdom.NewElemTable()
	table.SetAttribute("width", "100%")
	table.SetAttribute("borderRadius", "4pt")
	tr := pdfdom.NewElemTr()
	tr.SetAttribute("backgroundColor", "#F8FAFC")
	td := pdfdom.NewElemTd()
	td.SetAttribute("width", "40%")
	td.SetAttribute("verticalAlign", "middle")
	td.SetAttribute("borderBottom", "0.5pt solid #CBD5E1")
	td.SetAttribute("borderLeft", "3pt solid #059669")
	mustAddNode(t, tr, td)
	mustAddNode(t, table, tr)

	def, err := layout.TableDefFromElement(table, 500)
	if err != nil {
		t.Fatalf("TableDefFromElement failed: %v", err)
	}
	if def.Borders.Radius != 4 {
		t.Fatalf("table borderRadius = %v, want 4", def.Borders.Radius)
	}
	if def.Columns[0].WidthPct != 40 {
		t.Fatalf("col[0].WidthPct = %v, want 40", def.Columns[0].WidthPct)
	}
	if def.Rows[0].Fill != "#F8FAFC" {
		t.Fatalf("row fill = %q, want #F8FAFC", def.Rows[0].Fill)
	}
	cell := def.Rows[0].Cells[0]
	if cell.VAlign != "middle" {
		t.Fatalf("cell.VAlign = %q, want middle", cell.VAlign)
	}
	if !cell.Borders.Bottom.active() || !cell.Borders.Left.active() || cell.Borders.Top.active() {
		t.Fatalf("unexpected per-side cell borders: %+v", cell.Borders)
	}
	if err := layout.tableRenderer.RenderTable(context.Background(), def); err != nil {
		t.Fatalf("RenderTable failed: %v", err)
	}
}

func TestTableWidthsColWidthsAndCellFontSizeHonorCSSUnitsAndRejectNonFinite(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	layout := &LayoutPDF{PDF: pdf, tableRenderer: NewTableRenderer(pdf, nil)}

	table := pdfdom.NewElemTable()
	table.SetAttribute("width", "360pt")
	cg := pdfdom.NewElemColgroup()
	c1 := pdfdom.NewElemCol()
	c1.SetAttribute("width", "120pt")
	c2 := pdfdom.NewElemCol()
	c2.SetAttribute("width", "50%")
	mustAddNode(t, cg, c1)
	mustAddNode(t, cg, c2)
	mustAddNode(t, table, cg)

	tr := pdfdom.NewElemTr()
	td1 := pdfdom.NewElemTd()
	td1.SetAttribute("font-size", "8pt")
	mustAddNode(t, td1, &pdfdom.PDFTextNode{Text: "Alpha"})
	td2 := pdfdom.NewElemTd()
	td2.SetAttribute("font-size", "NaN")
	mustAddNode(t, td2, &pdfdom.PDFTextNode{Text: "Beta"})
	mustAddNode(t, tr, td1)
	mustAddNode(t, tr, td2)
	mustAddNode(t, table, tr)

	def, err := layout.TableDefFromElement(table, 500)
	if err != nil {
		t.Fatalf("TableDefFromElement with pt units failed: %v", err)
	}
	if def.Width != 360 || def.Columns[0].Width != 120 || def.Columns[1].WidthPct != 50 {
		t.Fatalf("unexpected table/col dimensions: width=%v cols=%+v", def.Width, def.Columns)
	}
	if def.Rows[0].Cells[0].FontSize != 8 {
		t.Fatalf("cell[0].FontSize = %v, want 8 (from font-size: 8pt)", def.Rows[0].Cells[0].FontSize)
	}
	if def.Rows[0].Cells[1].FontSize != 0 {
		t.Fatalf("cell[1].FontSize for NaN = %v, want 0 (fallback)", def.Rows[0].Cells[1].FontSize)
	}

	// Non-finite percentage or length widths must be rejected.
	for _, badW := range []string{"Inf%", "NaN%", "-10%", "NaN", "Inf"} {
		badTable := pdfdom.NewElemTable()
		badTable.SetAttribute("width", badW)
		if _, wErr := layout.TableDefFromElement(badTable, 500); wErr == nil {
			t.Errorf("expected TableDefFromElement to reject table width=%q", badW)
		}
	}
	for _, badCol := range []string{"Inf%", "NaN%", "-5pt", "NaN"} {
		badTable := pdfdom.NewElemTable()
		badTable.SetAttribute("width", "300pt")
		badCG := pdfdom.NewElemColgroup()
		badC := pdfdom.NewElemCol()
		badC.SetAttribute("width", badCol)
		mustAddNode(t, badCG, badC)
		mustAddNode(t, badTable, badCG)
		if _, cErr := layout.TableDefFromElement(badTable, 500); cErr == nil {
			t.Errorf("expected TableDefFromElement to reject col width=%q", badCol)
		}
	}
	div := pdfdom.NewElemDiv()
	div.SetAttribute("width", "Inf%")
	if _, ok := resolveElementWidth(div, 500); ok {
		t.Error("expected resolveElementWidth to reject Inf%")
	}
}
