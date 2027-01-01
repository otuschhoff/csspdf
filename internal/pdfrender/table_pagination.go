package pdfrender

import (
	"context"
	"fmt"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

const tableCursorGap = 5.0

type paginatedTableCursor struct {
	tableDef   *TableDef
	layout     resolvedTableLayout
	rowHeights []float64
	availWidth float64
	xPos       float64
	yPos       float64
}

func (state *docFlowState) renderPaginatedTable(ctx context.Context, node *pdfdom.ElemTable, initial *TableDef, initialX, initialY float64) error {
	headerCount := leadingHeaderRowCount(initial.Rows)
	dataIndex := headerCount
	if dataIndex == len(initial.Rows) {
		dataIndex = 0
		headerCount = 0
	}
	layout, rowHeights, err := state.layout.tableRenderer.resolvedTableLayoutAndHeights(initial)
	if err != nil {
		return fmt.Errorf("failed to measure table rows: %w", err)
	}
	cursor := paginatedTableCursor{
		tableDef:   initial,
		layout:     layout,
		rowHeights: rowHeights,
		availWidth: state.maxWidth,
		xPos:       initialX,
		yPos:       initialY,
	}
	firstFragment := true

	for dataIndex < len(cursor.tableDef.Rows) {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("table pagination canceled at row %d: %w", dataIndex, err)
			}
		}
		nextIndex, advanced, stepErr := state.renderPaginatedTableStep(ctx, node, &cursor, headerCount, dataIndex, firstFragment)
		if stepErr != nil {
			return stepErr
		}
		if !advanced {
			continue
		}
		dataIndex = nextIndex
		firstFragment = false
		if dataIndex < len(cursor.tableDef.Rows) {
			if err := state.advanceTablePage(ctx, node, &cursor); err != nil {
				return err
			}
		}
	}

	state.currentY = state.layout.PDF.GetY()
	state.pendingBottomMargin = cursor.tableDef.MarginBottom
	return nil
}

func (state *docFlowState) renderPaginatedTableStep(ctx context.Context, node *pdfdom.ElemTable, cursor *paginatedTableCursor, headerCount, dataIndex int, firstFragment bool) (int, bool, error) {
	available := state.layout.CurrentFlowBottom() - cursor.yPos - cursor.tableDef.MarginBottom - tableCursorGap
	fragmentRows, fragmentHeights, end, baseHeight := selectTableFragment(cursor.tableDef, cursor.rowHeights, headerCount, dataIndex, available, firstFragment)
	if state.shouldDeferTableToNextPage(node, cursor.tableDef, cursor.rowHeights, end, dataIndex, firstFragment) {
		if pageErr := state.advanceTablePage(ctx, node, cursor); pageErr != nil {
			return dataIndex, false, pageErr
		}
		return dataIndex, false, nil
	}
	if end == dataIndex {
		return dataIndex, false, fmt.Errorf("table row %d height %.2f exceeds available content height %.2f with repeated headers", dataIndex, cursor.rowHeights[dataIndex], available-baseHeight)
	}
	if err := state.renderTableFragment(ctx, cursor.tableDef, cursor.layout, fragmentRows, fragmentHeights, cursor.xPos, cursor.yPos, firstFragment); err != nil {
		return dataIndex, false, fmt.Errorf("failed to render table fragment beginning at row %d: %w", dataIndex, err)
	}
	return end, true, nil
}

func (state *docFlowState) shouldDeferTableToNextPage(node *pdfdom.ElemTable, table *TableDef, rowHeights []float64, end, dataIndex int, firstFragment bool) bool {
	if !firstFragment || state.currentY <= state.y {
		return false
	}
	if end == dataIndex {
		return true
	}
	if !ShouldAvoidBreakInside(node) || end >= len(table.Rows) {
		return false
	}
	fullPageAvailable := state.layout.CurrentFlowBottom() - state.y - table.MarginTop - table.MarginBottom - tableCursorGap
	return tableTotalHeight(table, rowHeights) <= fullPageAvailable
}

func (state *docFlowState) renderTableFragment(ctx context.Context, table *TableDef, layout resolvedTableLayout, rows []RowDef, rowHeights []float64, x, y float64, first bool) error {
	fragment := *table
	fragment.Rows = rows
	if !first {
		fragment.Title = ""
	}
	state.layout.PDF.SetXY(x, y)
	return state.layout.tableRenderer.renderTableWithLayout(ctx, &fragment, layout, rowHeights)
}

func (state *docFlowState) advanceTablePage(ctx context.Context, node *pdfdom.ElemTable, cursor *paginatedTableCursor) error {
	if err := state.nextPage(ctx); err != nil {
		return err
	}
	xPos, _, width, _ := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	if width != cursor.availWidth {
		tableDef, err := state.layout.TableDefFromElement(node, width)
		if err != nil {
			return fmt.Errorf("failed to rebuild table definition after page break: %w", err)
		}
		layout, rowHeights, err := state.layout.tableRenderer.resolvedTableLayoutAndHeights(tableDef)
		if err != nil {
			return fmt.Errorf("failed to measure table rows after page break: %w", err)
		}
		cursor.tableDef = tableDef
		cursor.layout = layout
		cursor.rowHeights = rowHeights
		cursor.availWidth = width
	}
	topMargin, _ := tableBlockMargins(cursor.tableDef)
	cursor.xPos = xPos
	cursor.yPos = state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, isVerticalMarginCollapsible(node))
	return nil
}

func selectTableFragment(table *TableDef, rowHeights []float64, headerCount, dataIndex int, available float64, firstFragment bool) ([]RowDef, []float64, int, float64) {
	cellSpacing := tableCellSpacing(table)
	baseHeight := cellSpacing
	if firstFragment && table.Title != "" {
		baseHeight += defaultTableFontSize + defaultTableFontSize
	}
	rows := append([]RowDef(nil), table.Rows[:headerCount]...)
	heights := append([]float64(nil), rowHeights[:headerCount]...)
	for index := range headerCount {
		baseHeight += rowHeights[index] + cellSpacing
	}
	end := dataIndex
	used := baseHeight
	for end < len(table.Rows) && used+rowHeights[end]+cellSpacing <= available {
		rows = append(rows, table.Rows[end])
		heights = append(heights, rowHeights[end])
		used += rowHeights[end] + cellSpacing
		end++
	}
	return rows, heights, end, baseHeight
}

func leadingHeaderRowCount(rows []RowDef) int {
	count := 0
	for count < len(rows) && rows[count].Header {
		count++
	}
	return count
}

func tableTotalHeight(table *TableDef, rowHeights []float64) float64 {
	total := 0.0
	if table != nil && table.Title != "" {
		total += defaultTableFontSize + defaultTableFontSize
	}
	total += tableRowsHeightWithSpacing(rowHeights, tableCellSpacing(table))
	return total
}
