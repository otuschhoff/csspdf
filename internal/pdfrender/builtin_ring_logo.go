package pdfrender

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/fileout"
)

const (
	LogoBaseRadius = 16.5
	logoExtentMult = 3.4
	LogoTplExtent  = logoExtentMult * LogoBaseRadius
	LogoTplCenter  = LogoTplExtent / 2

	linGradAngle       = 53.0
	widthFillRatio     = 4.4 / 16.5
	widthStrokeRatio   = 1.1 / 16.5
	shadowOffsetXRatio = 0.1 / 16.5
	shadowOffsetYRatio = 2.5 / 16.5
	shadowWidthRatio   = 1.0
	gradientCenterUnit = 0.5
	degreesHalfTurn    = 180.0
	logoWhiteChannel   = 0xFF
)

//nolint:gochecknoglobals // read-only gradient stop tables for built-in ring logo
var (
	shadowGradientStops = []gofpdf.ColorStop{
		{Position: 0.0, R: logoWhiteChannel, G: logoWhiteChannel, B: logoWhiteChannel},
		{Position: 0.333, R: logoWhiteChannel, G: logoWhiteChannel, B: logoWhiteChannel}, //nolint:mnd // radial shadow stop geometry
		{Position: 0.666, R: 0x6D, G: 0x6D, B: 0x6D},                                     //nolint:mnd // radial shadow stop geometry and neutral gray
		{Position: 0.933, R: logoWhiteChannel, G: logoWhiteChannel, B: logoWhiteChannel}, //nolint:mnd // radial shadow stop geometry
		{Position: 1.0, R: logoWhiteChannel, G: logoWhiteChannel, B: logoWhiteChannel},
	}
	mainGradientStops = []gofpdf.ColorStop{
		{Position: 0.0, R: 0xF4, G: 0xDC, B: 0xDB}, //nolint:mnd // brand gradient highlight RGB
		{Position: 0.4, R: 0xE2, G: 0x76, B: 0x72}, //nolint:mnd // brand gradient midpoint stop and RGB
		{Position: 1.0, R: 0xAA, G: 0x39, B: 0x2D}, //nolint:mnd // brand gradient shadow RGB
	}
)

//nolint:interfacebloat // unexported seam bridging *gofpdf.Fpdf and *gofpdf.Tpl drawing methods
type logoDrawer interface {
	ClipCircle(x, y, r float64, outline bool)
	LinearGradient(x, y, w, h float64, r1, g1, b1, r2, g2, b2 int, x1, y1, x2, y2 float64)
	RadialGradientMultiStop(x, y, w, h float64, colorStops []gofpdf.ColorStop, x1, y1, x2, y2, r float64)
	LinearGradientMultiStop(x, y, w, h float64, colorStops []gofpdf.ColorStop, x1, y1, x2, y2 float64)
	TransformBegin()
	TransformEnd()
	MoveTo(x, y float64)
	CurveBezierCubicTo(cx0, cy0, cx1, cy1, x, y float64)
	ClosePath()
	DrawPath(styleStr string)
	ClipEnd()
	SetFillColor(r, g, b int)
	Circle(x, y, r float64, style string)
	SetDrawColor(r, g, b int)
	SetLineWidth(width float64)
}

type logoGeometry struct {
	widthFill         float64
	widthStroke       float64
	shadowOffsetX     float64
	shadowOffsetY     float64
	shadowWidth       float64
	linGradOffsetX    float64
	linGradOffsetY    float64
	outerShadowRadius float64
	innerShadowRadius float64
	shadowX           float64
	shadowY           float64
	outerMainRadius   float64
	innerMainRadius   float64
}

func CreateRingLogoTemplate(pdf *gofpdf.Fpdf, r, cx, cy float64) gofpdf.Template {
	return CreateRingLogoTemplateWithLayers(pdf, r, cx, cy, true, true)
}

func CreateRingLogoTemplateWithLayers(pdf *gofpdf.Fpdf, r, cx, cy float64, renderBg, renderFg bool) gofpdf.Template {
	if pdf == nil || math.IsNaN(r) || math.IsInf(r, 0) || r <= 0 {
		return nil
	}
	name := "RingLogo"
	switch {
	case renderBg && !renderFg:
		name = "RingLogo-BG"
	case !renderBg && renderFg:
		name = "RingLogo-FG"
	case !renderBg && !renderFg:
		name = "RingLogo-Empty"
	}

	return pdf.CreateTemplateCustomNamed(
		gofpdf.PointType{X: 0, Y: 0},
		gofpdf.SizeType{Wd: logoExtentMult * r, Ht: logoExtentMult * r},
		name,
		func(t *gofpdf.Tpl) {
			drawRingLogoCore(t, r, cx, cy, renderBg, renderFg)
		},
	)
}

