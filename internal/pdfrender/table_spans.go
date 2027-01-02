package pdfrender

import (
	"errors"
	"fmt"
	"iter"
)

type tableCellPlacement struct {
	cellIndex int
	column    int
	span      int
	offset    float64
	width     float64
}

func eachTableCellPlacement(row *RowDef, colWidths []float64) iter.Seq[tableCellPlacement] {
	return func(yield func(tableCellPlacement) bool) {
		column := 0
		offset := 0.0
		for cellIndex := range row.Cells {
			span := normalizedColspan(row.Cells[cellIndex].Colspan)
			width := 0.0
			for idx := column; idx < column+span && idx < len(colWidths); idx++ {
				width += colWidths[idx]
			}
			if !yield(tableCellPlacement{cellIndex: cellIndex, column: column, span: span, offset: offset, width: width}) {
				return
			}
			column += span
			offset += width
		}
	}
}

func tableCellPlacements(row *RowDef, colWidths []float64) []tableCellPlacement {
	placements := make([]tableCellPlacement, 0, len(row.Cells))
	for placement := range eachTableCellPlacement(row, colWidths) {
		placements = append(placements, placement)
	}
	return placements
}

func normalizedColspan(span int) int {
	if span < 1 {
		return 1
	}
	return span
}

func validateTableSpans(table *TableDef, columnCount int) error {
	for rowIndex := range table.Rows {
		row := &table.Rows[rowIndex]
		occupied := 0
		for cellIndex := range row.Cells {
			span := normalizedColspan(row.Cells[cellIndex].Colspan)
			if span > columnCount-occupied {
				return fmt.Errorf("table row %d cell %d colspan %d exceeds %d remaining columns", rowIndex, cellIndex, span, columnCount-occupied)
			}
			occupied += span
		}
	}
	return nil
}

func (tr *TableRenderer) resolvedTableLayoutAndHeights(table *TableDef) (resolvedTableLayout, []float64, error) {
	if table == nil {
		return resolvedTableLayout{}, nil, errors.New("table cannot be nil")
	}
	if len(table.Columns) == 0 {
		return resolvedTableLayout{}, nil, errors.New("table must define at least one column")
	}
	layout := tr.resolveTableLayout(table)
	if err := validateTableSpans(table, len(layout.colWidths)); err != nil {
		return resolvedTableLayout{}, nil, err
	}
	heights := make([]float64, len(table.Rows))
	for rowIndex := range table.Rows {
		row := &table.Rows[rowIndex]
		height := row.Height
		if height == 0 {
			height = layout.rowHeightMin
		}
		if calculated := tr.calculateRowHeight(row, height, layout.padding, layout.colWidths); calculated > height {
			height = calculated
		}
		heights[rowIndex] = height
	}
	return layout, heights, nil
}

func (tr *TableRenderer) resolvedRowHeights(table *TableDef) ([]float64, error) {
	_, heights, err := tr.resolvedTableLayoutAndHeights(table)
	return heights, err
}
