package pdfrender

import (
	"context"
	"fmt"
	"sort"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

type verticalBand struct {
	top    float64
	bottom float64
}

func (state *docFlowState) renderBlockContinuation(ctx context.Context, node pdfdom.PDFElementNode, box pdfdom.PDFTextBox, bottomMargin float64) error {
	plan, metrics, err := state.engine.layoutNode(node, state.engine.defaultStyle, resolveBox(&box))
	if err != nil {
		return err
	}
	bands := mergedPlanBands(plan, box.Y)
	if len(bands) == 0 {
		return fmt.Errorf("oversized %s block has no splittable text or image content", node.ElementType())
	}

	start := 0.0
	targetY := box.Y
	for {
		available := state.layout.CurrentFlowBottom() - targetY
		end, next, done, ok := nextPlanWindow(bands, start, available, metrics.Height)
		if !ok {
			return fmt.Errorf("%s content at offset %.2f exceeds available page height %.2f", node.ElementType(), start, available)
		}
		state.engine.fontSet = false
		if err := state.engine.renderPlanWindow(ctx, plan, box.Y, start, end, targetY); err != nil {
			return err
		}
		if done {
			state.currentY = targetY + (metrics.Height - start) - bottomMargin
			state.pendingBottomMargin = bottomMargin
			return nil
		}
		start = next
		if err := state.nextPage(ctx); err != nil {
			return err
		}
		targetY = state.y
	}
}

func mergedPlanBands(plan *textPlan, originY float64) []verticalBand {
	bands := make([]verticalBand, 0)
	collectPlanBands(plan, originY, &bands)
	sort.Slice(bands, func(i, j int) bool {
		if bands[i].top == bands[j].top {
			return bands[i].bottom < bands[j].bottom
		}
		return bands[i].top < bands[j].top
	})
	merged := make([]verticalBand, 0, len(bands))
	for _, band := range bands {
		if len(merged) == 0 || band.top >= merged[len(merged)-1].bottom {
			merged = append(merged, band)
			continue
		}
		if band.bottom > merged[len(merged)-1].bottom {
			merged[len(merged)-1].bottom = band.bottom
		}
	}
	return merged
}

func collectPlanBands(plan *textPlan, originY float64, bands *[]verticalBand) {
	if plan == nil {
		return
	}
	for line := range plan.lines {
		top := plan.box.Y + plan.style.PaddingTop - originY + float64(line)*plan.lineHeight
		*bands = append(*bands, verticalBand{top: top, bottom: top + plan.lineHeight})
	}
	if plan.imagePath != "" && plan.imageHeight > 0 {
		top := plan.box.Y - originY
		*bands = append(*bands, verticalBand{top: top, bottom: top + plan.imageHeight})
	}
	if plan.svgDoc != nil && plan.svgHeight > 0 {
		top := plan.box.Y - originY
		*bands = append(*bands, verticalBand{top: top, bottom: top + plan.svgHeight})
	}
	for _, child := range plan.children {
		collectPlanBands(child, originY, bands)
	}
}

func nextPlanWindow(bands []verticalBand, start, available, totalHeight float64) (float64, float64, bool, bool) {
	limit := start + available
	first := sort.Search(len(bands), func(index int) bool { return bands[index].bottom > start })
	if first == len(bands) || bands[first].bottom > limit {
		return 0, 0, false, false
	}
	last := first
	for last+1 < len(bands) && bands[last+1].bottom <= limit {
		last++
	}
	end := bands[last].bottom
	if last+1 < len(bands) {
		return end, bands[last+1].top, false, true
	}
	if totalHeight-start > available {
		if last > first {
			return bands[last-1].bottom, bands[last].top, false, true
		}
		return 0, 0, false, false
	}
	return totalHeight, totalHeight, true, true
}

func (e *PDFTextEngine) renderPlanWindow(ctx context.Context, plan *textPlan, originY, start, end, targetY float64) error {
	if plan == nil {
		return nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("text continuation canceled: %w", err)
		}
	}
	shiftY := targetY - originY - start
	windowTop := originY + start
	windowBottom := originY + end
	e.renderPlanWindowDecoration(plan, windowTop, windowBottom, shiftY)
	if err := e.renderPlanWindowReplaced(ctx, plan, windowTop, windowBottom, shiftY); err != nil {
		return err
	}
	e.renderPlanWindowText(plan, windowTop, windowBottom, shiftY)
	for _, child := range plan.children {
		if err := e.renderPlanWindow(ctx, child, originY, start, end, targetY); err != nil {
			return err
		}
	}
	return nil
}

