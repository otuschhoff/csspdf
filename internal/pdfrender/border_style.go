package pdfrender

import (
	"math"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

type borderSide struct {
	Width    float64
	WidthSet bool
	Style    string
	Color    string
}

func (s borderSide) active() bool {
	return hasExplicitBorder(s.Style, s.Width, s.WidthSet)
}

func (s borderSide) resolvedWidth() float64 {
	if s.Width > 0 {
		return s.Width
	}
	return 1
}

func (s borderSide) resolvedColor() string {
	if strings.TrimSpace(s.Color) != "" {
		return s.Color
	}
	return defaultTextColorHex
}

type boxBorders struct {
	All    borderSide
	Top    borderSide
	Right  borderSide
	Bottom borderSide
	Left   borderSide
	Radius float64
}

func (b boxBorders) hasSideOverride() bool {
	return b.Top.Style != "" || b.Top.WidthSet ||
		b.Right.Style != "" || b.Right.WidthSet ||
		b.Bottom.Style != "" || b.Bottom.WidthSet ||
		b.Left.Style != "" || b.Left.WidthSet
}

func (b boxBorders) anyActive() bool {
	if b.hasSideOverride() {
		return b.resolvedSide(b.Top).active() ||
			b.resolvedSide(b.Right).active() ||
			b.resolvedSide(b.Bottom).active() ||
			b.resolvedSide(b.Left).active()
	}
	return b.All.active()
}

func (b boxBorders) resolvedSide(side borderSide) borderSide {
	if side.Style == "" && !side.WidthSet && side.Color == "" {
		return b.All
	}
	return side
}

func parseBoxBorders(node pdfdom.PDFElementNode) boxBorders {
	var b boxBorders
	b.All.Color = firstTrimmedAttribute(node, "borderColor", "border-color")
	b.All.Style = strings.ToLower(firstTrimmedAttribute(node, "borderStyle", "border-style"))
	if rawWidth := firstTrimmedAttribute(node, "borderWidth", "border-width"); rawWidth != "" {
		if parsed, ok := templateload.ParseLengthValue(rawWidth); ok {
			b.All.Width = parsed
			b.All.WidthSet = true
		}
	}
	if raw, ok := node.Attribute("border"); ok {
		b.All = mergeBorderShorthand(b.All, raw)
	}
	if raw := firstTrimmedAttribute(node, "borderTop", "border-top"); raw != "" {
		b.Top = parseBorderSideShorthand(raw)
	}
	if raw := firstTrimmedAttribute(node, "borderRight", "border-right"); raw != "" {
		b.Right = parseBorderSideShorthand(raw)
	}
	if raw := firstTrimmedAttribute(node, "borderBottom", "border-bottom"); raw != "" {
		b.Bottom = parseBorderSideShorthand(raw)
	}
	if raw := firstTrimmedAttribute(node, "borderLeft", "border-left"); raw != "" {
		b.Left = parseBorderSideShorthand(raw)
	}
	if rawRadius := firstTrimmedAttribute(node, "borderRadius", "border-radius"); rawRadius != "" {
		if parsed, ok := templateload.ParseLengthValue(rawRadius); ok && parsed > 0 {
			b.Radius = parsed
		}
	}
	return b
}

func mergeBorderShorthand(base borderSide, raw string) borderSide {
	width, style, color := templateload.ParseBorderShorthand(raw)
	if !base.WidthSet && width >= 0 {
		base.Width = width
		if strings.EqualFold(style, "none") || width > 0 {
			base.WidthSet = true
		}
	}
	if base.Style == "" {
		base.Style = style
	}
	if base.Color == "" {
		base.Color = color
	}
	return base
}

func parseBorderSideShorthand(raw string) borderSide {
	width, style, color := templateload.ParseBorderShorthand(raw)
	return borderSide{
		Width:    width,
		WidthSet: strings.EqualFold(style, "none") || width >= 0,
		Style:    style,
		Color:    color,
	}
}

func clampBorderRadius(radius, width, height float64) float64 {
	if radius <= 0 || width <= 0 || height <= 0 {
		return 0
	}
	return math.Min(radius, math.Min(width, height)/2)
}

func drawBoxFill(pdf *gofpdf.Fpdf, colorFn func(string) (int, int, int), x, y, width, height float64, bgColor string, radius float64) {
	if strings.TrimSpace(bgColor) == "" || width <= 0 || height <= 0 {
		return
	}
	r, g, b := colorFn(bgColor)
	pdf.SetFillColor(r, g, b)
	if clamped := clampBorderRadius(radius, width, height); clamped > 0 {
		pdf.RoundedRect(x, y, width, height, clamped, "1234", "F")
		return
	}
	pdf.Rect(x, y, width, height, "F")
}

func drawBoxStroke(pdf *gofpdf.Fpdf, colorFn func(string) (int, int, int), x, y, width, height float64, borders boxBorders) {
	if width <= 0 || height <= 0 || !borders.anyActive() {
		return
	}
	if borders.hasSideOverride() {
		drawPerSideBorder(pdf, colorFn, x, y, x+width, y, borders.resolvedSide(borders.Top))
		drawPerSideBorder(pdf, colorFn, x+width, y, x+width, y+height, borders.resolvedSide(borders.Right))
		drawPerSideBorder(pdf, colorFn, x, y+height, x+width, y+height, borders.resolvedSide(borders.Bottom))
		drawPerSideBorder(pdf, colorFn, x, y, x, y+height, borders.resolvedSide(borders.Left))
		return
	}
	r, g, b := colorFn(borders.All.resolvedColor())
	pdf.SetDrawColor(r, g, b)
	pdf.SetLineWidth(borders.All.resolvedWidth())
	if clamped := clampBorderRadius(borders.Radius, width, height); clamped > 0 {
		pdf.RoundedRect(x, y, width, height, clamped, "1234", "D")
		return
	}
	pdf.Rect(x, y, width, height, "D")
}

func drawPerSideBorder(pdf *gofpdf.Fpdf, colorFn func(string) (int, int, int), x1, y1, x2, y2 float64, side borderSide) {
	if !side.active() {
		return
	}
	// Use square (projecting) caps so adjacent perpendicular hairlines meet
	// cleanly at corners, then restore the PDF default "butt" cap so underlines
	// and subsequent vector strokes do not inherit projecting endpoints.
	pdf.SetLineCapStyle("square")
	r, g, b := colorFn(side.resolvedColor())
	pdf.SetDrawColor(r, g, b)
	pdf.SetLineWidth(side.resolvedWidth())
	pdf.Line(x1, y1, x2, y2)
	pdf.SetLineCapStyle("butt")
}
