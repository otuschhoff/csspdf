package pdfrender

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func TestTextTransformCapitalizeTitlecaseAndCaseModes(t *testing.T) {
	if got := applyTextTransform("hello world", "uppercase"); got != "HELLO WORLD" {
		t.Fatalf("uppercase = %q", got)
	}
	if got := applyTextTransform("HELLO WORLD", "lowercase"); got != "hello world" {
		t.Fatalf("lowercase = %q", got)
	}
	if got := applyTextTransform("hello-world 3d test", "capitalize"); got != "Hello-World 3d Test" {
		t.Fatalf("capitalize = %q", got)
	}
	if got := applyTextTransform("Keep Me", "none"); got != "Keep Me" {
		t.Fatalf("none = %q", got)
	}
}

func TestLetterSpacingLatin1SingleByteEncodingPreservesNonASCII(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 10)

	// Encode UTF-8 string into CP-1252 single-byte form just as layoutTextNode does.
	encoded := encodePDFTextLatin1("März € 100")
	baseW := pdf.GetStringWidth(encoded)
	spacedW := measureSpacedLineWidth(pdf, encoded, 1.5)
	wantW := baseW + 1.5*float64(len(encoded)-1)
	if math.Abs(spacedW-wantW) > 1e-4 {
		t.Fatalf("measureSpacedLineWidth(CP-1252) = %.4f, want %.4f", spacedW, wantW)
	}

	// Render with letter-spacing and confirm no U+FFFD replacement bytes appear.
	drawSpacedTextLine(pdf, 40, 60, encoded, 1.5)
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatalf("pdf output failed: %v", err)
	}
	if bytes.Contains(buf.Bytes(), []byte("\xef\xbf\xbd")) {
		t.Fatalf("CP-1252 text with letter-spacing was corrupted with UTF-8 replacement characters")
	}

	// Verify hardBreakLine on CP-1252 string with non-ASCII bytes does not corrupt.
	tr := NewTableRenderer(pdf, nil)
	longLatin1 := encodePDFTextLatin1(strings.Repeat("äöüß€", 10))
	broken := tr.hardBreakLine(longLatin1, 40, 0)
	if len(broken) < 2 {
		t.Fatalf("expected long CP-1252 token to break into multiple lines, got %d", len(broken))
	}
	if strings.Join(broken, "") != longLatin1 {
		t.Fatalf("hardBreakLine corrupted CP-1252 bytes")
	}
}

func TestLetterSpacingWrappingAndClippingHonorsBoxWidth(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	engine := NewPDFTextEngine(pdf, nil)

	div := pdfdom.NewElemDiv()
	mustAddNode(t, div, &pdfdom.PDFTextNode{
		Text: "ALPHA BETA GAMMA DELTA",
		Style: &pdfdom.PDFTextStyle{
			FontFace:         "Helvetica",
			FontSize:         10,
			LetterSpacing:    3.0,
			LetterSpacingSet: true,
			TextDecoration:   "underline line-through",
		},
	})
	metrics, err := engine.RenderInBox(context.Background(), div, &PDFTextBox{X: 20, Y: 20, Width: 90, Fit: TextFitWrap})
	if err != nil {
		t.Fatalf("RenderInBox with letter-spacing failed: %v", err)
	}
	if metrics.LineCount < 2 {
		t.Fatalf("expected letter-spaced text to wrap into >=2 lines in 90pt box, got %d", metrics.LineCount)
	}

	// Clip mode must also account for letter-spacing.
	clipped, changed := engine.clipToWidth("ABCDEFGH", 40, 4.0)
	if !changed || measureSpacedLineWidth(pdf, clipped, 4.0) > 40.01 {
		t.Fatalf("clipToWidth with letter-spacing failed: clipped=%q changed=%v width=%.2f", clipped, changed, measureSpacedLineWidth(pdf, clipped, 4.0))
	}
}

func TestFlexLayoutAllJustifyAndAlignModesAndWhitespaceSkipping(t *testing.T) {
	justifies := []string{"flex-start", "center", "flex-end", "space-between", "space-around", "space-evenly"}
	aligns := []string{"flex-start", "center", "flex-end"}

	for _, justify := range justifies {
		for _, align := range aligns {
			pdf := gofpdf.New("P", "pt", "A4", "")
			pdf.AddPage()
			engine := NewPDFTextEngine(pdf, nil)

			flex := pdfdom.NewElemDiv()
			flex.SetAttribute("display", "flex")
			flex.SetAttribute("gap", "8pt")
			flex.SetAttribute("justifyContent", justify)
			flex.SetAttribute("alignItems", align)

			left := pdfdom.NewElemDiv()
			left.SetAttribute("width", "60pt")
			mustAddNode(t, left, &pdfdom.PDFTextNode{Text: "Line 1\nLine 2"})

			hidden := pdfdom.NewElemDiv()
			hidden.SetAttribute("display", "none")
			mustAddNode(t, hidden, &pdfdom.PDFTextNode{Text: "HIDDEN"})

			right := pdfdom.NewElemDiv()
			right.SetAttribute("width", "50pt")
			mustAddNode(t, right, &pdfdom.PDFTextNode{Text: "Right"})

			// Include a whitespace-only text node that HTML formatting introduces.
			mustAddNode(t, flex, &pdfdom.PDFTextNode{Text: "   \n  "})
			mustAddNode(t, flex, left)
			mustAddNode(t, flex, hidden)
			mustAddNode(t, flex, right)

			plan, metrics, err := engine.layoutNode(flex, engine.defaultStyle, PDFTextBox{X: 20, Y: 30, Width: 200, Fit: TextFitWrap})
			if err != nil {
				t.Fatalf("flex(%s, %s) layout failed: %v", justify, align, err)
			}
			if len(plan.children) != 2 {
				t.Fatalf("flex(%s, %s) expected 2 visible children (whitespace & display:none excluded), got %d", justify, align, len(plan.children))
			}
			if metrics.Width != 200 || metrics.Height <= 0 {
				t.Fatalf("flex(%s, %s) unexpected metrics: %+v", justify, align, metrics)
			}
			if plan.children[1].box.X <= plan.children[0].box.X {
				t.Fatalf("flex(%s, %s) right child did not advance horizontally: left=%.2f right=%.2f", justify, align, plan.children[0].box.X, plan.children[1].box.X)
			}
		}
	}
}

