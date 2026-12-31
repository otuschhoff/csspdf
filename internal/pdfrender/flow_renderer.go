package pdfrender

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

var runningPositionRe = regexp.MustCompile(`^running\(\s*([a-z0-9_-]+)\s*\)$`)

// ExtractRunningFooterElement finds the first element with
// position="running(name)" and returns the matched name, the element, and a
// filtered slice without it. When name is empty, the first element with any
// position="running(...)" value is matched. Returns ("", nil, elements) when
// no match is found.
func ExtractRunningFooterElement(elements []pdfdom.PDFElementNode, name string) (string, pdfdom.PDFElementNode, []pdfdom.PDFElementNode) {
	if len(elements) == 0 {
		return "", nil, elements
	}
	want := strings.ToLower(strings.TrimSpace(name))
	filtered := make([]pdfdom.PDFElementNode, 0, len(elements))
	var footer pdfdom.PDFElementNode
	var foundName string

	for _, el := range elements {
		if footer == nil {
			if raw, ok := el.Attribute("position"); ok {
				match := runningPositionRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(raw)))
				if len(match) == 2 && (want == "" || match[1] == want) {
					foundName = match[1]
					footer = el
					continue
				}
			}
		}
		filtered = append(filtered, el)
	}

	if footer == nil {
		return "", nil, elements
	}
	return foundName, footer, filtered
}

// RenderDocTemplateFlow renders a document flow from pre-built PDFDOM elements.
// Elements with CSS position:running(name) are extracted, registered as
// running footer templates, and stamped on every page via BeginPage.
func RenderDocTemplateFlow(l *LayoutPDF, elements []pdfdom.PDFElementNode) error {
	return renderDocTemplateFlow(l, elements, true)
}

// RenderDocTemplateOverlay renders page-local content without advancing the
// persistent normal-flow cursor.
func RenderDocTemplateOverlay(l *LayoutPDF, elements []pdfdom.PDFElementNode) error {
	return renderDocTemplateFlow(l, elements, false)
}

func renderDocTemplateFlow(l *LayoutPDF, elements []pdfdom.PDFElementNode, persistCursor bool) error {
	remaining, err := registerRunningFooter(l, elements)
	if err != nil {
		return err
	}

	state := newDocFlowState(l, persistCursor)
	for idx, elem := range remaining {
		var nextElem pdfdom.PDFElementNode
		if idx+1 < len(remaining) {
			nextElem = remaining[idx+1]
		}
		if err := state.renderFlowElement(elem, nextElem); err != nil {
			return err
		}
	}
	state.persist()
	return nil
}

func registerRunningFooter(l *LayoutPDF, elements []pdfdom.PDFElementNode) ([]pdfdom.PDFElementNode, error) {
	remaining := elements
	for {
		name, elem, nextRemaining := ExtractRunningFooterElement(remaining, "")
		if elem == nil {
			break
		}
		remaining = nextRemaining
		var err error
		errMsg := "failed to register running footer %q"
		if l.hasMarginBoxForElement(name) {
			errMsg = "failed to register running margin element %q"
			err = l.RegisterRunningElementTemplate(name, elem)
		} else {
			err = l.SetRunningFooterTemplateFromElement(name, elem)
		}
		if err != nil {
			if recErr := l.recoverableRenderError(errMsg, err, name); recErr != nil {
				return nil, recErr
			}
		}
	}
	return remaining, nil
}

func (state *docFlowState) renderFlowElement(elem, nextElem pdfdom.PDFElementNode) error {
	if err := state.layout.ctx.Err(); err != nil {
		return fmt.Errorf("layout canceled: %w", err)
	}
	if err := state.applyPageBreak(ShouldBreakPageBefore(elem), "before"); err != nil {
		return err
	}
	if err := state.applyKeepWithNext(elem, nextElem); err != nil {
		return err
	}
	skipPageAfter, err := state.renderElement(elem)
	if err != nil {
		return err
	}
	if skipPageAfter {
		return nil
	}
	return state.applyPageBreak(ShouldBreakPageAfter(elem), "after")
}

