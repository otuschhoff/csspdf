package pdfrender

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func TestSemanticPDFPreservesSectionPlacement(t *testing.T) {
	layout := newFlowTestLayout(t)
	layout.PDF.SetCompression(false)
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{textDiv(t, "FIRST")}); err != nil {
		t.Fatalf("render first section: %v", err)
	}
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{textDiv(t, "SECOND")}); err != nil {
		t.Fatalf("render second section: %v", err)
	}
	pdfBytes := outputLayoutPDF(t, layout)
	pages := validateAndExtractPDF(t, pdfBytes, 1)
	firstY := textY(t, pages[0], "FIRST")
	secondY := textY(t, pages[0], "SECOND")
	if firstY == secondY {
		t.Fatalf("sections overlap at PDF y coordinate %.2f", firstY)
	}
}

func TestSemanticPDFHonorsExplicitBreakAndSubsequentPageMargin(t *testing.T) {
	defaultPage := templateload.PageSettings{Width: 300, Height: 400, Margins: templateload.PageMargins{Top: 60, Right: 20, Bottom: 20, Left: 20}}
	firstPage := defaultPage
	firstPage.Margins.Top = 20
	layout, err := NewLayoutPDF(defaultPage, firstPage, nil, nil)
	if err != nil {
		t.Fatalf("create layout: %v", err)
	}
	layout.StartFlow()
	layout.PDF.SetCompression(false)
	first := textDiv(t, "FIRST-PAGE")
	first.SetAttribute("breakAfter", "page")
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{first, textDiv(t, "SECOND-PAGE")}); err != nil {
		t.Fatalf("render explicit break: %v", err)
	}
	pages := validateAndExtractPDF(t, outputLayoutPDF(t, layout), 2)
	firstY := textY(t, pages[0], "FIRST-PAGE")
	secondY := textY(t, pages[1], "SECOND-PAGE")
	if math.Abs((firstY-secondY)-40) > 0.01 {
		t.Fatalf("page text y difference = %.2f, want 40pt margin difference", firstY-secondY)
	}
}

func TestSemanticPDFRunningFooterPersistsAcrossPages(t *testing.T) {
	layout := newFlowTestLayout(t)
	layout.PDF.SetCompression(false)
	footer := textDiv(t, "RUNNING-FOOTER")
	footer.SetAttribute("position", "running(site-footer)")
	footer.SetAttribute("height", "20")
	var text strings.Builder
	for line := range 80 {
		fmt.Fprintf(&text, "FOOTER-LINE-%03d\n", line)
	}
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{footer, textDiv(t, text.String())}); err != nil {
		t.Fatalf("render running footer document: %v", err)
	}
	if layout.runningFooterTemplate == nil || layout.totalPages < 2 {
		t.Fatalf("running footer was not retained across pagination: pages=%d", layout.totalPages)
	}
	pages := validateAndExtractPDF(t, outputLayoutPDF(t, layout), layout.totalPages)
	for page, content := range pages {
		if !strings.Contains(content, " Do") {
			t.Fatalf("page %d does not stamp the running-footer template", page+1)
		}
	}
}

func TestSemanticPDFValidatesPaginatedTableAndText(t *testing.T) {
	layout := newFlowTestLayout(t)
	layout.PDF.SetCompression(false)
	table := paginationTestTable(t, make([]float64, 100))
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{table}); err != nil {
		t.Fatalf("render table: %v", err)
	}
	pdfBytes := outputLayoutPDF(t, layout)
	pages := validateAndExtractPDF(t, pdfBytes, layout.totalPages)
	allContent := strings.Join(pages, "\n")
	for row := range 100 {
		marker := fmt.Sprintf("ROW-%03d", row)
		if count := strings.Count(allContent, marker); count != 1 {
			t.Fatalf("marker %q occurs %d times in parsed content, want once", marker, count)
		}
	}
	for page, content := range pages {
		if !strings.Contains(content, "HEADER") {
			t.Fatalf("page %d does not contain repeated table header", page+1)
		}
	}
}