func TestMarginShorthandAutoCenteringPaddingShorthandAndMaxSize(t *testing.T) {
	div := pdfdom.NewElemDiv()
	div.SetAttribute("margin", "10pt auto 14pt auto")
	div.SetAttribute("padding", "4pt 8pt 6pt 12pt")
	div.SetAttribute("paddingTop", "0pt")
	div.SetAttribute("width", "100pt")
	div.SetAttribute("maxWidth", "80pt")

	spacing := elementSpacingFor(div, PDFTextStyle{})
	if spacing.marginTop != 10 || spacing.marginBottom != 14 || !spacing.marginLeftAuto || !spacing.marginRightAuto {
		t.Fatalf("unexpected margin shorthand parsing: %+v", spacing)
	}
	if spacing.paddingTop != 0 || spacing.paddingRight != 8 || spacing.paddingBottom != 6 || spacing.paddingLeft != 12 {
		t.Fatalf("unexpected padding shorthand / zero override: %+v", spacing)
	}

	// Verify max-width clamps width to 80pt and margin:auto centers inside 200pt container.
	box := applyHorizontalSpacing(div, spacing, PDFTextBox{X: 20, Y: 10, Width: 200})
	if math.Abs(box.Width-80) > 1e-4 || math.Abs(box.X-80) > 1e-4 {
		t.Fatalf("expected centered 80pt box at X=80, got X=%.2f Width=%.2f", box.X, box.Width)
	}

	// Verify 1-value, 2-value, and 3-value margin shorthands + flowBlockMargins parity.
	for _, tc := range []struct {
		raw       string
		top, bots float64
	}{
		{"12pt", 12, 12},
		{"6pt 10pt", 6, 6},
		{"4pt 8pt 12pt", 4, 12},
	} {
		el := pdfdom.NewElemDiv()
		el.SetAttribute("margin", tc.raw)
		top, bot := flowBlockMargins(el, nil)
		if top != tc.top || bot != tc.bots {
			t.Errorf("flowBlockMargins(margin=%q) = (%.1f, %.1f), want (%.1f, %.1f)", tc.raw, top, bot, tc.top, tc.bots)
		}
	}

	// Proportional max-width / max-height clamping.
	w, h := clampDimensionsProportional(200, 100, 100, 30)
	if math.Abs(w-60) > 1e-4 || math.Abs(h-30) > 1e-4 {
		t.Fatalf("clampDimensionsProportional(200,100,100,30) = (%.2f, %.2f), want (60, 30)", w, h)
	}
}

func TestDisplayNoneTopLevelElementsProduceZeroFlowAdvance(t *testing.T) {
	layout := newFlowTestLayout(t)
	layout.PDF.SetCompression(false)

	hiddenDiv := textDiv(t, "SHOULD-NOT-APPEAR-DIV")
	hiddenDiv.SetAttribute("display", "none")
	hiddenDiv.SetAttribute("margin", "20pt 0")

	hiddenTable := paginationTestTable(t, []float64{20})
	hiddenTable.SetAttribute("display", "none")

	visible := textDiv(t, "VISIBLE-ITEM")
	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{hiddenDiv, hiddenTable, visible}); err != nil {
		t.Fatalf("RenderDocTemplateFlow failed: %v", err)
	}
	pdfBytes := outputLayoutPDF(t, layout)
	if bytes.Contains(pdfBytes, []byte("SHOULD-NOT-APPEAR-DIV")) || bytes.Contains(pdfBytes, []byte("ROW-000")) {
		t.Fatalf("display:none top-level element leaked into PDF")
	}
	if !bytes.Contains(pdfBytes, []byte("VISIBLE-ITEM")) {
		t.Fatalf("visible element missing from PDF")
	}
}

func TestTableBorderSpacingMeasuredAndPaginatedAccurately(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	tr := NewTableRenderer(pdf, nil)

	base := &TableDef{
		Width:          200,
		Padding:        0,
		PaddingSet:     true,
		BorderCollapse: "separate",
		BorderSpacing:  6,
		Columns:        []ColumnDef{{Width: 100}, {Width: 100}},
		Rows: []RowDef{
			{Height: 20, Cells: []CellDef{{Text: "A"}, {Text: "B"}}},
			{Height: 20, Cells: []CellDef{{Text: "C"}, {Text: "D"}}},
		},
	}
	hSeparate, err := tr.MeasureTableHeight(base)
	if err != nil {
		t.Fatalf("MeasureTableHeight separate failed: %v", err)
	}
	// 2 rows * 20pt + 3 spacing gaps * 6pt = 58pt.
	if math.Abs(hSeparate-58) > 1e-4 {
		t.Fatalf("MeasureTableHeight separate = %.2f, want 58.00", hSeparate)
	}

	collapsed := *base
	collapsed.BorderCollapse = "collapse"
	hCollapse, err := tr.MeasureTableHeight(&collapsed)
	if err != nil {
		t.Fatalf("MeasureTableHeight collapse failed: %v", err)
	}
	if math.Abs(hCollapse-40) > 1e-4 {
		t.Fatalf("MeasureTableHeight collapse = %.2f, want 40.00", hCollapse)
	}

	// Render separated table and verify cursor advance matches MeasureTableHeight + tableCursorGap.
	pdf.SetXY(20, 40)
	if err := tr.RenderTable(context.Background(), base); err != nil {
		t.Fatalf("RenderTable separate failed: %v", err)
	}
	wantY := 40 + hSeparate + tableCursorGap
	if math.Abs(pdf.GetY()-wantY) > 0.01 {
		t.Fatalf("RenderTable final Y = %.2f, want %.2f", pdf.GetY(), wantY)
	}
}