func (state *docFlowState) applyKeepWithNext(elem, nextElem pdfdom.PDFElementNode) error {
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
	return state.nextPage()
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
	total := tableCursorGap
	for i := range keepRows {
		total += heights[i]
	}
	return total
}

func (state *docFlowState) applyPageBreak(required bool, position string) error {
	if !required {
		return nil
	}
	if !state.persistCursor {
		return fmt.Errorf("page-local overlay cannot contain break-%s: page", position)
	}
	return state.nextPage()
}

type docFlowState struct {
	layout              *LayoutPDF
	engine              *PDFTextEngine
	x, y, maxWidth      float64
	currentY            float64
	pendingBottomMargin float64
	persistCursor       bool
}

func newDocFlowState(layout *LayoutPDF, persistCursor bool) *docFlowState {
	x, y, maxWidth := layout.CurrentFlowBox()
	currentY := y
	pendingBottomMargin := 0.0
	if persistCursor && layout.flowCursorValid {
		currentY = layout.flowCursorY
		pendingBottomMargin = layout.flowBottomMargin
	}
	return &docFlowState{
		layout:              layout,
		engine:              layout.newTextEngine(layout.PDF, layout.I18n),
		x:                   x,
		y:                   y,
		maxWidth:            maxWidth,
		currentY:            currentY,
		pendingBottomMargin: pendingBottomMargin,
		persistCursor:       persistCursor,
	}
}

func (state *docFlowState) persist() {
	if !state.persistCursor {
		return
	}
	state.layout.flowCursorY = state.currentY
	state.layout.flowBottomMargin = state.pendingBottomMargin
	state.layout.flowCursorValid = true
}

func (state *docFlowState) renderPageLocalTable(tableDef *TableDef, xPos, yPos, bottomMargin float64) error {
	tableHeight, err := state.layout.tableRenderer.MeasureTableHeight(tableDef)
	if err != nil {
		return fmt.Errorf("failed to measure page-local table: %w", err)
	}
	if err := validateWholeBlockHeight("page-local table", tableHeight+bottomMargin, state.layout.CurrentFlowBottom()-yPos); err != nil {
		return err
	}
	state.layout.PDF.SetXY(xPos, yPos)
	return state.layout.tableRenderer.RenderTable(tableDef)
}

func (state *docFlowState) nextPage() error {
	if err := state.layout.NextFlowPage(); err != nil {
		return err
	}
	state.x, state.y, state.maxWidth = state.layout.CurrentFlowBox()
	state.currentY = state.y
	state.pendingBottomMargin = 0
	return nil
}

func (state *docFlowState) renderElement(elem pdfdom.PDFElementNode) (bool, error) {
	switch node := elem.(type) {
	case *pdfdom.ElemDiv, *pdfdom.ElemH1, *pdfdom.ElemH2, *pdfdom.ElemH3:
		return state.renderBlock(node)
	case *pdfdom.ElemTable:
		return false, state.renderTable(node)
	case *pdfdom.ElemImg:
		return state.renderReplaced(node, "image")
	case *pdfdom.ElemSVG:
		return state.renderReplaced(node, "svg")
	case *pdfdom.ElemUseTemplate:
		return false, state.renderUseTemplate(node)
	case *pdfdom.ElemCreateTemplate:
		return false, state.renderCreateTemplate(node)
	default:
		return false, nil
	}
}

