package csspdf_test

import (
	"bytes"
	"context"
	"testing"

	pdfcpuapi "github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/otuschhoff/csspdf"
)

func TestRenderInlineSVGElementsNatively(t *testing.T) {
	t.Parallel()

	htmlDoc := `{{define "doc"}}
<h1>Vector SVG Report</h1>
<svg class="banner" viewBox="0 0 240 60">
  <defs>
    <linearGradient id="bannerGrad" x1="0%" y1="0%" x2="100%" y2="0%">
      <stop offset="0%" stop-color="#1d4ed8"/>
      <stop offset="100%" stop-color="#0ea5e9"/>
    </linearGradient>
  </defs>
  <rect x="0" y="0" width="240" height="60" rx="8" fill="url(#bannerGrad)"/>
  <circle cx="30" cy="30" r="16" fill="#ffffff" fill-opacity="0.9"/>
  <path d="M 22 30 L 28 36 L 39 24" fill="none" stroke="#1d4ed8" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>
  <text x="60" y="35" font-size="16" font-weight="bold" fill="#ffffff">Native PDF Vectors</text>
</svg>
<div class="card">
  <p>Embedded icon inside a container:</p>
  <svg width="24pt" height="24pt" viewBox="0 0 24 24">
    <polygon points="12,2 22,20 2,20" fill="#f59e0b" stroke="#b45309" stroke-width="1.5"/>
  </svg>
</div>
<table width="100%">
  <colgroup><col width="40%"/><col width="60%"/></colgroup>
  <tbody>
    <tr>
      <td>Status</td>
      <td><svg width="16pt" height="16pt" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#16a34a"/></svg></td>
    </tr>
  </tbody>
</table>
{{end}}`
	cssDoc := `
@page { size: A4; margin: 36pt; }
svg.banner { width: 240pt; margin-top: 8pt; margin-bottom: 12pt; }
.card { margin-top: 8pt; margin-bottom: 8pt; }
`

	pdfBytes, err := csspdf.RenderToBytesContext(context.Background(), csspdf.RenderInput{
		Assets: csspdf.Assets{
			HTML: htmlDoc,
			CSS:  cssDoc,
			Flow: csspdf.Flow{
				MainFlow: []csspdf.Section{{Template: "doc", Transformer: "generic"}},
			},
		},
		SourceData: map[string]any{},
	})
	if err != nil {
		t.Fatalf("csspdf.RenderToBytesContext failed: %v", err)
	}
	if len(pdfBytes) == 0 {
		t.Fatal("expected non-empty PDF output")
	}

	if err := pdfcpuapi.Validate(bytes.NewReader(pdfBytes), nil); err != nil {
		t.Fatalf("pdfcpu validation failed: %v", err)
	}
	pageCount, err := pdfcpuapi.PageCount(bytes.NewReader(pdfBytes), nil)
	if err != nil {
		t.Fatalf("pdfcpu PageCount failed: %v", err)
	}
	if pageCount != 1 {
		t.Fatalf("expected 1 page, got %d", pageCount)
	}
	if bytes.Contains(pdfBytes, []byte("/Subtype /Image")) {
		t.Fatal("expected pure vector Form XObjects, found raster /Subtype /Image")
	}
	if !bytes.Contains(pdfBytes, []byte("/Subtype /Form")) {
		t.Fatal("expected /Subtype /Form XObject for inline SVG")
	}
}