func TestSemanticPDFValidatesLongTextContinuation(t *testing.T) {
	layout := newFlowTestLayout(t)
	layout.PDF.SetCompression(false)
	var text strings.Builder
	for line := range 80 {
		if line > 0 {
			text.WriteByte('\n')
		}
		fmt.Fprintf(&text, "SEMANTIC-%03d", line)
	}
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{textDiv(t, text.String())}); err != nil {
		t.Fatalf("render long text: %v", err)
	}
	pdfBytes := outputLayoutPDF(t, layout)
	pages := validateAndExtractPDF(t, pdfBytes, layout.totalPages)
	allContent := strings.Join(pages, "\n")
	for line := range 80 {
		marker := fmt.Sprintf("SEMANTIC-%03d", line)
		if count := strings.Count(allContent, marker); count != 1 {
			t.Fatalf("marker %q occurs %d times in parsed content, want once", marker, count)
		}
	}
}

func outputLayoutPDF(t *testing.T, layout *LayoutPDF) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := layout.PDF.Output(&output); err != nil {
		t.Fatalf("output PDF: %v", err)
	}
	return output.Bytes()
}

func validateAndExtractPDF(t *testing.T, pdfBytes []byte, wantPages int) []string {
	t.Helper()
	configuration, err := api.LoadConfiguration(api.ConfigurationOptions{Mode: api.ConfigurationModeStateless})
	if err != nil {
		t.Fatalf("pdfcpu LoadConfiguration failed: %v", err)
	}
	if err = api.Validate(t.Context(), bytes.NewReader(pdfBytes), configuration, nil); err != nil {
		t.Fatalf("pdfcpu validation failed: %v", err)
	}
	pageCount, err := api.PageCount(t.Context(), bytes.NewReader(pdfBytes), configuration)
	if err != nil {
		t.Fatalf("pdfcpu page count failed: %v", err)
	}
	if pageCount != wantPages {
		t.Fatalf("parsed page count = %d, want %d", pageCount, wantPages)
	}
	pages := make([]string, pageCount)
	err = api.ExtractContent(t.Context(), bytes.NewReader(pdfBytes), nil, func(reader io.Reader, page int) error {
		content, readErr := io.ReadAll(reader)
		if readErr != nil {
			return readErr
		}
		if page < 1 || page > len(pages) {
			return fmt.Errorf("unexpected page number %d", page)
		}
		pages[page-1] = string(content)
		return nil
	}, configuration)
	if err != nil {
		t.Fatalf("pdfcpu content extraction failed: %v", err)
	}
	return pages
}

func textY(t *testing.T, content, marker string) float64 {
	t.Helper()
	pattern := regexp.MustCompile(`(?m)[-0-9.]+\s+([-0-9.]+)\s+Td\s+\(` + regexp.QuoteMeta(marker) + `\)\s+Tj`)
	match := pattern.FindStringSubmatch(content)
	if len(match) != 2 {
		t.Fatalf("could not find text position for %q in content stream", marker)
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		t.Fatalf("parse y coordinate for %q: %v", marker, err)
	}
	return value
}

func TestInlineSpanPaddingBorderRadiusDashedAndChildIsolation(t *testing.T) {
	t.Parallel()

	cssText := `
.badge { background-color: #059669; color: #ffffff; padding: 4pt 8pt; border-radius: 4pt; border: 1pt dashed #047857; }
.outline { border: 1.5pt dotted #1d4ed8; padding: 2pt 5pt; }
`
	sheet, err := templateload.PrepareStylesheet(cssText)
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	elements, err := pdfdom.ParseHTMLDocFlowPrepared(
		`<div><span class="badge"><strong>PASS</strong></span> <span class="outline">TAG</span></div>`,
		sheet,
	)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlowPrepared failed: %v", err)
	}

	layout := newFlowTestLayout(t)
	if rErr := RenderDocTemplateFlow(t.Context(), layout, elements); rErr != nil {
		t.Fatalf("RenderDocTemplateFlow failed: %v", rErr)
	}
	var out bytes.Buffer
	if oErr := layout.PDF.Output(&out); oErr != nil {
		t.Fatalf("PDF.Output failed: %v", oErr)
	}
	pages := validateAndExtractPDF(t, out.Bytes(), 1)
	stream := pages[0]
	for _, wantOp := range []string{"(PASS)", "(TAG)", " c \n", "] 0.00 d\n", "[] 0.00 d\n"} {
		if !strings.Contains(stream, wantOp) {
			t.Fatalf("expected inline span stream to contain %q, got:\n%s", wantOp, stream)
		}
	}

	// Verify child <strong> inside .badge did NOT inherit background/border/padding,
	// and verify renderPlan honors context cancellation.
	engine := layout.newTextEngine(layout.PDF, layout.I18n)
	badgeNode := elements[0].ElementChildren()[0].(*pdfdom.PDFTextNode)
	plan, metrics, err := engine.layoutNode(badgeNode, engine.defaultStyle, pdfdom.PDFTextBox{X: 20, Y: 20, Width: 200, Fit: pdfdom.TextFitWrap})
	if err != nil {
		t.Fatalf("layoutNode(badge) failed: %v", err)
	}
	if plan.borders.Radius != 4 || !plan.borders.All.active() || plan.backgroundWidth != metrics.Width || plan.backgroundHeight != metrics.Height {
		t.Fatalf("unexpected badge plan decoration: radius=%v borders=%+v bg=%vx%v metrics=%+v", plan.borders.Radius, plan.borders, plan.backgroundWidth, plan.backgroundHeight, metrics)
	}
	if len(plan.children) != 1 || plan.children[0].backgroundColor != "" || plan.children[0].borders.anyActive() {
		t.Fatalf("child <strong> inside .badge leaked box decoration: %+v", plan.children)
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if cErr := engine.renderPlan(canceledCtx, plan); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from renderPlan, got %v", cErr)
	}
}

