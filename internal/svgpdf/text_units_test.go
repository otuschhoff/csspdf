package svgpdf

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"testing"

	pdfcpuapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"golang.org/x/net/html"
)

func TestSVGFontRelativeUnitsEmExQAndPercentageFontSize(t *testing.T) {
	// W3C SVG 1.1 §7.10 & §10.10:
	// - em resolves against fontSize (NOT hardcoded 12pt pica)
	// - ex resolves against 0.5 * fontSize
	// - pc resolves to 12pt; rem resolves to defaultFontSizePt (12pt)
	// - Q resolves to 0.25mm (72 / 101.6 pt)
	if got, ok := parseLengthWithFont("0.5em", 0, 24); !ok || math.Abs(got-12) > 1e-6 {
		t.Fatalf("parseLengthWithFont(0.5em, fontSize=24) = (%v, %v), want (12, true)", got, ok)
	}
	if got, ok := parseLengthWithFont("2ex", 0, 20); !ok || math.Abs(got-20) > 1e-6 {
		t.Fatalf("parseLengthWithFont(2ex, fontSize=20) = (%v, %v), want (20, true)", got, ok)
	}
	if got, ok := parseLengthWithFont("1em", 0, 0); !ok || math.Abs(got-defaultFontSizePt) > 1e-6 {
		t.Fatalf("parseLengthWithFont(1em, fontSize=0) = (%v, %v), want (%v, true)", got, ok, defaultFontSizePt)
	}
	if got, ok := parseLength("2pc", 0); !ok || math.Abs(got-24) > 1e-6 {
		t.Fatalf("parseLength(2pc) = (%v, %v), want (24, true)", got, ok)
	}
	if got, ok := parseLength("1.5rem", 0); !ok || math.Abs(got-18) > 1e-6 {
		t.Fatalf("parseLength(1.5rem) = (%v, %v), want (18, true)", got, ok)
	}
	if got, ok := parseLength("40Q", 0); !ok || math.Abs(got-(720.0/25.4)) > 1e-6 {
		t.Fatalf("parseLength(40Q) = (%v, %v), want (%v, true)", got, ok, 720.0/25.4)
	}

	// Inherited font-size: em, ex, and percentage resolve against parent font-size,
	// and stroke-width / stroke-dasharray / stroke-dashoffset resolve against the
	// element's own computed font-size.
	parent := defaultRenderStyle()
	parent.fontSize = 20

	child := inheritStyle(&parent, &Node{
		Tag: "text",
		Attrs: map[string]string{
			"font-size":         "150%",
			"stroke-width":      "0.1em",
			"stroke-dasharray":  "0.5em 1ex",
			"stroke-dashoffset": "0.2em",
		},
	}, 500) // refSize=500 must NOT pollute percentage font-size!
	if math.Abs(child.fontSize-30) > 1e-6 {
		t.Fatalf("child font-size(150%% of 20) = %v, want 30", child.fontSize)
	}
	if math.Abs(child.strokeWidth-3) > 1e-6 {
		t.Fatalf("child stroke-width(0.1em of 30) = %v, want 3", child.strokeWidth)
	}
	if len(child.dashArray) != 2 || math.Abs(child.dashArray[0]-15) > 1e-6 || math.Abs(child.dashArray[1]-15) > 1e-6 {
		t.Fatalf("child stroke-dasharray(0.5em 1ex of 30) = %v, want [15 15]", child.dashArray)
	}
	if math.Abs(child.dashOffset-6) > 1e-6 {
		t.Fatalf("child stroke-dashoffset(0.2em of 30) = %v, want 6", child.dashOffset)
	}
}

