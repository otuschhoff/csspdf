package templating

import (
	"slices"
	"strings"
	"testing"

	css "github.com/aymerick/douceur/css"
	"golang.org/x/net/html"
)

func TestNilNodeHelpersAreSafe(t *testing.T) {
	SetOrReplaceAttr(nil, "id", "x")
	if got := FindFirst(nil, "div"); got != nil {
		t.Fatalf("FindFirst(nil) = %v, want nil", got)
	}
	if got := FindFirstByID(nil, "div", "x"); got != nil {
		t.Fatalf("FindFirstByID(nil) = %v, want nil", got)
	}
	if got := AttrVal(nil, "id"); got != "" {
		t.Fatalf("AttrVal(nil) = %q, want empty", got)
	}
	if got := ElemChildren(nil); got != nil {
		t.Fatalf("ElemChildren(nil) = %v, want nil", got)
	}
}

func TestCSSDeclarationToAttr_MapsBreakProperties(t *testing.T) {
	attr, value, ok := CSSDeclarationToAttr(&css.Declaration{Property: "break-before", Value: "page"})
	if !ok || attr != "break-before" || value != "page" {
		t.Fatalf("expected break-before=page mapping, got attr=%q value=%q ok=%v", attr, value, ok)
	}

	attr, value, ok = CSSDeclarationToAttr(&css.Declaration{Property: "break-after", Value: "page"})
	if !ok || attr != "break-after" || value != "page" {
		t.Fatalf("expected break-after=page mapping, got attr=%q value=%q ok=%v", attr, value, ok)
	}

	attr, value, ok = CSSDeclarationToAttr(&css.Declaration{Property: "break-inside", Value: "avoid"})
	if !ok || attr != "break-inside" || value != "avoid" {
		t.Fatalf("expected break-inside=avoid mapping, got attr=%q value=%q ok=%v", attr, value, ok)
	}

	attr, value, ok = CSSDeclarationToAttr(&css.Declaration{Property: "fill", Value: "#DDDDDD"})
	if !ok || attr != "fill" || value != "#DDDDDD" {
		t.Fatalf("expected fill mapping, got attr=%q value=%q ok=%v", attr, value, ok)
	}

	attr, value, ok = CSSDeclarationToAttr(&css.Declaration{Property: "white-space", Value: "nowrap"})
	if !ok || attr != "white-space" || value != "nowrap" {
		t.Fatalf("expected white-space=nowrap mapping, got attr=%q value=%q ok=%v", attr, value, ok)
	}
}

func TestParseLengthValue(t *testing.T) {
	if got, ok := ParseLengthValue("12px"); !ok || got != 12 {
		t.Fatalf("expected 12px to parse to 12, got %f (ok=%v)", got, ok)
	}
	if got, ok := ParseLengthValue("7.5pt"); !ok || got != 7.5 {
		t.Fatalf("expected 7.5pt to parse to 7.5, got %f (ok=%v)", got, ok)
	}
	if _, ok := ParseLengthValue("abc"); ok {
		t.Fatalf("expected invalid length parsing to fail")
	}
}

func TestCSSDeclarationToAttrMapsMinimumTableRowHeight(t *testing.T) {
	attr, value, ok := CSSDeclarationToAttr(&css.Declaration{Property: "row-height-min", Value: "10"})
	if !ok || attr != "row-height-min" || value != "10" {
		t.Fatalf("expected row-height-min=10 mapping, got attr=%q value=%q ok=%v", attr, value, ok)
	}
}