func calculateLogoGeometry(r, cx, cy float64) logoGeometry {
	g := logoGeometry{
		widthFill:     widthFillRatio * r,
		widthStroke:   widthStrokeRatio * r,
		shadowOffsetX: shadowOffsetXRatio * r,
		shadowOffsetY: shadowOffsetYRatio * r,
		shadowWidth:   shadowWidthRatio * r,
	}

	g.linGradOffsetX = r * math.Sin(linGradAngle*math.Pi/degreesHalfTurn)
	g.linGradOffsetY = math.Sqrt(r*r + g.linGradOffsetX*g.linGradOffsetX)

	g.outerShadowRadius = r + g.shadowWidth/2
	g.innerShadowRadius = r - g.shadowWidth/2
	g.shadowX = cx + g.shadowOffsetX
	g.shadowY = cy + g.shadowOffsetY

	g.outerMainRadius = r + g.widthFill/2
	g.innerMainRadius = r - g.widthFill/2

	return g
}

func drawShadowRing(d logoDrawer, g logoGeometry) {
	if g.outerShadowRadius <= 0 {
		return
	}
	d.ClipCircle(g.shadowX, g.shadowY, g.outerShadowRadius, false)
	d.RadialGradientMultiStop(
		g.shadowX-g.outerShadowRadius,
		g.shadowY-g.outerShadowRadius,
		2*g.outerShadowRadius,
		2*g.outerShadowRadius,
		shadowGradientStops,
		gradientCenterUnit, gradientCenterUnit,
		gradientCenterUnit, gradientCenterUnit,
		gradientCenterUnit,
	)
	d.ClipEnd()
	if g.innerShadowRadius > 0 {
		d.SetFillColor(logoWhiteChannel, logoWhiteChannel, logoWhiteChannel)
		d.Circle(g.shadowX, g.shadowY, g.innerShadowRadius, "F")
	}
}

func drawMainRing(d logoDrawer, cx, cy float64, g logoGeometry) {
	if g.outerMainRadius <= 0 {
		return
	}
	d.TransformBegin()
	clipDonut(d, cx, cy, g.outerMainRadius, g.innerMainRadius)
	d.LinearGradientMultiStop(
		cx-g.outerMainRadius,
		cy-g.outerMainRadius,
		2*g.outerMainRadius,
		2*g.outerMainRadius,
		mainGradientStops,
		gradientCenterUnit-g.linGradOffsetX/(2*g.outerMainRadius),
		gradientCenterUnit+g.linGradOffsetY/(2*g.outerMainRadius),
		gradientCenterUnit+g.linGradOffsetX/(2*g.outerMainRadius),
		gradientCenterUnit-g.linGradOffsetY/(2*g.outerMainRadius),
	)
	d.TransformEnd()

	d.SetLineWidth(g.widthStroke)
	d.SetDrawColor(0, 0, 0)
	d.Circle(cx, cy, g.outerMainRadius, "D")
	if g.innerMainRadius > 0 {
		d.Circle(cx, cy, g.innerMainRadius, "D")
	}
}

func clipDonut(d logoDrawer, cx, cy, rOuter, rInner float64) {
	appendCubicCircle(d, cx, cy, rOuter)
	if rInner > 0 {
		appendCubicCircle(d, cx, cy, rInner)
	}
	d.DrawPath("W* n")
}

func appendCubicCircle(d logoDrawer, cx, cy, radius float64) {
	const kappa = 0.552284749831

	k := radius * kappa
	d.MoveTo(cx, cy-radius)
	d.CurveBezierCubicTo(cx+k, cy-radius, cx+radius, cy-k, cx+radius, cy)
	d.CurveBezierCubicTo(cx+radius, cy+k, cx+k, cy+radius, cx, cy+radius)
	d.CurveBezierCubicTo(cx-k, cy+radius, cx-radius, cy+k, cx-radius, cy)
	d.CurveBezierCubicTo(cx-radius, cy-k, cx-k, cy-radius, cx, cy-radius)
	d.ClosePath()
}

func drawRingLogoCore(d logoDrawer, r, cx, cy float64, renderBg, renderFg bool) {
	if math.IsNaN(r) || math.IsInf(r, 0) || r <= 0 {
		return
	}
	g := calculateLogoGeometry(r, cx, cy)
	if renderBg {
		drawShadowRing(d, g)
	}
	if renderFg {
		drawMainRing(d, cx, cy, g)
	}
}

func RenderLogoPDF(outputPath string, pageWidth, pageHeight, x, y, r float64, renderBg, renderFg bool) error {
	if strings.TrimSpace(outputPath) == "" {
		return errors.New("logo output path is required")
	}
	for _, v := range []float64{pageWidth, pageHeight, x, y, r} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("logo PDF parameters must be finite")
		}
	}
	if pageWidth <= 0 || pageHeight <= 0 || r <= 0 {
		return errors.New("logo page dimensions and radius must be positive")
	}
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPageFormat("P", gofpdf.SizeType{Wd: pageWidth, Ht: pageHeight})

	drawRingLogoCore(pdf, r, x, y, renderBg, renderFg)

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return fmt.Errorf("failed to render logo PDF for %s: %w", outputPath, err)
	}
	if err := fileout.WriteAtomically(outputPath, buf.Bytes()); err != nil {
		return fmt.Errorf("failed to write logo PDF to %s: %w", outputPath, err)
	}

	return nil
}