func TestSVGTextCoordinateListsNestedTspanAndCDATAStyles(t *testing.T) {
	// Single-value coordinate attributes must stay zero-allocation on the fast path.
	allocs := testing.AllocsPerRun(100, func() {
		got := parseUserCoordList("24.5", 100, 12)
		if !got.hasFirst || got.first != 24.5 || len(got.rest) != 0 {
			t.Fatalf("unexpected single-value coord list: %+v", got)
		}
	})
	if allocs != 0 {
		t.Fatalf("parseUserCoordList(single) allocs = %v, want 0", allocs)
	}

	// Multi-value lists with invalid trailing tokens truncate cleanly at the valid prefix.
	list := parseUserCoordList("10, 1.5em 2ex bogus 99", 100, 20)
	if !list.hasFirst || list.first != 10 || len(list.rest) != 2 || list.rest[0] != 30 || list.rest[1] != 20 {
		t.Fatalf("parseUserCoordList(mixed em/ex + invalid tail) = %+v, want first=10 rest=[30 20]", list)
	}

	svgMarkup := `<?xml version="1.0" encoding="UTF-8"?>
<svg viewBox="0 0 240 140" width="240pt" height="140pt">
  <style><![CDATA[
    .accent { fill: #059669; font-weight: bold; }
  ]]></style>
  <defs>
    <path id="curve" d="M 10 110 L 220 110"/>
  </defs>
  <text x="10 50 90" y="24" font-size="16">ABC</text>
  <text x="10" y="52" font-size="20">
    <tspan dx="0 0.25em" dy="0 0.2em">Hi tail</tspan>
    <tspan x="120" dy="0.5ex">Outer <tspan class="accent">Inner</tspan> End</tspan>
  </text>
  <text font-size="14">
    <textPath href="#curve" startOffset="1.5em"><tspan>Path <tspan class="accent">Nested</tspan></tspan></textPath>
  </text>
</svg>`

	doc, err := ParseString(svgMarkup, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	pdf := newTestPDF()
	pdf.SetCompression(false)
	if renderErr := RenderToBox(context.Background(), pdf, doc, 0, 0, 240, 140, Options{}); renderErr != nil {
		t.Fatalf("RenderToBox failed: %v", renderErr)
	}
	var out bytes.Buffer
	if outErr := pdf.Output(&out); outErr != nil {
		t.Fatalf("pdf.Output failed: %v", outErr)
	}
	if valErr := pdfcpuapi.Validate(t.Context(), bytes.NewReader(out.Bytes()), statelessPDFCPUConfig(t), nil); valErr != nil {
		t.Fatalf("pdfcpu Validate failed: %v", valErr)
	}
	raw := out.String()
	// Coordinate list x="10 50 90" emits three anchored glyph chunks ("(A) Tj", "(B) Tj", "(C) Tj").
	for _, want := range []string{"(A) Tj", "(B) Tj", "(C) Tj", "(H) Tj", "(i tail) Tj", "(Outer ) Tj", "(Inner) Tj", "( End) Tj"} {
		if !strings.Contains(raw, want) {
			t.Errorf("expected rendered SVG PDF stream to contain %q, stream:\n%s", want, raw)
		}
	}
	// Embedded <style><![CDATA[ .accent { fill: #059669; } ]]> must apply RGB 5/255, 150/255, 105/255.
	if !strings.Contains(raw, "0.02 0.588 0.412 rg") {
		t.Errorf("expected CDATA .accent fill color in PDF stream, got:\n%s", raw)
	}

	// Also verify ParseHTMLNode unwraps raw <![CDATA[...]]> text nodes directly,
	// and svgMarkupWrapReader handles 0-byte and 1-byte reads identically to strings.Reader.
	manualSVG := &html.Node{Type: html.ElementNode, Data: "svg"}
	styleNode := &html.Node{Type: html.ElementNode, Data: "style"}
	styleNode.AppendChild(&html.Node{Type: html.TextNode, Data: "<![CDATA[ rect { fill: #ff0000; } ]]>"})
	rectNode := &html.Node{Type: html.ElementNode, Data: "rect", Attr: []html.Attribute{{Key: "width", Val: "10"}, {Key: "height", Val: "10"}}}
	manualSVG.AppendChild(styleNode)
	manualSVG.AppendChild(rectNode)
	manualDoc, err := ParseHTMLNode(manualSVG, DefaultLimits())
	if err != nil {
		t.Fatalf("ParseHTMLNode(manual CDATA) failed: %v", err)
	}
	if gotFill := manualDoc.Root.Children[1].CSSMap["fill"]; gotFill != "#ff0000" {
		t.Fatalf("manual CDATA <style> fill = %q, want #ff0000", gotFill)
	}

	reader := &svgMarkupWrapReader{prefix: "<html><body>", body: "<svg/>", suffix: "</body></html>"}
	if n, rErr := reader.Read(nil); n != 0 || rErr != nil {
		t.Fatalf("0-byte Read = (%d, %v), want (0, nil)", n, rErr)
	}
	var streamed bytes.Buffer
	oneByte := make([]byte, 1)
	for {
		n, rErr := reader.Read(oneByte)
		if n > 0 {
			streamed.Write(oneByte[:n])
		}
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			t.Fatalf("1-byte Read failed: %v", rErr)
		}
	}
	if streamed.String() != "<html><body><svg/></body></html>" {
		t.Fatalf("streamed svgMarkupWrapReader = %q", streamed.String())
	}
}