func (state *docFlowState) renderBlock(node pdfdom.PDFElementNode) (bool, error) {
	topMargin, bottomMargin := flowBlockMargins(node, nil)
	collapseMargins := isVerticalMarginCollapsible(node)
	xPos, yPos, width, absolute, err := state.prepareBlockPlacement(node, topMargin, bottomMargin, collapseMargins)
	if err != nil {
		return false, err
	}
	box := pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap}
	measured, err := state.engine.MeasureInBox(node, &box)
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to measure doc flow element", err)
	}
	if !absolute && measured.Height > state.layout.CurrentFlowBottom()-yPos {
		if !state.persistCursor {
			return false, validateWholeBlockHeight("page-local overlay", measured.Height, state.layout.CurrentFlowBottom()-yPos)
		}
		return false, state.renderBlockContinuation(node, box, bottomMargin)
	}
	if absolute {
		if err = validateAbsoluteElementBounds(node.ElementType(), xPos, yPos, measured.Width, measured.Height, state.layout.pageWidth, state.layout.pageHeight); err != nil {
			return false, err
		}
	}
	metrics, err := state.engine.RenderInBox(node, &box)
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to render doc flow element", err)
	}
	if !absolute {
		state.currentY = yPos + topMargin + max(0, metrics.Height-topMargin-bottomMargin)
		state.pendingBottomMargin = bottomMargin
	}
	return false, nil
}

func (state *docFlowState) prepareBlockPlacement(node pdfdom.PDFElementNode, topMargin, bottomMargin float64, collapseMargins bool) (float64, float64, float64, bool, error) {
	xPos, yPos, width, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	if absolute {
		return xPos, yPos, width, true, nil
	}
	contentTop := state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, collapseMargins)
	yPos = contentTop - topMargin
	metrics, err := state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return 0, 0, 0, false, state.layout.recoverableRenderError("failed to measure doc flow element", err)
	}
	contentHeight := max(0, metrics.Height-topMargin-bottomMargin)
	if state.currentY <= state.y || contentTop+contentHeight+bottomMargin <= state.layout.CurrentFlowBottom() {
		return xPos, yPos, width, false, nil
	}
	if err := state.nextPage(); err != nil {
		return 0, 0, 0, false, err
	}
	xPos, _, width, absolute = state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	contentTop = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, collapseMargins)
	return xPos, contentTop - topMargin, width, absolute, nil
}

func (state *docFlowState) renderReplaced(node pdfdom.PDFElementNode, kind string) (bool, error) {
	topMargin, bottomMargin := flowBlockMargins(node, nil)
	xPos, yPos, width, absolute, skip, err := state.prepareReplacedPlacement(node, kind, topMargin, bottomMargin)
	if err != nil || skip {
		return skip, err
	}
	measured, err := state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to measure doc "+kind, err)
	}
	if err = state.validateReplacedBounds(kind, absolute, xPos, yPos, measured); err != nil {
		return false, err
	}
	metrics, err := state.engine.RenderInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to render doc "+kind, err)
	}
	if !absolute {
		state.currentY = yPos + topMargin + max(0, metrics.Height-topMargin-bottomMargin)
		state.pendingBottomMargin = bottomMargin
	}
	return false, nil
}

func (state *docFlowState) prepareReplacedPlacement(node pdfdom.PDFElementNode, kind string, topMargin, bottomMargin float64) (float64, float64, float64, bool, bool, error) {
	xPos, yPos, width, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	if absolute {
		return xPos, yPos, width, true, false, nil
	}
	contentTop := state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, false)
	yPos = contentTop - topMargin
	metrics, err := state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return 0, 0, 0, false, true, state.layout.recoverableRenderError("failed to measure doc "+kind, err)
	}
	contentHeight := max(0, metrics.Height-topMargin-bottomMargin)
	if state.currentY <= state.y || contentTop+contentHeight+bottomMargin <= state.layout.CurrentFlowBottom() {
		return xPos, yPos, width, false, false, nil
	}
	if err := state.nextPage(); err != nil {
		return 0, 0, 0, false, false, err
	}
	xPos, _, width, absolute = state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	contentTop = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, false)
	return xPos, contentTop - topMargin, width, absolute, false, nil
}

func (state *docFlowState) validateReplacedBounds(kind string, absolute bool, xPos, yPos float64, measured PDFTextMetrics) error {
	if absolute {
		return validateAbsoluteElementBounds(kind, xPos, yPos, measured.Width, measured.Height, state.layout.pageWidth, state.layout.pageHeight)
	}
	return validateWholeBlockHeight(kind, measured.Height, state.layout.CurrentFlowBottom()-yPos)
}

