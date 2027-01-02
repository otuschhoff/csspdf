package templating

import (
	"math"
	"strings"
	"testing"
)

func TestParsePageMarginBoxes_AllSlotsAndDeclarations(t *testing.T) {
	cssText := `
@page {
  size: A4;
  margin: 40pt;
  @top-left {
    content: "Invoice \"ACME\" \\ 2026";
    font-family: Helvetica;
    font-size: 9pt;
    font-weight: bold;
    font-style: italic;
    color: #112233;
    text-align: left;
    border-bottom: 0.5pt solid #cccccc;
    padding-bottom: 3pt;
  }
  @top-center { content: 'Center\'s Title'; }
  @top-right { content: "Page " counter(page) " of " counter(pages, decimal); }
  @bottom-left { content: element(legal-footer); }
  @bottom-center { content: ""; }
  @bottom-right {
    content: counter(page) "/" counter(pages);
    border-top: 1pt solid #000;
    padding-top: 4pt;
  }
}
@page :first {
  @top-left { content: none; }
  @top-right { content: "Cover"; }
}
@page landscape {
  @top-left { content: "Should be ignored"; }
}
`
	rules := ParsePageMarginBoxes(cssText)
	if len(rules) != 8 {
		t.Fatalf("expected 8 rules (6 default + 2 :first), got %d: %+v", len(rules), rules)
	}

	r0 := rules[0]
	if r0.Slot != MarginBoxTopLeft || r0.FirstPageOnly {
		t.Fatalf("unexpected first rule slot/firstOnly: %+v", r0)
	}
	if got := r0.EvaluateContent(1, 3); got != `Invoice "ACME" \ 2026` {
		t.Fatalf("unescaped top-left content = %q", got)
	}
	if r0.FontFace != "Helvetica" || r0.FontSize != 9 || r0.FontWeight != "bold" || r0.FontStyle != "italic" || r0.Color != "#112233" || r0.TextAlign != "left" || r0.BorderBottom != "0.5pt solid #cccccc" || r0.PaddingBottom != 3 {
		t.Fatalf("unexpected top-left properties: %+v", r0)
	}

	if got := rules[1].EvaluateContent(1, 3); got != "Center's Title" {
		t.Fatalf("top-center content = %q", got)
	}
	if got := rules[2].EvaluateContent(2, 5); got != "Page 2 of 5" {
		t.Fatalf("top-right content = %q", got)
	}
	if rules[3].ElementName != "legal-footer" {
		t.Fatalf("bottom-left element = %q, want legal-footer", rules[3].ElementName)
	}
	if got := rules[4].EvaluateContent(1, 1); got != "" {
		t.Fatalf("bottom-center empty string content = %q", got)
	}
	if rules[5].BorderTop != "1pt solid #000" || rules[5].PaddingTop != 4 {
		t.Fatalf("unexpected bottom-right border/padding: %+v", rules[5])
	}

	// :first overrides
	if !rules[6].FirstPageOnly || rules[6].Slot != MarginBoxTopLeft || !rules[6].ContentNone || rules[6].EvaluateContent(1, 2) != "" {
		t.Fatalf("expected :first @top-left content:none, got %+v", rules[6])
	}
	if !rules[7].FirstPageOnly || rules[7].Slot != MarginBoxTopRight || rules[7].EvaluateContent(1, 2) != "Cover" {
		t.Fatalf("expected :first @top-right Cover, got %+v", rules[7])
	}
}

func TestParsePageMarginBoxes_IgnoresCommentsAndHandlesBracesInStrings(t *testing.T) {
	cssText := `
/* @page { @top-left { content: "commented out"; } } */
@page {
  margin: 30pt;
  /* @top-center { content: "also commented"; } */
  @top-right {
    /* } inside comment must not close block */
    content: "A } ; { B";
    color: #222;
  }
}
div {
  content: "@top-left { content: 'literal'; }";
}
`
	rules := ParsePageMarginBoxes(cssText)
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d: %+v", len(rules), rules)
	}
	if got := rules[0].EvaluateContent(1, 1); got != "A } ; { B" {
		t.Fatalf("evaluated content = %q, want %q", got, "A } ; { B")
	}

	// Stripping margin boxes must not corrupt string literal containing @top-left.
	stripped := stripPageMarginBoxes(cssText)
	if !strings.Contains(stripped, `"@top-left { content: 'literal'; }"`) {
		t.Fatalf("stripPageMarginBoxes corrupted string literal: %s", stripped)
	}
	if strings.Contains(stripped, "@top-right") {
		t.Fatalf("stripPageMarginBoxes did not strip @top-right: %s", stripped)
	}
}

