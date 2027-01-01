package svgpdf

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"

	pdfcpuapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"github.com/otuschhoff/gofpdf"
)

func statelessPDFCPUConfig(t *testing.T) *model.Configuration {
	t.Helper()
	conf, err := pdfcpuapi.LoadConfiguration(pdfcpuapi.ConfigurationOptions{Mode: pdfcpuapi.ConfigurationModeStateless})
	if err != nil {
		t.Fatalf("pdfcpu LoadConfiguration failed: %v", err)
	}
	return conf
}

func TestParseColorAndPaint(t *testing.T) {
	t.Parallel()

	colorCases := []struct {
		raw string
		r   uint8
		g   uint8
		b   uint8
		a   float64
		ok  bool
	}{
		{"#f0a", 0xFF, 0x00, 0xAA, 1.0, true},
		{"#0f88", 0x00, 0xFF, 0x88, float64(0x88) / 255.0, true},
		{"#123456", 0x12, 0x34, 0x56, 1.0, true},
		{"#12345680", 0x12, 0x34, 0x56, float64(0x80) / 255.0, true},
		{"rgb(10, 20, 30)", 10, 20, 30, 1.0, true},
		{"rgba(100%, 50%, 0%, 0.5)", 255, 128, 0, 0.5, true},
		{"rgb(10 20 30 / 50%)", 10, 20, 30, 0.5, true},
		{"cornflowerblue", 0x64, 0x95, 0xED, 1.0, true},
		{"transparent", 0, 0, 0, 0, true},
		{"not-a-color", 0, 0, 0, 0, false},
		{"#12", 0, 0, 0, 0, false},
	}

	for _, tc := range colorCases {
		got, ok := parseColor(tc.raw)
		if ok != tc.ok {
			t.Fatalf("parseColor(%q) ok=%v, want %v", tc.raw, ok, tc.ok)
		}
		if !ok {
			continue
		}
		if got.R != tc.r || got.G != tc.g || got.B != tc.b || math.Abs(got.A-tc.a) > 0.01 {
			t.Fatalf("parseColor(%q) = %+v, want RGB(%d,%d,%d) A=%.2f", tc.raw, got, tc.r, tc.g, tc.b, tc.a)
		}
	}

	if p, ok := parsePaint("none"); !ok || p.Kind != PaintNone {
		t.Fatalf("expected PaintNone, got %+v ok=%v", p, ok)
	}
	if p, ok := parsePaint("currentColor"); !ok || p.Kind != PaintCurrentColor {
		t.Fatalf("expected PaintCurrentColor, got %+v ok=%v", p, ok)
	}
	if p, ok := parsePaint("url('#grad1')"); !ok || p.Kind != PaintURL || p.RefID != "grad1" {
		t.Fatalf("expected PaintURL grad1, got %+v ok=%v", p, ok)
	}
	if _, ok := parsePaint("url(https://example.com/evil.svg#g)"); ok {
		t.Fatal("external url() paint reference must be rejected")
	}
}

func TestParseTransformAndMatrix(t *testing.T) {
	t.Parallel()

	m, ok := ParseTransform("translate(10, 20) scale(2) rotate(90, 5, 5) skewX(0) skewY(0)")
	if !ok {
		t.Fatal("expected valid transform")
	}
	x, y := m.Apply(5, 5)
	if math.Abs(x-20) > 1e-6 || math.Abs(y-30) > 1e-6 {
		t.Fatalf("unexpected transformed point: (%.4f, %.4f), want (20, 30)", x, y)
	}

	mm, ok := ParseTransform("matrix(1 0 0 1 15 -5)")
	if !ok {
		t.Fatal("expected valid matrix transform")
	}
	pdfM := mm.ToPDFTransform(100, 1)
	if math.Abs(pdfM.E-15) > 1e-6 || math.Abs(pdfM.F-5) > 1e-6 {
		t.Fatalf("unexpected PDF transform: %+v", pdfM)
	}
}

