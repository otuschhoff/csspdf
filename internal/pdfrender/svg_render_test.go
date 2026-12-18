package pdfrender

import (
	"bytes"
	"math"
	"testing"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

func TestTextEngineLayoutAndRenderSvg(t *testing.T) {
	t.Parallel()

	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 10)

	engine := NewPDFTextEngine(pdf, nil)
	svgNode := pdfdom.NewElemSvg(`<svg viewBox="0 0 100 50"><rect width="100" height="50" fill="#2563eb"/><text x="50" y="30" font-weight="bold" font-style="italic" text-anchor="middle" fill="#fff">Hi</text></svg>`)
	svgNode.SetAttribute("width", "80pt")
	svgNode.SetAttribute("margin-top", "4pt")
	svgNode.SetAttribute("margin-bottom", "6pt")
	svgNode.SetAttribute("align", "center")

	metrics, err := engine.RenderInBox(svgNode, &PDFTextBox{X: 20, Y: 30, Width: 200, Fit: TextFitWrap})
	if err != nil {
		t.Fatalf("RenderInBox failed: %v", err)
	}
	if math.Abs(metrics.Width-80) > 1e-4 || math.Abs(metrics.Height-50) > 1e-4 {
		t.Fatalf("unexpected metrics: %+v (want width=80, height=50)", metrics)
	}

	// Test height-only scaling, intrinsic fallback clamped to available width, and invalid SVG error.
	heightOnly := pdfdom.NewElemSvg(`<svg viewBox="0 0 100 50"><circle cx="50" cy="25" r="20"/></svg>`)
	heightOnly.SetAttribute("height", "25pt")
	m2, err := engine.MeasureInBox(heightOnly, &PDFTextBox{X: 0, Y: 0, Width: 200, Fit: TextFitWrap})
	if err != nil || math.Abs(m2.Width-50) > 1e-4 || math.Abs(m2.Height-25) > 1e-4 {
		t.Fatalf("height-only MeasureInBox = %+v err=%v", m2, err)
	}

	clamped := pdfdom.NewElemSvg(`<svg viewBox="0 0 400 200"><rect width="400" height="200"/></svg>`)
	m3, err := engine.MeasureInBox(clamped, &PDFTextBox{X: 0, Y: 0, Width: 100, Fit: TextFitWrap})
	if err != nil || math.Abs(m3.Width-100) > 1e-4 || math.Abs(m3.Height-50) > 1e-4 {
		t.Fatalf("clamped MeasureInBox = %+v err=%v", m3, err)
	}

	bad := pdfdom.NewElemSvg(`not svg`)
	if _, err := engine.MeasureInBox(bad, &PDFTextBox{X: 0, Y: 0, Width: 100}); err == nil {
		t.Fatal("expected error for invalid SVG markup")
	}

	// Test custom font fallback path in svgFontResolver.
	customResolver := svgFontResolver(PDFTextStyle{FontFace: "CustomSans", FontStyle: ""})
	sel, ok := customResolver("sans-serif", "bold", "italic")
	if !ok || sel.Family != "CustomSans" || sel.Style != "" {
		t.Fatalf("unexpected custom font resolution: %+v ok=%v", sel, ok)
	}
	if svgFontStyleCode("bold", "") != "B" || svgFontStyleCode("", "italic") != "I" || svgFontStyleCode("normal", "normal") != "" {
		t.Fatal("unexpected svgFontStyleCode results")
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("/Subtype /Form")) {
		t.Fatal("expected Form XObject in PDF output")
	}
}
