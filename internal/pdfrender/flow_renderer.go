package pdfrender

import (
	"context"
	"errors"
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
func RenderDocTemplateFlow(ctx context.Context, l *LayoutPDF, elements []pdfdom.PDFElementNode) error {
	return renderDocTemplateFlow(ctx, l, elements, true)
}

// RenderDocTemplateOverlay renders page-local content without advancing the
// persistent normal-flow cursor.
func RenderDocTemplateOverlay(ctx context.Context, l *LayoutPDF, elements []pdfdom.PDFElementNode) error {
	return renderDocTemplateFlow(ctx, l, elements, false)
}

func renderDocTemplateFlow(ctx context.Context, l *LayoutPDF, elements []pdfdom.PDFElementNode, persistCursor bool) error {
	if l == nil || l.PDF == nil {
		return errors.New("layout PDF is not initialized")
	}
	remaining, err := registerRunningFooter(ctx, l, elements)
	if err != nil {
		return err
	}

	state := newDocFlowState(l, persistCursor)
	for idx, elem := range remaining {
		nextElem := nextVisibleFlowElement(remaining[idx+1:])
		if err := state.renderFlowElement(ctx, elem, nextElem); err != nil {
			return err
		}
	}
	state.persist()
	return nil
}

func nextVisibleFlowElement(rest []pdfdom.PDFElementNode) pdfdom.PDFElementNode {
	for _, candidate := range rest {
		if candidate != nil && !isDisplayNone(candidate) {
			return candidate
		}
	}
	return nil
}

func registerRunningFooter(ctx context.Context, l *LayoutPDF, elements []pdfdom.PDFElementNode) ([]pdfdom.PDFElementNode, error) {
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
			err = l.RegisterRunningElementTemplate(ctx, name, elem)
		} else {
			err = l.SetRunningFooterTemplateFromElement(ctx, name, elem)
		}
		if err != nil {
			if recErr := l.recoverableRenderError(errMsg, err, name); recErr != nil {
				return nil, recErr
			}
		}
	}
	return remaining, nil
}

func (state *docFlowState) renderFlowElement(ctx context.Context, elem, nextElem pdfdom.PDFElementNode) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("layout canceled: %w", err)
		}
	}
	if elem == nil || isDisplayNone(elem) {
		return nil
	}
	if err := state.applyPageBreak(ctx, ShouldBreakPageBefore(elem), "before"); err != nil {
		return err
	}
	if err := state.applyKeepWithNext(ctx, elem, nextElem); err != nil {
		return err
	}
	skipPageAfter, err := state.renderElement(ctx, elem)
	if err != nil {
		return err
	}
	if skipPageAfter {
		return nil
	}
	return state.applyPageBreak(ctx, ShouldBreakPageAfter(elem), "after")
}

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
	total := tableCursorGap
	for i := range keepRows {
		total += heights[i]
	}
	return total
}

func (state *docFlowState) applyPageBreak(ctx context.Context, required bool, position string) error {
	if !required {
		return nil
	}
	if !state.persistCursor {
		return fmt.Errorf("page-local overlay cannot contain break-%s: page", position)
	}
	return state.nextPage(ctx)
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

func (state *docFlowState) renderPageLocalTable(ctx context.Context, tableDef *TableDef, xPos, yPos, bottomMargin float64) error {
	tableHeight, err := state.layout.tableRenderer.MeasureTableHeight(tableDef)
	if err != nil {
		return fmt.Errorf("failed to measure page-local table: %w", err)
	}
	if err := validateWholeBlockHeight("page-local table", tableHeight+bottomMargin, state.layout.CurrentFlowBottom()-yPos); err != nil {
		return err
	}
	state.layout.PDF.SetXY(xPos, yPos)
	return state.layout.tableRenderer.RenderTable(ctx, tableDef)
}

func (state *docFlowState) nextPage(ctx context.Context) error {
	if err := state.layout.NextFlowPage(ctx); err != nil {
		return err
	}
	state.x, state.y, state.maxWidth = state.layout.CurrentFlowBox()
	state.currentY = state.y
	state.pendingBottomMargin = 0
	return nil
}

func (state *docFlowState) renderElement(ctx context.Context, elem pdfdom.PDFElementNode) (bool, error) {
	switch node := elem.(type) {
	case *pdfdom.ElemDiv, *pdfdom.ElemH1, *pdfdom.ElemH2, *pdfdom.ElemH3:
		return state.renderBlock(ctx, node)
	case *pdfdom.ElemTable:
		return false, state.renderTable(ctx, node)
	case *pdfdom.ElemImg:
		return state.renderReplaced(ctx, node, "image")
	case *pdfdom.ElemSVG:
		return state.renderReplaced(ctx, node, "svg")
	case *pdfdom.ElemUseTemplate:
		return false, state.renderUseTemplate(node)
	case *pdfdom.ElemCreateTemplate:
		return false, state.renderCreateTemplate(ctx, node)
	default:
		return false, nil
	}
}

func (state *docFlowState) renderBlock(ctx context.Context, node pdfdom.PDFElementNode) (bool, error) {
	topMargin, bottomMargin := flowBlockMargins(node, nil)
	collapseMargins := isVerticalMarginCollapsible(node)
	xPos, yPos, width, absolute, err := state.prepareBlockPlacement(ctx, node, topMargin, bottomMargin, collapseMargins)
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
		return false, state.renderBlockContinuation(ctx, node, box, bottomMargin)
	}
	if absolute {
		if err = validateAbsoluteElementBounds(node.ElementType(), xPos, yPos, measured.Width, measured.Height, state.layout.pageWidth, state.layout.pageHeight); err != nil {
			return false, err
		}
	}
	metrics, err := state.engine.RenderInBox(ctx, node, &box)
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to render doc flow element", err)
	}
	if !absolute {
		state.currentY = yPos + topMargin + max(0, metrics.Height-topMargin-bottomMargin)
		state.pendingBottomMargin = bottomMargin
	}
	return false, nil
}