func TestPageMarginBoxesEdgeCases(t *testing.T) {
	if rules := ParsePageMarginBoxes("   "); rules != nil {
		t.Fatalf("expected nil for empty CSS, got %+v", rules)
	}
	// Unclosed braces must terminate safely without panic.
	if rules := ParsePageMarginBoxes(`@page { @top-left { content: "x"`); len(rules) != 0 {
		t.Fatalf("expected 0 rules for unclosed braces, got %+v", rules)
	}
	if stripped := stripPageMarginBoxes(`@page { @top-left { content: "x"`); !strings.Contains(stripped, "@top-left") {
		t.Fatalf("expected unclosed block to pass through unchanged, got %q", stripped)
	}
	if got := findMatchingBrace("abc", -1); got != -1 {
		t.Fatalf("expected -1 for negative index, got %d", got)
	}
	if got := findMatchingBrace("abc", 0); got != -1 {
		t.Fatalf("expected -1 for non-brace index, got %d", got)
	}
	if got := unescapeCSSString(`a\\\"b\n\t`); got != "a\\\"b\n\t" {
		t.Fatalf("unescapeCSSString = %q", got)
	}
	if got := stripCSSComments(`div { color: red; } /* unterminated`); got != "div { color: red; } " {
		t.Fatalf("stripCSSComments unterminated = %q", got)
	}
	if got := stripCSSComments(`div { content: "/* keep */"; } /* drop */`); got != `div { content: "/* keep */"; } ` {
		t.Fatalf("stripCSSComments with string = %q", got)
	}
	if got := splitDeclarations(`content: "a;b"; color: #000; baddecl;`); len(got) != 3 {
		t.Fatalf("splitDeclarations = %#v", got)
	}
	if tok := parseMarginContentTokens("not-a-valid-token"); tok != nil {
		t.Fatalf("expected nil tokens for invalid content, got %#v", tok)
	}
}