func TestStyledFragmentAppliesSelectorsWithoutOverwritingInlineAttributes(t *testing.T) {
	doc, err := ParseStyledFragment(`<div id="card" color="inline"><span class="note"> hello </span></div>`, `
#card { color: css; background-color: #eee; }
.note { font-weight: 700; text-align: RIGHT; }
`)
	if err != nil {
		t.Fatalf("ParseStyledFragment returned error: %v", err)
	}
	card := FindFirstByID(doc, "div", "card")
	if card == nil || AttrVal(card, "color") != "inline" || AttrVal(card, "background-color") != "#eee" {
		t.Fatalf("unexpected card attributes: %#v", card)
	}
	span := FindFirst(card, "span")
	if span == nil || AttrVal(span, "font-weight") != "bold" || AttrVal(span, "align") != "right" {
		t.Fatalf("unexpected span attributes: %#v", span)
	}
	if got := CollectText(span); got != "hello" {
		t.Fatalf("CollectText = %q, want hello", got)
	}
	if children := ElemChildren(card); len(children) != 1 || children[0] != span {
		t.Fatalf("ElemChildren = %#v, want the span", children)
	}
}

func TestPreparedStylesheetAndDOMHelpers(t *testing.T) {
	stylesheet, err := PrepareStylesheet(`div, span { margin-top: 4pt; } ignored { unknown: value; }`)
	if err != nil {
		t.Fatalf("PrepareStylesheet returned error: %v", err)
	}
	doc, err := ParsePreparedStyledFragment(`<div id="outer"><span data-state="old">x</span></div>`, stylesheet)
	if err != nil {
		t.Fatalf("ParsePreparedStyledFragment returned error: %v", err)
	}
	outer := FindFirstByID(doc, "div", "outer")
	span := FindFirst(outer, "span")
	if AttrVal(outer, "margin-top") != "4pt" || AttrVal(span, "margin-top") != "4pt" {
		t.Fatalf("prepared stylesheet was not applied: outer=%#v span=%#v", outer.Attr, span.Attr)
	}
	attrs := CaptureAttrNames(doc)
	if _, ok := attrs[span]["data-state"]; !ok {
		t.Fatalf("CaptureAttrNames omitted data-state: %#v", attrs[span])
	}
	SetOrReplaceAttr(span, "data-state", "new")
	SetOrReplaceAttr(span, "data-extra", "added")
	if AttrVal(span, "data-state") != "new" || AttrVal(span, "data-extra") != "added" || AttrVal(span, "missing") != "" {
		t.Fatalf("unexpected attributes after replacement: %#v", span.Attr)
	}
	if err := ApplyPreparedStylesheet(doc, nil); err != nil {
		t.Fatalf("nil stylesheet returned error: %v", err)
	}
}

func TestApplyCSSDeclarationIgnoresInvalidInputsAndUnsupportedProperties(t *testing.T) {
	node := &html.Node{Type: html.ElementNode, Data: "div"}
	ApplyCSSDeclaration(nil, &css.Declaration{Property: "color", Value: "red"}, nil)
	ApplyCSSDeclaration(node, nil, nil)
	ApplyCSSDeclaration(node, &css.Declaration{Property: "display", Value: "grid"}, nil)
	ApplyCSSDeclaration(node, &css.Declaration{Property: "font-weight", Value: "1001"}, nil)
	if len(node.Attr) != 0 {
		t.Fatalf("unsupported declarations changed node: %#v", node.Attr)
	}
	ApplyCSSDeclaration(node, &css.Declaration{Property: "color", Value: "red"}, map[string]struct{}{"font-color": {}})
	if len(node.Attr) != 0 {
		t.Fatalf("inline attribute was overwritten: %#v", node.Attr)
	}
}

