package pdfrender

import (
	"bytes"
	"context"
	"errors"
	"math"
	"testing"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
)

func TestTextEngineLayoutAndRenderSVG(t *testing.T) {
	t.Parallel()

	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 10)

	engine := NewPDFTextEngine(pdf, nil)
	svgNode := pdfdom.NewElemSVG(`<svg viewBox="0 0 100 50"><rect width="100" height="50" fill="#2563eb"/><text x="50" y="30" font-weight="bold" font-style="italic" text-anchor="middle" fill="#fff">Hi</text></svg>`)
	svgNode.SetAttribute("width", "80pt")
	svgNode.SetAttribute("margin-top", "4pt")
	svgNode.SetAttribute("margin-bottom", "6pt")
	svgNode.SetAttribute("align", "center")

	metrics, err := engine.RenderInBox(context.Background(), svgNode, &PDFTextBox{X: 20, Y: 30, Width: 200, Fit: TextFitWrap})
	if err != nil {
		t.Fatalf("RenderInBox failed: %v", err)
	}
	if math.Abs(metrics.Width-80) > 1e-4 || math.Abs(metrics.Height-50) > 1e-4 {
		t.Fatalf("unexpected metrics: %+v (want width=80, height=50)", metrics)
	}

	// Test height-only scaling, intrinsic fallback clamped to available width, and invalid SVG error.
	heightOnly := pdfdom.NewElemSVG(`<svg viewBox="0 0 100 50"><circle cx="50" cy="25" r="20"/></svg>`)
	heightOnly.SetAttribute("height", "25pt")
	m2, err := engine.MeasureInBox(heightOnly, &PDFTextBox{X: 0, Y: 0, Width: 200, Fit: TextFitWrap})
	if err != nil || math.Abs(m2.Width-50) > 1e-4 || math.Abs(m2.Height-25) > 1e-4 {
		t.Fatalf("height-only MeasureInBox = %+v err=%v", m2, err)
	}

	clamped := pdfdom.NewElemSVG(`<svg viewBox="0 0 400 200"><rect width="400" height="200"/></svg>`)
	m3, err := engine.MeasureInBox(clamped, &PDFTextBox{X: 0, Y: 0, Width: 100, Fit: TextFitWrap})
	if err != nil || math.Abs(m3.Width-100) > 1e-4 || math.Abs(m3.Height-50) > 1e-4 {
		t.Fatalf("clamped MeasureInBox = %+v err=%v", m3, err)
	}

	bad := pdfdom.NewElemSVG(`not svg`)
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

	if svgImageLoader(nil) != nil {
		t.Fatal("expected nil svgImageLoader for nil input")
	}
	wrapped := svgImageLoader(func(name string) (ImageResource, error) {
		return ImageResource{Name: name, Type: "PNG", Data: []byte("ok")}, nil
	})
	res, loadErr := wrapped("icon.png")
	if loadErr != nil || res.Name != "icon.png" || res.Type != "PNG" {
		t.Fatalf("unexpected wrapped svgImageLoader result: %+v err=%v", res, loadErr)
	}

	// Verify SVG continuation window rendering and glyph registry helpers.
	plan, _, planErr := engine.layoutNode(svgNode, engine.defaultStyle, PDFTextBox{X: 20, Y: 30, Width: 200, Fit: TextFitWrap})
	if planErr != nil {
		t.Fatalf("layoutNode svg failed: %v", planErr)
	}
	bands := mergedPlanBands(plan, 30)
	if len(bands) != 1 {
		t.Fatalf("expected 1 vertical band for SVG plan, got %d", len(bands))
	}
	if winErr := engine.renderPlanWindow(context.Background(), plan, 30, 0, 100, 30); winErr != nil {
		t.Fatalf("renderPlanWindow failed: %v", winErr)
	}

	// Verify repeated identical SVG reuses cached parsed document and Form XObject template.
	if _, repErr := engine.RenderInBox(context.Background(), svgNode, &PDFTextBox{X: 20, Y: 90, Width: 200, Fit: TextFitWrap}); repErr != nil {
		t.Fatalf("second RenderInBox failed: %v", repErr)
	}
	if len(engine.svgTplCache) != 1 {
		t.Fatalf("expected 1 cached SVG Form XObject template, got %d", len(engine.svgTplCache))
	}

	// Verify TableRenderer respects canceled context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tr := NewTableRenderer(pdf, nil)
	tblErr := tr.RenderTable(ctx, &TableDef{
		Width:   100,
		Columns: []ColumnDef{{Width: 100}},
		Rows:    []RowDef{{Cells: []CellDef{{Text: "row"}}}},
	})
	if !errors.Is(tblErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from TableRenderer, got: %v", tblErr)
	}

	reg := NewFontGlyphRegistry()
	reg.Record("Helvetica", "AB")
	if got := string(reg.UsedGlyphs("Helvetica")); got != "AB" {
		t.Fatalf("UsedGlyphs = %q, want AB", got)
	}
	if snap := reg.Snapshot(); len(snap["Helvetica"]) != 2 {
		t.Fatalf("unexpected Snapshot: %+v", snap)
	}
	if clampBorderRadius(20, 10, 10) != 5 {
		t.Fatal("expected clampBorderRadius to clamp to min(w,h)/2")
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("/Subtype /Form")) {
		t.Fatal("expected Form XObject in PDF output")
	}
}