func TestPageMarginBoxesFirstOverrideMultipleRunningElementsAndBorders(t *testing.T) {
	cssText := `
@page {
  size: 300pt 400pt;
  margin: 40pt 30pt 40pt 30pt;
  @top-left {
    content: "HDR";
    font-family: "Helvetica", Arial, sans-serif;
    font-size: 8pt;
    font-weight: bold;
    font-style: italic;
    color: #112233;
    border-bottom: 0.5pt solid #888888;
    padding-bottom: 2pt;
  }
  @top-center { content: "MID"; text-align: center; }
  @top-right { content: "P" counter(page) "/" counter(pages); }
  @bottom-left { content: element(run-a); }
  @bottom-right { content: element(run-b); }
}
@page :first {
  @top-left { content: none; }
}
`
	settings := templateload.PageSettings{
		Width: 300, Height: 400,
		Margins: templateload.PageMargins{Top: 40, Right: 30, Bottom: 40, Left: 30},
	}
	layout, err := NewLayoutPDF(settings, settings, nil, nil)
	if err != nil {
		t.Fatalf("NewLayoutPDF failed: %v", err)
	}
	layout.PDF.SetCompression(false)
	layout.StartFlow()
	layout.SetPageMarginBoxes(templateload.ParsePageMarginBoxes(cssText))
	if !layout.HasPageCounterMarginBoxes() {
		t.Fatal("expected HasPageCounterMarginBoxes() == true")
	}

	runA := textDiv(t, "RUN-A-TEXT")
	runA.SetAttribute("position", "running(run-a)")
	runA.SetAttribute("width", "100pt")
	runA.SetAttribute("height", "16pt")

	runB := textDiv(t, "RUN-B-TEXT")
	runB.SetAttribute("position", "running(run-b)")
	runB.SetAttribute("width", "100pt")
	runB.SetAttribute("height", "16pt")

	p1 := textDiv(t, "PAGE-ONE")
	p1.SetAttribute("breakAfter", "page")
	p2 := textDiv(t, "PAGE-TWO")

	if err := RenderDocTemplateFlow(context.Background(), layout, []pdfdom.PDFElementNode{runA, runB, p1, p2}); err != nil {
		t.Fatalf("RenderDocTemplateFlow failed: %v", err)
	}
	if err := layout.RenderFinalFlowPageNums(context.Background()); err != nil {
		t.Fatalf("RenderFinalFlowPageNums failed: %v", err)
	}

	pages := validateAndExtractPDF(t, outputLayoutPDF(t, layout), 2)
	// Page 1 must NOT contain "HDR" (suppressed by @page :first content: none).
	if strings.Contains(pages[0], "(HDR)") {
		t.Errorf("page 1 rendered suppressed @top-left content HDR")
	}
	// Page 2 MUST contain "HDR".
	if !strings.Contains(pages[1], "(HDR)") {
		t.Errorf("page 2 missing @top-left content HDR")
	}
	// Page 1 must stamp each running element template ONCE (2 Do ops, not 3!).
	if doCount := strings.Count(pages[0], " Do"); doCount != 2 {
		t.Errorf("page 1 template stamp count = %d, want 2 (no duplicate running element stamping)", doCount)
	}
	if !strings.Contains(pages[0], "(P1/2)") || !strings.Contains(pages[1], "(P2/2)") {
		t.Errorf("expected page counters P1/2 and P2/2 across pages")
	}
}

func TestDrawPerSideBorderRestoresButtLineCap(t *testing.T) {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	drawPerSideBorder(pdf, hexToRGB, 10, 10, 100, 10, borderSide{Width: 1, WidthSet: true, Style: "solid", Color: "#000"})

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatalf("pdf output failed: %v", err)
	}
	// PDF line cap codes: "2 J" = projecting square cap, "0 J" = butt cap.
	content := buf.String()
	idxProj := strings.Index(content, "2 J")
	idxButt := strings.LastIndex(content, "0 J")
	if idxProj < 0 || idxButt <= idxProj {
		t.Fatalf("expected projecting cap (2 J) followed by restored butt cap (0 J)")
	}
}