func TestTableCellZeroPaddingOverridesTablePaddingAndCellMarginWrapBoundary(t *testing.T) {
	t.Parallel()

	sheet, err := templateload.PrepareStylesheet(`
table { width: 100%; padding: 8pt; }
td.zero-all { padding: 0; }
td.zero-left { padding-left: 0; }
`)
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	elems, err := pdfdom.ParseHTMLDocFlowPrepared(
		`<table><tbody><tr><td class="zero-all">A</td><td class="zero-left">B</td><td>C</td></tr></tbody></table>`,
		sheet,
	)
	if err != nil || len(elems) != 1 {
		t.Fatalf("ParseHTMLDocFlowPrepared(table) = (%d, %v)", len(elems), err)
	}

	layout := newFlowTestLayout(t)
	def, tErr := layout.TableDefFromElement(elems[0].(*pdfdom.ElemTable), 400)
	if tErr != nil {
		t.Fatalf("TableDefFromElement failed: %v", tErr)
	}
	tr := layout.tableRenderer
	c0 := &def.Rows[0].Cells[0]
	c1 := &def.Rows[0].Cells[1]
	c2 := &def.Rows[0].Cells[2]

	if pTop, pRight, pBot, pLeft := tr.resolvedCellPadding(c0, def.Padding); pTop != 0 || pRight != 0 || pBot != 0 || pLeft != 0 {
		t.Fatalf("td.zero-all padding = (%v,%v,%v,%v), want (0,0,0,0)", pTop, pRight, pBot, pLeft)
	}
	if pTop, pRight, pBot, pLeft := tr.resolvedCellPadding(c1, def.Padding); pTop != 8 || pRight != 8 || pBot != 8 || pLeft != 0 {
		t.Fatalf("td.zero-left padding = (%v,%v,%v,%v), want (8,8,8,0)", pTop, pRight, pBot, pLeft)
	}
	if pTop, pRight, pBot, pLeft := tr.resolvedCellPadding(c2, def.Padding); pTop != 8 || pRight != 8 || pBot != 8 || pLeft != 8 {
		t.Fatalf("default td padding = (%v,%v,%v,%v), want (8,8,8,8)", pTop, pRight, pBot, pLeft)
	}

	// Verify single-line fast path agrees with SplitLines right around width - 2*cMargin.
	layout.PDF.SetFont("Helvetica", "", 10)
	sample := "Alpha Beta"
	rawW := layout.PDF.GetStringWidth(sample)
	cMargin := layout.PDF.GetCellMargin()
	// Just tighter than rawW + 2*cMargin: must wrap into 2 lines rather than falsely taking fast path.
	var buf1, buf2 [1]string
	tightLines := tr.wrapSpacedTextLinesInto(sample, rawW+cMargin, 0, false, &buf1)
	if len(tightLines) < 2 {
		t.Fatalf("expected %q to wrap when width < rawW + 2*cMargin, got %q", sample, tightLines)
	}
	wideLines := tr.wrapSpacedTextLinesInto(sample, rawW+2*cMargin+1, 0, false, &buf2)
	if len(wideLines) != 1 || wideLines[0] != sample {
		t.Fatalf("expected %q to stay on 1 line when width > rawW + 2*cMargin, got %q", sample, wideLines)
	}
}