func TestSVGDocCacheBoundedAndNilSafe(t *testing.T) {
	t.Parallel()

	var nilCache *SVGDocCache
	if doc, ok := nilCache.Get("k"); doc != nil || ok || nilCache.Len() != 0 {
		t.Fatalf("nil SVGDocCache returned unexpected state")
	}
	nilCache.Put("k", nil)

	cache := NewSVGDocCache(1)
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.AddPage()
	e1 := NewPDFTextEngine(pdf, nil)
	e1.SetSharedSVGDocCache(cache)

	svg1 := `<svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`
	svg2 := `<svg viewBox="0 0 20 20"><circle cx="10" cy="10" r="8"/></svg>`
	doc1, err := e1.parseSVGCached(svg1)
	if err != nil {
		t.Fatalf("parseSVGCached(svg1) failed: %v", err)
	}
	if cache.Len() != 1 {
		t.Fatalf("cache.Len() = %d, want 1", cache.Len())
	}

	// Second engine reuses cached pointer without re-parsing.
	e2 := NewPDFTextEngine(pdf, nil)
	e2.SetSharedSVGDocCache(cache)
	doc1Reused, err := e2.parseSVGCached(svg1)
	if err != nil || doc1Reused != doc1 {
		t.Fatalf("expected shared SVGDocCache to reuse parsed doc pointer")
	}

	// Bounded capacity prevents unbounded growth beyond maxEntries=1.
	if _, err := e2.parseSVGCached(svg2); err != nil {
		t.Fatalf("parseSVGCached(svg2) failed: %v", err)
	}
	if cache.Len() != 1 {
		t.Fatalf("bounded cache exceeded maxEntries=1: got %d", cache.Len())
	}

	// Shared SVGDocCache must isolate entries by structural parse limits so a
	// stricter engine does not bypass MaxNodes via an entry parsed with looser limits.
	strictCache := NewSVGDocCache(8)
	looseEngine := NewPDFTextEngine(pdf, nil)
	looseEngine.SetSharedSVGDocCache(strictCache)
	if _, err := looseEngine.parseSVGCached(svg1); err != nil {
		t.Fatalf("loose parseSVGCached failed: %v", err)
	}
	strictEngine := NewPDFTextEngine(pdf, nil)
	strictEngine.SetSharedSVGDocCache(strictCache)
	strictEngine.SetSVGLimits(svgpdf.Limits{MaxNodes: 1, MaxDepth: 1})
	if _, err := strictEngine.parseSVGCached(svg1); err == nil {
		t.Fatal("strict engine bypassed MaxNodes=1 via shared SVGDocCache")
	}
	if svgFontStyleCode("600", "italic") != "BI" {
		t.Fatalf("svgFontStyleCode(600, italic) = %q, want BI", svgFontStyleCode("600", "italic"))
	}
}
