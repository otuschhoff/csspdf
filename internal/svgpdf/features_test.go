package svgpdf

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	pdfcpuapi "github.com/pdfcpu/pdfcpu/pkg/api"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 0x1D, G: 0x4E, B: 0xD8, A: 0xFF})
	img.Set(1, 0, color.RGBA{R: 0x10, G: 0xB9, B: 0x81, A: 0xFF})
	img.Set(0, 1, color.RGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF})
	img.Set(1, 1, color.RGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestEmbeddedStyleCascade(t *testing.T) {
	t.Parallel()

	markup := `
<svg viewBox="0 0 100 50">
  <style>
    rect { fill: #112233; stroke-width: 2; }
    .accent { fill: #445566; }
    #override { fill: #778899; }
  </style>
  <rect id="a" width="20" height="20" fill="#000000"/>
  <rect id="b" class="accent" width="20" height="20"/>
  <rect id="override" class="accent" style="fill: #aabbcc" width="20" height="20"/>
</svg>`

	doc, err := ParseString(markup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if got := doc.DefsByID["a"].prop("fill"); got != "#112233" {
		t.Fatalf("expected <style> rule to override presentation attr, got %q", got)
	}
	if got := doc.DefsByID["b"].prop("fill"); got != "#445566" {
		t.Fatalf("expected .accent rule, got %q", got)
	}
	if got := doc.DefsByID["override"].prop("fill"); got != "#aabbcc" {
		t.Fatalf("expected inline style to override <style>, got %q", got)
	}
}

func TestRenderTier2FeaturesToValidPDF(t *testing.T) {
	pngBytes := makeTinyPNG(t)
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	svgMarkup := `
<svg viewBox="0 0 320 220" width="320pt" height="220pt" xmlns="http://www.w3.org/2000/svg">
  <style>
    .arrow { stroke: #1e293b; stroke-width: 2; fill: none; marker-start: url(#dot); marker-mid: url(#dot); marker-end: url(#arrowHead); }
    .curved-label { font-size: 10; fill: #0f172a; }
  </style>
  <defs>
    <marker id="arrowHead" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
      <path d="M 0 0 L 10 5 L 0 10 z" fill="#dc2626"/>
    </marker>
    <marker id="dot" viewBox="0 0 6 6" refX="3" refY="3" markerWidth="4" markerHeight="4" markerUnits="userSpaceOnUse" orient="0">
      <circle cx="3" cy="3" r="2.5" fill="#2563eb"/>
    </marker>

    <pattern id="baseStripes" width="8" height="8" patternUnits="userSpaceOnUse">
      <rect width="8" height="8" fill="#f8fafc"/>
      <line x1="0" y1="0" x2="8" y2="8" stroke="#94a3b8" stroke-width="1"/>
    </pattern>
    <pattern id="stripes" href="#baseStripes" patternTransform="rotate(15)"/>

    <symbol id="star" viewBox="0 0 20 20">
      <polygon points="10,1 13,7 19,8 14,12 16,19 10,15 4,19 6,12 1,8 7,7" fill="#f59e0b"/>
    </symbol>

    <mask id="windowMask" maskUnits="userSpaceOnUse" x="10" y="130" width="80" height="60">
      <rect x="10" y="130" width="80" height="60" fill="#000000"/>
      <circle cx="50" cy="160" r="24" fill="#ffffff"/>
    </mask>

    <path id="curvePath" d="M 110 185 C 150 140 230 140 280 185"/>
  </defs>

  <!-- Pattern fill -->
  <rect x="10" y="10" width="90" height="50" fill="url(#stripes)" stroke="#334155" stroke-width="1"/>

  <!-- Markers on polyline and cubic path -->
  <polyline class="arrow" points="120,25 180,55 240,20 295,50"/>
  <path d="M 120 90 C 160 65 220 115 280 85" fill="none" stroke="#0f766e" stroke-width="1.5" marker-start="url(#arrowHead)" marker-end="url(#arrowHead)"/>

  <!-- Symbol with viewBox + explicit width/height -->
  <use href="#star" x="15" y="75" width="32" height="32"/>
  <use href="#star" x="55" y="75" width="20" height="20"/>

  <!-- Mask -->
  <rect x="10" y="130" width="80" height="60" fill="#6366f1" mask="url(#windowMask)"/>

  <!-- Embedded data URI image + confined loader image + blocked external image -->
  <image x="255" y="120" width="24" height="24" href="` + dataURI + `" opacity="0.9"/>
  <image x="285" y="120" width="24" height="24" href="confined-icon.png" preserveAspectRatio="xMidYMid meet"/>
  <image x="285" y="150" width="20" height="20" href="https://example.com/blocked.png"/>

  <!-- Text along curved path -->
  <text class="curved-label" text-anchor="middle">
    <textPath href="#curvePath" startOffset="50%">Curved Vector Label</textPath>
  </text>
</svg>`

	doc, err := ParseString(svgMarkup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}

	var warnings []string
	pdf := newTestPDF()
	err = RenderToBox(context.Background(), pdf, doc, 36, 36, 320, 220, Options{
		TemplateName: "Tier2Showcase",
		DefaultFont:  FontSelection{Family: "Helvetica"},
		ImageLoader: func(href string) (ImageResource, error) {
			if href == "confined-icon.png" {
				return ImageResource{Name: href, Type: "PNG", Data: pngBytes}, nil
			}
			return ImageResource{}, nil
		},
		Warnf: func(format string, _ ...any) {
			warnings = append(warnings, format)
		},
	})
	if err != nil {
		t.Fatalf("RenderToBox failed: %v", err)
	}
	if len(warnings) == 0 {
		t.Fatal("expected warning for blocked external https:// image href")
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		t.Fatalf("pdf.Output failed: %v", err)
	}
	pdfBytes := out.Bytes()
	if err := pdfcpuapi.Validate(t.Context(), bytes.NewReader(pdfBytes), statelessPDFCPUConfig(t), nil); err != nil {
		t.Fatalf("pdfcpu validation failed: %v", err)
	}
	if !bytes.Contains(pdfBytes, []byte("/Subtype /Form")) {
		t.Fatal("expected /Subtype /Form XObject")
	}
	if !bytes.Contains(pdfBytes, []byte("/Subtype /Image")) {
		t.Fatal("expected embedded /Subtype /Image from <image> element")
	}
}

func TestPatternTileLimitAndMarkerCycle(t *testing.T) {
	t.Parallel()

	manyTilesSVG := `
<svg viewBox="0 0 100 100">
  <defs>
    <pattern id="tiny" width="1" height="1" patternUnits="userSpaceOnUse">
      <rect width="1" height="1" fill="#000"/>
    </pattern>
  </defs>
  <rect width="100" height="100" fill="url(#tiny)"/>
</svg>`

	doc, err := ParseString(manyTilesSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	var warned bool
	pdf := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf, doc, 0, 0, 100, 100, Options{
		Limits: Limits{MaxPatternTiles: 10},
		Warnf: func(format string, _ ...any) {
			if strings.Contains(format, "tile count capped") {
				warned = true
			}
		},
	}); renderErr != nil {
		t.Fatalf("RenderToBox failed: %v", renderErr)
	}
	if !warned {
		t.Fatal("expected tile cap warning")
	}

	cyclicMarkerSVG := `
<svg viewBox="0 0 20 20">
  <defs>
    <marker id="m1" markerWidth="4" markerHeight="4">
      <line x1="0" y1="0" x2="4" y2="4" stroke="#000" marker-end="url(#m1)"/>
    </marker>
  </defs>
  <line x1="0" y1="10" x2="20" y2="10" stroke="#000" marker-end="url(#m1)"/>
</svg>`
	cDoc, err := ParseString(cyclicMarkerSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString cyclic marker failed: %v", err)
	}
	pdf2 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf2, cDoc, 0, 0, 20, 20, Options{}); renderErr == nil || !strings.Contains(renderErr.Error(), "cycle") {
		t.Fatalf("expected marker cycle error, got: %v", renderErr)
	}
}

func TestSVGSecurityBudgetsAndContextCancellation(t *testing.T) {
	t.Parallel()

	// Malformed <style> prelude with stray semicolon must not hang douceur.
	malformedStyle := `<svg viewBox="0 0 10 10"><style>rect; { fill: red; }</style><rect id="r" width="10" height="10" fill="#123456"/></svg>`
	malformedDoc, parseErr := ParseString(malformedStyle, DefaultLimits())
	if parseErr != nil {
		t.Fatalf("ParseString malformedStyle failed: %v", parseErr)
	}
	if got := malformedDoc.DefsByID["r"].prop("fill"); got != "#123456" {
		t.Fatalf("expected presentation fill #123456 when <style> prelude is invalid, got %q", got)
	}

	// Style byte budget
	bigStyle := `<svg viewBox="0 0 10 10"><style>` + strings.Repeat("rect{fill:#000}", 20) + `</style><rect width="10" height="10"/></svg>`
	if _, err := ParseString(bigStyle, Limits{MaxStyleBytes: 32}); err == nil || !strings.Contains(err.Error(), "bytes limit") {
		t.Fatalf("expected style byte limit error, got: %v", err)
	}

	// Image pixel budget (2x2 = 4 pixels > limit 2)
	pngBytes := makeTinyPNG(t)
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	imgSVG := `<svg viewBox="0 0 10 10"><image width="10" height="10" href="` + dataURI + `"/></svg>`
	imgDoc, err := ParseString(imgSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString imgSVG failed: %v", err)
	}
	pdf := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf, imgDoc, 0, 0, 10, 10, Options{Limits: Limits{MaxImagePixels: 2}}); renderErr == nil || !strings.Contains(renderErr.Error(), "max pixels") {
		t.Fatalf("expected max pixels error, got: %v", renderErr)
	}

	// Malformed / whitespace-prefixed data URIs must not panic.
	for _, badURI := range []string{"", "x,y", "data:,", "   data:,", "data:image/png,raw", "data:image/png;base64,not-valid-b64!"} {
		if _, decErr := decodeDataURIImage(badURI, 1024); decErr == nil {
			t.Errorf("expected error for malformed data URI %q", badURI)
		}
	}
	if _, decErr := decodeDataURIImage("   "+dataURI, 1024); decErr != nil {
		t.Errorf("expected whitespace-prefixed valid data URI to decode, got: %v", decErr)
	}

	// Canceled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	simpleDoc, err := ParseString(`<svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString simpleDoc failed: %v", err)
	}
	pdf2 := newTestPDF()
	if renderErr := RenderToBox(ctx, pdf2, simpleDoc, 0, 0, 10, 10, Options{}); !errors.Is(renderErr, context.Canceled) {
		t.Fatalf("expected context.Canceled error, got: %v", renderErr)
	}

	// Polygon/polyline points must honor MaxPathCommands to prevent DoS.
	polySVG := `<svg viewBox="0 0 100 100"><polygon points="0,0 10,0 10,10 0,10 5,5"/></svg>`
	polyDoc, err := ParseString(polySVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString polySVG failed: %v", err)
	}
	pdf3 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf3, polyDoc, 0, 0, 100, 100, Options{Limits: Limits{MaxPathCommands: 3}}); renderErr == nil || !strings.Contains(renderErr.Error(), "points limit exceeded") {
		t.Fatalf("expected poly points limit error, got: %v", renderErr)
	}

	// Negative dash lengths must be rejected per SVG 1.1 §11.4, and oversized dash lists bounded.
	if _, ok := parseValidDashArray("4, -2"); ok {
		t.Fatal("expected negative stroke-dasharray to be rejected")
	}
	if _, ok := parseValidDashArray(strings.Repeat("2 ", maxDashArrayEntries+5)); ok {
		t.Fatal("expected oversized stroke-dasharray to be rejected")
	}
	if dashes, ok := parseValidDashArray("4, 2, 1"); !ok || len(dashes) != 3 {
		t.Fatalf("expected valid stroke-dasharray [4 2 1], got %v ok=%v", dashes, ok)
	}

	// Radial gradient with gradientTransform must render without error.
	rgSVG := `<svg viewBox="0 0 100 100"><defs><radialGradient id="rg" gradientTransform="translate(0.1 0.1) scale(0.8)"><stop offset="0" stop-color="#fff"/><stop offset="1" stop-color="#000"/></radialGradient></defs><rect width="100" height="100" fill="url(#rg)"/></svg>`
	rgDoc, err := ParseString(rgSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString rgSVG failed: %v", err)
	}
	pdf4 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf4, rgDoc, 0, 0, 100, 100, Options{}); renderErr != nil {
		t.Fatalf("RenderToBox radialGradient with gradientTransform failed: %v", renderErr)
	}

	// Non-finite values (NaN/Inf) must be rejected across SVG color, opacity, gradient, and marker parsers.
	for _, bad := range []string{"NaN", "Inf", "-Inf", "NaN%", "Inf%"} {
		if _, ok := parseRGBChannel(bad); ok {
			t.Errorf("parseRGBChannel(%q) unexpectedly accepted non-finite input", bad)
		}
		if _, ok := parseAlphaValue(bad); ok {
			t.Errorf("parseAlphaValue(%q) unexpectedly accepted non-finite input", bad)
		}
		if _, ok := parseGradientCoord(bad); ok {
			t.Errorf("parseGradientCoord(%q) unexpectedly accepted non-finite input", bad)
		}
	}
	if clampUnit(math.NaN()) != 0 || clampByte(math.NaN()) != 0 {
		t.Fatal("clampUnit/clampByte failed to clamp NaN to 0")
	}
	if got := resolveMarkerAngle("NaNdeg", markerVertex{}, false); got != 0 {
		t.Fatalf("resolveMarkerAngle(NaNdeg) = %v, want 0", got)
	}
	if got := resolveMarkerAngle("Inf", markerVertex{}, false); got != 0 {
		t.Fatalf("resolveMarkerAngle(Inf) = %v, want 0", got)
	}

	// Microscopic SVG pattern tiles and extreme arc radii must terminate safely without overflow or DoS.
	if _, _, ok := computePatternTileRange(0, 100, 0, 1e-20, 64); ok {
		t.Fatal("expected computePatternTileRange to reject overflowing microscopic tile size")
	}
	if segs := splitArcToCubics(0, 0, 10, 10, 1, 0, 0, math.NaN()); len(segs) != 0 {
		t.Fatalf("expected nil segments for NaN dTheta, got %d", len(segs))
	}
	if segs := arcToCubicSegments(0, 0, 1e308, 1e308, 0, false, true, 10, 10); len(segs) > 4 {
		t.Fatalf("unexpected arc segment count for extreme radius: %d", len(segs))
	}
	tinyPatSVG := `<svg viewBox="0 0 100 100"><defs><pattern id="tp" patternUnits="userSpaceOnUse" width="1e-20" height="1e-20"><rect width="1" height="1" fill="#000"/></pattern></defs><rect width="100" height="100" fill="url(#tp)"/></svg>`
	tinyPatDoc, err := ParseString(tinyPatSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString tinyPatSVG failed: %v", err)
	}
	pdf5 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf5, tinyPatDoc, 0, 0, 100, 100, Options{}); renderErr != nil {
		t.Fatalf("RenderToBox microscopic pattern failed: %v", renderErr)
	}

	// Singular skew angles, overflowing transforms, post-scale length overflows, and microscopic viewBox must stay finite.
	for _, badTransform := range []string{"skewX(90)", "skewY(-90)", "skewX(270)"} {
		if _, ok := ParseTransform(badTransform); ok {
			t.Errorf("ParseTransform(%q) unexpectedly accepted singular skew", badTransform)
		}
	}
	if m, ok := ParseTransform("scale(1e200) scale(1e200)"); ok && !m.isFinite() {
		t.Fatalf("ParseTransform produced non-finite matrix: %+v", m)
	}
	if _, ok := parseLength("1e308in", 0); ok {
		t.Fatal("parseLength(1e308in) accepted overflowing length")
	}
	if _, ok := parseUserCoord("1e308%", 100); ok {
		t.Fatal("parseUserCoord(1e308%%, 100) accepted overflowing coordinate")
	}
	if vbM := computeViewBoxTransform(ViewBox{MinX: 0, MinY: 0, Width: 1e-308, Height: 1e-308, Valid: true}, PreserveAspectRatio{Align: "xMidYMid"}, 100, 100); !vbM.isFinite() {
		t.Fatalf("computeViewBoxTransform produced non-finite matrix: %+v", vbM)
	}

	// Gradient href inheritance must preserve parent gradientUnits, r="0" fills with final stop, and negative r is skipped safely.
	gradInheritSVG := `<svg viewBox="0 0 100 100"><defs>
		<linearGradient id="baseG" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="100" y2="0"><stop offset="0" stop-color="#f00"/><stop offset="1" stop-color="#00f"/></linearGradient>
		<linearGradient id="childG" href="#baseG"/>
		<radialGradient id="zeroR" r="0"><stop offset="0" stop-color="#f00"/><stop offset="1" stop-color="#0f0"/></radialGradient>
		<radialGradient id="negR" r="-5"><stop offset="0" stop-color="#f00"/><stop offset="1" stop-color="#00f"/></radialGradient>
	</defs><rect width="100" height="30" fill="url(#childG)"/><rect y="35" width="100" height="30" fill="url(#zeroR)"/><rect y="70" width="100" height="30" fill="url(#negR)"/></svg>`
	gradDoc, err := ParseString(gradInheritSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString gradInheritSVG failed: %v", err)
	}
	resolvedG, ok := gradDoc.resolveGradient("childG")
	if !ok || !strings.EqualFold(resolvedG.Units, unitsUserSpaceOnUse) {
		t.Fatalf("childG inherited Units = %q (ok=%v), want userSpaceOnUse", resolvedG.Units, ok)
	}
	pdf6 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf6, gradDoc, 0, 0, 100, 100, Options{}); renderErr != nil {
		t.Fatalf("RenderToBox gradient inheritance/zero-r/neg-r failed: %v", renderErr)
	}

	// Binary search samplePathAt edge cases and <textPath> alpha + context cancellation propagation.
	if x, y, a := samplePathAt([]pathSample{{x: 3, y: 4, dist: 0}}, 5); x != 3 || y != 4 || a != 0 {
		t.Fatalf("single-sample samplePathAt = (%v,%v,%v), want (3,4,0)", x, y, a)
	}
	tpSVG := `<svg viewBox="0 0 200 100"><defs><path id="tp" d="M 10 50 C 60 10, 140 90, 190 50"/></defs><text opacity="0.5"><textPath href="#tp">Hello World</textPath></text></svg>`
	tpDoc, err := ParseString(tpSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString tpSVG failed: %v", err)
	}
	pdf7 := newTestPDF()
	if renderErr := RenderToBox(context.Background(), pdf7, tpDoc, 0, 0, 200, 100, Options{}); renderErr != nil {
		t.Fatalf("RenderToBox semi-transparent textPath failed: %v", renderErr)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	pdf8 := newTestPDF()
	if renderErr := RenderToBox(canceledCtx, pdf8, tpDoc, 0, 0, 200, 100, Options{}); !errors.Is(renderErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from canceled textPath render, got %v", renderErr)
	}

	// SVG 2 marker orient angle units (deg, rad, grad, turn) and non-finite rejection.
	if got := resolveMarkerAngle("0.25turn", markerVertex{}, false); math.Abs(got-90) > 1e-6 {
		t.Fatalf("resolveMarkerAngle(0.25turn) = %v, want 90", got)
	}
	if got := resolveMarkerAngle("100grad", markerVertex{}, false); math.Abs(got-90) > 1e-6 {
		t.Fatalf("resolveMarkerAngle(100grad) = %v, want 90", got)
	}
	if got := resolveMarkerAngle("1.5707963267948966rad", markerVertex{}, false); math.Abs(got-90) > 1e-5 {
		t.Fatalf("resolveMarkerAngle(pi/2 rad) = %v, want 90", got)
	}
	if got := resolveMarkerAngle("1e308turn", markerVertex{}, false); got != 0 {
		t.Fatalf("resolveMarkerAngle(1e308turn) = %v, want 0 (overflow rejected)", got)
	}

	// IntrinsicSize must never return Inf/NaN on extreme aspect-ratio viewBoxes.
	w1, h1 := intrinsicFromViewBox(ViewBox{Width: 1e-10, Height: 10, Valid: true}, 1e308, 0, true, false)
	if !isFiniteFloat(w1) || !isFiniteFloat(h1) || w1 <= 0 || h1 <= 0 {
		t.Fatalf("intrinsicFromViewBox overflowed width-only: (%v, %v)", w1, h1)
	}
	w2, h2 := intrinsicFromViewBox(ViewBox{Width: 10, Height: 1e-10, Valid: true}, 0, 1e308, false, true)
	if !isFiniteFloat(w2) || !isFiniteFloat(h2) || w2 <= 0 || h2 <= 0 {
		t.Fatalf("intrinsicFromViewBox overflowed height-only: (%v, %v)", w2, h2)
	}

	// <pattern href="#parent"> must inherit patternUnits and patternContentUnits,
	// and large-radius SVG arcs (rx*ry > 1e154) must compute finite cubics without overflow.
	patInheritSVG := `<svg viewBox="0 0 100 100"><defs>
		<pattern id="baseP" patternUnits="userSpaceOnUse" patternContentUnits="objectBoundingBox" width="20" height="20"><rect width="0.5" height="0.5" fill="#000"/></pattern>
		<pattern id="childP" href="#baseP"/>
	</defs><rect width="100" height="100" fill="url(#childP)"/></svg>`
	patDoc, err := ParseString(patInheritSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString patInheritSVG failed: %v", err)
	}
	resolvedP, ok := patDoc.resolvePattern("childP")
	if !ok || !strings.EqualFold(resolvedP.Units, unitsUserSpaceOnUse) || !strings.EqualFold(resolvedP.ContentUnits, unitsObjectBoundingBox) {
		t.Fatalf("childP inherited Units=%q ContentUnits=%q (ok=%v), want userSpaceOnUse/objectBoundingBox", resolvedP.Units, resolvedP.ContentUnits, ok)
	}
	largeArcSegs := arcToCubicSegments(0, 0, 1e160, 1e160, 0, false, true, 1e159, 1e159)
	if len(largeArcSegs) == 0 {
		t.Fatal("expected finite cubic segments for large-radius arc (1e160)")
	}
	for _, seg := range largeArcSegs {
		if !allFiniteFloats(seg.x0, seg.y0, seg.x1, seg.y1, seg.x, seg.y) {
			t.Fatalf("large-radius arc produced non-finite segment: %+v", seg)
		}
	}

	// Gradient stop-color="currentColor", uniform stop-opacity, zero-alpha gradient/pattern
	// short-circuiting, and clipPathUnits="objectBoundingBox" (skipping display:none children).
	svgConformity := `<svg viewBox="0 0 120 120">
		<defs>
			<linearGradient id="curColGrad">
				<stop offset="0" stop-color="currentColor" stop-opacity="0.5"/>
				<stop offset="1" stop-color="#0000ff" stop-opacity="0.5"/>
			</linearGradient>
			<linearGradient id="zeroStopGrad">
				<stop offset="0" stop-color="#ff0000" stop-opacity="0"/>
				<stop offset="1" stop-color="#00ff00" stop-opacity="0"/>
			</linearGradient>
			<pattern id="zeroPat" width="0.5" height="0.5"><rect width="5" height="5" fill="#111"/></pattern>
			<clipPath id="obbClip" clipPathUnits="objectBoundingBox">
				<rect x="0" y="0" width="1" height="1" display="none"/>
				<circle cx="0.5" cy="0.5" r="0.4" visibility="hidden"/>
				<rect x="0.1" y="0.1" width="0.8" height="0.8"/>
			</clipPath>
		</defs>
		<g color="#ff0000" clip-path="url(#obbClip)">
			<rect x="10" y="10" width="40" height="40" fill="url(#curColGrad)"/>
		</g>
		<rect x="60" y="10" width="40" height="40" fill="url(#zeroStopGrad)"/>
		<rect x="10" y="60" width="40" height="40" fill="url(#zeroPat)" fill-opacity="0"/>
	</svg>`
	confDoc, err := ParseString(svgConformity, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString svgConformity failed: %v", err)
	}
	pdfConf := newTestPDF()
	pdfConf.SetCompression(false)
	if renderErr := RenderToBox(context.Background(), pdfConf, confDoc, 0, 0, 120, 120, Options{}); renderErr != nil {
		t.Fatalf("RenderToBox svgConformity failed: %v", renderErr)
	}
	var confOut bytes.Buffer
	if outErr := pdfConf.Output(&confOut); outErr != nil {
		t.Fatalf("pdfConf.Output failed: %v", outErr)
	}
	if err := pdfcpuapi.Validate(t.Context(), bytes.NewReader(confOut.Bytes()), statelessPDFCPUConfig(t), nil); err != nil {
		t.Fatalf("pdfcpu Validate failed on svgConformity PDF: %v", err)
	}
	stops := buildColorStops([]GradientStop{{Offset: 0, CurrentColor: true, Opacity: 0.5}}, Color{R: 0xAA, G: 0xBB, B: 0xCC, A: 1})
	if len(stops) != 2 || stops[0].R != 0xAA || stops[0].G != 0xBB || stops[0].B != 0xCC {
		t.Fatalf("currentColor stop did not resolve to style.color: %+v", stops)
	}
	if alpha := effectiveGradientAlpha([]GradientStop{{Offset: 0, Opacity: 0, Color: Color{A: 1}}}, Color{A: 1}, 1); alpha != 0 {
		t.Fatalf("effectiveGradientAlpha for stop-opacity=0 = %v, want 0", alpha)
	}
	if alpha := effectiveGradientAlpha([]GradientStop{
		{Offset: 0, Opacity: 0.4, Color: Color{A: 1}},
		{Offset: 1, Opacity: 0.4, Color: Color{A: 1}},
	}, Color{A: 1}, 0.5); math.Abs(alpha-0.2) > 1e-6 {
		t.Fatalf("effectiveGradientAlpha uniform 0.4 * 0.5 = %v, want 0.2", alpha)
	}
}