func TestCSSColorFunctionsNamedColorsAndASCIIBitsetGlyphRegistry(t *testing.T) {
	t.Parallel()

	colorCases := []struct {
		raw     string
		r, g, b int
	}{
		{"#059669", 5, 150, 105},
		{"#0F8", 0, 255, 136},
		{"#059669cc", 5, 150, 105},
		{"#0f8c", 0, 255, 136},
		{"rgb(37, 99, 235)", 37, 99, 235},
		{"rgba(220, 38, 38, 0.75)", 220, 38, 38},
		{"rgb(100%, 50%, 0%)", 255, 128, 0},
		{"navy", 0, 0, 128},
		{"teal", 0, 128, 128},
		{"crimson", 220, 20, 60},
		{"rebeccapurple", 102, 51, 153},
	}
	for _, tc := range colorCases {
		gotR, gotG, gotB := hexToRGB(tc.raw)
		if gotR != tc.r || gotG != tc.g || gotB != tc.b {
			t.Fatalf("hexToRGB(%q) = (%d,%d,%d), want (%d,%d,%d)", tc.raw, gotR, gotG, gotB, tc.r, tc.g, tc.b)
		}
	}

	// Verify 128-bit ASCII bitset boundary runes (0, 63='?', 64='@', 127=DEL) + non-ASCII sorting.
	var reg FontGlyphRegistry
	reg.Record("Inter", "\x7f@?\x00€ä🚀")
	got := reg.UsedGlyphs("Inter")
	want := []rune{0, '?', '@', 0x7f, 'ä', '€', '🚀'}
	if len(got) != len(want) {
		t.Fatalf("UsedGlyphs len = %d (%v), want %v", len(got), got, want)
	}
	for idx := range want {
		if got[idx] != want[idx] {
			t.Fatalf("UsedGlyphs[%d] = %U, want %U", idx, got[idx], want[idx])
		}
	}
}

func TestTableCaptionFirstPageOnlyMultiSubTextLinesAndNestedInlineCells(t *testing.T) {
	t.Parallel()

	var rows strings.Builder
	rows.WriteString(`<tr><td><div>MainLine</div><div>SubLineOne</div><div>SubLineTwo</div></td><td><span class="pill"><strong>NESTED_BADGE</strong></span></td></tr>`)
	for i := range 35 {
		fmt.Fprintf(&rows, `<tr><td>Row-%02d</td><td>Val-%02d</td></tr>`, i, i)
	}
	sheet, err := templateload.PrepareStylesheet(`table { width: 100%; } .pill { background-color: #059669; color: #ffffff; padding: 2pt 4pt; }`)
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	htmlFrag := `<table><caption>LEDGER_CAPTION</caption><thead><tr><th>ColA</th><th>ColB</th></tr></thead><tbody>` + rows.String() + `</tbody></table>`
	elems, err := pdfdom.ParseHTMLDocFlowPrepared(htmlFrag, sheet)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlowPrepared failed: %v", err)
	}

	layout := newFlowTestLayout(t)
	if rErr := RenderDocTemplateFlow(t.Context(), layout, elems); rErr != nil {
		t.Fatalf("RenderDocTemplateFlow failed: %v", rErr)
	}
	var out bytes.Buffer
	if oErr := layout.PDF.Output(&out); oErr != nil {
		t.Fatalf("PDF.Output failed: %v", oErr)
	}
	pages := validateAndExtractPDF(t, out.Bytes(), 3)
	for _, wantP1 := range []string{"(LEDGER_CAPTION)", "(MainLine)", "(SubLineOne)", "(SubLineTwo)", "(NESTED_BADGE)"} {
		if !strings.Contains(pages[0], wantP1) {
			t.Fatalf("page 1 stream missing %q:\n%s", wantP1, pages[0])
		}
	}
	if strings.Contains(pages[1], "(LEDGER_CAPTION)") || strings.Contains(pages[2], "(LEDGER_CAPTION)") {
		t.Fatalf("table caption must appear only on page 1, but also appeared on continuation pages")
	}
}