func TestInlineTextAndBorderParsing(t *testing.T) {
	textTests := map[string]string{
		"\n alpha\t beta \r": " alpha beta ",
		"   ":                "",
		"plain":              "plain",
		"1\u00a0000\t€":      "1\u00a0000 €",
		"a\fb":               "a b",
	}
	for input, want := range textTests {
		if got := NormaliseInlineTextNode(input); got != want {
			t.Errorf("NormaliseInlineTextNode(%q) = %q, want %q", input, got, want)
		}
	}
	if got := CollectText(nil); got != "" {
		t.Fatalf("CollectText(nil) = %q, want empty", got)
	}
	sheet, err := PrepareStylesheet(".a { color: red; }")
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	if err := ApplyPreparedStylesheet(nil, sheet); err != nil {
		t.Fatalf("ApplyPreparedStylesheet(nil, sheet) returned error: %v", err)
	}
	if _, ok := ParseLengthValue("1e308in"); ok {
		t.Fatal("ParseLengthValue(1e308in) unexpectedly accepted overflowing scaled length")
	}
	width, style, color := ParseBorderShorthand("2pt DASHED #AABBCC")
	if width != 2 || style != "dashed" || color != "#aabbcc" {
		t.Fatalf("ParseBorderShorthand = %v %q %q", width, style, color)
	}
	width, style, color = ParseBorderShorthand("none")
	if width != 0 || style != "none" || color != "" {
		t.Fatalf("ParseBorderShorthand(none) = %v %q %q", width, style, color)
	}
	w, wSet, st, col := ParseBorderShorthandWithWidth("solid #333")
	if w != 0 || wSet || st != "solid" || col != "#333" {
		t.Fatalf("ParseBorderShorthandWithWidth(solid #333) = %v %v %q %q", w, wSet, st, col)
	}
	w, wSet, st, col = ParseBorderShorthandWithWidth("0 solid #333")
	if w != 0 || !wSet || st != "solid" || col != "#333" {
		t.Fatalf("ParseBorderShorthandWithWidth(0 solid #333) = %v %v %q %q", w, wSet, st, col)
	}
}

func TestPrepareStylesheetRejectsInvalidCSSAndSelector(t *testing.T) {
	if _, err := PrepareStylesheet("div:unknown( { color: red; }"); err == nil || !strings.Contains(err.Error(), "selector") {
		t.Fatalf("invalid selector error = %v", err)
	}
}

func TestCSSSupportContract(t *testing.T) {
	properties := SupportedCSSProperties()
	for _, want := range []string{"font-weight", "row-height-min", "text-align"} {
		if !containsString(properties, want) {
			t.Errorf("SupportedCSSProperties omitted %q", want)
		}
	}
	diagnostics, err := AnalyzeCSSSupport(`.card { color: red; display: grid; mystery: yes; }`)
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport returned error: %v", err)
	}
	if len(diagnostics) != 2 || diagnostics[0].Code != UnsupportedCSSPropertyCode || diagnostics[0].Selector != ".card" {
		t.Fatalf("unexpected diagnostics: %#v", diagnostics)
	}
	if got := diagnostics[0].Error(); !strings.Contains(got, "CSS001") || !strings.Contains(got, "display") {
		t.Fatalf("diagnostic Error() = %q", got)
	}
	if diagnostics, err := AnalyzeCSSSupport(" "); err != nil || diagnostics != nil {
		t.Fatalf("blank CSS = %#v, %v", diagnostics, err)
	}
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

func TestAnalyzeCSSSupportPageRules(t *testing.T) {
	cssText := `
@page {
  size: A4 landscape;
  margin-top: 24pt;
  margin-right: 26pt;
  margin-bottom: 28pt;
  margin-left: 26pt;
}
@page :first {
  margin: 12pt;
}
body { color: #111; }
`
	diagnostics, err := AnalyzeCSSSupport(cssText)
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport returned error: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics for valid @page rules, got %#v", diagnostics)
	}

	badDiags, err := AnalyzeCSSSupport(`@page :first { size: A4; bleed: 3mm; }`)
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport returned error: %v", err)
	}
	if len(badDiags) != 1 || badDiags[0].Property != "bleed" || badDiags[0].Selector != "@page :first" {
		t.Fatalf("unexpected @page diagnostics: %#v", badDiags)
	}
}