func (e *PDFTextEngine) renderPlanWindowText(plan *textPlan, windowTop, windowBottom, shiftY float64) {
	if len(plan.lines) == 0 {
		return
	}
	e.applyStyle(plan.style)
	contentX := plan.box.X + plan.style.PaddingLeft
	contentW := max(0, plan.box.Width-plan.style.PaddingLeft-plan.style.PaddingRight)
	needWidth := (plan.style.Align != "" && plan.style.Align != TextAlignLeft) ||
		(plan.style.TextDecoration != "" && plan.style.TextDecoration != cssKeywordNone)
	for line, text := range plan.lines {
		top := plan.box.Y + plan.style.PaddingTop + float64(line)*plan.lineHeight
		if text == "" || top < windowTop || top+plan.lineHeight > windowBottom {
			continue
		}
		lineWidth := 0.0
		if needWidth {
			lineWidth = e.measureLineWidth(text, plan.style)
		}
		x := alignedX(plan.style.Align, contentX, contentW, lineWidth)
		e.drawStyledTextLine(x, top+shiftY+plan.style.FontSize, text, lineWidth, plan.style)
	}
}

func (e *PDFTextEngine) renderPlanWindowReplaced(ctx context.Context, plan *textPlan, windowTop, windowBottom, shiftY float64) error {
	if plan.imagePath != "" && plan.imageHeight > 0 && plan.box.Y >= windowTop && plan.box.Y+plan.imageHeight <= windowBottom {
		e.drawPlanImage(plan, shiftY)
	}
	if plan.svgDoc != nil && plan.svgHeight > 0 && plan.box.Y >= windowTop && plan.box.Y+plan.svgHeight <= windowBottom {
		return e.renderPlanSVG(ctx, plan, shiftY)
	}
	return nil
}

func (e *PDFTextEngine) renderPlanWindowDecoration(plan *textPlan, windowTop, windowBottom, shiftY float64) {
	if plan.backgroundHeight <= 0 {
		return
	}
	top := max(plan.box.Y, windowTop)
	bottom := min(plan.box.Y+plan.backgroundHeight, windowBottom)
	width := plan.backgroundWidth
	if width <= 0 {
		width = plan.metrics.Width
	}
	if bottom <= top || width <= 0 {
		return
	}
	drawY := top + shiftY
	drawH := bottom - top
	if plan.backgroundColor != "" {
		drawBoxFill(e.pdf, hexToRGB, plan.box.X, drawY, width, drawH, plan.backgroundColor, plan.borders.Radius)
	}
	if plan.borders.hasSideOverride() {
		e.drawPlanWindowSlicedBorders(plan, plan.box.X, drawY, width, drawH, windowTop, windowBottom)
		return
	}
	if plan.borders.anyActive() {
		drawBoxStroke(e.pdf, hexToRGB, plan.box.X, drawY, width, drawH, plan.borders)
	}
}

func (e *PDFTextEngine) drawPlanWindowSlicedBorders(plan *textPlan, x, y, width, height, windowTop, windowBottom float64) {
	if plan.box.Y >= windowTop {
		drawPerSideBorder(e.pdf, hexToRGB, x, y, x+width, y, plan.borders.resolvedSide(plan.borders.Top))
	}
	drawPerSideBorder(e.pdf, hexToRGB, x+width, y, x+width, y+height, plan.borders.resolvedSide(plan.borders.Right))
	if plan.box.Y+plan.backgroundHeight <= windowBottom {
		drawPerSideBorder(e.pdf, hexToRGB, x, y+height, x+width, y+height, plan.borders.resolvedSide(plan.borders.Bottom))
	}
	drawPerSideBorder(e.pdf, hexToRGB, x, y, x, y+height, plan.borders.resolvedSide(plan.borders.Left))
}