func TestParseLengthValueUnitsAndFiniteValidation(t *testing.T) {
	tests := []struct {
		raw  string
		want float64
		ok   bool
	}{
		{"12pt", 12, true},
		{"12px", 12, true},
		{"2pc", 24, true},
		{"1.5rem", 18, true},
		{"1in", 72, true},
		{"2.54cm", 72, true},
		{"25.4mm", 72, true},
		{"101.6Q", 72, true},
		{"0", 0, true},
		{"-4pt", -4, true},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{"-Inf", 0, false},
		{"10pxpt", 0, false},
	}
	for _, tc := range tests {
		got, ok := ParseLengthValue(tc.raw)
		if ok != tc.ok {
			t.Errorf("ParseLengthValue(%q) ok = %v, want %v", tc.raw, ok, tc.ok)
			continue
		}
		if ok && math.Abs(got-tc.want) > 1e-6 {
			t.Errorf("ParseLengthValue(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestPageMarginBoxesCounterStylesPaddingShorthandAndStringSpoofGuard(t *testing.T) {
	cssText := `
.decoy { content: "@page { @top-left { content: \"SPOOFED\"; } }"; }
@page {
  @top-left { content: "Sec " counter(page, upper-alpha) " (@top-right { content: \"INNER_SPOOF\"; })"; padding: 3pt 6pt 5pt; }
  @bottom-left { content: counter(page, lower-roman) " / " counter(pages, upper-roman); }
  @bottom-right { content: counter(page, lower-alpha); padding: 4pt; }
}
`
	rules := ParsePageMarginBoxes(cssText)
	if len(rules) != 3 {
		t.Fatalf("expected 3 real margin box rules (ignoring string decoys), got %d: %+v", len(rules), rules)
	}
	if rules[0].Slot != MarginBoxTopLeft || rules[0].PaddingTop != 3 || rules[0].PaddingBottom != 5 {
		t.Fatalf("unexpected top-left rule: %+v", rules[0])
	}
	if got := rules[0].EvaluateContent(27, 30); !strings.HasPrefix(got, "Sec AA ") {
		t.Fatalf("upper-alpha counter(27) = %q, want prefix 'Sec AA '", got)
	}
	if got := rules[1].EvaluateContent(4, 14); got != "iv / XIV" {
		t.Fatalf("roman counters(4, 14) = %q, want 'iv / XIV'", got)
	}
	if got := rules[1].EvaluateContent(0, 4000); got != "0 / 4000" {
		t.Fatalf("out-of-range roman counters(0, 4000) = %q, want decimal fallback '0 / 4000'", got)
	}
	if got := rules[2].EvaluateContent(28, 30); got != "ab" || rules[2].PaddingTop != 4 || rules[2].PaddingBottom != 4 {
		t.Fatalf("lower-alpha(28) / padding shorthand = %q (%v/%v), want 'ab' (4/4)", got, rules[2].PaddingTop, rules[2].PaddingBottom)
	}
	if got := formatCounterValue(0, "lower-alpha"); got != "0" {
		t.Fatalf("formatCounterValue(0, lower-alpha) = %q, want '0'", got)
	}
}

func TestPageMarginBoxesImportantHexEscapesAndBackgroundPadding(t *testing.T) {
	cssText := `
@page {
  @top-center {
    content: "\00A9  2026 \2014  \20AC 99" !important;
    content: "overridden";
    color: #ef4444 !important;
    color: #3b82f6;
    font-size: 9pt !important;
    font-size: 6pt;
    background-color: #fef3c7;
    padding: 2pt 6pt 4pt 8pt;
  }
  @bottom-center {
    content: none !important;
  }
  @bottom-left {
    content: "\0000|\D800|\110000|\0041` + "\r\n" + `B";
    padding-left: 5pt;
    padding-right: 7pt;
  }
}
`
	rules := ParsePageMarginBoxes(cssText)
	if len(rules) != 3 {
		t.Fatalf("expected 3 margin-box rules, got %d: %+v", len(rules), rules)
	}
	top := rules[0]
	if got := top.EvaluateContent(1, 1); got != "© 2026 — €99" {
		t.Fatalf("EvaluateContent(CSS hex escapes) = %q, want %q", got, "© 2026 — €99")
	}
	if top.Color != "#ef4444" || top.FontSize != 9 || top.BackgroundColor != "#fef3c7" {
		t.Fatalf("unexpected !important / background-color resolution: %+v", top)
	}
	if top.PaddingTop != 2 || top.PaddingRight != 6 || top.PaddingBottom != 4 || top.PaddingLeft != 8 {
		t.Fatalf("unexpected 4-side margin-box padding: %+v", top)
	}
	if !rules[1].ContentNone {
		t.Fatal("expected content: none !important to set ContentNone=true")
	}
	if got := rules[2].EvaluateContent(1, 1); got != "\uFFFD|\uFFFD|\uFFFD|AB" {
		t.Fatalf("expected zero/surrogate/out-of-range/CRLF CSS hex escapes, got %q", got)
	}
	if rules[2].PaddingLeft != 5 || rules[2].PaddingRight != 7 {
		t.Fatalf("unexpected individual padding-left/right: %+v", rules[2])
	}

	// Verify wrappedHTMLReader handles 0-byte and 1-byte reads identically and
	// ParseRunningFooterName exits in 0 allocs when "running(" is absent.
	wr := &wrappedHTMLReader{prefix: "<html><body>", body: "<div>ok</div>", suffix: "</body></html>"}
	if n, err := wr.Read(nil); n != 0 || err != nil {
		t.Fatalf("wrappedHTMLReader 0-byte Read = (%d, %v)", n, err)
	}
	var got strings.Builder
	var b [1]byte
	for {
		n, err := wr.Read(b[:])
		if n > 0 {
			got.Write(b[:n])
		}
		if err != nil {
			break
		}
	}
	if got.String() != "<html><body><div>ok</div></body></html>" {
		t.Fatalf("wrappedHTMLReader 1-byte stream = %q", got.String())
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, ok := ParseRunningFooterName("body { color: #111; font-size: 10pt; }"); ok {
			t.Fatal("unexpected running footer match")
		}
	})
	if allocs != 0 {
		t.Fatalf("ParseRunningFooterName(no running()) allocs = %v, want 0", allocs)
	}
	if name, ok := ParseRunningFooterName("FOOTER { POSITION: RUNNING(Site-Ftr); } @PAGE { @BOTTOM-CENTER { CONTENT: ELEMENT(Site-Ftr); } }"); !ok || name != "site-ftr" {
		t.Fatalf("case-insensitive ParseRunningFooterName = (%q, %v), want (site-ftr, true)", name, ok)
	}
}