func TestSupportedCSSPropertiesParityWithParserAndAnalyzer(t *testing.T) {
	props := SupportedCSSProperties()
	if len(props) == 0 {
		t.Fatal("SupportedCSSProperties returned empty list")
	}
	if !slices.IsSorted(props) {
		t.Fatalf("SupportedCSSProperties must remain sorted: %v", props)
	}

	sampleValues := map[string]string{
		"display":     "flex",
		"font-weight": "bold",
	}
	seen := make(map[string]struct{}, len(props))
	var cssBuilder strings.Builder
	cssBuilder.WriteString(".all-props { ")
	for _, prop := range props {
		if _, dup := seen[prop]; dup {
			t.Fatalf("duplicate property %q in SupportedCSSProperties", prop)
		}
		seen[prop] = struct{}{}

		val := sampleValues[prop]
		if val == "" {
			val = "10pt"
		}
		attr, mappedVal, ok := CSSDeclarationToAttr(&css.Declaration{Property: prop, Value: val})
		if !ok || attr == "" || mappedVal == "" {
			t.Errorf("SupportedCSSProperties entry %q is not mapped by CSSDeclarationToAttr", prop)
		}
		cssBuilder.WriteString(prop)
		cssBuilder.WriteString(": ")
		cssBuilder.WriteString(val)
		cssBuilder.WriteString("; ")
	}
	cssBuilder.WriteString("}")

	diags, err := AnalyzeCSSSupport(cssBuilder.String())
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport failed for all supported properties: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("SupportedCSSProperties produced unexpected CSS001 diagnostics: %+v", diags)
	}
}

func TestParseBoxShorthandAndPrecompiledCSSAndZeroAttrNodes(t *testing.T) {
	validCases := []struct {
		raw                   string
		top, right, bot, left float64
	}{
		{"6pt", 6, 6, 6, 6},
		{"0", 0, 0, 0, 0},
		{"4pt 8pt", 4, 8, 4, 8},
		{"2pt 6pt 10pt", 2, 6, 10, 6},
		{"1pt 2pt 3pt 4pt", 1, 2, 3, 4},
		{"1in 0pt", 72, 0, 72, 0},
	}
	for _, tc := range validCases {
		gotT, gotR, gotB, gotL, ok := ParseBoxShorthand(tc.raw)
		if !ok || gotT != tc.top || gotR != tc.right || gotB != tc.bot || gotL != tc.left {
			t.Fatalf("ParseBoxShorthand(%q) = (%v,%v,%v,%v,%v), want (%v,%v,%v,%v,true)", tc.raw, gotT, gotR, gotB, gotL, ok, tc.top, tc.right, tc.bot, tc.left)
		}
	}
	for _, bad := range []string{"", "   ", "-1pt", "4pt -2pt", "4pt bogus", "1 2 3 4 5", "NaN", "1e999pt"} {
		if _, _, _, _, ok := ParseBoxShorthand(bad); ok {
			t.Fatalf("ParseBoxShorthand(%q) unexpectedly succeeded", bad)
		}
	}

	// PrepareStylesheet must still reject invalid selectors even when all declarations in the rule are unsupported.
	if _, err := PrepareStylesheet(`div[unclosed { unknown-prop: 1; }`); err == nil {
		t.Fatal("expected PrepareStylesheet to reject invalid selector on rule with unsupported declaration")
	}

	// CaptureAttrNames omits elements without inline attributes while preserving inline overrides.
	sheet, err := PrepareStylesheet(`td { padding: 4pt; unknown-prop: 1; }`)
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	doc, err := html.Parse(strings.NewReader(`<html><body><table><tr><td>plain</td><td padding="9pt">override</td></tr></table></body></html>`))
	if err != nil {
		t.Fatalf("html.Parse failed: %v", err)
	}
	captured := CaptureAttrNames(doc)
	if len(captured) != 1 {
		t.Fatalf("CaptureAttrNames map len = %d, want 1 (only element with inline attribute)", len(captured))
	}
	if aErr := ApplyPreparedStylesheet(doc, sheet); aErr != nil {
		t.Fatalf("ApplyPreparedStylesheet failed: %v", aErr)
	}
	firstTD := FindFirst(doc, "td")
	if firstTD == nil || firstTD.NextSibling == nil {
		t.Fatal("expected two td elements in parsed document")
	}
	secondTD := firstTD.NextSibling
	if AttrVal(firstTD, "padding") != "4pt" || AttrVal(secondTD, "padding") != "9pt" {
		t.Fatalf("unexpected td padding attrs: first=%q second=%q", AttrVal(firstTD, "padding"), AttrVal(secondTD, "padding"))
	}

	// Inline style="..." overrides stylesheet rules, honors !important suffix, works with nil stylesheet, and skips <svg>.
	styledDoc, err := ParsePreparedStyledFragment(
		`<div id="box" style="color: #ef4444 !important; break-before: page; bogus"><svg style="color: #00ff00"><rect style="fill: #123456"/></svg></div>`,
		sheet,
	)
	if err != nil {
		t.Fatalf("ParsePreparedStyledFragment(inline style) failed: %v", err)
	}
	box := FindFirstByID(styledDoc, "div", "box")
	svgElem := FindFirst(styledDoc, "svg")
	if box == nil || AttrVal(box, "font-color") != "#ef4444" || AttrVal(box, "break-before") != "page" {
		t.Fatalf("inline style attribute was not mapped onto div: %+v", box)
	}
	if svgElem == nil || AttrVal(svgElem, "font-color") != "" {
		t.Fatalf("inline style mapper must skip <svg> subtrees, got attrs=%+v", svgElem)
	}
}

