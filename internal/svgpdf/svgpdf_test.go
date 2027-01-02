package svgpdf

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"

	pdfcpuapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"golang.org/x/image/font/gofont/goregular"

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
		got, ok := ParseColor(tc.raw)
		if ok != tc.ok {
			t.Fatalf("ParseColor(%q) ok=%v, want %v", tc.raw, ok, tc.ok)
		}
		if !ok {
			continue
		}
		if got.R != tc.r || got.G != tc.g || got.B != tc.b || math.Abs(got.A-tc.a) > 0.01 {
			t.Fatalf("ParseColor(%q) = %+v, want RGB(%d,%d,%d) A=%.2f", tc.raw, got, tc.r, tc.g, tc.b, tc.a)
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

func TestSVGZeroDashArrayNegativeRectRadiusClipUseMaskContentUnitsAndImageZeroDim(t *testing.T) {
	t.Parallel()

	// 1. All-zero stroke-dasharray normalizes to nil ("none") per SVG 1.1 §11.4 and ISO 32000-1 §8.4.3.6.
	if dashes, ok := parseValidDashArray("0, 0, 0"); !ok || dashes != nil {
		t.Fatalf("parseValidDashArray('0, 0, 0') = (%v, %v), want (nil, true)", dashes, ok)
	}

	// 2. preserveAspectRatio validates align keywords case-insensitively and falls back on bogus tokens.
	if par := parsePreserveAspectRatio("DEFER xminymax SLICE"); par.Align != "xMinYMax" || !par.Slice {
		t.Fatalf("parsePreserveAspectRatio(DEFER xminymax SLICE) = %+v", par)
	}
	if par := parsePreserveAspectRatio("xMinBogusYMax slice"); par.Align != "xMidYMid" || par.Slice {
		t.Fatalf("expected bogus preserveAspectRatio align to fall back to xMidYMid meet, got %+v", par)
	}

	// 3. End-to-end SVG exercising:
	//    - stroke-dasharray="0 0" (must not emit illegal [0.00 0.00] 0.00 d)
	//    - <rect rx="-5" ry="6"/> (negative rx ignored -> inherits ry=6 rounded corners)
	//    - <clipPath><use href="#clip-shape" x="2" y="2"/></clipPath> with clip-rule="evenodd"
	//    - <mask maskContentUnits="objectBoundingBox">
	//    - <image width="0" .../> suppressed + duplicate data-URI <image> deduplicated to 1 PDF Image XObject
	const tinyPNGDataURI = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg=="
	svgMarkup := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
  <defs>
    <path id="clip-shape" d="M 0 0 L 40 0 L 40 40 L 0 40 Z" clip-rule="evenodd"/>
    <clipPath id="cp-use"><use href="#clip-shape" x="2" y="2"/></clipPath>
    <mask id="bbox-mask" maskContentUnits="objectBoundingBox">
      <rect x="0" y="0" width="0.5" height="1" fill="#ffffff"/>
    </mask>
  </defs>
  <line x1="0" y1="5" x2="90" y2="5" stroke="#112233" stroke-dasharray="0 0"/>
  <rect x="10" y="10" width="40" height="20" rx="-5" ry="6" fill="#2563eb"/>
  <rect x="0" y="0" width="50" height="50" fill="#10b981" clip-path="url(#cp-use)"/>
  <rect x="50" y="10" width="40" height="30" fill="#ef4444" mask="url(#bbox-mask)"/>
  <image x="0" y="60" width="0" height="20" href="` + tinyPNGDataURI + `"/>
  <image x="10" y="60" width="12" height="12" href="` + tinyPNGDataURI + `"/>
  <image x="30" y="60" width="12" height="12" href="` + tinyPNGDataURI + `"/>
</svg>`

	doc, err := ParseString(svgMarkup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	pdf := newTestPDF()
	if rErr := RenderToBox(t.Context(), pdf, doc, 20, 20, 100, 100, Options{}); rErr != nil {
		t.Fatalf("RenderToBox failed: %v", rErr)
	}
	var out bytes.Buffer
	if oErr := pdf.Output(&out); oErr != nil {
		t.Fatalf("pdf.Output failed: %v", oErr)
	}
	pdfBytes := out.Bytes()
	if vErr := pdfcpuapi.Validate(t.Context(), bytes.NewReader(pdfBytes), statelessPDFCPUConfig(t), nil); vErr != nil {
		t.Fatalf("pdfcpu validation failed: %v", vErr)
	}
	if bytes.Contains(pdfBytes, []byte("[0.00 0.00]")) || bytes.Contains(pdfBytes, []byte("[0 0] 0")) {
		t.Fatal("illegal all-zero PDF dash array emitted")
	}
	if !bytes.Contains(pdfBytes, []byte("W* n")) {
		t.Fatal("expected <clipPath><use> to inherit clip-rule=evenodd (W* n)")
	}
	if rectSegs := buildRectSegments(&Node{Attrs: map[string]string{"width": "40", "height": "20", "rx": "-5", "ry": "6"}}, 100, 100); len(rectSegs) != 10 {
		t.Fatalf("expected <rect rx='-5' ry='6'> to inherit ry=6 (10 rounded segments), got %d", len(rectSegs))
	}
	if !bytes.Contains(pdfBytes, []byte(" c\n")) && !bytes.Contains(pdfBytes, []byte(" c ")) {
		t.Fatal("expected <rect rx='-5' ry='6'> to emit cubic Bezier corners in PDF stream")
	}
	// One RGBA PNG embeds 1 RGB Image + 1 alpha /SMask Image = 2 /Subtype /Image objects total
	// (instead of 6 when width=0 was rendered and duplicate data URIs were not deduplicated).
	if count := bytes.Count(pdfBytes, []byte("/Subtype /Image")); count != 2 {
		t.Fatalf("expected deduplicated RGBA data-URI <image> (with width=0 skipped) to embed 2 /Subtype /Image objects (RGB + SMask), got %d", count)
	}
}

func TestSVGTextTspanInterleavingChunkAnchorAndImportantStyles(t *testing.T) {
	t.Parallel()

	svgMarkup := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 120">
  <style>.imp-fill { fill: #2563eb !important; }</style>
  <rect class="imp-fill" x="5" y="5" width="20" height="10" style="stroke: #dc2626 !important; stroke-width: 1"/>
  <text x="10" y="35">Hello <tspan font-weight="bold">World</tspan>!</text>
  <text x="100" y="65" text-anchor="middle">
    Logo <tspan font-style="italic">  SVG  </tspan>
  </text>
  <text x="10" y="90">LineA<tspan x="10" y="108">LineB</tspan></text>
</svg>`

	doc, err := ParseString(svgMarkup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	pdf := newTestPDF()
	if rErr := RenderToBox(t.Context(), pdf, doc, 0, 0, 200, 120, Options{}); rErr != nil {
		t.Fatalf("RenderToBox failed: %v", rErr)
	}
	var out bytes.Buffer
	if oErr := pdf.Output(&out); oErr != nil {
		t.Fatalf("pdf.Output failed: %v", oErr)
	}
	pdfBytes := out.Bytes()
	if vErr := pdfcpuapi.Validate(t.Context(), bytes.NewReader(pdfBytes), statelessPDFCPUConfig(t), nil); vErr != nil {
		t.Fatalf("pdfcpu validation failed: %v", vErr)
	}
	stream := string(pdfBytes)

	// Verify interleaved <text>/<tspan> source order: "(Hello )" -> "(World)" -> "(!)".
	idxHello := strings.Index(stream, "(Hello )")
	idxWorld := strings.Index(stream, "(World)")
	idxBang := strings.Index(stream, "(!)")
	if idxHello < 0 || idxWorld <= idxHello || idxBang <= idxWorld {
		t.Fatalf("expected source-order runs '(Hello )' < '(World)' < '(!)', indices=(%d, %d, %d)\n%s", idxHello, idxWorld, idxBang, stream)
	}

	// Verify SVG 1.1 §10.15 cross-run whitespace collapse ("(Logo )" + "(SVG)" with no trailing space)
	// and !important style parsing (#2563eb -> 0.145 0.388 0.922 rg).
	if !strings.Contains(stream, "(Logo )") || !strings.Contains(stream, "(SVG)") || !strings.Contains(stream, "(LineA)") || !strings.Contains(stream, "(LineB)") {
		t.Fatalf("missing expected SVG text chunks in stream:\n%s", stream)
	}
	if !strings.Contains(stream, "0.145 0.388 0.922 rg") {
		t.Fatalf("expected !important fill #2563eb in stream:\n%s", stream)
	}
}

func TestSVGGradientStopClampingZeroMarkerSuppressionAndPolygonBisectors(t *testing.T) {
	t.Parallel()

	// 1. SVG 1.1 §13.2.4: stop offsets clamp upward to preceding max rather than sorting.
	stops := buildColorStops([]GradientStop{
		{Offset: 0.6, Color: Color{R: 255, G: 0, B: 0, A: 1}, Opacity: 1},
		{Offset: 0.2, Color: Color{R: 0, G: 0, B: 255, A: 1}, Opacity: 1},
	}, Color{})
	// Expected: pad 0.0 (red), stop 0.6 (red), clamped stop 0.6 (blue), pad 1.0 (blue).
	if len(stops) != 4 || stops[1].Position != 0.6 || stops[1].R != 255 || stops[2].Position != 0.6 || stops[2].B != 255 {
		t.Fatalf("unexpected clamped gradient stops: %+v", stops)
	}

	// 2. Closed polygon start/end vertex bisector: right triangle (0,0)->(10,0)->(0,10)->Z
	// has incoming closing angle -90° (upward) and outgoing first angle 0° (rightward) -> bisector -45°.
	polySegs, err := buildPolySegments("0,0 10,0 0,10", true, 16)
	if err != nil {
		t.Fatalf("buildPolySegments failed: %v", err)
	}
	verts := extractMarkerVertices(polySegs)
	if len(verts) < 2 || !verts[0].hasIn || !verts[0].hasOut {
		t.Fatalf("expected closed polygon start vertex to have both in and out tangents: %+v", verts)
	}
	if bisector := vertexBisectorAngle(verts[0]); bisector < -45.01 || bisector > -44.99 {
		t.Fatalf("closed polygon start bisector = %v, want -45", bisector)
	}

	// 3. <marker markerWidth="0"> disables rendering per SVG 1.1 §11.6.2.
	zeroMarkerSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 50 50">
  <defs>
    <marker id="zero-m" markerWidth="0" markerHeight="6" orient="auto">
      <circle cx="3" cy="3" r="3" fill="#ff0000"/>
    </marker>
  </defs>
  <line x1="5" y1="25" x2="45" y2="25" stroke="#000000" marker-end="url(#zero-m)"/>
</svg>`
	doc, err := ParseString(zeroMarkerSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString(zeroMarkerSVG) failed: %v", err)
	}
	if mk := doc.Markers["zero-m"]; mk == nil || !mk.Disabled {
		t.Fatal("expected markerWidth='0' to mark Marker.Disabled = true")
	}
	pdf := newTestPDF()
	if rErr := RenderToBox(t.Context(), pdf, doc, 0, 0, 50, 50, Options{}); rErr != nil {
		t.Fatalf("RenderToBox(zeroMarkerSVG) failed: %v", rErr)
	}
	var out bytes.Buffer
	if oErr := pdf.Output(&out); oErr != nil {
		t.Fatalf("pdf.Output failed: %v", oErr)
	}
	if bytes.Contains(out.Bytes(), []byte("1 0 0 rg")) {
		t.Fatal("disabled markerWidth=0 marker should not render its red circle")
	}
}

func TestTransformExactArgCountsMatrixInverseAndZeroAlloc(t *testing.T) {
	validTransforms := []string{
		"translate(10)",
		"translate(10, 20)",
		"scale(2)",
		"scale(2, 3)",
		"rotate(45)",
		"rotate(45, 10, 20)",
		"skewX(30)",
		"skewY(15)",
		"matrix(1 0 0 1 5 6)",
	}
	for _, raw := range validTransforms {
		if _, ok := ParseTransform(raw); !ok {
			t.Errorf("expected valid SVG 1.1 §7.6 transform %q to parse", raw)
		}
	}

	invalidTransforms := []string{
		"translate()",
		"translate(1 2 3)",
		"scale(1 2 3)",
		"rotate(45 10)",
		"rotate(45 10 20 30)",
		"skewX(10 20)",
		"skewY(10 20)",
		"matrix(1 0 0 1 5)",
		"matrix(1 0 0 1 5 6 7)",
	}
	for _, raw := range invalidTransforms {
		if _, ok := ParseTransform(raw); ok {
			t.Errorf("expected non-conformant SVG 1.1 §7.6 transform %q to be rejected", raw)
		}
	}

	allocs := testing.AllocsPerRun(100, func() {
		if _, ok := ParseTransform("translate(10 20) rotate(45 5 5) scale(0.5)"); !ok {
			t.Fatal("compound ParseTransform failed")
		}
	})
	if allocs != 0 {
		t.Fatalf("ParseTransform heap allocs = %v, want 0", allocs)
	}

	compound, ok := ParseTransform("translate(12, -8) rotate(33, 4, 5) scale(2, 0.5) skewX(20)")
	if !ok {
		t.Fatal("expected compound matrix to parse")
	}
	inv, invertible := compound.Inverse()
	if !invertible {
		t.Fatal("expected non-singular compound matrix to be invertible")
	}
	prod := compound.Mul(inv)
	const eps = 1e-9
	if prod.A < 1-eps || prod.A > 1+eps || prod.D < 1-eps || prod.D > 1+eps ||
		prod.B < -eps || prod.B > eps || prod.C < -eps || prod.C > eps ||
		prod.E < -eps || prod.E > eps || prod.F < -eps || prod.F > eps {
		t.Fatalf("m.Mul(m.Inverse()) = %+v, want identity", prod)
	}
	if singular, ok := ParseTransform("scale(0)"); !ok {
		t.Fatal("scale(0) should parse")
	} else if _, invOK := singular.Inverse(); invOK {
		t.Fatal("singular scale(0) matrix must not be invertible")
	}
}

func TestPatternTransformInverseBoundsCoverShrunkAndSingularTiles(t *testing.T) {
	// With patternTransform="scale(0.25)", filling a [0, 100] x [0, 40] rect requires
	// tiling pattern space up to X=400 (20 columns of 20-wide tiles), not stopping at X=100.
	svgRaw := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 40">
  <defs>
    <pattern id="shrunk" width="20" height="20" patternUnits="userSpaceOnUse" patternTransform="scale(0.25)">
      <rect x="0" y="0" width="10" height="10" fill="#00ff00"/>
    </pattern>
    <pattern id="singular" width="10" height="10" patternUnits="userSpaceOnUse" patternTransform="scale(0)">
      <rect x="0" y="0" width="5" height="5" fill="#ff0000"/>
    </pattern>
  </defs>
  <rect x="0" y="0" width="100" height="20" fill="url(#shrunk)"/>
  <rect x="0" y="20" width="100" height="20" fill="url(#singular)"/>
</svg>`
	doc, err := ParseString(svgRaw, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	pdf := newTestPDF()
	if err := RenderToBox(t.Context(), pdf, doc, 0, 0, 100, 40, Options{}); err != nil {
		t.Fatalf("RenderToBox failed: %v", err)
	}
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	stream := out.String()
	// Tile column 19 starts at X = 380 in pattern space ("1 0 0 1 380 0 cm").
	if !strings.Contains(stream, "1 0 0 1 380 0 cm") {
		t.Fatal("expected inverse-transformed pattern tiles extending to X=380 in PDF stream")
	}
	// Singular scale(0) pattern must be skipped cleanly without emitting its red fill.
	if strings.Contains(stream, "1.000 0.000 0.000 rg") || strings.Contains(stream, "1 0 0 rg") {
		t.Fatal("singular patternTransform=scale(0) should be skipped without rendering")
	}
}

func TestSVGGradientSingleStopGreenAspectRatioValidationAndCP1252Text(t *testing.T) {
	// 1. buildColorStops clamps [-0.25, 1.5] to [0, 1] and preserves Green channel on NaN single-stop edge case.
	stops := buildColorStops([]GradientStop{
		{Offset: -0.25, Color: Color{R: 10, G: 200, B: 30, A: 1}, Opacity: 1},
		{Offset: 1.5, Color: Color{R: 40, G: 50, B: 220, A: 1}, Opacity: 1},
	}, Color{})
	if len(stops) != 2 || stops[0].Position != 0 || stops[1].Position != 1 {
		t.Fatalf("unexpected clamped stops: %+v", stops)
	}
	nanStops := buildColorStops([]GradientStop{
		{Offset: math.NaN(), Color: Color{R: 12, G: 180, B: 45, A: 1}, Opacity: 1},
	}, Color{})
	if len(nanStops) < 2 || nanStops[1].G != 180 || nanStops[1].R != 12 || nanStops[1].B != 45 {
		t.Fatalf("single-stop gradient corrupted RGB channels: %+v", nanStops)
	}

	// 2. SVG 1.1 §7.8 preserveAspectRatio validation.
	if par := parsePreserveAspectRatio("defer xMinYMax slice"); par.Align != "xMinYMax" || !par.Slice {
		t.Fatalf("unexpected valid preserveAspectRatio: %+v", par)
	}
	if par := parsePreserveAspectRatio("none slice"); par.Align != "none" || par.Slice {
		t.Fatalf("expected 'none slice' to keep Slice=false, got %+v", par)
	}
	for _, invalid := range []string{"xMinYMin bogus", "xMidYMid slice extra", "defer"} {
		if par := parsePreserveAspectRatio(invalid); par.Align != defaultAspectAlign || par.Slice {
			t.Errorf("parsePreserveAspectRatio(%q) = %+v, want default xMidYMid meet", invalid, par)
		}
	}

	// 3. Built-in non-UTF8 PDF font encodes € and ä via CP-1252 in <text> and <textPath>
	// (including whitespace collapsing in <textPath>), while custom UTF-8 font keeps UTF-8.
	svgText := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 60">
  <defs><path id="tp" d="M 10 45 L 190 45"/></defs>
  <text x="10" y="20">100 € — März</text>
  <text><textPath href="#tp">
    €
    ä
  </textPath></text>
</svg>`
	doc, err := ParseString(svgText, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	corePDF := newTestPDF()
	if rErr := RenderToBox(t.Context(), corePDF, doc, 0, 0, 200, 60, Options{
		DefaultFont: FontSelection{Family: "Helvetica"},
	}); rErr != nil {
		t.Fatalf("RenderToBox(core font) failed: %v", rErr)
	}
	var coreBuf bytes.Buffer
	if oErr := corePDF.Output(&coreBuf); oErr != nil {
		t.Fatalf("corePDF.Output failed: %v", oErr)
	}
	coreBytes := coreBuf.Bytes()
	if bytes.Contains(coreBytes, []byte("\xe2\x82\xac")) {
		t.Fatal("built-in core font emitted raw multi-byte UTF-8 for '€' instead of CP-1252 0x80")
	}
	if !bytes.Contains(coreBytes, []byte("100 \x80 \x97 M\xe4rz")) {
		t.Fatal("expected CP-1252 encoded '100 € — März' in core-font SVG stream")
	}

	utf8PDF := newTestPDF()
	utf8PDF.AddUTF8FontFromBytes("GoRegular", "", goregular.TTF)
	if rErr := RenderToBox(t.Context(), utf8PDF, doc, 0, 0, 200, 60, Options{
		DefaultFont: FontSelection{Family: "GoRegular"},
	}); rErr != nil {
		t.Fatalf("RenderToBox(UTF-8 font) failed: %v", rErr)
	}
	var utf8Buf bytes.Buffer
	if oErr := utf8PDF.Output(&utf8Buf); oErr != nil {
		t.Fatalf("utf8PDF.Output failed: %v", oErr)
	}
	if utf8Buf.Len() == 0 {
		t.Fatal("expected non-empty UTF-8 SVG PDF output")
	}
}

func TestCSSColorHSLZeroAllocAndSVGPaintServerFallbacks(t *testing.T) {
	hslCases := []struct {
		raw     string
		r, g, b uint8
		a       float64
	}{
		{"hsl(0, 100%, 50%)", 255, 0, 0, 1},
		{"hsl(120deg, 100%, 50%)", 0, 255, 0, 1},
		{"hsl(240 100% 50% / 50%)", 0, 0, 255, 0.5},
		{"hsla(-120, 100%, 50%, 0.25)", 0, 0, 255, 0.25},
		{"hsl(0.5turn 100% 50%)", 0, 255, 255, 1},
		{"hsl(200grad 100% 50%)", 0, 255, 255, 1},
		{"hsl(0, 0%, 100%)", 255, 255, 255, 1},
		{"hsl(0, 0%, 0%)", 0, 0, 0, 1},
	}
	for _, tc := range hslCases {
		got, ok := ParseColor(tc.raw)
		if !ok || got.R != tc.r || got.G != tc.g || got.B != tc.b || math.Abs(got.A-tc.a) > 1e-6 {
			t.Errorf("ParseColor(%q) = (%+v, %v), want (%d,%d,%d,%v, true)", tc.raw, got, ok, tc.r, tc.g, tc.b, tc.a)
		}
	}
	for _, invalid := range []string{"hsl(10, 50, 50%)", "hsl(10, 50%, 50%) extra", "rgb(10, 20)", "rgba(1,2,3,4,5)"} {
		if _, ok := ParseColor(invalid); ok {
			t.Errorf("ParseColor(%q) unexpectedly succeeded", invalid)
		}
	}

	allocs := testing.AllocsPerRun(100, func() {
		if _, ok := ParseColor("hsl(210deg 80% 50% / 75%)"); !ok {
			t.Fatal("hsl ParseColor failed")
		}
		if _, ok := ParseColor("rgba(10, 20, 30, 0.5)"); !ok {
			t.Fatal("rgba ParseColor failed")
		}
	})
	if allocs != 0 {
		t.Fatalf("ParseColor(hsl/rgba) heap allocs = %v, want 0", allocs)
	}

	// SVG 1.1 §11.2 <funciri> [ none | currentColor | <color> ] fallback paints.
	if _, ok := parsePaint("url(#missing) invalid-token"); ok {
		t.Fatal("expected invalid <funciri> fallback token to be rejected")
	}
	fallbackSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 20" color="#ff00ff">
  <rect x="0" y="0" width="20" height="20" fill="url(#missing) #00ff00" stroke="url(#missing) #0000ff" stroke-width="1"/>
  <rect x="20" y="0" width="20" height="20" fill="url(#missing) currentColor"/>
  <rect x="40" y="0" width="20" height="20" fill="url(#missing) none"/>
</svg>`
	doc, err := ParseString(fallbackSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString(fallbackSVG) failed: %v", err)
	}
	pdf := newTestPDF()
	if rErr := RenderToBox(t.Context(), pdf, doc, 0, 0, 60, 20, Options{}); rErr != nil {
		t.Fatalf("RenderToBox(fallbackSVG) failed: %v", rErr)
	}
	var out bytes.Buffer
	if oErr := pdf.Output(&out); oErr != nil {
		t.Fatalf("pdf.Output failed: %v", oErr)
	}
	stream := out.String()
	if !strings.Contains(stream, "0 1 0 rg") || !strings.Contains(stream, "0 0 1 RG") || !strings.Contains(stream, "1 0 1 rg") {
		t.Fatalf("expected SVG 1.1 §11.2 fallback fill (#00ff00 & currentColor #ff00ff) and stroke (#0000ff) in stream:\n%s", stream)
	}
}

func TestSVGStyleAndInlineImportantCascadePrecedence(t *testing.T) {
	svgMarkup := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 20">
  <style>
    .box { fill: #00ff00 !important; }
    .box { fill: #ff0000; }
  </style>
  <rect id="r1" class="box" x="0" y="0" width="20" height="20" style="fill: #0000ff"/>
  <rect id="r2" class="box" x="20" y="0" width="20" height="20" style="fill: #ff00ff !important"/>
  <rect id="plain" x="40" y="0" width="20" height="20" fill="#112233"/>
</svg>`
	doc, err := ParseString(svgMarkup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if got := doc.DefsByID["r1"].prop("fill"); got != "#00ff00" {
		t.Fatalf("expected <style> !important (#00ff00) to beat later <style> and normal inline style on #r1, got %q", got)
	}
	if got := doc.DefsByID["r2"].prop("fill"); got != "#ff00ff" {
		t.Fatalf("expected inline style !important (#ff00ff) to beat <style> !important on #r2, got %q", got)
	}
	plain := doc.DefsByID["plain"]
	if plain == nil || plain.ImportantMap != nil {
		t.Fatal("expected plain SVG element without !important to keep ImportantMap == nil")
	}
}

func TestSVGPathInitialMovetoStrictViewBoxDashUnitsAndPolyTruncation(t *testing.T) {
	// 1. SVG 1.1 §8.3.2: non-empty <path d="..."> must begin with M or m.
	for _, badPath := range []string{"L 10 10", "Z", "C 0 0 5 5 10 10", "H 20"} {
		if _, err := parsePathData(badPath, 64); err == nil {
			t.Errorf("parsePathData(%q) unexpectedly accepted path not starting with moveto", badPath)
		}
	}
	if segs, err := parsePathData("m 10 20 5 5", 64); err != nil || len(segs) != 2 || segs[1].x != 15 || segs[1].y != 25 {
		t.Fatalf("parsePathData('m 10 20 5 5') = (%+v, %v)", segs, err)
	}
	if segs := splitArcToCubics(0, 0, 10, 10, 1, 0, 0, 1e20); len(segs) > maxArcCubicSegments {
		t.Fatalf("splitArcToCubics(huge dTheta) = %d segs, want <= %d", len(segs), maxArcCubicSegments)
	}

	// 2. SVG 1.1 §7.7: strict zero-alloc parseViewBox rejects trailing units and garbage tokens.
	for _, invalidVB := range []string{"0 0 100px 50px", "foo 0 0 100 50", "0 0 100 50 60", "0 0 0 50"} {
		if vb := parseViewBox(invalidVB); vb.Valid {
			t.Errorf("parseViewBox(%q) unexpectedly succeeded: %+v", invalidVB, vb)
		}
	}
	vbAllocs := testing.AllocsPerRun(100, func() {
		if vb := parseViewBox("0, -10, 200.5, 100.25"); !vb.Valid || vb.Width != 200.5 {
			t.Fatalf("unexpected parseViewBox: %+v", vb)
		}
	})
	if vbAllocs != 0 {
		t.Fatalf("parseViewBox heap allocs = %v, want 0", vbAllocs)
	}

	// 3. SVG 1.1 §11.4: stroke-dasharray supports <length> units and <percentage>s, and rejects garbage tokens.
	if _, ok := parseValidDashArrayWithRef("4 bogus 2", 100); ok {
		t.Fatal("expected stroke-dasharray with invalid token to be rejected")
	}
	dashes, ok := parseValidDashArrayWithRef("6pt, 10%, 4px", 50)
	if !ok || len(dashes) != 3 || dashes[0] != 6 || dashes[1] != 5 || dashes[2] != 4 {
		t.Fatalf("parseValidDashArrayWithRef('6pt, 10%%, 4px', 50) = (%v, %v), want [6 5 4]", dashes, ok)
	}

	// 4. SVG 1.1 §9.8.1: <polygon>/<polyline> points truncate at the first invalid coordinate
	// and drop a trailing odd coordinate.
	truncSegs, err := buildPolySegments("0,0 20,0 20,20 bad 40,40", true, 64)
	if err != nil || len(truncSegs) != 4 || truncSegs[2].x != 20 || truncSegs[2].y != 20 || truncSegs[3].kind != segClose {
		t.Fatalf("expected 3 vertices + close before invalid token, got (%+v, %v)", truncSegs, err)
	}
	oddSegs, err := buildPolySegments("0,0 20,10 99", false, 64)
	if err != nil || len(oddSegs) != 2 || oddSegs[1].x != 20 || oddSegs[1].y != 10 {
		t.Fatalf("expected trailing odd coordinate to be dropped, got (%+v, %v)", oddSegs, err)
	}
}
