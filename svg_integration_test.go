package csspdf_test

import (
	"bytes"
	"context"
	"testing"

	pdfcpuapi "github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/otuschhoff/csspdf"
)

func TestRenderInlineSVGElementsNatively(t *testing.T) {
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

	conf, err := pdfcpuapi.LoadConfiguration(pdfcpuapi.ConfigurationOptions{Mode: pdfcpuapi.ConfigurationModeStateless})
	if err != nil {
		t.Fatalf("pdfcpu LoadConfiguration failed: %v", err)
	}
	if valErr := pdfcpuapi.Validate(t.Context(), bytes.NewReader(pdfBytes), conf, nil); valErr != nil {
		t.Fatalf("pdfcpu validation failed: %v", valErr)
	}
	pageCount, err := pdfcpuapi.PageCount(t.Context(), bytes.NewReader(pdfBytes), conf)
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

func TestRenderInlineSVGTier2RichFeatures(t *testing.T) {
	htmlDoc := `{{define "doc"}}
<h1>Tier 2 SVG Diagram</h1>
<svg class="diagram" viewBox="0 0 300 120">
  <style>
    .edge { stroke: #1e293b; stroke-width: 2; fill: none; marker-end: url(#arrow); }
    .node-box { fill: url(#grid); stroke: #0f172a; stroke-width: 1.5; }
  </style>
  <defs>
    <marker id="arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
      <path d="M 0 0 L 10 5 L 0 10 z" fill="#1e293b"/>
    </marker>
    <pattern id="grid" width="10" height="10" patternUnits="userSpaceOnUse">
      <rect width="10" height="10" fill="#f1f5f9"/>
      <path d="M 10 0 L 0 0 0 10" fill="none" stroke="#cbd5e1" stroke-width="0.5"/>
    </pattern>
    <symbol id="check" viewBox="0 0 16 16">
      <circle cx="8" cy="8" r="7" fill="#16a34a"/>
      <path d="M 4 8 L 7 11 L 12 5" fill="none" stroke="#ffffff" stroke-width="2"/>
    </symbol>
    <path id="arc" d="M 85 95 C 120 70 180 70 215 95"/>
  </defs>
  <rect class="node-box" x="10" y="20" width="80" height="40" rx="6"/>
  <rect class="node-box" x="210" y="20" width="80" height="40" rx="6"/>
  <line class="edge" x1="90" y1="40" x2="206" y2="40"/>
  <use href="#check" x="272" y="12" width="18" height="18"/>
  <text font-size="10" fill="#334155" text-anchor="middle">
    <textPath href="#arc" startOffset="50%">Flow Pipeline</textPath>
  </text>
</svg>
{{end}}`
	cssDoc := `@page { size: A4; margin: 36pt; } svg.diagram { width: 300pt; margin-top: 10pt; }`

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
	conf, err := pdfcpuapi.LoadConfiguration(pdfcpuapi.ConfigurationOptions{Mode: pdfcpuapi.ConfigurationModeStateless})
	if err != nil {
		t.Fatalf("pdfcpu LoadConfiguration failed: %v", err)
	}
	if err := pdfcpuapi.Validate(t.Context(), bytes.NewReader(pdfBytes), conf, nil); err != nil {
		t.Fatalf("pdfcpu validation failed: %v", err)
	}
	if bytes.Contains(pdfBytes, []byte("/Subtype /Image")) {
		t.Fatal("expected pure vector Form XObject, found raster /Subtype /Image")
	}
	if !bytes.Contains(pdfBytes, []byte("/Subtype /Form")) {
		t.Fatal("expected /Subtype /Form XObject for Tier 2 inline SVG")
	}
}