func TestParsePathDataAllCommandsAndArcs(t *testing.T) {
	t.Parallel()

	d := "M 0 0 L 10 0 h 5 v 10 H 20 V 20 C 20 25 25 30 30 30 s 10 5 10 10 Q 45 45 50 40 t 10 0 A 10 5 30 1 0 70 40 a 5 5 0 0 1 10 0 Z"
	segs, err := parsePathData(d, 100)
	if err != nil {
		t.Fatalf("parsePathData failed: %v", err)
	}
	if len(segs) < 12 {
		t.Fatalf("expected >=12 normalized segments, got %d", len(segs))
	}
	bounds := segmentsBounds(segs)
	if !bounds.Valid || bounds.MinX > 0 || bounds.MaxX < 80 {
		t.Fatalf("unexpected path bounds: %+v", bounds)
	}

	if _, err := parsePathData(d, 3); err == nil {
		t.Fatal("expected command limit error")
	}
	if _, err := parsePathData("10 20", 10); err == nil {
		t.Fatal("expected missing initial command error")
	}
}

func TestIntrinsicSizeAndViewBox(t *testing.T) {
	t.Parallel()

	cases := []struct {
		markup string
		wantW  float64
		wantH  float64
	}{
		{`<svg width="100pt" height="50pt"></svg>`, 100, 50},
		{`<svg width="100pt" viewBox="0 0 200 100"></svg>`, 100, 50},
		{`<svg height="50pt" viewBox="0 0 200 100"></svg>`, 100, 50},
		{`<svg viewBox="0 0 64 32"></svg>`, 64, 32},
		{`<svg></svg>`, 300, 150},
	}
	for _, tc := range cases {
		doc, err := ParseString(tc.markup, DefaultLimits())
		if err != nil {
			t.Fatalf("ParseString(%q) error: %v", tc.markup, err)
		}
		w, h := doc.IntrinsicSize()
		if math.Abs(w-tc.wantW) > 1e-4 || math.Abs(h-tc.wantH) > 1e-4 {
			t.Fatalf("IntrinsicSize(%q) = (%.2f, %.2f), want (%.2f, %.2f)", tc.markup, w, h, tc.wantW, tc.wantH)
		}
	}

	vb := ViewBox{MinX: 10, MinY: 20, Width: 100, Height: 50, Valid: true}
	mMeet := computeViewBoxTransform(vb, parsePreserveAspectRatio("xMaxYMax meet"), 200, 200)
	x, y := mMeet.Apply(110, 70)
	if math.Abs(x-200) > 1e-4 || math.Abs(y-200) > 1e-4 {
		t.Fatalf("xMaxYMax meet bottom-right = (%.2f, %.2f), want (200, 200)", x, y)
	}
	mNone := computeViewBoxTransform(vb, parsePreserveAspectRatio("none"), 200, 200)
	x2, y2 := mNone.Apply(110, 70)
	if math.Abs(x2-200) > 1e-4 || math.Abs(y2-200) > 1e-4 {
		t.Fatalf("none bottom-right = (%.2f, %.2f), want (200, 200)", x2, y2)
	}
}

func TestParseAndUseLimits(t *testing.T) {
	t.Parallel()

	if _, err := ParseString(`<svg><g><g><rect width="1" height="1"/></g></g></svg>`, Limits{MaxDepth: 2}); err == nil {
		t.Fatal("expected depth limit error")
	}
	if _, err := ParseString(`<svg><rect/><rect/><rect/></svg>`, Limits{MaxNodes: 2}); err == nil {
		t.Fatal("expected node limit error")
	}

	cyclicSVG := `<svg viewBox="0 0 20 20"><defs><g id="a"><use href="#b"/></g><g id="b"><use href="#a"/></g></defs><use href="#a"/></svg>`
	doc, err := ParseString(cyclicSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString cyclic failed: %v", err)
	}
	pdf := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf, doc, 10, 10, 40, 40, Options{}); renderErr == nil || !strings.Contains(renderErr.Error(), "cycle") {
		t.Fatalf("expected cycle error, got: %v", renderErr)
	}

	bombSVG := `<svg viewBox="0 0 20 20"><defs><rect id="r" width="2" height="2"/></defs><use href="#r"/><use href="#r"/><use href="#r"/></svg>`
	bombDoc, err := ParseString(bombSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString bomb failed: %v", err)
	}
	pdf2 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf2, bombDoc, 10, 10, 40, 40, Options{Limits: Limits{MaxUseExpansions: 2}}); renderErr == nil || !strings.Contains(renderErr.Error(), "expansion limit") {
		t.Fatalf("expected expansion limit error, got: %v", renderErr)
	}
}

