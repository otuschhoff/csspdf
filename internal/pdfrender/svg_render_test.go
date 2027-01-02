package pdfrender

import (
	"bytes"
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"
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

func TestSVGDocCacheFIFOEvictionAndConcurrentSingleflightCoalescing(t *testing.T) {
	t.Parallel()

	// 1. Ring-buffer FIFO eviction admits new SVGs past maxEntries by evicting the oldest entry.
	fifo := NewSVGDocCache(2)
	s1 := `<svg viewBox="0 0 10 10"><rect width="1" height="1"/></svg>`
	s2 := `<svg viewBox="0 0 10 10"><rect width="2" height="2"/></svg>`
	s3 := `<svg viewBox="0 0 10 10"><rect width="3" height="3"/></svg>`
	d1, _ := svgpdf.ParseString(s1, svgpdf.Limits{})
	d2, _ := svgpdf.ParseString(s2, svgpdf.Limits{})
	d3, _ := svgpdf.ParseString(s3, svgpdf.Limits{})
	fifo.Put(s1, d1)
	fifo.Put(s2, d2)
	fifo.Put(s3, d3)
	if fifo.Len() != 2 {
		t.Fatalf("fifo.Len() = %d, want 2", fifo.Len())
	}
	if _, ok := fifo.Get(s1); ok {
		t.Fatal("expected oldest entry s1 to be evicted from capacity-2 FIFO cache")
	}
	if got2, ok2 := fifo.Get(s2); !ok2 || got2 != d2 {
		t.Fatal("expected s2 to remain cached after evicting s1")
	}
	if got3, ok3 := fifo.Get(s3); !ok3 || got3 != d3 {
		t.Fatal("expected newly inserted s3 to be cached after evicting s1")
	}

	// 2. Concurrent cold misses for the same SVG coalesce into a single parseFn execution.
	coalesceCache := NewSVGDocCache(8)
	const workers = 16
	startGate := make(chan struct{})
	releaseParse := make(chan struct{})
	parseStarted := make(chan struct{})
	var parseCalls atomic.Int32
	results := make([]*svgpdf.Document, workers)
	errs := make([]error, workers)

	var wg sync.WaitGroup
	for idx := range workers {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			<-startGate
			results[slot], errs[slot] = coalesceCache.loadOrParse(s1, svgpdf.Limits{}, func() (*svgpdf.Document, error) {
				if parseCalls.Add(1) == 1 {
					close(parseStarted)
				}
				<-releaseParse
				return d1, nil
			})
		}(idx)
	}
	close(startGate)
	<-parseStarted
	close(releaseParse)
	wg.Wait()

	if gotCalls := parseCalls.Load(); gotCalls != 1 {
		t.Fatalf("expected 1 coalesced parse call across %d concurrent misses, got %d", workers, gotCalls)
	}
	for idx := range workers {
		if errs[idx] != nil || results[idx] != d1 {
			t.Fatalf("worker %d got (%p, %v), want (%p, nil)", idx, results[idx], errs[idx], d1)
		}
	}

	// 3. Failed parses are not cached; a subsequent retry succeeds.
	sentinel := errors.New("transient parse failure")
	if _, err := coalesceCache.loadOrParse(s2, svgpdf.Limits{}, func() (*svgpdf.Document, error) {
		return nil, sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel parse error, got %v", err)
	}
	if _, ok := coalesceCache.Get(s2); ok {
		t.Fatal("failed parse must not populate SVGDocCache")
	}

	// 4. Panic inside parseFn recovers cleanly, wakes concurrent waiters, and does not poison the key.
	panicStarted := make(chan struct{})
	releasePanic := make(chan struct{})
	var pWG sync.WaitGroup
	var pErr0, pErr1 error
	pWG.Go(func() {
		_, pErr0 = coalesceCache.loadOrParse(s3, svgpdf.Limits{}, func() (*svgpdf.Document, error) {
			close(panicStarted)
			<-releasePanic
			panic(sentinel)
		})
	})
	<-panicStarted
	waiterReady := make(chan struct{})
	pWG.Go(func() {
		close(waiterReady)
		_, pErr1 = coalesceCache.loadOrParse(s3, svgpdf.Limits{}, func() (*svgpdf.Document, error) {
			return d3, nil
		})
	})
	<-waiterReady
	for {
		coalesceCache.inflightMu.Lock()
		_, inMap := coalesceCache.inflight[makeSVGDocCacheKey(s3, svgpdf.Limits{})]
		coalesceCache.inflightMu.Unlock()
		if inMap {
			break
		}
	}
	close(releasePanic)
	pWG.Wait()
	if !errors.Is(pErr0, sentinel) || !errors.Is(pErr1, sentinel) {
		t.Fatalf("expected wrapped panic sentinel on both callers, got (%v, %v)", pErr0, pErr1)
	}
	recoveredDoc, recErr := coalesceCache.loadOrParse(s3, svgpdf.Limits{}, func() (*svgpdf.Document, error) {
		return d3, nil
	})
	if recErr != nil || recoveredDoc != d3 {
		t.Fatalf("retry after SVG parse panic failed: doc=%p err=%v", recoveredDoc, recErr)
	}
}
