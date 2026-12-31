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
	if style.LetterSpacing != 0 {
		curX := x
		for _, r := range line {
			ch := string(r)
			e.pdf.Text(curX, y, ch)
			curX += e.pdf.GetStringWidth(ch) + style.LetterSpacing
		}
	} else {
		e.pdf.Text(x, y, line)
	}
	drawTextDecoration(e.pdf, x, y, lineWidth, style.FontSize, style.FontColor, style.TextDecoration)
}

func drawTextDecoration(pdf *gofpdf.Fpdf, x, baselineY, width, fontSize float64, colorHex, decoration string) {
	if width <= 0 || decoration == "" || decoration == "none" {
		return
	}
	r, g, b := hexToRGB(colorHex)
	pdf.SetDrawColor(r, g, b)
	thickness := fontSize * 0.075
	if thickness < 0.5 {
		thickness = 0.5
	}
	pdf.SetLineWidth(thickness)
	if hasDecorationToken(decoration, "underline") {
		uy := baselineY + fontSize*0.14
		pdf.Line(x, uy, x+width, uy)
	}
	if hasDecorationToken(decoration, "line-through") {
		sy := baselineY - fontSize*0.32
		pdf.Line(x, sy, x+width, sy)
	}
}

func hasDecorationToken(decoration, want string) bool {
	for start := 0; start < len(decoration); {
		for start < len(decoration) && decoration[start] == ' ' {
			start++
		}
		end := start
		for end < len(decoration) && decoration[end] != ' ' {
			end++
		}
		if decoration[start:end] == want {
			return true
		}
		start = end
	}
	return false
}