func TestRenderComprehensiveTier1SVGToValidPDF(t *testing.T) {
	svgMarkup := `
<svg viewBox="0 0 200 140" width="200pt" height="140pt" xmlns="http://www.w3.org/2000/svg">
  <title>Tier 1 Test</title>
  <defs>
    <linearGradient id="baseGrad">
      <stop offset="0%" stop-color="#1e40af"/>
      <stop offset="100%" stop-color="#60a5fa"/>
    </linearGradient>
    <linearGradient id="linGrad" href="#baseGrad" x1="0%" y1="0%" x2="100%" y2="100%"/>
    <radialGradient id="radGrad" cx="50%" cy="50%" r="50%">
      <stop offset="0%" stop-color="#fef08a"/>
      <stop offset="100%" stop-color="#ea580c"/>
    </radialGradient>
    <clipPath id="clipCircle">
      <circle cx="150" cy="40" r="25"/>
    </clipPath>
    <g id="badge">
      <circle cx="0" cy="0" r="6" fill="currentColor"/>
    </g>
  </defs>

  <rect x="5" y="5" width="90" height="50" rx="8" ry="8" fill="url(#linGrad)" stroke="#0f172a" stroke-width="2"/>
  <circle cx="150" cy="40" r="30" fill="url(#radGrad)" clip-path="url(#clipCircle)"/>
  <ellipse cx="40" cy="90" rx="25" ry="12" style="fill: #10b981; fill-opacity: 0.6; stroke: #065f46; stroke-width: 1.5; stroke-dasharray: 4 2"/>
  <line x1="10" y1="120" x2="90" y2="120" stroke="#334155" stroke-width="2" stroke-linecap="round"/>
  <polyline points="100,90 115,75 130,90 145,75" fill="none" stroke="#dc2626" stroke-width="2" stroke-linejoin="round"/>
  <polygon points="160,75 180,75 170,95" fill="#7c3aed" opacity="0.8"/>
  <path d="M 100 105 L 130 105 L 130 130 L 100 130 Z M 108 112 L 122 112 L 122 123 L 108 123 Z" fill="#0ea5e9" fill-rule="evenodd"/>
  <g color="#e11d48" transform="translate(160, 118) rotate(15)">
    <use href="#badge" x="0" y="0"/>
  </g>
  <svg x="175" y="108" width="20" height="20" viewBox="0 0 10 10">
    <rect x="1" y="1" width="8" height="8" fill="#14b8a6"/>
  </svg>
  <text x="50" y="34" font-size="11" font-weight="bold" fill="#ffffff" text-anchor="middle">Logo<tspan dx="3" font-style="italic">SVG</tspan></text>
  <rect x="0" y="0" width="10" height="10" display="none"/>
  <rect x="0" y="0" width="10" height="10" visibility="hidden"/>
  <filter id="ignored"/>
</svg>`

	doc, err := ParseString(svgMarkup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}

	var warnings []string
	pdf := newTestPDF()
	err = RenderToBox(context.Background(), pdf, doc, 36, 36, 200, 140, Options{
		TemplateName: "Tier1Showcase",
		DefaultFont:  FontSelection{Family: "Helvetica"},
		Warnf: func(format string, _ ...any) {
			warnings = append(warnings, format)
		},
	})
	if err != nil {
		t.Fatalf("RenderToBox failed: %v", err)
	}
	if len(warnings) == 0 {
		t.Fatal("expected warning for unsupported <filter> element")
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	pdfBytes := out.Bytes()
	if err := pdfcpuapi.Validate(t.Context(), bytes.NewReader(pdfBytes), statelessPDFCPUConfig(t), nil); err != nil {
		t.Fatalf("pdfcpu validation failed: %v", err)
	}
	for _, marker := range []string{"/Subtype /Form", "f*", "W n"} {
		if !bytes.Contains(pdfBytes, []byte(marker)) {
			t.Fatalf("expected PDF vector marker %q in output", marker)
		}
	}
}

func newTestPDF() *gofpdf.Fpdf {
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 10)
	return pdf
}
