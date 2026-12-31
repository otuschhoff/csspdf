package pdfrender

import (
	"bytes"
	"context"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

const (
	textDecorationThicknessRatio = 0.075
	textDecorationMinThickness   = 0.5
	textUnderlineOffsetRatio     = 0.14
	textStrikethroughOffsetRatio = 0.32
)

func (e *PDFTextEngine) renderPlan(ctx context.Context, plan *textPlan) error {
	if plan == nil {
		return nil
	}
	e.renderPlanBackground(plan)
	e.renderPlanBorder(plan)
	e.drawPlanImage(plan, 0)
	if err := e.renderPlanSVG(ctx, plan, 0); err != nil {
		return err
	}
	e.renderPlanText(plan)
	for _, child := range plan.children {
		if err := e.renderPlan(ctx, child); err != nil {
			return err
		}
	}
	return nil
}

func (e *PDFTextEngine) renderPlanBackground(plan *textPlan) {
	if plan.backgroundColor == "" || plan.backgroundHeight <= 0 {
		return
	}
	width := plan.backgroundWidth
	if width <= 0 {
		width = plan.metrics.Width
	}
	drawBoxFill(e.pdf, hexToRGB, plan.box.X, plan.box.Y, width, plan.backgroundHeight, plan.backgroundColor, plan.borders.Radius)
}

func (e *PDFTextEngine) renderPlanBorder(plan *textPlan) {
	if plan.backgroundHeight <= 0 {
		return
	}
	width := plan.backgroundWidth
	if width <= 0 {
		width = plan.metrics.Width
	}
	if plan.borders.anyActive() {
		drawBoxStroke(e.pdf, hexToRGB, plan.box.X, plan.box.Y, width, plan.backgroundHeight, plan.borders)
		return
	}
	if plan.borderWidth <= 0 || plan.borderStyle == cssKeywordNone {
		return
	}
	r, g, b := hexToRGB(plan.borderColor)
	e.pdf.SetDrawColor(r, g, b)
	e.pdf.SetLineWidth(plan.borderWidth)
	if width > 0 {
		e.pdf.Rect(plan.box.X, plan.box.Y, width, plan.backgroundHeight, "D")
	}
}

func (e *PDFTextEngine) drawPlanImage(plan *textPlan, shiftY float64) {
	if plan.imagePath == "" || plan.imageWidth <= 0 || plan.imageHeight <= 0 {
		return
	}
	options := gofpdf.ImageOptions{ImageType: plan.imageType}
	if len(plan.imageData) > 0 {
		e.pdf.RegisterImageOptionsReader(plan.imagePath, options, bytes.NewReader(plan.imageData))
	}
	e.pdf.ImageOptions(plan.imagePath, plan.box.X, plan.box.Y+shiftY, plan.imageWidth, plan.imageHeight, false, options, 0, "")
}

func (e *PDFTextEngine) renderPlanText(plan *textPlan) {
	e.applyStyle(plan.style)
	y := plan.box.Y + plan.style.FontSize
	for _, line := range plan.lines {
		lineWidth := e.measureLineWidth(line, plan.style)
		x := alignedX(plan.style.Align, plan.box.X, plan.box.Width, lineWidth)
		e.drawStyledTextLine(x, y, line, lineWidth, plan.style)
		y += plan.lineHeight
	}
}

func (e *PDFTextEngine) drawStyledTextLine(x, y float64, line string, lineWidth float64, style PDFTextStyle) {
	if line == "" {
		return
	}
	drawSpacedTextLine(e.pdf, x, y, line, style.LetterSpacing)
	drawTextDecoration(e.pdf, x, y, lineWidth, style.FontSize, style.FontColor, style.TextDecoration)
}

func drawTextDecoration(pdf *gofpdf.Fpdf, x, baselineY, width, fontSize float64, colorHex, decoration string) {
	if width <= 0 || decoration == "" || decoration == cssKeywordNone {
		return
	}
	r, g, b := hexToRGB(colorHex)
	pdf.SetDrawColor(r, g, b)
	thickness := max(fontSize*textDecorationThicknessRatio, textDecorationMinThickness)
	pdf.SetLineWidth(thickness)
	if hasDecorationToken(decoration, "underline") {
		uy := baselineY + fontSize*textUnderlineOffsetRatio
		pdf.Line(x, uy, x+width, uy)
	}
	if hasDecorationToken(decoration, "line-through") {
		sy := baselineY - fontSize*textStrikethroughOffsetRatio
		pdf.Line(x, sy, x+width, sy)
	}
}

func hasDecorationToken(decoration, want string) bool {
	for token := range strings.FieldsSeq(decoration) {
		if token == want {
			return true
		}
	}
	return false
}
