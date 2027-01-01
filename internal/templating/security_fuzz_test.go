package templating

import "testing"

func FuzzParsePageMarginBoxesAndCSSSupport(f *testing.F) {
	f.Add(`@page { size: A4; margin: 20pt; @top-left { content: "A"; } @bottom-right { content: counter(page) "/" counter(pages); } }`)
	f.Add(`/* @page { @top-center { content: "commented"; } } */ @page :first { @top-left { content: none; } }`)
	f.Add(`div { content: "@top-left { content: 'literal'; }"; display: flex; }`)
	f.Add(`@page { @top-left { content: "unterminated`)
	f.Add(`div; { color: red; }`)
	f.Add(`@page landscape { @bottom-left { content: element(foot); } }`)

	defaults := PageSettings{
		Width:  A4Width,
		Height: A4Height,
		Margins: PageMargins{
			Top: 20, Right: 20, Bottom: 20, Left: 20,
		},
	}

	f.Fuzz(func(_ *testing.T, cssText string) {
		if len(cssText) > 16*1024 {
			return
		}
		rules := ParsePageMarginBoxes(cssText)
		for _, rule := range rules {
			_ = rule.EvaluateContent(1, 2)
		}
		_, _ = AnalyzeCSSSupport(cssText)
		_, _, _ = ParseCSSPageSettings(cssText, defaults, ParseLengthValue)
		_, _ = ParseRunningFooterName(cssText)
	})
}
