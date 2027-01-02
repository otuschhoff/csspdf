package pdfrender

import (
	"context"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

const headingDefaultMarginRatio = 0.67

func (state *docFlowState) applyKeepWithNext(ctx context.Context, elem, nextElem pdfdom.PDFElementNode) error {
	if !state.persistCursor || nextElem == nil || !ShouldAvoidBreakAfter(elem) || state.currentY <= state.y {
		return nil
	}
	elemHeight := state.estimateFlowBlockHeight(elem)
	nextHeight := state.estimateKeepNextHeight(nextElem)
	if elemHeight <= 0 || nextHeight <= 0 {
		return nil
	}
	if state.currentY+elemHeight+nextHeight <= state.layout.CurrentFlowBottom() {
		return nil
	}
	return state.nextPage(ctx)
}

func (state *docFlowState) estimateFlowBlockHeight(node pdfdom.PDFElementNode) float64 {
	xPos, _, width, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	if absolute {
		return 0
	}
	metrics, err := state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: state.currentY, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return 0
	}
	return metrics.Height
}

func (state *docFlowState) estimateKeepNextHeight(node pdfdom.PDFElementNode) float64 {
	if table, ok := node.(*pdfdom.ElemTable); ok {
		return state.estimateTableKeepHeight(table)
	}
	return state.estimateFlowBlockHeight(node)
}

func (state *docFlowState) estimateTableKeepHeight(table *pdfdom.ElemTable) float64 {
	_, _, width, absolute := state.layout.ResolveFlowPlacement(table, state.x, state.currentY, state.maxWidth)
	if absolute {
		return 0
	}
	tableDef, err := state.layout.TableDefFromElement(table, width)
	if err != nil || len(tableDef.Rows) == 0 {
		return 0
	}
	heights, err := state.layout.tableRenderer.resolvedRowHeights(tableDef)
	if err != nil || len(heights) == 0 {
		return 0
	}
	if ShouldAvoidBreakInside(table) {
		full := tableTotalHeight(tableDef, heights) + tableDef.MarginTop + tableDef.MarginBottom + tableCursorGap
		if full <= state.layout.CurrentFlowBottom()-state.y {
			return full
		}
	}
	keepRows := min(leadingHeaderRowCount(tableDef.Rows)+1, len(heights))
	total := tableCursorGap + tableRowsHeightWithSpacing(heights[:keepRows], tableCellSpacing(tableDef))
	if tableDef.Title != "" {
		total += defaultTableFontSize + defaultTableFontSize
	}
	return total
}

func interElementSpacing(previousBottom, currentTop float64, collapse bool) float64 {
	if !collapse {
		return previousBottom + currentTop
	}
	if previousBottom > currentTop {
		return previousBottom
	}
	return currentTop
}

func flowBlockMargins(node pdfdom.PDFElementNode, table *TableDef) (float64, float64) {
	if node == nil {
		return 0, 0
	}
	switch n := node.(type) {
	case *pdfdom.ElemH1:
		spacing := parseBlockMargins(n)
		top, bottom := spacing.marginTop, spacing.marginBottom
		if !hasAnyAttribute(n, "margin", "marginTop", "margin-top") {
			top = headingDefaultMargin(n)
		}
		if !hasAnyAttribute(n, "margin", "marginBottom", "margin-bottom") {
			bottom = headingDefaultMargin(n)
		}
		return top, bottom
	case *pdfdom.ElemDiv, *pdfdom.ElemH2, *pdfdom.ElemH3, *pdfdom.ElemUl, *pdfdom.ElemOl, *pdfdom.ElemImg, *pdfdom.ElemSVG:
		spacing := parseBlockMargins(n)
		return spacing.marginTop, spacing.marginBottom
	case *pdfdom.ElemTable:
		if table != nil {
			return tableBlockMargins(table)
		}
	}
	return 0, 0
}

func hasAnyAttribute(node pdfdom.PDFElementNode, keys ...string) bool {
	for _, key := range keys {
		if _, ok := node.Attribute(key); ok {
			return true
		}
	}
	return false
}

func headingDefaultMargin(node pdfdom.PDFElementNode) float64 {
	if node == nil {
		return 0
	}
	style := node.ElementStyle()
	if style == nil || style.FontSize <= 0 {
		return 0
	}
	return style.FontSize * headingDefaultMarginRatio
}

func isVerticalMarginCollapsible(node pdfdom.PDFElementNode) bool {
	if node == nil {
		return false
	}
	switch node.(type) {
	case *pdfdom.ElemDiv, *pdfdom.ElemH1, *pdfdom.ElemH2, *pdfdom.ElemH3, *pdfdom.ElemUl, *pdfdom.ElemOl, *pdfdom.ElemTable:
		return true
	default:
		return false
	}
}

func tableBlockMargins(table *TableDef) (float64, float64) {
	if table == nil {
		return 0, 0
	}
	top := table.MarginTop
	if !table.MarginTopSet {
		top = defaultTableFontSize
	}
	bottom := table.MarginBottom
	if !table.MarginBottomSet {
		bottom = defaultTableFontSize
	}
	return top, bottom
}
