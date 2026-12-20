package pdfrender

import (
	"bytes"

	"github.com/otuschhoff/gofpdf"
)

func (e *PDFTextEngine) renderPlan(plan *textPlan) error {
	if plan == nil {
		return nil
	}
	e.renderPlanBackground(plan)
	e.renderPlanBorder(plan)
	e.drawPlanImage(plan, 0)
	if err := e.renderPlanSVG(plan, 0); err != nil {
		return err
	}
	e.renderPlanText(plan)
	for _, child := range plan.children {
		if err := e.renderPlan(child); err != nil {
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
	if plan.borderWidth <= 0 || plan.borderStyle == "none" {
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
		lineWidth := e.pdf.GetStringWidth(line)
		x := alignedX(plan.style.Align, plan.box.X, plan.box.Width, lineWidth)
		e.pdf.Text(x, y, line)
		y += plan.lineHeight
	}
}