func TestParseCSSBundleSinglePassAndCaseInsensitiveMarginBoxScan(t *testing.T) {
	t.Parallel()

	var nilBundle *CSSBundle
	defSettings := PageSettings{Width: 595.28, Height: 841.89}
	if d, f, err := nilBundle.PageSettings(defSettings, ParseLengthValue); err != nil || d != defSettings || f != defSettings {
		t.Fatalf("nil CSSBundle.PageSettings = (%+v, %+v, %v)", d, f, err)
	}
	if s, err := nilBundle.CompileStylesheet(); err != nil || s == nil {
		t.Fatalf("nil CSSBundle.CompileStylesheet = (%+v, %v)", s, err)
	}

	cssText := `
@page {
  size: A4 landscape;
  margin: 24pt;
  @TOP-LEFT { content: "HDR"; font-size: 8pt; }
}
@page :first {
  margin: 36pt;
  @BOTTOM-RIGHT { content: counter(page); }
}
.title { color: #123456; font-weight: bold; }
`
	bundle, err := ParseCSSBundle(cssText)
	if err != nil {
		t.Fatalf("ParseCSSBundle failed: %v", err)
	}
	if len(bundle.MarginBoxes) != 2 {
		t.Fatalf("len(bundle.MarginBoxes) = %d, want 2", len(bundle.MarginBoxes))
	}
	defPage, firstPage, err := bundle.PageSettings(defSettings, ParseLengthValue)
	if err != nil || defPage.Width != 841.89 || defPage.Height != 595.28 || firstPage.Margins.Top != 36 {
		t.Fatalf("unexpected bundle page settings: default=%+v first=%+v err=%v", defPage, firstPage, err)
	}
	sheet, err := bundle.CompileStylesheet()
	if err != nil {
		t.Fatalf("bundle.CompileStylesheet failed: %v", err)
	}
	doc, err := ParsePreparedStyledFragment(`<div class="title">T</div>`, sheet)
	if err != nil {
		t.Fatalf("ParsePreparedStyledFragment failed: %v", err)
	}
	div := FindFirst(doc, "div")
	if div == nil || AttrVal(div, "font-color") != "#123456" || AttrVal(div, "font-weight") != "bold" {
		t.Fatalf("compiled bundle stylesheet not applied: %+v", div)
	}
}

