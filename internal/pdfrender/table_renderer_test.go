package pdfrender

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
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
		red, green, blue := hexToRGB(test.color)
		if red != test.red || green != test.green || blue != test.blue {
			t.Fatalf("hexToRGB(%q) = (%d,%d,%d), want (%d,%d,%d)", test.color, red, green, blue, test.red, test.green, test.blue)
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
	placements := slices.Collect(eachTableCellPlacement(&row, []float64{80, 120, 60}))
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
	want := renderer.measureCellHeight(&row.Cells[0], 200, 4, nil)
	if got := renderer.calculateRowHeight(&row, 0, 4, widths, nil); got != want {
		t.Fatalf("row height = %f, want spanning-cell height %f", got, want)
	}
}

func TestResolveTableLayoutAutoKeepsSpanPlacementsConsistent(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	renderer := NewTableRenderer(pdf, nil)
	table := &TableDef{Width: 300, TableLayout: "auto", Columns: []ColumnDef{{}, {}, {}}, Rows: []RowDef{{Cells: []CellDef{{Text: "wide spanning heading", Colspan: 2}, {Text: "last"}}}}}
	layout := renderer.resolveTableLayout(table)
	placements := slices.Collect(eachTableCellPlacement(&table.Rows[0], layout.colWidths))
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

	requiredDate := r.measureNoWrapCellRequiredWidth(&table.Rows[0].Cells[0], table.Padding, nil)
	requiredHours := r.measureNoWrapCellRequiredWidth(&table.Rows[0].Cells[1], table.Padding, nil)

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
	var wrapBuf [1]string
	lines := r.wrapSpacedTextLinesInto(token, maxWidth, 0, false, &wrapBuf)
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

func TestTableCellNamedColorsSpacedWrappingAndSubTextMetrics(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	r := NewTableRenderer(pdf, nil)

	// Named CSS colors must apply to main text and subtext (not drop to black or leak).
	table := &TableDef{
		Width: 200,
		Columns: []ColumnDef{
			{Width: 100},
			{Width: 100},
		},
		Rows: []RowDef{
			{Cells: []CellDef{
				{Text: "RedMain", FontColor: "red", SubText: "BlueSub", SubFontColor: "blue", FontSize: 16},
				{Text: "WhiteMain", FontColor: "white", FontSize: 10},
			}},
		},
	}
	if err := r.RenderTable(context.Background(), table); err != nil {
		t.Fatalf("RenderTable failed: %v", err)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	raw := buf.String()
	if !strings.Contains(raw, "q 1 0 0 rg") {
		t.Fatalf("expected named color 'red' RGB operator in PDF stream:\n%s", raw)
	}
	if !strings.Contains(raw, "q 0 0 1 rg") {
		t.Fatalf("expected named color 'blue' RGB operator for subtext in PDF stream:\n%s", raw)
	}
	if !strings.Contains(raw, "q 1 g") {
		t.Fatalf("expected named color 'white' gray operator in PDF stream:\n%s", raw)
	}

	// Letter-spacing must wrap and increase measured height in narrow table cells.
	narrowNormal := &CellDef{Text: "Alpha Beta Gamma", FontSize: 10}
	narrowSpaced := &CellDef{Text: "Alpha Beta Gamma", FontSize: 10, LetterSpacing: 3.0}
	hNormal := r.measureCellHeight(narrowNormal, 75, 4, nil)
	hSpaced := r.measureCellHeight(narrowSpaced, 75, 4, nil)
	if hSpaced <= hNormal {
		t.Fatalf("expected letter-spaced cell height (%v) > unspaced height (%v)", hSpaced, hNormal)
	}
	var spacedBuf [1]string
	if lines := r.wrapSpacedTextLinesInto("ABCDEFGHIJ", 35, 3.0, false, &spacedBuf); len(lines) < 2 {
		t.Fatalf("expected hard-broken spaced word across multiple lines, got %q", lines)
	}

	// Subtext height measurement must match renderCellSubText's mainSize-3 sizing.
	subCell := &CellDef{Text: "Title", SubText: "Subtitle", FontSize: 16}
	measuredH := r.measureCellHeight(subCell, 120, 5, nil)
	// Expected: top(5) + main(16*1.2=19.2) + gap(19.2) + sub(13*1.2=15.6) + bottom(5) = 64.0
	if measuredH < 63.5 {
		t.Fatalf("measureCellHeight for 16pt main + subtext = %.2f, expected >= 63.5 (matching 13pt subtext)", measuredH)
	}
}

func TestPaginatedTableWidthChangeAndCreateTemplateGuards(t *testing.T) {
	// First page has wider margins than subsequent pages, testing width-change rebuild
	// on page 2 and cached reuse on page 3+.
	firstPage := templateload.PageSettings{Width: 300, Height: 140, Margins: templateload.PageMargins{Top: 15, Right: 40, Bottom: 15, Left: 40}}
	defaultPage := templateload.PageSettings{Width: 300, Height: 140, Margins: templateload.PageMargins{Top: 15, Right: 15, Bottom: 15, Left: 15}}
	layout, err := NewLayoutPDF(defaultPage, firstPage, nil, nil)
	if err != nil {
		t.Fatalf("NewLayoutPDF failed: %v", err)
	}
	layout.StartFlow()
	if err := layout.BeginPage(context.Background(), 1); err != nil {
		t.Fatalf("BeginPage failed: %v", err)
	}

	table := pdfdom.NewElemTable()
	table.SetAttribute("width", "100%")
	thead := pdfdom.NewElemThead()
	hRow := pdfdom.NewElemTr()
	hCell := pdfdom.NewElemTh()
	mustAddNode(t, hCell, &pdfdom.PDFTextNode{Text: "Header"})
	mustAddNode(t, hRow, hCell)
	mustAddNode(t, thead, hRow)
	mustAddNode(t, table, thead)
	tbody := pdfdom.NewElemTbody()
	for i := range 12 {
		row := pdfdom.NewElemTr()
		cell := pdfdom.NewElemTd()
		mustAddNode(t, cell, &pdfdom.PDFTextNode{Text: fmt.Sprintf("Row-%02d", i)})
		mustAddNode(t, row, cell)
		mustAddNode(t, tbody, row)
	}
	mustAddNode(t, table, tbody)

	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{table}); err != nil {
		t.Fatalf("RenderDocTemplateFlow paginated table failed: %v", err)
	}
	if layout.TotalPages() < 3 {
		t.Fatalf("expected at least 3 pages for 12-row compact table, got %d", layout.TotalPages())
	}

	// Nil LayoutPDF guards on template APIs.
	var nilLayout *LayoutPDF
	if err := nilLayout.RenderCreateTemplateElement(context.Background(), pdfdom.NewElemCreateTemplate()); err == nil {
		t.Fatal("expected error from nil LayoutPDF.RenderCreateTemplateElement")
	}
	if _, _, err := nilLayout.RenderUseTemplateElement(pdfdom.NewElemUseTemplate(), 0, 0); err == nil {
		t.Fatal("expected error from nil LayoutPDF.RenderUseTemplateElement")
	}
	if _, err := nilLayout.TemplateByName("x"); err == nil {
		t.Fatal("expected error from nil LayoutPDF.TemplateByName")
	}

	// <create-template> skips display:none children and honors canceled context.
	tplElem := pdfdom.NewElemCreateTemplate()
	tplElem.SetAttribute("name", "box-tpl")
	tplElem.SetAttribute("width", "120")
	tplElem.SetAttribute("height", "40")
	hidden := pdfdom.NewElemDiv()
	hidden.SetAttribute("display", "none")
	mustAddNode(t, hidden, &pdfdom.PDFTextNode{Text: "HIDDEN_TPL_CHILD"})
	visible := pdfdom.NewElemDiv()
	mustAddNode(t, visible, &pdfdom.PDFTextNode{Text: "VISIBLE_TPL_CHILD"})
	mustAddNode(t, tplElem, hidden)
	mustAddNode(t, tplElem, visible)

	tplLayout := newFlowTestLayout(t)
	tplLayout.PDF.SetCompression(false)
	if err := tplLayout.RenderCreateTemplateElement(context.Background(), tplElem); err != nil {
		t.Fatalf("RenderCreateTemplateElement failed: %v", err)
	}
	var out bytes.Buffer
	if err := tplLayout.PDF.Output(&out); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	if strings.Contains(out.String(), "HIDDEN_TPL_CHILD") {
		t.Fatal("display:none child inside <create-template> was rendered")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := tplLayout.RenderCreateTemplateElement(canceledCtx, tplElem); err == nil {
		t.Fatal("expected canceled context error in RenderCreateTemplateElement")
	}

	// estimateTableKeepHeight accounts for border-spacing on separate-border tables.
	sepTable := pdfdom.NewElemTable()
	sepTable.SetAttribute("width", "100%")
	sepTable.SetAttribute("border-collapse", "separate")
	sepTable.SetAttribute("border-spacing", "8pt")
	sepBody := pdfdom.NewElemTbody()
	for range 2 {
		r := pdfdom.NewElemTr()
		c := pdfdom.NewElemTd()
		mustAddNode(t, c, &pdfdom.PDFTextNode{Text: "X"})
		mustAddNode(t, r, c)
		mustAddNode(t, sepBody, r)
	}
	mustAddNode(t, sepTable, sepBody)
	plainTable := pdfdom.NewElemTable()
	plainTable.SetAttribute("width", "100%")
	mustAddNode(t, plainTable, sepBody)
	st := newDocFlowState(tplLayout, true)
	hSep := st.estimateTableKeepHeight(sepTable)
	hPlain := st.estimateTableKeepHeight(plainTable)
	if hSep <= hPlain {
		t.Fatalf("expected border-spacing keep height (%v) > plain table keep height (%v)", hSep, hPlain)
	}
}

func TestTableColspanDoSCapSpanOverflowRowHeightUnitsAndPlainErrors(t *testing.T) {
	layout := newFlowTestLayout(t)

	// Huge colspan without <colgroup> must fail fast instead of OOMing.
	dosTable := pdfdom.NewElemTable()
	dosTable.SetAttribute("width", "100%")
	dosRow := pdfdom.NewElemTr()
	dosCell := pdfdom.NewElemTd()
	dosCell.SetAttribute("colspan", "100000000")
	mustAddNode(t, dosCell, &pdfdom.PDFTextNode{Text: "x"})
	mustAddNode(t, dosRow, dosCell)
	mustAddNode(t, dosTable, dosRow)
	if _, err := layout.TableDefFromElement(dosTable, 400); err == nil || !strings.Contains(err.Error(), "exceeds maximum") {
		t.Fatalf("expected maxTableColumns error for huge colspan, got %v", err)
	}

	// Huge <colgroup> exceeding maxTableColumns must fail fast.
	wideTable := pdfdom.NewElemTable()
	wideTable.SetAttribute("width", "100%")
	wideCG := pdfdom.NewElemColgroup()
	for range maxTableColumns + 1 {
		mustAddNode(t, wideCG, pdfdom.NewElemCol())
	}
	mustAddNode(t, wideTable, wideCG)
	if _, err := layout.TableDefFromElement(wideTable, 400); err == nil || !strings.Contains(err.Error(), "exceeding maximum") {
		t.Fatalf("expected colgroup column cap error, got %v", err)
	}

	// validateTableSpans must reject math.MaxInt colspan without signed overflow bypass.
	overflowTable := &TableDef{
		Columns: []ColumnDef{{Width: 100}, {Width: 100}},
		Rows: []RowDef{{Cells: []CellDef{
			{Text: "a", Colspan: 1},
			{Text: "b", Colspan: math.MaxInt},
		}}},
	}
	if err := validateTableSpans(overflowTable, 2); err == nil {
		t.Fatal("validateTableSpans allowed math.MaxInt colspan via signed overflow")
	}

	// Non-positive table width must be rejected; <tr height> honors CSS length units and ignores invalid values.
	for _, badW := range []string{"0", "-50pt"} {
		badT := pdfdom.NewElemTable()
		badT.SetAttribute("width", badW)
		if _, err := layout.TableDefFromElement(badT, 400); err == nil {
			t.Errorf("expected rejection of table width=%q", badW)
		}
	}
	unitTable := pdfdom.NewElemTable()
	unitTable.SetAttribute("width", "200pt")
	r1 := pdfdom.NewElemTr()
	r1.SetAttribute("height", "10mm")
	c1 := pdfdom.NewElemTd()
	mustAddNode(t, c1, &pdfdom.PDFTextNode{Text: "ok"})
	mustAddNode(t, r1, c1)
	r2 := pdfdom.NewElemTr()
	r2.SetAttribute("height", "-10pt")
	c2 := pdfdom.NewElemTd()
	mustAddNode(t, c2, &pdfdom.PDFTextNode{Text: "neg"})
	mustAddNode(t, r2, c2)
	mustAddNode(t, unitTable, r1)
	mustAddNode(t, unitTable, r2)
	def, err := layout.TableDefFromElement(unitTable, 400)
	if err != nil {
		t.Fatalf("TableDefFromElement(unitTable) failed: %v", err)
	}
	if math.Abs(def.Rows[0].Height-(10*72.0/25.4)) > 1e-3 {
		t.Fatalf("row[0].Height = %v, want 10mm ≈ 28.346pt", def.Rows[0].Height)
	}
	if def.Rows[1].Height != 0 {
		t.Fatalf("row[1].Height for -10pt = %v, want 0", def.Rows[1].Height)
	}

	// Invalid <col> width error must not embed raw ANSI escape codes.
	badCol := pdfdom.NewElemCol()
	badCol.SetAttribute("width", "bogus")
	colErr := newInvalidColWidthError(badCol, 1, "bogus")
	if strings.Contains(colErr.Error(), "\x1b[") {
		t.Fatalf("invalid col width error leaked ANSI escape codes: %q", colErr.Error())
	}

	// TableRenderer with nil CellFormatter must never panic when formatting typed CellDef values.
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	nilFmtRenderer := NewTableRenderer(pdf, nil)
	typedTable := &TableDef{
		Width:   300,
		Columns: []ColumnDef{{Width: 60}, {Width: 60}, {Width: 60}, {Width: 60}, {Width: 60}},
		Rows: []RowDef{{Cells: []CellDef{
			{Type: "currency", Value: 12.5},
			{Type: "float", Value: 3.14159},
			{Type: "date", Value: "2027-01-01"},
			{Type: "workweek", Value: "2027-01-01"},
			{Type: "duration", Value: 2.5},
		}}},
	}
	if renderErr := nilFmtRenderer.RenderTable(context.Background(), typedTable); renderErr != nil {
		t.Fatalf("RenderTable with nil CellFormatter failed: %v", renderErr)
	}
}

func TestTableTitleCP1252SubTextTypographyTrackerSwitchingAndMarginBoxBg(t *testing.T) {
	// 1. TableDef.Title encodes CP-1252 (€, —, Ü), SubText honors TextTransform + LetterSpacing,
	// and tablePassTracker switches cleanly across dashed/badge/underlined/row-stroked/solid cells
	// while deduplicating redundant Tf operators on uniform rows.
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	tr := NewTableRenderer(pdf, nil)
	rowStroke := true
	tbl := &TableDef{
		Title:   "Übersicht — Positionen (€)",
		Width:   300,
		Columns: []ColumnDef{{Width: 150}, {Width: 150}},
		Rows: []RowDef{
			{
				Header: true,
				Cells:  []CellDef{{Text: "Header A", Bold: true}, {Text: "Header B", Bold: true}},
			},
			{
				Stroke: &rowStroke,
				Cells: []CellDef{
					{
						Text:            "main",
						SubText:         "sub line",
						TextTransform:   "uppercase",
						LetterSpacing:   1.0,
						TextDecoration:  "underline",
						BorderStyle:     "dashed",
						BorderWidth:     1.5,
						BorderWidthSet:  true,
						BorderColor:     "#ff0000",
						BadgeBackground: "#eeeeee",
					},
					{Text: "Plain 1", BorderStyle: "solid", BorderWidth: 0.5, BorderWidthSet: true},
				},
			},
			{Cells: []CellDef{{Text: "Plain 2", BorderStyle: "solid", BorderWidth: 0.5, BorderWidthSet: true}, {Text: "Plain 3", BorderStyle: "solid", BorderWidth: 0.5, BorderWidthSet: true}}},
			{Cells: []CellDef{{Text: "Plain 4", BorderStyle: "solid", BorderWidth: 0.5, BorderWidthSet: true}, {Text: "Plain 5", BorderStyle: "solid", BorderWidth: 0.5, BorderWidthSet: true}}},
		},
	}
	if err := tr.RenderTable(t.Context(), tbl); err != nil {
		t.Fatalf("RenderTable failed: %v", err)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	raw := buf.Bytes()
	if bytes.Contains(raw, []byte("\xe2\x82\xac")) {
		t.Fatal("TableDef.Title emitted raw UTF-8 for '€' instead of CP-1252 0x80")
	}
	if !bytes.Contains(raw, []byte("\xdcbersicht \x97 Positionen \\(\x80\\)")) {
		t.Fatal("expected CP-1252 encoded TableDef.Title in PDF stream")
	}
	// Uppercase SubText ("SUB LINE") rendered with letter-spacing emits individual glyph (S) .. (U) .. (B).
	if !bytes.Contains(raw, []byte("(S) Tj")) || !bytes.Contains(raw, []byte("(L) Tj")) {
		t.Fatal("expected uppercase letter-spaced SubText glyphs in PDF stream")
	}

	// 2. @page margin box with background-color + horizontal padding + CSS hex escape.
	mbLayout := newFlowTestLayout(t)
	mbLayout.PDF.SetCompression(false)
	mbLayout.SetPageMarginBoxes(templateload.ParsePageMarginBoxes(`
@page {
  @top-center {
    content: "\00A9  2027";
    background-color: #fef3c7;
    padding: 2pt 6pt;
    color: #111111 !important;
  }
}`))
	if err := mbLayout.RenderFinalFlowPageNums(t.Context()); err != nil {
		t.Fatalf("RenderFinalFlowPageNums failed: %v", err)
	}
	var mbBuf bytes.Buffer
	if err := mbLayout.PDF.Output(&mbBuf); err != nil {
		t.Fatalf("mbLayout.PDF.Output failed: %v", err)
	}
	if !bytes.Contains(mbBuf.Bytes(), []byte("\xa9 2027")) {
		t.Fatal("expected CP-1252 encoded '© 2027' from CSS hex escape in margin box stream")
	}
}
