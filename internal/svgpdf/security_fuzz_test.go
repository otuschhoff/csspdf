package svgpdf

import (
	"context"
	"testing"

	"github.com/otuschhoff/gofpdf"
)

func FuzzParseAndRenderSVG(f *testing.F) {
	f.Add(`<svg viewBox="0 0 100 100"><rect x="0" y="0" width="50" height="50" fill="#123456"/></svg>`)
	f.Add(`<svg viewBox="0 0 50 50"><style>rect { fill: #f00; }</style><path d="M0 0 L10 10 A5 5 0 1 1 20 20 Z"/></svg>`)
	f.Add(`<svg viewBox="0 0 20 20"><defs><g id="a"><use href="#a"/></g></defs><use href="#a"/></svg>`)
	f.Add(`<svg viewBox="0 0 20 20"><image href="data:," width="10" height="10"/></svg>`)
	f.Add(`<svg viewBox="0 0 20 20"><style>rect; { fill: red; }</style><text x="5" y="10">hi</text></svg>`)

	limits := Limits{
		MaxNodes:         128,
		MaxDepth:         16,
		MaxPathCommands:  512,
		MaxUseExpansions: 32,
		MaxUseDepth:      8,
		MaxPatternTiles:  16,
		MaxImageBytes:    64 * 1024,
		MaxImagePixels:   100_000,
		MaxStyleBytes:    8 * 1024,
	}

	f.Fuzz(func(_ *testing.T, markup string) {
		if len(markup) > 16*1024 {
			return
		}
		doc, err := ParseString(markup, limits)
		if err != nil {
			return
		}
		pdf := gofpdf.New("P", "pt", "A4", "")
		pdf.AddPage()
		_ = RenderToBox(context.Background(), pdf, doc, 10, 10, 100, 100, Options{Limits: limits})
	})
}
