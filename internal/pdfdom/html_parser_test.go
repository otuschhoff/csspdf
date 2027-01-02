package pdfdom

import (
	"fmt"
	"strings"
	"testing"
)

const numColCSS = `
table thead th.num-col,
table tbody td.num-col {
	text-align: right;
}
`

func TestParseHTMLDocFlowRejectsInvalidNumericSpanAttributes(t *testing.T) {
	for _, attribute := range []string{`font-size="large"`, `border-width="wide"`, `font-size="NaN"`, `font-size="-1"`} {
		t.Run(attribute, func(t *testing.T) {
			_, err := ParseHTMLDocFlow(`<div><span `+attribute+`>text</span></div>`, "")
			if err == nil || !strings.Contains(err.Error(), "invalid span attribute") {
				t.Fatalf("expected contextual span attribute error, got %v", err)
			}
		})
	}
}

func TestParseHTMLDocFlowAcceptsUnitLengths(t *testing.T) {
	elements, err := ParseHTMLDocFlow(`<div><span font-size="12pt" border-width="1px">text</span></div>`, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	span := elements[0].ElementChildren()[0].(*PDFTextNode)
	if span.Style == nil || span.Style.FontSize != 12 || span.Style.BorderWidth != 1 {
		t.Fatalf("unexpected parsed span style: %+v", span.Style)
	}
}

func TestParseHTMLDocFlowLegacyWarnsAndIgnoresInvalidSpanAttribute(t *testing.T) {
	var warnings []string
	elements, err := ParseHTMLDocFlowPreparedWithOptions(
		`<div><span font-size="large">text</span></div>`,
		nil,
		ParseOptions{
			AllowInvalidSpanAttributes: true,
			Warnf: func(format string, args ...any) {
				warnings = append(warnings, fmt.Sprintf(format, args...))
			},
		},
	)
	if err != nil {
		t.Fatalf("legacy parse returned error: %v", err)
	}
	if len(elements) != 1 || len(warnings) != 1 || !strings.Contains(warnings[0], `font-size="large"`) {
		t.Fatalf("unexpected legacy result: elements=%d warnings=%q", len(elements), warnings)
	}
}

func TestParseHTMLTableElem_AppliesNumColHeaderAlignment(t *testing.T) {
	table, err := ParseHTMLTableElem(
		"<table><thead><tr><th class=\"num-col\"><span>Amount</span></th></tr></thead></table>",
		numColCSS)
	if err != nil {
		t.Fatalf("ParseHTMLTableElem returned error: %v", err)
	}
	sections := table.ElementChildren()
	if len(sections) != 1 {
		t.Fatalf("expected 1 table section, got %d", len(sections))
	}
	thead, ok := sections[0].(*ElemThead)
	if !ok {
		t.Fatalf("expected thead section, got %T", sections[0])
	}
	rows := thead.ElementChildren()
	if len(rows) != 1 {
		t.Fatalf("expected 1 header row, got %d", len(rows))
	}
	row, ok := rows[0].(*ElemTr)
	if !ok {
		t.Fatalf("expected header row, got %T", rows[0])
	}
	cells := row.ElementChildren()
	if len(cells) != 1 {
		t.Fatalf("expected 1 header cell, got %d", len(cells))
	}
	cell, ok := cells[0].(*ElemTh)
	if !ok {
		t.Fatalf("expected th cell, got %T", cells[0])
	}
	if got, ok := cell.Attribute("align"); !ok || got != "right" {
		t.Fatalf("expected th align=right, got %q (present=%v)", got, ok)
	}
}

func TestParseHTMLTableElem_AppliesWhiteSpaceNoWrapToHeaderCell(t *testing.T) {
	css := `table th.nowrap-col { white-space: nowrap; }`
	table, err := ParseHTMLTableElem(
		"<table><thead><tr><th class=\"nowrap-col\"><span>Date</span></th></tr></thead></table>",
		css,
	)
	if err != nil {
		t.Fatalf("ParseHTMLTableElem returned error: %v", err)
	}
	thead := table.ElementChildren()[0].(*ElemThead)
	row := thead.ElementChildren()[0].(*ElemTr)
	cell := row.ElementChildren()[0].(*ElemTh)
	if got, ok := cell.Attribute("whiteSpace"); !ok || got != "nowrap" {
		t.Fatalf("expected th whiteSpace=nowrap, got %q (present=%v)", got, ok)
	}
}

func TestParseHTMLTableElem_AppliesNthChildNoWrapToLeadingColumns(t *testing.T) {
	css := `
#timesheet-table th:nth-child(-n+4),
#timesheet-table td:nth-child(-n+4) {
	white-space: nowrap;
}`
	html := `<table id="timesheet-table"><thead><tr><th>A</th><th>B</th><th>C</th><th>D</th><th>E</th></tr></thead></table>`
	table, err := ParseHTMLTableElem(html, css)
	if err != nil {
		t.Fatalf("ParseHTMLTableElem returned error: %v", err)
	}
	thead := table.ElementChildren()[0].(*ElemThead)
	row := thead.ElementChildren()[0].(*ElemTr)
	cells := row.ElementChildren()
	if len(cells) != 5 {
		t.Fatalf("expected 5 header cells, got %d", len(cells))
	}
	for i := range 4 {
		cell := cells[i].(*ElemTh)
		if got, ok := cell.Attribute("whiteSpace"); !ok || got != "nowrap" {
			t.Fatalf("expected cell %d whiteSpace=nowrap, got %q (present=%v)", i+1, got, ok)
		}
	}
	cell5 := cells[4].(*ElemTh)
	if _, ok := cell5.Attribute("whiteSpace"); ok {
		t.Fatalf("expected 5th header cell not to have whiteSpace override")
	}
}

func TestParseHTMLTableElem_AppliesTableLayoutAuto(t *testing.T) {
	css := `#timesheet-table { table-layout: auto; }`
	html := `<table id="timesheet-table"><thead><tr><th>A</th></tr></thead></table>`
	table, err := ParseHTMLTableElem(html, css)
	if err != nil {
		t.Fatalf("ParseHTMLTableElem returned error: %v", err)
	}
	if got, ok := table.Attribute("tableLayout"); !ok || got != "auto" {
		t.Fatalf("expected tableLayout=auto, got %q (present=%v)", got, ok)
	}
}

func TestParseHTMLDocFlow_IncludesTopLevelImage(t *testing.T) {
	h := "<div id=\"closing\">Regards</div>" +
		"<img id=\"signature\" src=\"Unterschrift.png\" width=\"100\" height=\"53\">"
	elements, err := ParseHTMLDocFlow(h, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 2 {
		t.Fatalf("expected 2 top-level elements, got %d", len(elements))
	}
	img, ok := elements[1].(*ElemImg)
	if !ok {
		t.Fatalf("expected second element to be *ElemImg, got %T", elements[1])
	}
	if got, ok := img.Attribute("src"); !ok || got != "Unterschrift.png" {
		t.Fatalf("expected src=Unterschrift.png, got %q (present=%v)", got, ok)
	}
	if got, ok := img.Attribute("width"); !ok || got != "100" {
		t.Fatalf("expected width=100, got %q (present=%v)", got, ok)
	}
	if got, ok := img.Attribute("height"); !ok || got != "53" {
		t.Fatalf("expected height=53, got %q (present=%v)", got, ok)
	}
}

func TestParseHTMLDocFlow_IncludesNestedImageInDiv(t *testing.T) {
	h := "<div>Regards<img src=\"Unterschrift.png\" width=\"100\" height=\"53\"></div>"
	elements, err := ParseHTMLDocFlow(h, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	div, ok := elements[0].(*ElemDiv)
	if !ok {
		t.Fatalf("expected first element to be *ElemDiv, got %T", elements[0])
	}
	children := div.ElementChildren()
	if len(children) != 2 {
		t.Fatalf("expected 2 nested children, got %d", len(children))
	}
	if _, ok := children[1].(*ElemImg); !ok {
		t.Fatalf("expected second child to be *ElemImg, got %T", children[1])
	}
}

func TestParseHTMLDocFlow_IncludesTopLevelUseTemplate(t *testing.T) {
	h := "<use-template name=\"Logo1\" x=\"75\" y=\"67\" width=\"56.1\" height=\"56.1\"></use-template>"
	elements, err := ParseHTMLDocFlow(h, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	useTpl, ok := elements[0].(*ElemUseTemplate)
	if !ok {
		t.Fatalf("expected first element to be *ElemUseTemplate, got %T", elements[0])
	}
	if got, ok := useTpl.Attribute("name"); !ok || got != "Logo1" {
		t.Fatalf("expected name=Logo1, got %q (present=%v)", got, ok)
	}
	if got, ok := useTpl.Attribute("x"); !ok || got != "75" {
		t.Fatalf("expected x=75, got %q (present=%v)", got, ok)
	}
	if got, ok := useTpl.Attribute("y"); !ok || got != "67" {
		t.Fatalf("expected y=67, got %q (present=%v)", got, ok)
	}
	if got, ok := useTpl.Attribute("width"); !ok || got != "56.1" {
		t.Fatalf("expected width=56.1, got %q (present=%v)", got, ok)
	}
	if got, ok := useTpl.Attribute("height"); !ok || got != "56.1" {
		t.Fatalf("expected height=56.1, got %q (present=%v)", got, ok)
	}
}

func TestParseHTMLDocFlow_IncludesTopLevelFooterAsContainer(t *testing.T) {
	h := `<footer><span>Footer Line 1</span><br><span>Footer Line 2</span></footer>`
	css := `footer { position: running(site-footer); }`
	elements, err := ParseHTMLDocFlow(h, css)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	footer, ok := elements[0].(*ElemDiv)
	if !ok {
		t.Fatalf("expected footer to map to *ElemDiv container, got %T", elements[0])
	}
	if got, ok := footer.Attribute("position"); !ok || got != "running(site-footer)" {
		t.Fatalf("expected footer position=running(site-footer), got %q (present=%v)", got, ok)
	}
	if len(footer.ElementChildren()) == 0 {
		t.Fatalf("expected footer container to keep children")
	}
}

func TestParseHTMLDocFlow_IncludesTopLevelHeading(t *testing.T) {
	const h1CSS = "h1 { font-size: 20; font-weight: normal; }"
	elements, err := ParseHTMLDocFlow("<h1>Leistungsnachweis</h1>", h1CSS)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	heading, ok := elements[0].(*ElemH1)
	if !ok {
		t.Fatalf("expected first element to be *ElemH1, got %T", elements[0])
	}
	children := heading.ElementChildren()
	if len(children) != 1 {
		t.Fatalf("expected 1 heading child, got %d", len(children))
	}
	textNode, ok := children[0].(*PDFTextNode)
	if !ok {
		t.Fatalf("expected heading child to be *PDFTextNode, got %T", children[0])
	}
	if textNode.Text != "Leistungsnachweis" {
		t.Fatalf("expected heading text Leistungsnachweis, got %q", textNode.Text)
	}
	style := heading.ElementStyle()
	if style == nil {
		t.Fatalf("expected h1 element to carry a default heading style")
	}
	if style.FontSize != 20 {
		t.Fatalf("expected default h1 font size 20, got %v", style.FontSize)
	}
	if style.FontStyle != "B" {
		t.Fatalf("expected default h1 font style B, got %q", style.FontStyle)
	}
}

func TestParseHTMLDocFlow_H1FontWeightNormalClearsDefaultBold(t *testing.T) {
	const h1CSS = "h1 { font-size: 20; font-weight: normal; }"
	elements, err := ParseHTMLDocFlow("<h1>Leistungsnachweis</h1>", h1CSS)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	heading := elements[0].(*ElemH1)
	children := heading.ElementChildren()
	if len(children) != 1 {
		t.Fatalf("expected 1 heading child, got %d", len(children))
	}
	textNode, ok := children[0].(*PDFTextNode)
	if !ok {
		t.Fatalf("expected heading child to be *PDFTextNode, got %T", children[0])
	}
	if textNode.Style == nil {
		t.Fatalf("expected heading text node to carry CSS-derived style override")
	}
	if !textNode.Style.FontStyleSet {
		t.Fatalf("expected heading text node to mark font-style as explicitly set")
	}
	if textNode.Style.FontStyle != "" {
		t.Fatalf("expected font-weight normal to clear bold style, got %q", textNode.Style.FontStyle)
	}
	if textNode.Style.FontSize != 20 {
		t.Fatalf("expected CSS h1 font size 20, got %v", textNode.Style.FontSize)
	}
}

func TestParseHTMLDocFlow_ComposesBoldAndItalicIndependently(t *testing.T) {
	for _, css := range []string{
		`span { font-style: italic; font-weight: bold; }`,
		`span { font-weight: bold; font-style: italic; }`,
	} {
		elements, err := ParseHTMLDocFlow(`<div><span>combined</span></div>`, css)
		if err != nil {
			t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
		}
		children := elements[0].ElementChildren()
		if len(children) != 1 {
			t.Fatalf("expected one styled child, got %d", len(children))
		}
		text, ok := children[0].(*PDFTextNode)
		if !ok || text.Style == nil || text.Style.FontStyle != "IB" {
			t.Fatalf("expected independent italic+bold style IB, got %#v", children[0])
		}
	}
}

func TestParseHTMLDocFlow_IncludesTopLevelParagraph(t *testing.T) {
	elements, err := ParseHTMLDocFlow("<p id=\"lead\">Hello paragraph</p>", "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	paragraph, ok := elements[0].(*ElemDiv)
	if !ok {
		t.Fatalf("expected paragraph to map to *ElemDiv, got %T", elements[0])
	}
	if got, hasID := paragraph.Attribute("id"); !hasID || got != "lead" {
		t.Fatalf("expected paragraph id=lead, got %q (present=%v)", got, hasID)
	}
	children := paragraph.ElementChildren()
	if len(children) != 1 {
		t.Fatalf("expected one paragraph child, got %d", len(children))
	}
	textNode, ok := children[0].(*PDFTextNode)
	if !ok {
		t.Fatalf("expected paragraph child to be *PDFTextNode, got %T", children[0])
	}
	if textNode.Text != "Hello paragraph" {
		t.Fatalf("expected paragraph text Hello paragraph, got %q", textNode.Text)
	}
}

func TestParseHTMLDocFlow_NestedHeadingAndParagraphInDiv(t *testing.T) {
	html := `<div id="card"><h1>Title</h1><p>Body line</p></div>`
	elements, err := ParseHTMLDocFlow(html, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	card, ok := elements[0].(*ElemDiv)
	if !ok {
		t.Fatalf("expected card to be *ElemDiv, got %T", elements[0])
	}
	children := card.ElementChildren()
	if len(children) != 2 {
		t.Fatalf("expected 2 nested children, got %d", len(children))
	}
	if _, isH1 := children[0].(*ElemH1); !isH1 {
		t.Fatalf("expected first nested child to be *ElemH1, got %T", children[0])
	}
	paragraph, ok := children[1].(*ElemDiv)
	if !ok {
		t.Fatalf("expected second nested child to be *ElemDiv paragraph, got %T", children[1])
	}
	paraChildren := paragraph.ElementChildren()
	if len(paraChildren) != 1 {
		t.Fatalf("expected one paragraph child, got %d", len(paraChildren))
	}
	paraText, ok := paraChildren[0].(*PDFTextNode)
	if !ok {
		t.Fatalf("expected paragraph child to be *PDFTextNode, got %T", paraChildren[0])
	}
	if paraText.Text != "Body line" {
		t.Fatalf("expected paragraph text Body line, got %q", paraText.Text)
	}
}

func TestParseHTMLDocFlow_NestedParagraphInheritsParentStyle(t *testing.T) {
	html := `<div id="card"><p id="body">Body line</p></div>`
	css := `#card { color: #223; background-color: #f3f3f3; border: 1px solid #c5c5c5; } #body { font-size: 11; }`

	elements, err := ParseHTMLDocFlow(html, css)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	card := elements[0].(*ElemDiv)
	paragraph := card.ElementChildren()[0].(*ElemDiv)
	paragraphStyle := paragraph.ElementStyle()
	if paragraphStyle != nil {
		if paragraphStyle.BorderStyle != "" || paragraphStyle.BorderWidth != 0 || paragraphStyle.BorderColor != "" {
			t.Fatalf("expected paragraph to not inherit border decoration, got style=%+v", paragraphStyle)
		}
		if paragraphStyle.BackgroundColor != "" {
			t.Fatalf("expected paragraph to not inherit background decoration, got style=%+v", paragraphStyle)
		}
	}
	textNode, ok := paragraph.ElementChildren()[0].(*PDFTextNode)
	if !ok {
		t.Fatalf("expected paragraph child to be *PDFTextNode, got %T", paragraph.ElementChildren()[0])
	}
	if textNode.Style == nil {
		t.Fatalf("expected inherited/merged paragraph text style to be set")
	}
	if textNode.Style.FontColor != "#223" {
		t.Fatalf("expected inherited font color #223, got %q", textNode.Style.FontColor)
	}
	if textNode.Style.FontSize != 11 {
		t.Fatalf("expected paragraph font size 11, got %v", textNode.Style.FontSize)
	}
	if textNode.Style.BorderStyle != "" || textNode.Style.BorderWidth != 0 || textNode.Style.BorderColor != "" {
		t.Fatalf("expected text node to not inherit border decoration, got style=%+v", textNode.Style)
	}
	if textNode.Style.BackgroundColor != "" {
		t.Fatalf("expected text node to not inherit background decoration, got style=%+v", textNode.Style)
	}
}

func TestParseHTMLDocFlow_NestedHeadingInheritsParentColor(t *testing.T) {
	html := `<div id="card"><h2>Section Title</h2></div>`
	css := `#card { color: #0f766e; }`

	elements, err := ParseHTMLDocFlow(html, css)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	card := elements[0].(*ElemDiv)
	heading, ok := card.ElementChildren()[0].(*ElemH2)
	if !ok {
		t.Fatalf("expected nested heading to be *ElemH2, got %T", card.ElementChildren()[0])
	}
	textNode, ok := heading.ElementChildren()[0].(*PDFTextNode)
	if !ok {
		t.Fatalf("expected heading child to be *PDFTextNode, got %T", heading.ElementChildren()[0])
	}
	if textNode.Style == nil {
		t.Fatalf("expected heading text style to be set")
	}
	if textNode.Style.FontColor != "#0f766e" {
		t.Fatalf("expected inherited heading color #0f766e, got %q", textNode.Style.FontColor)
	}
}

func TestParseHTMLDocFlow_IncludesInlineCurrencyValueInDiv(t *testing.T) {
	html := `<div><span>Total:</span> <currency-value v="22500"></currency-value></div>`
	elements, err := ParseHTMLDocFlow(html, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected 1 top-level element, got %d", len(elements))
	}
	div, ok := elements[0].(*ElemDiv)
	if !ok {
		t.Fatalf("expected first element to be *ElemDiv, got %T", elements[0])
	}
	children := div.ElementChildren()
	if len(children) != 2 {
		t.Fatalf("expected 2 nested children, got %d", len(children))
	}
	if _, isText := children[0].(*PDFTextNode); !isText {
		t.Fatalf("expected first child to be *PDFTextNode, got %T", children[0])
	}
	currency, ok := children[1].(*ElemCurrencyValue)
	if !ok {
		t.Fatalf("expected second child to be *ElemCurrencyValue, got %T", children[1])
	}
	if currency.Value != 22500 {
		t.Fatalf("expected currency value 22500, got %v", currency.Value)
	}
}

func TestParseHTMLDocFlow_InlineCurrencyValueErrorIncludesSnippet(t *testing.T) {
	_, err := ParseHTMLDocFlow(`<div>Total: <currency-value v="abc"></currency-value></div>`, "")
	if err == nil {
		t.Fatalf("expected parse error for invalid inline currency-value")
	}
	msg := err.Error()
	if !strings.Contains(msg, `<currency-value> invalid v="abc"`) {
		t.Fatalf("expected error to include invalid currency-value details, got %q", msg)
	}
	if !strings.Contains(msg, `<currency-value v="abc"></currency-value>`) {
		t.Fatalf("expected error to include offending HTML snippet, got %q", msg)
	}
}

func TestParseHTMLDocFlow_TypographyLineHeightAndLetterSpacing(t *testing.T) {
	cssText := `
.unitless { line-height: 1.5; letter-spacing: 0.5pt; text-decoration: underline; text-transform: uppercase; }
.percent { line-height: 140%; letter-spacing: normal; }
.absolute { line-height: 18pt; letter-spacing: -0.25pt; text-decoration: line-through; text-transform: capitalize; }
.metric { line-height: 10mm; }
.normal { line-height: normal; }
.inline-item { display: inline-block; }
`
	htmlStr := `
<header class="unitless"><span>A</span><span class="percent">B</span><span class="absolute">C</span><span class="metric">D</span><span class="normal">E</span></header>
<div><div class="inline-item">One</div><div class="inline-item">Two</div></div>
`
	elements, err := ParseHTMLDocFlow(htmlStr, cssText)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 2 {
		t.Fatalf("expected 2 root elements, got %d", len(elements))
	}
	header := elements[0].(*ElemDiv)
	children := header.ElementChildren()
	if len(children) != 5 {
		t.Fatalf("expected 5 span children, got %d", len(children))
	}

	sA := children[0].(*PDFTextNode).Style
	if sA.LineHeight != 1.5 || sA.LineHeightPt != 0 || sA.LetterSpacing != 0.5 || !sA.LetterSpacingSet || sA.TextDecoration != "underline" || sA.TextTransform != "uppercase" {
		t.Fatalf("unexpected style for .unitless: %+v", sA)
	}
	sB := children[1].(*PDFTextNode).Style
	if sB.LineHeight != 1.4 || sB.LineHeightPt != 0 || sB.LetterSpacing != 0 || !sB.LetterSpacingSet {
		t.Fatalf("unexpected style for .percent: %+v", sB)
	}
	sC := children[2].(*PDFTextNode).Style
	if sC.LineHeightPt != 18 || sC.LetterSpacing != -0.25 || sC.TextDecoration != "line-through" || sC.TextTransform != "capitalize" {
		t.Fatalf("unexpected style for .absolute: %+v", sC)
	}
	sD := children[3].(*PDFTextNode).Style
	if sD.LineHeightPt <= 28 || sD.LineHeightPt >= 29 {
		t.Fatalf("expected 10mm ≈ 28.346pt, got %v", sD.LineHeightPt)
	}
	sE := children[4].(*PDFTextNode).Style
	if sE.LineHeight != 1.5 {
		t.Fatalf("expected .normal to inherit parent line-height 1.5, got %v", sE.LineHeight)
	}

	// Verify display: inline-block sets childLineBreaks=false.
	container := elements[1].(*ElemDiv)
	breaks := container.ElementChildLineBreaks()
	if len(breaks) != 2 || breaks[0] || breaks[1] {
		t.Fatalf("expected inline-block children to have no line breaks, got %v", breaks)
	}
}

func TestParseHTMLDocFlow_RejectsInvalidLineHeightAndLetterSpacing(t *testing.T) {
	invalidCases := []string{
		`<div><span line-height="0">x</span></div>`,
		`<div><span line-height="-1">x</span></div>`,
		`<div><span line-height="0%">x</span></div>`,
		`<div><span line-height="NaN%">x</span></div>`,
		`<div><span line-height="Inf">x</span></div>`,
		`<div><span line-height="abc">x</span></div>`,
		`<div><span letter-spacing="NaN">x</span></div>`,
		`<div><span letter-spacing="abc">x</span></div>`,
	}
	for _, htmlStr := range invalidCases {
		if _, err := ParseHTMLDocFlow(htmlStr, ""); err == nil {
			t.Errorf("expected error for invalid span attribute in %q", htmlStr)
		}
	}
}

func TestPDFTextStyle_MergeTypographyAndBoxProperties(t *testing.T) {
	base := PDFTextStyle{
		FontFace:         "Helvetica",
		FontSize:         10,
		LineHeight:       1.2,
		LineHeightPt:     16,
		TextDecoration:   "underline",
		TextTransform:    "uppercase",
		LetterSpacing:    1.0,
		LetterSpacingSet: true,
	}
	merged := base.Merge(&PDFTextStyle{
		LineHeight:       1.5,
		LetterSpacing:    0,
		LetterSpacingSet: true,
		TextDecoration:   "none",
		TextTransform:    "lowercase",
		BackgroundColor:  "#eee",
		BorderColor:      "#111",
		BorderStyle:      "solid",
		BorderWidth:      1,
		BorderRadius:     4,
		PaddingTop:       2,
		PaddingRight:     3,
		PaddingBottom:    4,
		PaddingLeft:      5,
	})
	if merged.LineHeight != 1.5 || merged.LineHeightPt != 0 || merged.LetterSpacing != 0 || merged.TextDecoration != "none" || merged.TextTransform != "lowercase" || merged.BorderRadius != 4 || merged.PaddingLeft != 5 {
		t.Fatalf("unexpected merged style: %+v", merged)
	}
}

func TestNormaliseTextAlign(t *testing.T) {
	cases := map[string]TextAlign{
		"left":     TextAlignLeft,
		" L ":      TextAlignLeft,
		"center":   TextAlignCenter,
		"C":        TextAlignCenter,
		"right":    TextAlignRight,
		"r":        TextAlignRight,
		"justify":  TextAlign("justify"),
		"  LEFT  ": TextAlignLeft,
	}
	for raw, want := range cases {
		if got := NormaliseTextAlign(raw); got != want {
			t.Errorf("NormaliseTextAlign(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestParseHTMLTableElem_PreservesTfootRows(t *testing.T) {
	htmlStr := `
<table>
  <thead><tr><th>Item</th><th>Amount</th></tr></thead>
  <tbody><tr><td>Consulting</td><td>100</td></tr></tbody>
  <tfoot><tr><td>Total</td><td>100</td></tr></tfoot>
</table>`
	table, err := ParseHTMLTableElem(htmlStr, "")
	if err != nil {
		t.Fatalf("ParseHTMLTableElem failed: %v", err)
	}
	children := table.ElementChildren()
	if len(children) != 3 {
		t.Fatalf("expected 3 table sections (thead, tbody, tfoot), got %d", len(children))
	}
	tfootBody, ok := children[2].(*ElemTbody)
	if !ok {
		t.Fatalf("expected tfoot mapped to *ElemTbody, got %T", children[2])
	}
	if len(tfootBody.ElementChildren()) != 1 {
		t.Fatalf("expected 1 row in tfoot, got %d", len(tfootBody.ElementChildren()))
	}
}

func TestParseHTMLDocFlow_RejectsNonFiniteValueElements(t *testing.T) {
	for _, htmlStr := range []string{
		`<div><currency-value v="NaN"></currency-value></div>`,
		`<div><currency-value v="Inf"></currency-value></div>`,
		`<div><duration-value v="-Inf"></duration-value></div>`,
		`<div><man-days-value v="NaN"></man-days-value></div>`,
	} {
		if _, err := ParseHTMLDocFlow(htmlStr, ""); err == nil || !strings.Contains(err.Error(), "non-finite") {
			t.Errorf("expected non-finite rejection for %q, got %v", htmlStr, err)
		}
	}

	// Whitespace-padded numeric value attributes must parse cleanly.
	elems, err := ParseHTMLDocFlow(`<div><currency-value v=" 42.50 "></currency-value></div>`, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow with padded numeric attr failed: %v", err)
	}
	cv, ok := elems[0].(*ElemDiv).ElementChildren()[0].(*ElemCurrencyValue)
	if !ok || cv.Value != 42.5 {
		t.Fatalf("expected ElemCurrencyValue(42.5), got %#v", elems[0].(*ElemDiv).ElementChildren())
	}
}

func TestParseHTMLDocFlow_SemanticInlineTagsAndLists(t *testing.T) {
	cssText := `
ul { margin-bottom: 10pt; }
li { margin-bottom: 3pt; }
.unbold { font-weight: normal; }
`
	htmlStr := `
<p>Plain <strong>Strong</strong> <b>Bold</b> <em>Emphasis</em> <i>Italic</i> <u>Under</u> <strong class="unbold">Normal</strong> <strong><em>Both</em></strong></p>
<ul><li>First bullet</li><li><strong>Second</strong> bullet</li></ul>
<div><ol><li>Step one</li><li>Step two</li></ol></div>
<table width="100%"><tbody><tr><td><ol><li>Cell one</li><li><em>Cell two</em></li></ol></td></tr></tbody></table>
`
	elems, err := ParseHTMLDocFlow(htmlStr, cssText)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow failed: %v", err)
	}
	if len(elems) != 4 {
		t.Fatalf("expected 4 top-level elements (p, ul, div, table), got %d", len(elems))
	}

	// Verify semantic inline styles on <p> children.
	pChildren := elems[0].(*ElemDiv).ElementChildren()
	var styles []string
	var decorations []string
	for _, ch := range pChildren {
		tn, isTN := ch.(*PDFTextNode)
		if !isTN || strings.TrimSpace(tn.Text) == "" && len(tn.Children) == 0 {
			continue
		}
		st := ""
		dec := ""
		if tn.Style != nil {
			st = tn.Style.FontStyle
			dec = tn.Style.TextDecoration
		}
		styles = append(styles, tn.Text+":"+st)
		decorations = append(decorations, tn.Text+":"+dec)
	}
	joinedStyles := strings.Join(styles, "|")
	for _, want := range []string{"Strong:B", "Bold:B", "Emphasis:I", "Italic:I", "Normal:"} {
		if !strings.Contains(joinedStyles, want) {
			t.Errorf("inline styles %q missing %q", joinedStyles, want)
		}
	}
	if !strings.Contains(strings.Join(decorations, "|"), "Under:underline") {
		t.Errorf("inline decorations %q missing Under:underline", decorations)
	}

	// Verify nested <strong><em>Both</em></strong> preserves BI on inner child.
	lastInline := pChildren[len(pChildren)-1].(*PDFTextNode)
	if len(lastInline.Children) != 1 {
		t.Fatalf("expected 1 nested child in <strong><em>Both</em></strong>, got %d", len(lastInline.Children))
	}
	nestedEm := lastInline.Children[0].(*PDFTextNode)
	if nestedEm.Text != "Both" || nestedEm.Style == nil || !strings.Contains(nestedEm.Style.FontStyle, "B") || !strings.Contains(nestedEm.Style.FontStyle, "I") {
		t.Fatalf("nested <strong><em> style = %+v, text=%q", nestedEm.Style, nestedEm.Text)
	}

	// Verify top-level <ul> preserves CSS margin-bottom and 2 bullet items.
	ulDiv := elems[1].(*ElemDiv)
	if mb, hasMB := ulDiv.Attribute("marginBottom"); !hasMB || mb != "10pt" {
		t.Fatalf("ul marginBottom = %q (ok=%v), want 10pt", mb, hasMB)
	}
	if len(ulDiv.ElementChildren()) != 2 {
		t.Fatalf("expected 2 <li> children in <ul>, got %d", len(ulDiv.ElementChildren()))
	}

	// Verify nested <ol> inside <div> numbers items "1. " and "2. ".
	olDiv := elems[2].(*ElemDiv).ElementChildren()[0].(*ElemDiv)
	firstLi := olDiv.ElementChildren()[0].(*ElemDiv)
	if marker := firstLi.ElementChildren()[0].(*PDFTextNode).Text; marker != "1. " {
		t.Fatalf("first <ol> marker = %q, want '1. '", marker)
	}

	// Verify <ol> inside <td> produces "1. Cell one\n2. Cell two".
	tbody := elems[3].(*ElemTable).ElementChildren()[0].(*ElemTbody)
	td := tbody.ElementChildren()[0].(*ElemTr).ElementChildren()[0].(*ElemTd)
	cellList := td.ElementChildren()[0].(*PDFTextNode)
	if cellList.Text != "1. Cell one\n2. Cell two" {
		t.Fatalf("table <ol> text = %q, want '1. Cell one\\n2. Cell two'", cellList.Text)
	}
}

func TestHTML5SectioningElementsH4ToH6AndDateValueShortAttr(t *testing.T) {
	htmlStr := `
<main>
  <section>
    <article>
      <nav><h4>H4 Title</h4><h5>H5 Title</h5><h6>H6 Title</h6></nav>
      <aside><date-value v="2026-04-15" long="true"></date-value></aside>
    </article>
  </section>
</main>`
	elems, err := ParseHTMLDocFlow(htmlStr, "")
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow(HTML5 sectioning + h4..h6) failed: %v", err)
	}
	if len(elems) != 1 {
		t.Fatalf("expected 1 top-level <main> element, got %d", len(elems))
	}
	mainDiv := elems[0].(*ElemDiv)
	sectionDiv := mainDiv.ElementChildren()[0].(*ElemDiv)
	articleDiv := sectionDiv.ElementChildren()[0].(*ElemDiv)
	navDiv := articleDiv.ElementChildren()[0].(*ElemDiv)
	asideDiv := articleDiv.ElementChildren()[1].(*ElemDiv)

	navChildren := navDiv.ElementChildren()
	if len(navChildren) != 3 {
		t.Fatalf("expected 3 headings (h4, h5, h6) inside <nav>, got %d", len(navChildren))
	}
	wantSizes := []float64{10, 9, 8}
	for idx, wantSz := range wantSizes {
		h := navChildren[idx].(*ElemH3)
		if h.ElementStyle().FontSize != wantSz || h.ElementStyle().FontStyle != "B" {
			t.Errorf("h%d style = %+v, want FontSize=%v FontStyle=B", idx+4, h.ElementStyle(), wantSz)
		}
	}

	dv, ok := asideDiv.ElementChildren()[0].(*ElemDateValue)
	if !ok || dv.Value != "2026-04-15" {
		t.Fatalf("expected <date-value v='2026-04-15'>, got %#v", asideDiv.ElementChildren())
	}
	if _, leakedV := dv.Attribute("v"); leakedV {
		t.Fatal("expected 'v' attribute to be excluded from copied ElemDateValue attributes")
	}
}
