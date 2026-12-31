package pdfrender

import (
	"context"
	"fmt"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

const tableCursorGap = 5.0

func (state *docFlowState) renderPaginatedTable(ctx context.Context, node *pdfdom.ElemTable, initial *TableDef, initialX, initialY float64) error {
	headerCount := leadingHeaderRowCount(initial.Rows)
	dataIndex := headerCount
	if dataIndex == len(initial.Rows) {
		dataIndex = 0
		headerCount = 0
	}
	firstFragment := true
	tableDef := initial
	xPos, yPos := initialX, initialY

	for dataIndex < len(tableDef.Rows) {
		nextIndex, advanced, err := state.renderPaginatedTableStep(ctx, node, &tableDef, &xPos, &yPos, headerCount, dataIndex, firstFragment)
		if err != nil {
			return err
		}
		if !advanced {
			continue
		}
		dataIndex = nextIndex
		firstFragment = false
		if dataIndex < len(tableDef.Rows) {
			tableDef, xPos, yPos, err = state.nextTablePage(ctx, node)
			if err != nil {
				return err
			}
		}
	}

	state.currentY = state.layout.PDF.GetY()
	state.pendingBottomMargin = tableDef.MarginBottom
	return nil
}

func (state *docFlowState) renderPaginatedTableStep(ctx context.Context, node *pdfdom.ElemTable, tableDef **TableDef, xPos, yPos *float64, headerCount, dataIndex int, firstFragment bool) (int, bool, error) {
	rowHeights, err := state.layout.tableRenderer.resolvedRowHeights(*tableDef)
	if err != nil {
		return dataIndex, false, fmt.Errorf("failed to measure table rows: %w", err)
	}
	available := state.layout.CurrentFlowBottom() - *yPos - (*tableDef).MarginBottom - tableCursorGap
	fragmentRows, end, baseHeight := selectTableFragment(*tableDef, rowHeights, headerCount, dataIndex, available, firstFragment)
	if state.shouldDeferTableToNextPage(node, *tableDef, rowHeights, end, dataIndex, firstFragment) {
		nextTable, nextX, nextY, pageErr := state.nextTablePage(ctx, node)
		if pageErr != nil {
			return dataIndex, false, pageErr
		}
		*tableDef, *xPos, *yPos = nextTable, nextX, nextY
		return dataIndex, false, nil
	}
	if end == dataIndex {
		return dataIndex, false, fmt.Errorf("table row %d height %.2f exceeds available content height %.2f with repeated headers", dataIndex, rowHeights[dataIndex], available-baseHeight)
	}
	if err := state.renderTableFragment(ctx, *tableDef, fragmentRows, *xPos, *yPos, firstFragment); err != nil {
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

func (state *docFlowState) renderTableFragment(ctx context.Context, table *TableDef, rows []RowDef, x, y float64, first bool) error {
	fragment := *table
	fragment.Rows = rows
	if !first {
		fragment.Title = ""
	}
	state.layout.PDF.SetXY(x, y)
	return state.layout.tableRenderer.RenderTable(ctx, &fragment)
}

func (state *docFlowState) nextTablePage(ctx context.Context, node *pdfdom.ElemTable) (*TableDef, float64, float64, error) {
	if err := state.nextPage(ctx); err != nil {
		return nil, 0, 0, err
	}
	return state.rebuildTableForCurrentPage(node)
}

func selectTableFragment(table *TableDef, rowHeights []float64, headerCount, dataIndex int, available float64, firstFragment bool) ([]RowDef, int, float64) {
	cellSpacing := tableCellSpacing(table)
	baseHeight := cellSpacing
	if firstFragment && table.Title != "" {
		baseHeight += defaultTableFontSize + defaultTableFontSize
	}
	rows := append([]RowDef(nil), table.Rows[:headerCount]...)
	for index := range headerCount {
		baseHeight += rowHeights[index] + cellSpacing
	}
	end := dataIndex
	used := baseHeight
	for end < len(table.Rows) && used+rowHeights[end]+cellSpacing <= available {
		rows = append(rows, table.Rows[end])
		used += rowHeights[end] + cellSpacing
		end++
	}
	return rows, end, baseHeight
}

func (state *docFlowState) rebuildTableForCurrentPage(node *pdfdom.ElemTable) (*TableDef, float64, float64, error) {
	xPos, _, width, _ := state.layout.ResolveFlowPlacement(node, state.x, state.currentY, state.maxWidth)
	tableDef, err := state.layout.TableDefFromElement(node, width)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("failed to rebuild table definition after page break: %w", err)
	}
	topMargin, _ := tableBlockMargins(tableDef)
	yPos := state.currentY + interElementSpacing(state.pendingBottomMargin, topMargin, isVerticalMarginCollapsible(node))
	return tableDef, xPos, yPos, nil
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