func (state *docFlowState) prepareBlockPlacement(ctx context.Context, node pdfdom.PDFElementNode, topMargin, bottomMargin float64, collapseMargins bool) (float64, float64, float64, bool, error) {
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
	if err := state.nextPage(ctx); err != nil {
		return 0, 0, 0, false, err
	}
	xPos, _, width, absolute = state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	contentTop = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, collapseMargins)
	return xPos, contentTop - topMargin, width, absolute, nil
}

func (state *docFlowState) renderReplaced(ctx context.Context, node pdfdom.PDFElementNode, kind string) (bool, error) {
	topMargin, bottomMargin := flowBlockMargins(node, nil)
	xPos, yPos, width, absolute, skip, err := state.prepareReplacedPlacement(ctx, node, kind, topMargin, bottomMargin)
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
	metrics, err := state.engine.RenderInBox(ctx, node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to render doc "+kind, err)
	}
	if !absolute {
		state.currentY = yPos + topMargin + max(0, metrics.Height-topMargin-bottomMargin)
		state.pendingBottomMargin = bottomMargin
	}
	return false, nil
}

func (state *docFlowState) prepareReplacedPlacement(ctx context.Context, node pdfdom.PDFElementNode, kind string, topMargin, bottomMargin float64) (float64, float64, float64, bool, bool, error) {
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
	if err := state.nextPage(ctx); err != nil {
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

func (state *docFlowState) renderTable(ctx context.Context, node *pdfdom.ElemTable) error {
	xPos, yPos, width, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	tableDef, err := state.layout.TableDefFromElement(node, width)
	if err != nil {
		return fmt.Errorf("failed to build table definition from doc flow: %w", err)
	}
	topMargin, bottomMargin := tableBlockMargins(tableDef)
	if !absolute {
		yPos = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, isVerticalMarginCollapsible(node))
		if !state.persistCursor {
			return state.renderPageLocalTable(ctx, tableDef, xPos, yPos, bottomMargin)
		}
		return state.renderPaginatedTable(ctx, node, tableDef, xPos, yPos)
	}
	tableHeight, err := state.layout.tableRenderer.MeasureTableHeight(tableDef)
	if err != nil {
		return fmt.Errorf("failed to measure absolute table: %w", err)
	}
	if err := validateAbsoluteElementBounds("table", xPos, yPos, width, tableHeight, state.layout.pageWidth, state.layout.pageHeight); err != nil {
		return err
	}
	state.layout.PDF.SetXY(xPos, yPos)
	if err := state.layout.tableRenderer.RenderTable(ctx, tableDef); err != nil {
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

func (state *docFlowState) renderCreateTemplate(ctx context.Context, node *pdfdom.ElemCreateTemplate) error {
	if err := state.layout.RenderCreateTemplateElement(ctx, node); err != nil {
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
	case *pdfdom.ElemDiv, *pdfdom.ElemH2, *pdfdom.ElemH3, *pdfdom.ElemImg, *pdfdom.ElemSVG:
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
