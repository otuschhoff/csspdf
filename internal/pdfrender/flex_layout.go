package pdfrender

import "strings"

// layoutFlexContainer arranges direct element children horizontally in a single
// flex row, supporting gap, justify-content (flex-start, space-between,
// space-around, space-evenly, center, flex-end), align-items (stretch [default],
// flex-start, center, flex-end), and explicit child widths.
func (e *PDFTextEngine) layoutFlexContainer(
	node PDFElementNode,
	parentStyle PDFTextStyle,
	box PDFTextBox,
) (*textPlan, PDFTextMetrics, error) {
	style := parentStyle.Merge(node.ElementStyle())
	plan := &textPlan{
		style:      style,
		box:        box,
		lineHeight: resolvedLineHeight(style),
		children:   []*textPlan{},
	}

	items := visibleFlexItems(node.ElementChildren())
	if len(items) == 0 {
		return plan, PDFTextMetrics{}, nil
	}

	gap := max(0, htmlLengthToFloat(node, "gap"))
	totalGap := gap * float64(len(items)-1)
	colWidths := resolveFlexWidths(items, max(0, box.Width-totalGap))

	childPlans, childMetrics, maxH, totalItemW, err := e.measureFlexItems(items, colWidths, style, box)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}

	justify := strings.ToLower(firstElementAttribute(node, "justifyContent", "justify-content"))
	alignItems := strings.ToLower(firstElementAttribute(node, "alignItems", "align-items"))
	positionFlexItems(plan, items, childPlans, childMetrics, colWidths, box, maxH, totalItemW, gap, totalGap, justify, alignItems)

	totalW := box.Width
	if totalW <= 0 {
		totalW = totalItemW + totalGap
	}
	metrics := PDFTextMetrics{Width: totalW, Height: maxH, LineCount: 1}
	plan.metrics = metrics
	return plan, metrics, nil
}

func visibleFlexItems(children []PDFNode) []PDFNode {
	items := make([]PDFNode, 0, len(children))
	for _, ch := range children {
		if ch == nil {
			continue
		}
		if tn, ok := ch.(*PDFTextNode); ok && strings.TrimSpace(tn.Text) == "" && len(tn.Children) == 0 {
			continue
		}
		if el, ok := ch.(PDFElementNode); ok && isDisplayNone(el) {
			continue
		}
		items = append(items, ch)
	}
	return items
}

func resolveFlexWidths(items []PDFNode, availW float64) []float64 {
	colWidths := make([]float64, len(items))
	usedExplicit := 0.0
	flexCount := 0
	for i, ch := range items {
		if el, ok := ch.(PDFElementNode); ok {
			if w, hasW := resolveElementWidth(el, availW); hasW {
				colWidths[i] = w
				usedExplicit += w
				continue
			}
		}
		flexCount++
	}
	if flexCount > 0 && availW > usedExplicit {
		share := (availW - usedExplicit) / float64(flexCount)
		for i := range items {
			if colWidths[i] == 0 {
				colWidths[i] = share
			}
		}
	}
	return colWidths
}

func (e *PDFTextEngine) measureFlexItems(
	items []PDFNode,
	colWidths []float64,
	style PDFTextStyle,
	box PDFTextBox,
) ([]*textPlan, []PDFTextMetrics, float64, float64, error) {
	childPlans := make([]*textPlan, len(items))
	childMetrics := make([]PDFTextMetrics, len(items))
	maxH, totalItemW := 0.0, 0.0
	for i, ch := range items {
		cBox := PDFTextBox{X: box.X, Y: box.Y, Width: colWidths[i], Height: box.Height, Fit: box.Fit}
		cp, cm, err := e.layoutNode(ch, style, cBox)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		childPlans[i] = cp
		childMetrics[i] = cm
		if cm.Height > maxH {
			maxH = cm.Height
		}
		w := colWidths[i]
		if w <= 0 {
			w = cm.Width
		}
		totalItemW += w
	}
	return childPlans, childMetrics, maxH, totalItemW, nil
}

func flexStartAndGap(justify string, count int, boxX, gap, extraSpace float64) (float64, float64) {
	switch justify {
	case "flex-end", "end", cssAlignRight:
		return boxX + extraSpace, gap
	case cssAlignCenter:
		return boxX + extraSpace/2, gap
	case "space-between":
		if count > 1 {
			return boxX, gap + extraSpace/float64(count-1)
		}
	case "space-around":
		if count > 0 {
			slot := extraSpace / float64(count)
			return boxX + slot/2, gap + slot
		}
	case "space-evenly":
		if count > 0 {
			slot := extraSpace / float64(count+1)
			return boxX + slot, gap + slot
		}
	}
	return boxX, gap
}

func positionFlexItems(
	plan *textPlan,
	items []PDFNode,
	childPlans []*textPlan,
	childMetrics []PDFTextMetrics,
	colWidths []float64,
	box PDFTextBox,
	maxH, totalItemW, gap, totalGap float64,
	justify, alignItems string,
) {
	extraSpace := max(0, box.Width-totalItemW-totalGap)
	curX, stepGap := flexStartAndGap(justify, len(childPlans), box.X, gap, extraSpace)
	stretchItems := alignItems == "" || alignItems == "stretch"

	for i := range childPlans {
		w := colWidths[i]
		if w <= 0 {
			w = childMetrics[i].Width
		}
		if stretchItems {
			stretchFlexItemBackground(items[i], childPlans[i], childMetrics[i].Height, maxH)
		}
		dy := 0.0
		switch alignItems {
		case cssAlignCenter:
			dy = (maxH - childMetrics[i].Height) / 2
		case "flex-end", "end", "bottom":
			dy = maxH - childMetrics[i].Height
		}
		shiftTextPlan(childPlans[i], curX-box.X, dy)
		plan.children = append(plan.children, childPlans[i])
		curX += w + stepGap
	}
}

func stretchFlexItemBackground(item PDFNode, childPlan *textPlan, itemHeight, maxH float64) {
	if childPlan == nil || maxH <= itemHeight {
		return
	}
	el, ok := item.(PDFElementNode)
	if !ok || hasAnyAttribute(el, "height", "maxHeight", "max-height") {
		return
	}
	if childPlan.backgroundColor == "" && !childPlan.borders.anyActive() {
		return
	}
	marginVertical := max(0, itemHeight-childPlan.backgroundHeight)
	if stretched := maxH - marginVertical; stretched > childPlan.backgroundHeight {
		childPlan.backgroundHeight = stretched
	}
}

func shiftTextPlan(plan *textPlan, dx, dy float64) {
	if plan == nil || (dx == 0 && dy == 0) {
		return
	}
	plan.box.X += dx
	plan.box.Y += dy
	for _, ch := range plan.children {
		shiftTextPlan(ch, dx, dy)
	}
}