func TestNormalizeCSSFontFamilyFallbackLists(t *testing.T) {
	cases := map[string]string{
		`"Helvetica", Arial, sans-serif`: "Helvetica",
		`serif`:                          "Times",
		`ui-serif`:                       "Times",
		`monospace`:                      "Courier",
		`ui-monospace, monospace`:        "Courier",
		`system-ui, sans-serif`:          "Helvetica",
		`ui-sans-serif`:                  "Helvetica",
		`Futura-Medium, sans-serif`:      "Helvetica",
		`  "Inter", sans-serif`:          "Inter",
		``:                               "Helvetica",
	}
	for input, want := range cases {
		if got := normalizeCSSFontFamily(input); got != want {
			t.Errorf("normalizeCSSFontFamily(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNilSafetyGuardsDoNotPanic(t *testing.T) {
	var nilLayout *LayoutPDF
	if err := nilLayout.RegisterRunningElementTemplate(context.Background(), "x", nil); err == nil {
		t.Error("expected error from nil LayoutPDF.RegisterRunningElementTemplate")
	}
	if err := nilLayout.SetRunningFooterTemplateFromElement(context.Background(), "x", nil); err == nil {
		t.Error("expected error from nil LayoutPDF.SetRunningFooterTemplateFromElement")
	}
	if err := RenderDocTemplateFlow(context.Background(), nil, nil); err == nil {
		t.Error("expected error from RenderDocTemplateFlow(nil)")
	}
	if got := nilLayout.ResolvePDFTextNode(&pdfdom.PDFTextNode{I18nKey: "k", Text: "fallback"}); got != "fallback" {
		t.Errorf("ResolvePDFTextNode with nil layout = %q, want fallback", got)
	}

	var nilTR *TableRenderer
	if err := nilTR.RenderTable(context.Background(), &TableDef{}); err == nil {
		t.Error("expected error from nil TableRenderer.RenderTable")
	}
	if _, err := nilTR.MeasureTableHeight(&TableDef{}); err == nil {
		t.Error("expected error from nil TableRenderer.MeasureTableHeight")
	}

	// RenderFinalFlowPageNums honors canceled context.
	layout := newFlowTestLayout(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := layout.RenderFinalFlowPageNums(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled from RenderFinalFlowPageNums, got %v", err)
	}
}

func TestElementLengthAttributesHonorCSSUnits(t *testing.T) {
	el := pdfdom.NewElemDiv()
	el.SetAttribute("width", "340pt")
	el.SetAttribute("height", "1in")
	el.SetAttribute("x", "25.4mm")
	el.SetAttribute("y", "2.54cm")
	el.SetAttribute("zero", "0pt")
	el.SetAttribute("neg", "-5pt")
	el.SetAttribute("bad", "NaN")

	if got := floatAttributeOrDefault(el, "width", 99, true); math.Abs(got-340) > 1e-4 {
		t.Errorf("floatAttributeOrDefault(340pt) = %v, want 340", got)
	}
	if got := floatAttributeOrDefault(el, "height", 99, true); math.Abs(got-72) > 1e-4 {
		t.Errorf("floatAttributeOrDefault(1in) = %v, want 72", got)
	}
	if got := floatAttributeOrDefault(el, "zero", 99, true); got != 99 {
		t.Errorf("floatAttributeOrDefault(0pt, positiveOnly=true) = %v, want fallback 99", got)
	}
	if got := floatAttributeOrDefault(el, "zero", 99, false); got != 0 {
		t.Errorf("floatAttributeOrDefault(0pt, positiveOnly=false) = %v, want 0", got)
	}
	if got := floatAttributeOrDefault(el, "neg", 99, true); got != 99 {
		t.Errorf("floatAttributeOrDefault(-5pt, positiveOnly=true) = %v, want fallback 99", got)
	}
	if got := floatAttributeOrDefault(el, "bad", 99, false); got != 99 {
		t.Errorf("floatAttributeOrDefault(NaN) = %v, want fallback 99", got)
	}

	if got, ok := templateElementLength(el, "x", 0); !ok || math.Abs(got-72) > 1e-4 {
		t.Errorf("templateElementLength(25.4mm) = %v, %v; want 72, true", got, ok)
	}
	if got, ok := templateElementLength(el, "y", 0); !ok || math.Abs(got-72) > 1e-4 {
		t.Errorf("templateElementLength(2.54cm) = %v, %v; want 72, true", got, ok)
	}
	if got, ok := templateElementLength(el, "bad", 15); ok || got != 15 {
		t.Errorf("templateElementLength(NaN) = %v, %v; want 15, false", got, ok)
	}

	// Verify RegisterRunningElementTemplate records CSS-unit width/height accurately.
	layout := newFlowTestLayout(t)
	layout.SetPageMarginBoxes([]templateload.PageMarginBoxRule{{
		Slot:        templateload.MarginBoxBottomLeft,
		ElementName: "unit-footer",
	}})
	footer := textDiv(t, "Unit Footer")
	footer.SetAttribute("width", "180pt")
	footer.SetAttribute("height", "22pt")
	if err := layout.RegisterRunningElementTemplate(context.Background(), "unit-footer", footer); err != nil {
		t.Fatalf("RegisterRunningElementTemplate failed: %v", err)
	}
	entry := layout.runningTemplates["unit-footer"]
	if math.Abs(entry.size.Wd-180) > 1e-4 || math.Abs(entry.size.Ht-22) > 1e-4 {
		t.Fatalf("running element size = %.2fx%.2f, want 180.00x22.00", entry.size.Wd, entry.size.Ht)
	}
}

func TestBorderShorthandWidthPresenceAndDashedDottedReset(t *testing.T) {
	// Per-side shorthand omitting width must remain active with default 1pt width.
	node := pdfdom.NewElemDiv()
	node.SetAttribute("border-top", "solid #333")
	node.SetAttribute("border-bottom", "0 solid #333")
	borders := parseBoxBorders(node)
	if !borders.Top.active() || borders.Top.resolvedWidth() != 1 {
		t.Fatalf("border-top: solid #333 should be active with width 1, got %+v", borders.Top)
	}
	if borders.Bottom.active() {
		t.Fatalf("border-bottom: 0 solid #333 should be inactive, got %+v", borders.Bottom)
	}

	// Full border shorthand with explicit 0 width must suppress border.
	zeroNode := pdfdom.NewElemDiv()
	zeroNode.SetAttribute("border", "0 solid #333")
	if parseBoxBorders(zeroNode).anyActive() {
		t.Fatal("border: 0 solid #333 should be inactive")
	}

	// Dashed & dotted strokes emit dash patterns and immediately reset to solid ("[] 0 d").
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	drawBoxStroke(pdf, hexToRGB, 10, 10, 100, 40, boxBorders{
		All: borderSide{Width: 1, WidthSet: true, Style: "dashed", Color: "#000"},
	})
	drawPerSideBorder(pdf, hexToRGB, 10, 60, 110, 60, borderSide{Width: 1, WidthSet: true, Style: "dotted", Color: "#000"})
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	raw := buf.String()
	if !strings.Contains(raw, "[3.00 2.00] 0.00 d") {
		t.Fatal("expected dashed border pattern in PDF stream")
	}
	if !strings.Contains(raw, "[1.00 1.50] 0.00 d") {
		t.Fatal("expected dotted border pattern in PDF stream")
	}
	if strings.Count(raw, "[] 0.00 d") < 2 {
		t.Fatalf("expected dash pattern reset after both dashed and dotted borders, got count=%d", strings.Count(raw, "[] 0.00 d"))
	}
}

func TestAbsoluteZeroOffsetsHeadingMarginShorthandAndRunningFooterFiltering(t *testing.T) {
	// position: absolute with explicit 0 offsets must place at page origin/edge, not flow cursor.
	absNode := pdfdom.NewElemDiv()
	absNode.SetAttribute("position", "absolute")
	absNode.SetAttribute("top", "0")
	absNode.SetAttribute("left", "0")
	x, y, w, abs := resolveFlowPlacementWith(absNode, 55, 120, 400, 595)
	if !abs || x != 0 || y != 0 || w != 400 {
		t.Fatalf("absolute top:0 left:0 = (%v,%v,%v,%v), want (0,0,400,true)", x, y, w, abs)
	}

	rightNode := pdfdom.NewElemDiv()
	rightNode.SetAttribute("position", "absolute")
	rightNode.SetAttribute("right", "0")
	rightNode.SetAttribute("width", "100pt")
	x, y, w, abs = resolveFlowPlacementWith(rightNode, 55, 120, 400, 595)
	if !abs || x != 495 || y != 120 || w != 100 {
		t.Fatalf("absolute right:0 width:100pt = (%v,%v,%v,%v), want (495,120,100,true)", x, y, w, abs)
	}

	// h1 with margin: 0 shorthand must override default heading vertical margins.
	h1Zero := pdfdom.NewElemH1()
	h1Zero.SetAttribute("margin", "0")
	spZero := elementSpacingFor(h1Zero, PDFTextStyle{FontSize: 20})
	if spZero.marginTop != 0 || spZero.marginBottom != 0 {
		t.Fatalf("h1 margin: 0 = top:%v bottom:%v, want 0/0", spZero.marginTop, spZero.marginBottom)
	}
	h1Default := pdfdom.NewElemH1()
	spDefault := elementSpacingFor(h1Default, PDFTextStyle{FontSize: 20})
	if spDefault.marginTop <= 0 || spDefault.marginBottom <= 0 {
		t.Fatalf("h1 default margin = top:%v bottom:%v, want > 0", spDefault.marginTop, spDefault.marginBottom)
	}

	// Running footer must skip display:none children and honor canceled context.
	layout := newFlowTestLayout(t)
	footer := pdfdom.NewElemDiv()
	hidden := textDiv(t, "HIDDEN_FOOTER_TEXT")
	hidden.SetAttribute("display", "none")
	visible := textDiv(t, "VISIBLE_FOOTER_TEXT")
	if err := footer.Add(hidden); err != nil {
		t.Fatalf("add hidden child: %v", err)
	}
	if err := footer.Add(visible); err != nil {
		t.Fatalf("add visible child: %v", err)
	}
	if err := layout.SetRunningFooterTemplateFromElement(context.Background(), "filtered", footer); err != nil {
		t.Fatalf("SetRunningFooterTemplateFromElement failed: %v", err)
	}
	layout.PDF.SetCompression(false)
	var buf bytes.Buffer
	if err := layout.PDF.Output(&buf); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	if strings.Contains(buf.String(), "HIDDEN_FOOTER_TEXT") {
		t.Fatal("display:none child inside running footer was rendered")
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	layout2 := newFlowTestLayout(t)
	if err := layout2.SetRunningFooterTemplateFromElement(canceledCtx, "canceled", footer); err == nil {
		t.Fatal("expected canceled context error in SetRunningFooterTemplateFromElement")
	}
}

func TestFontGlyphRegistryZeroValueAndUTF8Runes(t *testing.T) {
	// Zero-value FontGlyphRegistry must be safe without calling NewFontGlyphRegistry.
	var reg FontGlyphRegistry
	reg.Record("Helvetica", "€ä")
	if got := string(reg.UsedGlyphs("Helvetica")); got != "ä€" {
		t.Fatalf("zero-value UsedGlyphs = %q, want %q", got, "ä€")
	}

	// Non-UTF8 font rendering must still record valid Unicode runes (not U+FFFD).
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	engine := NewPDFTextEngine(pdf, nil)
	if _, err := engine.RenderInBox(context.Background(), &PDFTextNode{Text: "März €"}, &PDFTextBox{X: 10, Y: 10, Width: 200}); err != nil {
		t.Fatalf("RenderInBox failed: %v", err)
	}
	glyphs := string(engine.GlyphRegistry().UsedGlyphs("Helvetica"))
	if strings.ContainsRune(glyphs, '\ufffd') || !strings.ContainsRune(glyphs, '€') || !strings.ContainsRune(glyphs, 'ä') {
		t.Fatalf("GlyphRegistry recorded corrupted CP-1252 runes: %q", glyphs)
	}
}

func TestPureASCIIFastPathAndBinarySearchClipToWidth(t *testing.T) {
	ascii := "Invoice #2026-0042 - Subtotal $1,250.00\tOK\nLine 2"
	allocs := testing.AllocsPerRun(100, func() {
		if got := encodePDFTextLatin1(ascii); got != ascii {
			t.Fatalf("encodePDFTextLatin1(ascii) = %q, want %q", got, ascii)
		}
	})
	if allocs != 0 {
		t.Fatalf("encodePDFTextLatin1(pure ASCII) allocs = %v, want 0", allocs)
	}
	if got := encodePDFTextLatin1("€ ä – Ω"); got != "\x80 \xe4 \x96 ?" {
		t.Fatalf("encodePDFTextLatin1(mixed CP-1252/Unicode) = %q", got)
	}

	// Pure-ASCII table text must bypass encodedTextCache map growth, while non-ASCII caches.
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 10)
	tr := NewTableRenderer(pdf, nil)
	if got := tr.normalizeTableTextForCurrentFont("Pure ASCII Cell"); got != "Pure ASCII Cell" {
		t.Fatalf("normalizeTableTextForCurrentFont(ASCII) = %q", got)
	}
	if len(tr.encodedTextCache) != 0 {
		t.Fatalf("expected encodedTextCache to stay empty for pure ASCII, got %d entries", len(tr.encodedTextCache))
	}
	if got := tr.normalizeTableTextForCurrentFont("100 €"); got != "100 \x80" || len(tr.encodedTextCache) != 1 {
		t.Fatalf("normalizeTableTextForCurrentFont(CP-1252) = %q, cache=%d", got, len(tr.encodedTextCache))
	}

	// Verify O(log N) clipToWidth matches exact linear prefix boundary for both CP-1252 and UTF-8 fonts.
	engine := NewPDFTextEngine(pdf, nil)
	longASCII := strings.Repeat("AbcdEfgh1234", 10)
	clipped, wasClipped := engine.clipToWidth(longASCII, 65, 0.5)
	if !wasClipped || clipped == "" || clipped == longASCII {
		t.Fatalf("CP-1252 clipToWidth = (%q, %v)", clipped, wasClipped)
	}
	if measureSpacedLineWidth(pdf, clipped, 0.5) > 65 {
		t.Fatal("clipped CP-1252 text still exceeds width")
	}
	if measureSpacedLineWidth(pdf, longASCII[:len(clipped)+1], 0.5) <= 65 {
		t.Fatal("CP-1252 binary search stopped too early")
	}
	if emptyClip, ok := engine.clipToWidth(longASCII, 0.5, 0); !ok || emptyClip != "" {
		t.Fatalf("tiny width CP-1252 clipToWidth = (%q, %v), want (\"\", true)", emptyClip, ok)
	}

	pdf.AddUTF8FontFromBytes("GoRegular", "", goregular.TTF)
	pdf.SetFont("GoRegular", "", 10)
	utf8Sample := "ÄÖÜß€—HelloWorldÄÖÜß€—HelloWorld"
	uClipped, uWasClipped := engine.clipToWidth(utf8Sample, 70, 0.4)
	if !uWasClipped || uClipped == "" || strings.ContainsRune(uClipped, '\ufffd') {
		t.Fatalf("UTF-8 clipToWidth = (%q, %v)", uClipped, uWasClipped)
	}
	if measureSpacedLineWidth(pdf, uClipped, 0.4) > 70 {
		t.Fatal("clipped UTF-8 text exceeds target width")
	}
	remRunes := []rune(utf8Sample[len(uClipped):])
	if len(remRunes) == 0 || measureSpacedLineWidth(pdf, uClipped+string(remRunes[0]), 0.4) <= 70 {
		t.Fatal("UTF-8 binary search stopped before maximal fitting rune boundary")
	}
	if emptyUTF8, ok := engine.clipToWidth(utf8Sample, 0.5, 0); !ok || emptyUTF8 != "" {
		t.Fatalf("tiny width UTF-8 clipToWidth = (%q, %v), want (\"\", true)", emptyUTF8, ok)
	}
}

func TestObliqueNumericWeightsTableHeaderWeightOverrideAndSVGCoreFont(t *testing.T) {
	// 1. font-style: oblique + font-weight: 600 ("IB" in DOM) must canonicalize to "BI"
	// so custom UTF-8 BoldItalic fonts registered under "BI" succeed without gofpdf error.
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	pdf.AddUTF8FontFromBytes("GoSans", "BI", goregular.TTF)
	engine := NewPDFTextEngine(pdf, nil)

	docElems, err := pdfdom.ParseHTMLDocFlow(
		`<p><span style="font-family: GoSans; font-style: oblique; font-weight: 600">Oblique SemiBold ÄÖÜ</span></p>`,
		"",
	)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow failed: %v", err)
	}
	if _, rErr := engine.RenderInBox(t.Context(), docElems[0], &PDFTextBox{X: 10, Y: 10, Width: 200}); rErr != nil {
		t.Fatalf("RenderInBox(oblique + 600 custom BI font) failed: %v", rErr)
	}
	if pdf.Err() {
		t.Fatalf("unexpected gofpdf error after oblique/600 SetFont: %v", pdf.Error())
	}

	// 2. <th> defaults to bold, but explicit font-weight: normal / 400 overrides it;
	// <td> with font-weight: 600 resolves bold.
	tableElem, err := pdfdom.ParseHTMLTableElem(
		`<table width="200"><thead><tr><th>DefaultTH</th><th style="font-weight: 400">NormalTH</th></tr></thead><tbody><tr><td style="font-weight: 600">SemiBoldTD</td></tr></tbody></table>`,
		"",
	)
	if err != nil {
		t.Fatalf("ParseHTMLTableElem failed: %v", err)
	}
	layout := newFlowTestLayout(t)
	tableDef, err := layout.TableDefFromElement(tableElem, 200)
	if err != nil {
		t.Fatalf("TableDefFromElement failed: %v", err)
	}
	if !tableDef.Rows[0].Cells[0].Bold {
		t.Fatal("expected default <th> to be bold")
	}
	if tableDef.Rows[0].Cells[1].Bold || strings.Contains(normalizeTableFontStyle(tableDef.Rows[0].Cells[1].FontStyle), "B") {
		t.Fatalf("expected <th style='font-weight: 400'> to clear bold, got %+v", tableDef.Rows[0].Cells[1])
	}
	if normalizeTableFontStyle(tableDef.Rows[1].Cells[0].FontStyle) != "B" {
		t.Fatalf("expected <td style='font-weight: 600'> to resolve 'B', got %q", tableDef.Rows[1].Cells[0].FontStyle)
	}

	// 3. @page margin-box and SVG core font-family resolution with numeric weights & oblique.
	if got := marginBoxFontStyle("600", "oblique"); got != "BI" {
		t.Fatalf("marginBoxFontStyle(600, oblique) = %q, want BI", got)
	}
	coreSVGResolver := svgFontResolver(PDFTextStyle{FontFace: "Helvetica"})
	if sel, ok := coreSVGResolver("ui-monospace, monospace", "650", "oblique"); !ok || sel.Family != "Courier" || sel.Style != "BI" {
		t.Fatalf("coreSVGResolver(ui-monospace, 650, oblique) = %+v, %v; want Courier/BI", sel, ok)
	}
	if sel, ok := coreSVGResolver("UnknownCustomFont", "400", "normal"); !ok || sel.Family != "Helvetica" || sel.Style != "" {
		t.Fatalf("coreSVGResolver(UnknownCustomFont) = %+v, %v; want Helvetica/''", sel, ok)
	}
}

func TestHeadingListPaddingIntrinsicImgAspectAndAbsoluteBottom(t *testing.T) {
	// 1. Headings (h1, h2, h3) and lists (ul, ol, li) honor padding.
	h1 := pdfdom.NewElemH1()
	h1.SetAttribute("padding", "6pt 10pt")
	spH1 := elementSpacingFor(h1, PDFTextStyle{FontSize: 20})
	if spH1.paddingTop != 6 || spH1.paddingRight != 10 || spH1.paddingBottom != 6 || spH1.paddingLeft != 10 || spH1.marginTop <= 0 {
		t.Fatalf("unexpected h1 spacing with padding: %+v", spH1)
	}
	h2 := pdfdom.NewElemH2()
	h2.SetAttribute("padding-bottom", "8pt")
	if spH2 := elementSpacingFor(h2, PDFTextStyle{FontSize: 16}); spH2.paddingBottom != 8 {
		t.Fatalf("unexpected h2 paddingBottom: %+v", spH2)
	}
	ul := pdfdom.NewElemUl()
	ul.SetAttribute("padding-left", "14pt")
	if spUL := elementSpacingFor(ul, PDFTextStyle{FontSize: 10}); spUL.paddingLeft != 14 {
		t.Fatalf("unexpected ul paddingLeft: %+v", spUL)
	}

	// 2. Intrinsic <img> aspect ratio when width and/or height is omitted.
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	engine := NewPDFTextEngine(pdf, nil)
	engine.SetImageLoader(func(name string) (ImageResource, error) {
		return ImageResource{
			Name:            "confined:" + name,
			Type:            "PNG",
			IntrinsicWidth:  40,
			IntrinsicHeight: 10,
		}, nil
	})

	imgWOnly := pdfdom.NewElemImg()
	imgWOnly.SetAttribute("src", "banner.png")
	imgWOnly.SetAttribute("width", "120pt")
	mW, err := engine.MeasureInBox(imgWOnly, &PDFTextBox{X: 0, Y: 0, Width: 400})
	if err != nil || math.Abs(mW.Width-120) > 1e-4 || math.Abs(mW.Height-30) > 1e-4 {
		t.Fatalf("width-only <img> metrics = %+v, err=%v; want 120x30", mW, err)
	}

	imgHOnly := pdfdom.NewElemImg()
	imgHOnly.SetAttribute("src", "banner.png")
	imgHOnly.SetAttribute("height", "25pt")
	mH, err := engine.MeasureInBox(imgHOnly, &PDFTextBox{X: 0, Y: 0, Width: 400})
	if err != nil || math.Abs(mH.Width-100) > 1e-4 || math.Abs(mH.Height-25) > 1e-4 {
		t.Fatalf("height-only <img> metrics = %+v, err=%v; want 100x25", mH, err)
	}

	imgAuto := pdfdom.NewElemImg()
	imgAuto.SetAttribute("src", "banner.png")
	mAuto, err := engine.MeasureInBox(imgAuto, &PDFTextBox{X: 0, Y: 0, Width: 20})
	if err != nil || math.Abs(mAuto.Width-20) > 1e-4 || math.Abs(mAuto.Height-5) > 1e-4 {
		t.Fatalf("intrinsic clamped <img> metrics = %+v, err=%v; want 20x5", mAuto, err)
	}

	// 3. CSS position: absolute; bottom: <length> anchors from page bottom when top is unset.
	bottomDiv := textDiv(t, "Bottom badge")
	bottomDiv.SetAttribute("position", "absolute")
	bottomDiv.SetAttribute("bottom", "20pt")
	bottomDiv.SetAttribute("left", "30pt")
	if gotY := resolveAbsoluteBottomY(bottomDiv, 100, 15, 800); math.Abs(gotY-765) > 1e-4 {
		t.Fatalf("resolveAbsoluteBottomY(bottom=20, h=15, pageH=800) = %v, want 765", gotY)
	}
	bottomDiv.SetAttribute("top", "12pt")
	if gotY := resolveAbsoluteBottomY(bottomDiv, 12, 15, 800); gotY != 12 {
		t.Fatalf("resolveAbsoluteBottomY with top set = %v, want 12", gotY)
	}

	flowLayout := newFlowTestLayout(t)
	absBottom := textDiv(t, "ABS_BOTTOM_BADGE")
	absBottom.SetAttribute("position", "absolute")
	absBottom.SetAttribute("bottom", "0")
	absBottom.SetAttribute("left", "40pt")
	absBottom.SetAttribute("width", "120pt")
	if fErr := RenderDocTemplateFlow(t.Context(), flowLayout, []pdfdom.PDFElementNode{absBottom}); fErr != nil {
		t.Fatalf("RenderDocTemplateFlow(position:absolute; bottom:0) failed: %v", fErr)
	}
}

func TestHeightClipIntOverflowFlexStretchAndPostTableFontRestore(t *testing.T) {
	// 1. Huge box.Height / tiny lineHeight (> math.MaxInt64) must NOT overflow int(ratio)
	// to math.MinInt64 and falsely clip lines to empty.
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 10)
	engine := NewPDFTextEngine(pdf, nil)

	lines, _, wasClipped := engine.layoutTextLines(
		"Line 1\nLine 2",
		PDFTextStyle{FontFace: "Helvetica", FontSize: 10, LineHeightPt: 0.01},
		PDFTextBox{Width: 200, Height: 1e25, Fit: TextFitWrap},
	)
	if wasClipped || len(lines) != 2 {
		t.Fatalf("huge Height/lineHeight overflowed maxLines: lines=%q wasClipped=%v", lines, wasClipped)
	}
	clippedLines, _, didClip := engine.layoutTextLines(
		"Line 1\nLine 2\nLine 3",
		PDFTextStyle{FontFace: "Helvetica", FontSize: 10, LineHeightPt: 10},
		PDFTextBox{Width: 200, Height: 15, Fit: TextFitWrap},
	)
	if !didClip || len(clippedLines) != 1 || clippedLines[0] != "Line 1" {
		t.Fatalf("expected 1 clipped line, got %q (didClip=%v)", clippedLines, didClip)
	}

	// 2. CSS Flexbox align-items defaults to stretch (equalizing card backgroundHeight
	// while respecting vertical margins and explicit height), and align-items: flex-start preserves intrinsic height.
	flexElems, err := pdfdom.ParseHTMLDocFlow(`
<div style="display: flex; gap: 10pt">
  <div style="background-color: #eeeeee; padding: 6pt">Tall line 1<br>Tall line 2</div>
  <div style="background-color: #dddddd; padding: 6pt">Short</div>
  <div style="background-color: #cccccc; padding: 6pt; height: 20pt">Fixed</div>
</div>
<div style="display: flex; align-items: flex-start; gap: 10pt">
  <div style="background-color: #eeeeee; padding: 6pt">Tall line 1<br>Tall line 2</div>
  <div style="background-color: #dddddd; padding: 6pt">Short</div>
</div>`, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow(flex) failed: %v", err)
	}
	stretchPlan, _, err := engine.layoutNode(flexElems[0], engine.defaultStyle, PDFTextBox{X: 0, Y: 0, Width: 300, Fit: TextFitWrap})
	if err != nil {
		t.Fatalf("layoutNode(stretch flex) failed: %v", err)
	}
	if math.Abs(stretchPlan.children[0].backgroundHeight-stretchPlan.children[1].backgroundHeight) > 1e-4 {
		t.Fatalf("expected default align-items:stretch to equalize card backgroundHeight: tall=%v short=%v",
			stretchPlan.children[0].backgroundHeight, stretchPlan.children[1].backgroundHeight)
	}
	if stretchPlan.children[2].backgroundHeight >= stretchPlan.children[0].backgroundHeight {
		t.Fatalf("expected explicit height child not to stretch: fixed=%v tall=%v",
			stretchPlan.children[2].backgroundHeight, stretchPlan.children[0].backgroundHeight)
	}
	startPlan, _, err := engine.layoutNode(flexElems[1], engine.defaultStyle, PDFTextBox{X: 0, Y: 0, Width: 300, Fit: TextFitWrap})
	if err != nil {
		t.Fatalf("layoutNode(flex-start) failed: %v", err)
	}
	if startPlan.children[1].backgroundHeight >= startPlan.children[0].backgroundHeight {
		t.Fatalf("expected align-items:flex-start to keep shorter card height: short=%v tall=%v",
			startPlan.children[1].backgroundHeight, startPlan.children[0].backgroundHeight)
	}

	// 3. Interleaved <p> (10pt) -> <table> (7pt bold) -> <p> (10pt) must restore 10pt regular font after table.
	interleaved, err := pdfdom.ParseHTMLDocFlow(`
<p>Before table</p>
<table width="200"><thead><tr><th style="font-size: 7pt">HDR</th></tr></thead><tbody><tr><td style="font-size: 7pt">CELL</td></tr></tbody></table>
<p>After table</p>`, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow(interleaved) failed: %v", err)
	}
	flowLayout := newFlowTestLayout(t)
	flowLayout.PDF.SetCompression(false)
	if rErr := RenderDocTemplateFlow(t.Context(), flowLayout, interleaved); rErr != nil {
		t.Fatalf("RenderDocTemplateFlow(interleaved) failed: %v", rErr)
	}
	var outBuf bytes.Buffer
	if oErr := flowLayout.PDF.Output(&outBuf); oErr != nil {
		t.Fatalf("flowLayout.PDF.Output failed: %v", oErr)
	}
	stream := outBuf.String()
	cellIdx := strings.Index(stream, "(CELL) Tj")
	afterIdx := strings.Index(stream, "(After table) Tj")
	if cellIdx < 0 || afterIdx <= cellIdx {
		t.Fatal("missing CELL or After table text in PDF stream")
	}
	between := stream[cellIdx:afterIdx]
	if !strings.Contains(between, " 10 Tf") {
		t.Fatalf("expected 10pt Tf font restore between 7pt table and 10pt paragraph, got:\n%s", between)
	}
}

func TestExtractRunningFooterElementZeroAllocMissAndSyntaxValidation(t *testing.T) {
	d1 := textDiv(t, "Body 1")
	d1.SetAttribute("position", "absolute")
	d2 := textDiv(t, "Body 2")
	elems := []pdfdom.PDFElementNode{d1, d2}

	allocs := testing.AllocsPerRun(100, func() {
		name, footer, out := ExtractRunningFooterElement(elems, "")
		if name != "" || footer != nil || len(out) != 2 {
			t.Fatalf("unexpected miss result: name=%q footer=%v len=%d", name, footer, len(out))
		}
	})
	if allocs != 0 {
		t.Fatalf("ExtractRunningFooterElement(miss) allocs = %v, want 0", allocs)
	}

	// Reject malformed running() syntax; accept whitespace-padded & uppercase identifiers.
	bad := textDiv(t, "Bad")
	bad.SetAttribute("position", "running(bad space)")
	good := textDiv(t, "Good")
	good.SetAttribute("position", "  RUNNING( Hdr_Footer-1 ) ")
	matchedName, matchedFooter, remaining := ExtractRunningFooterElement([]pdfdom.PDFElementNode{d1, bad, good, d2}, "hdr_footer-1")
	if matchedName != "hdr_footer-1" || matchedFooter != good || len(remaining) != 3 {
		t.Fatalf("ExtractRunningFooterElement(match) = (%q, %v, len=%d)", matchedName, matchedFooter, len(remaining))
	}
	if _, ok := parseRunningPositionName("running()"); ok {
		t.Fatal("parseRunningPositionName accepted empty running()")
	}
}