func TestCSSFontsLevel4WeightsAndCascadeImportantPrecedence(t *testing.T) {
	t.Parallel()

	boldWeights := []string{"bold", "BOLD", "bolder", "600", "650", "700", "800", "900", "1000"}
	for _, w := range boldWeights {
		got, ok := NormalizeCSSFontWeight(w)
		if !ok || got != "bold" {
			t.Errorf("NormalizeCSSFontWeight(%q) = (%q, %v), want (\"bold\", true)", w, got, ok)
		}
	}
	normalWeights := []string{"normal", "lighter", "1", "100", "300", "400", "500", "599.5"}
	for _, w := range normalWeights {
		got, ok := NormalizeCSSFontWeight(w)
		if !ok || got != "normal" {
			t.Errorf("NormalizeCSSFontWeight(%q) = (%q, %v), want (\"normal\", true)", w, got, ok)
		}
	}
	for _, bad := range []string{"", "0", "-100", "1000.1", "NaN", "Inf", "heavy"} {
		if got, ok := NormalizeCSSFontWeight(bad); ok {
			t.Errorf("NormalizeCSSFontWeight(%q) = (%q, true), want false", bad, got)
		}
	}

	// W3C CSS Cascade Level 4 §6.1-6.2:
	// normal author < normal inline < !important author < !important inline < explicit HTML attribute.
	cssText := `
.box { color: #ef4444 !important; background-color: #111111; font-weight: 600 !important; }
.box { color: #3b82f6; background-color: #222222; font-weight: 400; }
.later-imp { color: #10b981 !important; }
`
	sheet, err := PrepareStylesheet(cssText)
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	doc, err := ParsePreparedStyledFragment(
		`<div id="a" class="box" style="color: #000000; background-color: #333333; font-weight: 300"></div>`+
			`<div id="b" class="box later-imp" style="background-color: #444444"></div>`+
			`<div id="c" class="box later-imp" style="color: #f59e0b !important"></div>`,
		sheet,
	)
	if err != nil {
		t.Fatalf("ParsePreparedStyledFragment failed: %v", err)
	}
	divA := FindFirstByID(doc, "div", "a")
	if AttrVal(divA, "font-color") != "#ef4444" || AttrVal(divA, "background-color") != "#333333" || AttrVal(divA, "font-weight") != "bold" {
		t.Fatalf("unexpected cascade on #a: %+v", divA.Attr)
	}
	divB := FindFirstByID(doc, "div", "b")
	if AttrVal(divB, "font-color") != "#10b981" || AttrVal(divB, "background-color") != "#444444" {
		t.Fatalf("unexpected cascade on #b: %+v", divB.Attr)
	}
	divC := FindFirstByID(doc, "div", "c")
	if AttrVal(divC, "font-color") != "#f59e0b" {
		t.Fatalf("expected inline !important on #c to win, got %q", AttrVal(divC, "font-color"))
	}
}

