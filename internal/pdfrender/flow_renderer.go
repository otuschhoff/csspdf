package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

func parseRunningPositionName(raw string) (string, bool) {
	const runningPrefix = "running("
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) <= len(runningPrefix)+1 || !strings.EqualFold(trimmed[:len(runningPrefix)], runningPrefix) || trimmed[len(trimmed)-1] != ')' {
		return "", false
	}
	ident := strings.TrimSpace(trimmed[len(runningPrefix) : len(trimmed)-1])
	if ident == "" {
		return "", false
	}
	for i := range len(ident) {
		ch := ident[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
			continue
		}
		return "", false
	}
	return strings.ToLower(ident), true
}

// ExtractRunningFooterElement finds the first element with
// position="running(name)" and returns the matched name, the element, and a
// filtered slice without it. When name is empty, the first element with any
// position="running(...)" value is matched. Returns ("", nil, elements) when
// no match is found without allocating a new slice.
func ExtractRunningFooterElement(elements []pdfdom.PDFElementNode, name string) (string, pdfdom.PDFElementNode, []pdfdom.PDFElementNode) {
	if len(elements) == 0 {
		return "", nil, elements
	}
	want := strings.ToLower(strings.TrimSpace(name))
	matchIdx := -1
	var foundName string

	for i, el := range elements {
		raw, ok := el.Attribute("position")
		if !ok {
			continue
		}
		matched, valid := parseRunningPositionName(raw)
		if valid && (want == "" || matched == want) {
			matchIdx = i
			foundName = matched
			break
		}
	}

	if matchIdx < 0 {
		return "", nil, elements
	}
	filtered := make([]pdfdom.PDFElementNode, 0, len(elements)-1)
	filtered = append(filtered, elements[:matchIdx]...)
	filtered = append(filtered, elements[matchIdx+1:]...)
	return foundName, elements[matchIdx], filtered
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
	case *pdfdom.ElemDiv, *pdfdom.ElemH1, *pdfdom.ElemH2, *pdfdom.ElemH3, *pdfdom.ElemUl, *pdfdom.ElemOl:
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

type flowPlacement struct {
	x        float64
	y        float64
	width    float64
	absolute bool
	measured PDFTextMetrics
	skip     bool
}

func (state *docFlowState) renderBlock(ctx context.Context, node pdfdom.PDFElementNode) (bool, error) {
	topMargin, bottomMargin := flowBlockMargins(node, nil)
	collapseMargins := isVerticalMarginCollapsible(node)
	placed, err := state.prepareFlowPlacement(ctx, node, topMargin, bottomMargin, collapseMargins, "failed to measure doc flow element")
	if err != nil {
		return placed.skip, err
	}
	box := pdfdom.PDFTextBox{X: placed.x, Y: placed.y, Width: placed.width, Fit: pdfdom.TextFitWrap}
	if !placed.absolute && placed.measured.Height > state.layout.CurrentFlowBottom()-placed.y {
		if !state.persistCursor {
			return false, validateWholeBlockHeight("page-local overlay", placed.measured.Height, state.layout.CurrentFlowBottom()-placed.y)
		}
		return false, state.renderBlockContinuation(ctx, node, box, bottomMargin)
	}
	if placed.absolute {
		if err = validateAbsoluteElementBounds(node.ElementType(), placed.x, placed.y, placed.measured.Width, placed.measured.Height, state.layout.pageWidth, state.layout.pageHeight); err != nil {
			return false, err
		}
	}
	metrics, err := state.engine.RenderInBox(ctx, node, &box)
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to render doc flow element", err)
	}
	if !placed.absolute {
		state.currentY = placed.y + topMargin + max(0, metrics.Height-topMargin-bottomMargin)
		state.pendingBottomMargin = bottomMargin
	}
	return false, nil
}

func (state *docFlowState) renderReplaced(ctx context.Context, node pdfdom.PDFElementNode, kind string) (bool, error) {
	topMargin, bottomMargin := flowBlockMargins(node, nil)
	placed, err := state.prepareFlowPlacement(ctx, node, topMargin, bottomMargin, false, "failed to measure doc "+kind)
	if err != nil || placed.skip {
		return placed.skip, err
	}
	if err = state.validateReplacedBounds(kind, placed.absolute, placed.x, placed.y, placed.measured); err != nil {
		return false, err
	}
	metrics, err := state.engine.RenderInBox(ctx, node, &pdfdom.PDFTextBox{X: placed.x, Y: placed.y, Width: placed.width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return true, state.layout.recoverableRenderError("failed to render doc "+kind, err)
	}
	if !placed.absolute {
		state.currentY = placed.y + topMargin + max(0, metrics.Height-topMargin-bottomMargin)
		state.pendingBottomMargin = bottomMargin
	}
	return false, nil
}

func (state *docFlowState) prepareFlowPlacement(ctx context.Context, node pdfdom.PDFElementNode, topMargin, bottomMargin float64, collapseMargins bool, measureErrMsg string) (flowPlacement, error) {
	xPos, yPos, width, absolute := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	if absolute {
		measured, err := state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
		if err != nil {
			return flowPlacement{skip: true}, state.layout.recoverableRenderError(measureErrMsg, err)
		}
		yPos = resolveAbsoluteBottomY(node, yPos, measured.Height, state.layout.pageHeight)
		return flowPlacement{x: xPos, y: yPos, width: width, absolute: true, measured: measured}, nil
	}
	contentTop := state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, collapseMargins)
	yPos = contentTop - topMargin
	metrics, err := state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return flowPlacement{skip: true}, state.layout.recoverableRenderError(measureErrMsg, err)
	}
	contentHeight := max(0, metrics.Height-topMargin-bottomMargin)
	if state.currentY <= state.y || contentTop+contentHeight+bottomMargin <= state.layout.CurrentFlowBottom() {
		return flowPlacement{x: xPos, y: yPos, width: width, measured: metrics}, nil
	}
	if err = state.nextPage(ctx); err != nil {
		return flowPlacement{}, err
	}
	prevWidth := width
	xPos, _, width, absolute = state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	contentTop = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, collapseMargins)
	yPos = contentTop - topMargin
	if width != prevWidth {
		metrics, err = state.engine.MeasureInBox(node, &pdfdom.PDFTextBox{X: xPos, Y: yPos, Width: width, Fit: pdfdom.TextFitWrap})
		if err != nil {
			return flowPlacement{skip: true}, state.layout.recoverableRenderError(measureErrMsg, err)
		}
	}
	return flowPlacement{x: xPos, y: yPos, width: width, absolute: absolute, measured: metrics}, nil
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
	yPos = resolveAbsoluteBottomY(node, yPos, tableHeight, state.layout.pageHeight)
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
