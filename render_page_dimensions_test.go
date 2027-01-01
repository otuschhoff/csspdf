package csspdf

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestResolvePageDimensions_DefaultsToA4Portrait(t *testing.T) {
	width, height, err := resolvePageDimensions(&RenderInput{})
	if err != nil {
		t.Fatalf("resolvePageDimensions returned error: %v", err)
	}
	if width != 595.28 || height != 841.89 {
		t.Fatalf("unexpected A4 portrait defaults: got %fx%f", width, height)
	}
}

func TestResolvePageDimensions_NamedFormatLandscape(t *testing.T) {
	width, height, err := resolvePageDimensions(&RenderInput{
		PageFormat:      "A5",
		PageOrientation: "landscape",
	})
	if err != nil {
		t.Fatalf("resolvePageDimensions returned error: %v", err)
	}
	if width != 595.28 || height != 419.53 {
		t.Fatalf("unexpected A5 landscape dimensions: got %fx%f", width, height)
	}
}

func TestResolvePageDimensions_InvalidFormatOrOrientation(t *testing.T) {
	if _, _, err := resolvePageDimensions(&RenderInput{PageFormat: "bogus"}); err == nil {
		t.Fatalf("expected error for unsupported format")
	}
	if _, _, err := resolvePageDimensions(&RenderInput{PageOrientation: "sideways"}); err == nil {
		t.Fatalf("expected error for unsupported orientation")
	}
}

func TestResolvePageDimensions_RejectsNonFiniteOverrides(t *testing.T) {
	testCases := []struct {
		name  string
		input RenderInput
	}{
		{name: "NaN width", input: RenderInput{PageWidth: math.NaN()}},
		{name: "positive infinite width", input: RenderInput{PageWidth: math.Inf(1)}},
		{name: "negative infinite height", input: RenderInput{PageHeight: math.Inf(-1)}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, _, err := resolvePageDimensions(&testCase.input); err == nil || !strings.Contains(err.Error(), "finite") {
				t.Fatalf("expected finite-dimension error, got %v", err)
			}
		})
	}
}

func TestCSSPageSizeAndFirstPagePrecedenceEndToEnd(t *testing.T) {
	t.Parallel()

	// 1. CSS @page { size: A4 landscape } must produce landscape MediaBox when RenderInput leaves page options unset.
	landscapeAssets := Assets{
		HTML: `{{define "doc"}}<div>Landscape Report</div>{{end}}`,
		CSS:  `@page { size: A4 landscape; margin: 24pt; }`,
		Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic", Payload: PayloadConfig{IncludeSource: true}}}},
	}
	pdfBytes, err := RenderToBytes(RenderInput{Assets: landscapeAssets, SourceData: map[string]any{}})
	if err != nil {
		t.Fatalf("RenderToBytes(@page A4 landscape) failed: %v", err)
	}
	if !bytes.Contains(pdfBytes, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("expected A4 landscape MediaBox 841.89x595.28 from @page rule")
	}

	compiled, err := CompileAssets(RenderInput{Assets: landscapeAssets})
	if err != nil {
		t.Fatalf("CompileAssets(@page A4 landscape) failed: %v", err)
	}
	compiledBytes, err := compiled.RenderToBytesContext(t.Context(), map[string]any{})
	if err != nil {
		t.Fatalf("compiled.RenderToBytesContext failed: %v", err)
	}
	if !bytes.Contains(compiledBytes, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("expected CompiledAssets to preserve @page A4 landscape MediaBox")
	}

	// 2. Distinct @page :first and @page sizes across 2 pages.
	mixedPageAssets := Assets{
		HTML: `{{define "doc"}}<div>Cover</div><div style="break-before: page">Body</div>{{end}}{{define "page-number"}}<div>{{.page.pageNumber}}</div>{{end}}`,
		CSS:  `@page { size: letter; margin: 20pt; } @page :first { size: 400pt 600pt; margin: 16pt; }`,
		Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic", Payload: PayloadConfig{IncludeSource: true}}}},
	}
	mixedPDF, err := RenderToBytes(RenderInput{Assets: mixedPageAssets, SourceData: map[string]any{}})
	if err != nil {
		t.Fatalf("RenderToBytes(@page :first + letter) failed: %v", err)
	}
	if !bytes.Contains(mixedPDF, []byte("/MediaBox [0 0 400 600]")) || !bytes.Contains(mixedPDF, []byte("/MediaBox [0 0 612 792]")) {
		t.Fatalf("expected both 400x600 (:first) and 612x792 (letter) MediaBoxes in multi-page PDF")
	}

	// 3. Explicit programmatic RenderInput options override @page { size }.
	portraitAssets := Assets{
		HTML: `{{define "doc"}}<div>Override</div>{{end}}`,
		CSS:  `@page { size: A4; margin: 20pt; }`,
		Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic", Payload: PayloadConfig{IncludeSource: true}}}},
	}
	orientOverridePDF, err := RenderToBytes(RenderInput{
		Assets:          portraitAssets,
		PageOrientation: PageOrientationLandscape,
		SourceData:      map[string]any{},
	})
	if err != nil {
		t.Fatalf("RenderToBytes(PageOrientation override) failed: %v", err)
	}
	if !bytes.Contains(orientOverridePDF, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("expected PageOrientation=landscape to orient @page A4 to 841.89x595.28")
	}

	dimOverridePDF, err := RenderToBytes(RenderInput{
		Assets:     landscapeAssets,
		PageFormat: "A5",
		PageWidth:  500,
		PageHeight: 700,
		SourceData: map[string]any{},
	})
	if err != nil {
		t.Fatalf("RenderToBytes(PageFormat/Width/Height override) failed: %v", err)
	}
	if !bytes.Contains(dimOverridePDF, []byte("/MediaBox [0 0 500 700]")) {
		t.Fatalf("expected explicit PageWidth/PageHeight 500x700 MediaBox")
	}

	// 4. Invalid @page size yields DiagnosticTemplate consistently in RenderToBytes and CompileAssets.
	badAssets := Assets{
		HTML: `{{define "doc"}}<div>x</div>{{end}}`,
		CSS:  `@page { size: bogus-format; }`,
		Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic"}}},
	}
	for _, run := range []func() error{
		func() error {
			_, rErr := RenderToBytes(RenderInput{Assets: badAssets, SourceData: map[string]any{}})
			return rErr
		},
		func() error { _, cErr := CompileAssets(RenderInput{Assets: badAssets}); return cErr },
	} {
		var diagErr *DiagnosticError
		if runErr := run(); !errors.As(runErr, &diagErr) || diagErr.Code != DiagnosticTemplate {
			t.Fatalf("expected DiagnosticTemplate for invalid @page size, got %T: %v", runErr, runErr)
		}
	}
}