func TestCSSShorthandResetsEarlierLonghandsAcrossLayersAndInlineStyle(t *testing.T) {
	t.Parallel()

	cssText := `
.base {
  padding-top: 24pt;
  margin-bottom: 18pt;
  border-width: 3pt;
  border-style: dashed;
  border-color: #111111;
  border-top: 2pt dotted #222222;
}
.shorthand-override {
  padding: 6pt;
  margin: 0;
  border: 1pt solid #ef4444;
}
.longhand-after {
  padding-top: 14pt;
}
`
	sheet, err := PrepareStylesheet(cssText)
	if err != nil {
		t.Fatalf("PrepareStylesheet failed: %v", err)
	}
	doc, err := ParsePreparedStyledFragment(
		`<div id="reset" class="base shorthand-override"></div>`+
			`<div id="reoverride" class="base shorthand-override longhand-after"></div>`+
			`<div id="html-inline" padding-top="30pt" class="base shorthand-override"></div>`+
			`<div id="style-attr" class="base" style="padding: 4pt; border: none"></div>`,
		sheet,
	)
	if err != nil {
		t.Fatalf("ParsePreparedStyledFragment failed: %v", err)
	}

	resetDiv := FindFirstByID(doc, "div", "reset")
	for _, cleared := range []string{"padding-top", "margin-bottom", "border-width", "border-style", "border-color", "border-top"} {
		if got := AttrVal(resetDiv, cleared); got != "" {
			t.Errorf("expected shorthand to clear CSS longhand %s on #reset, got %q", cleared, got)
		}
	}
	if AttrVal(resetDiv, "padding") != "6pt" || AttrVal(resetDiv, "margin") != "0" || AttrVal(resetDiv, "border") != "1pt solid #ef4444" {
		t.Fatalf("unexpected shorthand values on #reset: %+v", resetDiv.Attr)
	}

	reDiv := FindFirstByID(doc, "div", "reoverride")
	if AttrVal(reDiv, "padding") != "6pt" || AttrVal(reDiv, "padding-top") != "14pt" {
		t.Fatalf("expected longhand after shorthand on #reoverride, got %+v", reDiv.Attr)
	}

	htmlDiv := FindFirstByID(doc, "div", "html-inline")
	if AttrVal(htmlDiv, "padding-top") != "30pt" {
		t.Fatalf("expected explicit HTML attribute padding-top='30pt' to remain protected, got %q", AttrVal(htmlDiv, "padding-top"))
	}

	styleDiv := FindFirstByID(doc, "div", "style-attr")
	if AttrVal(styleDiv, "padding-top") != "" || AttrVal(styleDiv, "padding") != "4pt" || AttrVal(styleDiv, "border-width") != "" || AttrVal(styleDiv, "border") != "none" {
		t.Fatalf("expected inline style shorthand to clear earlier CSS longhands, got %+v", styleDiv.Attr)
	}
}

func TestMergeCSSBundlesPreservesLayerCascadePageSettingsAndMarginBoxes(t *testing.T) {
	t.Parallel()

	if empty := MergeCSSBundles(nil, &CSSBundle{}); empty == nil || empty.sheet != nil || len(empty.MarginBoxes) != 0 {
		t.Fatalf("MergeCSSBundles(nil, empty) = %+v", empty)
	}

	b1, err := ParseCSSBundle(`
@page { size: A4; margin: 20pt; @top-left { content: "Base"; } }
.card { color: #111111; padding-top: 12pt; unknown-base: 1; }
`)
	if err != nil {
		t.Fatalf("ParseCSSBundle(b1) failed: %v", err)
	}
	b2, err := ParseCSSBundle(`
@page { margin: 36pt; @top-right { content: "Override"; } }
.card { color: #ef4444; padding: 4pt; }
`)
	if err != nil {
		t.Fatalf("ParseCSSBundle(b2) failed: %v", err)
	}
	if diags := b1.SupportDiagnostics(); len(diags) != 1 || diags[0].Property != "unknown-base" {
		t.Fatalf("b1.SupportDiagnostics() = %+v", diags)
	}

	merged := MergeCSSBundles(b1, nil, b2)
	if len(merged.MarginBoxes) != 2 {
		t.Fatalf("len(merged.MarginBoxes) = %d, want 2", len(merged.MarginBoxes))
	}
	defPage, _, err := merged.PageSettings(PageSettings{Width: 595.28, Height: 841.89}, ParseLengthValue)
	if err != nil || defPage.Margins.Top != 36 {
		t.Fatalf("merged PageSettings = %+v, err=%v", defPage, err)
	}
	sheet, err := merged.CompileStylesheet()
	if err != nil {
		t.Fatalf("merged.CompileStylesheet() failed: %v", err)
	}
	doc, err := ParsePreparedStyledFragment(`<div class="card">x</div>`, sheet)
	if err != nil {
		t.Fatalf("ParsePreparedStyledFragment failed: %v", err)
	}
	card := FindFirst(doc, "div")
	if AttrVal(card, "font-color") != "#ef4444" || AttrVal(card, "padding") != "4pt" || AttrVal(card, "padding-top") != "" {
		t.Fatalf("unexpected merged layer attributes: %+v", card.Attr)
	}
}