func (state *docFlowState) renderTable(node *pdfdom.ElemTable) error {
	xPos, yPos, width, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	tableDef, err := state.layout.TableDefFromElement(node, width)
	if err != nil {
		return fmt.Errorf("failed to build table definition from doc flow: %w", err)
	}
	topMargin, bottomMargin := tableBlockMargins(tableDef)
	if !absolute {
		yPos = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, isVerticalMarginCollapsible(node))
		if !state.persistCursor {
			return state.renderPageLocalTable(tableDef, xPos, yPos, bottomMargin)
		}
		return state.renderPaginatedTable(node, tableDef, xPos, yPos)
	}
	tableHeight, err := state.layout.tableRenderer.MeasureTableHeight(tableDef)
	if err != nil {
		return fmt.Errorf("failed to measure absolute table: %w", err)
	}
	if err := validateAbsoluteElementBounds("table", xPos, yPos, width, tableHeight, state.layout.pageWidth, state.layout.pageHeight); err != nil {
		return err
	}
	state.layout.PDF.SetXY(xPos, yPos)
	if err := state.layout.tableRenderer.RenderTable(tableDef); err != nil {
		return fmt.Errorf("failed to render table from doc flow: %w", err)
	}
	return nil
}

func (state *docFlowState) renderUseTemplate(node *pdfdom.ElemUseTemplate) error {
	xPos, yPos, _, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	height, _, err := state.layout.RenderUseTemplateElement(node, xPos, yPos)
	if err != nil {
		return state.layout.recoverableRenderError("failed to render use-template element", err)
	}
	if !absolute {
		state.currentY += height
		state.pendingBottomMargin = 0
	}
	return nil
}

func (state *docFlowState) renderCreateTemplate(node *pdfdom.ElemCreateTemplate) error {
	if err := state.layout.RenderCreateTemplateElement(node); err != nil {
		return state.layout.recoverableRenderError("failed to create template", err)
	}
	return nil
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
	var top, bottom float64
	switch n := node.(type) {
	case *pdfdom.ElemDiv:
		top = htmlLengthToFloat(n, "marginTop", "margin-top")
		bottom = htmlLengthToFloat(n, "marginBottom", "margin-bottom")
	case *pdfdom.ElemH1:
		top = headingDefaultMargin(n)
		bottom = headingDefaultMargin(n)
		if _, ok := n.Attribute("marginTop"); ok {
			top = htmlLengthToFloat(n, "marginTop", "margin-top")
		} else if _, ok := n.Attribute("margin-top"); ok {
			top = htmlLengthToFloat(n, "marginTop", "margin-top")
		}
		if _, ok := n.Attribute("marginBottom"); ok {
			bottom = htmlLengthToFloat(n, "marginBottom", "margin-bottom")
		} else if _, ok := n.Attribute("margin-bottom"); ok {
			bottom = htmlLengthToFloat(n, "marginBottom", "margin-bottom")
		}
	case *pdfdom.ElemH2, *pdfdom.ElemH3:
		top = htmlLengthToFloat(n, "marginTop", "margin-top")
		bottom = htmlLengthToFloat(n, "marginBottom", "margin-bottom")
	case *pdfdom.ElemImg, *pdfdom.ElemSVG:
		top = htmlLengthToFloat(n, "marginTop", "margin-top")
		bottom = htmlLengthToFloat(n, "marginBottom", "margin-bottom")
	case *pdfdom.ElemTable:
		if table != nil {
			top, bottom = tableBlockMargins(table)
		}
	}
	return top, bottom
}

const headingDefaultMarginRatio = 0.67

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
	case *pdfdom.ElemDiv, *pdfdom.ElemH1, *pdfdom.ElemH2, *pdfdom.ElemH3, *pdfdom.ElemTable:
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
