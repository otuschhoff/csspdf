package pdfrender

import (
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func (l *LayoutPDF) TableDefFromElement(table *pdfdom.ElemTable, availableWidth float64) (*TableDef, error) {
	width, err := parseTableWidthAttr(table, availableWidth)
	if err != nil {
		return nil, err
	}
	padding, paddingSet, err := parseOptionalLayoutLengthAttr(table, "padding")
	if err != nil {
		return nil, err
	}
	rowHeight, _, err := parseOptionalLayoutLengthAttr(table, "rowHeightMin")
	if err != nil {
		return nil, err
	}
	tableDef := &TableDef{Width: width, Padding: padding, PaddingSet: paddingSet, RowHeightMin: rowHeight}
	applyTableStyle(tableDef, table)
	columnsDefined, err := parseTableColumns(tableDef, table)
	if err != nil {
		return nil, err
	}
	if err := l.appendTableChildren(tableDef, table, &columnsDefined); err != nil {
		return nil, err
	}
	return tableDef, nil
}

func applyTableStyle(tableDef *TableDef, table *pdfdom.ElemTable) {
	tableDef.Title = firstTrimmedAttribute(table, "title")
	tableDef.TableLayout = strings.ToLower(firstTrimmedAttribute(table, "tableLayout", "table-layout"))
	tableDef.BorderCollapse = strings.ToLower(firstTrimmedAttribute(table, "borderCollapse", "border-collapse"))
	tableDef.BorderSpacing = htmlLengthToFloat(table, "borderSpacing", "border-spacing")
	applyTableMargins(tableDef, table)
	if tableDef.MarginLeft > 0 || tableDef.MarginRight > 0 {
		if reduced := tableDef.Width - tableDef.MarginLeft - tableDef.MarginRight; reduced > 0 {
			tableDef.Width = reduced
		}
	}
	if maxW := htmlLengthToFloat(table, "maxWidth", "max-width"); maxW > 0 && tableDef.Width > maxW {
		tableDef.Width = maxW
	}
	tableDef.Background = firstTrimmedAttribute(table, "backgroundColor", "background-color")
	applyTableBorder(tableDef, table)
}

func applyTableMargins(tableDef *TableDef, table *pdfdom.ElemTable) {
	spacing := parseBlockMargins(table)
	tableDef.MarginLeft = spacing.marginLeft
	tableDef.MarginRight = spacing.marginRight
	if _, ok := table.Attribute("margin"); ok {
		tableDef.MarginTop, tableDef.MarginTopSet = spacing.marginTop, true
		tableDef.MarginBottom, tableDef.MarginBottomSet = spacing.marginBottom, true
	}
	if _, ok := table.Attribute("marginTop"); ok {
		tableDef.MarginTop, tableDef.MarginTopSet = htmlLengthToFloat(table, "marginTop", "margin-top"), true
	} else if _, ok := table.Attribute("margin-top"); ok {
		tableDef.MarginTop, tableDef.MarginTopSet = htmlLengthToFloat(table, "marginTop", "margin-top"), true
	}
	if _, ok := table.Attribute("marginBottom"); ok {
		tableDef.MarginBottom, tableDef.MarginBottomSet = htmlLengthToFloat(table, "marginBottom", "margin-bottom"), true
	} else if _, ok := table.Attribute("margin-bottom"); ok {
		tableDef.MarginBottom, tableDef.MarginBottomSet = htmlLengthToFloat(table, "marginBottom", "margin-bottom"), true
	}
}

func applyTableBorder(tableDef *TableDef, table *pdfdom.ElemTable) {
	borders := parseBoxBorders(table)
	tableDef.Borders = borders
	tableDef.BorderColor = borders.All.Color
	tableDef.BorderStyle = borders.All.Style
	tableDef.BorderWidth = borders.All.Width
	tableDef.BorderWidthSet = borders.All.WidthSet
}

func parseTableColumns(tableDef *TableDef, table *pdfdom.ElemTable) (bool, error) {
	defined, groupCount := false, 0
	for _, child := range table.ElementChildren() {
		group, ok := child.(*pdfdom.ElemColgroup)
		if !ok {
			continue
		}
		groupCount++
		if groupCount > 1 {
			return false, errors.New("table may contain at most one colgroup")
		}
		columns, err := parseColgroupColumns(group)
		if err != nil {
			return false, err
		}
		tableDef.Columns = columns
		defined = true
	}
	return defined, nil
}

const maxTableColumns = 1000 // matches HTML5 §4.9.11 colspan cap to prevent OOM DoS

func parseColgroupColumns(group *pdfdom.ElemColgroup) ([]ColumnDef, error) {
	children := group.ElementChildren()
	if len(children) > maxTableColumns {
		return nil, fmt.Errorf("table colgroup defines %d columns, exceeding maximum %d", len(children), maxTableColumns)
	}
	columns := make([]ColumnDef, 0, len(children))
	for _, node := range children {
		column, ok := node.(*pdfdom.ElemCol)
		if !ok {
			return nil, errors.New("colgroup contains non-col child")
		}
		width, ok := column.Attribute("width")
		if !ok || strings.TrimSpace(width) == "" {
			columns = append(columns, ColumnDef{})
			continue
		}
		trimmed := strings.TrimSpace(width)
		if strings.HasSuffix(trimmed, "%") {
			pct, valid := parsePositivePercent(trimmed)
			if !valid {
				return nil, newInvalidColWidthError(column, len(columns)+1, width)
			}
			columns = append(columns, ColumnDef{WidthPct: pct})
			continue
		}
		parsed, valid := templateload.ParseLengthValue(trimmed)
		if !valid || parsed < 0 {
			return nil, newInvalidColWidthError(column, len(columns)+1, width)
		}
		columns = append(columns, ColumnDef{Width: parsed})
	}
	return columns, nil
}

func (l *LayoutPDF) appendTableChildren(tableDef *TableDef, table *pdfdom.ElemTable, columnsDefined *bool) error {
	for _, child := range table.ElementChildren() {
		switch element := child.(type) {
		case *pdfdom.ElemColgroup:
			continue
		case *pdfdom.ElemThead:
			if err := l.appendTableSectionRows(tableDef, element.ElementChildren(), true, columnsDefined, "thead"); err != nil {
				return err
			}
		case *pdfdom.ElemTbody:
			if err := l.appendTableSectionRows(tableDef, element.ElementChildren(), false, columnsDefined, "tbody"); err != nil {
				return err
			}
		case *pdfdom.ElemTr:
			if err := l.appendTableRow(tableDef, element, false, columnsDefined); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported table child element %T", child)
		}
	}
	return nil
}

func (l *LayoutPDF) appendTableSectionRows(table *TableDef, nodes []pdfdom.PDFNode, header bool, columnsDefined *bool, section string) error {
	for _, node := range nodes {
		row, ok := node.(*pdfdom.ElemTr)
		if !ok {
			return fmt.Errorf("%s contains non-tr child", section)
		}
		if err := l.appendTableRow(table, row, header, columnsDefined); err != nil {
			return err
		}
	}
	return nil
}

func (l *LayoutPDF) appendTableRow(tableDef *TableDef, row *pdfdom.ElemTr, isHeader bool, columnsDefined *bool) error {
	cells := row.ElementChildren()
	if !*columnsDefined {
		columns, err := columnsFromCells(cells)
		if err != nil {
			return err
		}
		tableDef.Columns, *columnsDefined = columns, true
	}
	rowDef := RowDef{
		Header: isHeader,
		Cells:  make([]CellDef, 0, len(cells)),
	}
	if fill := firstTrimmedAttribute(row, "fill", "backgroundColor", "background-color"); fill != "" {
		rowDef.Fill = fill
	}
	if stroke, ok := row.Attribute("stroke"); ok {
		value := stroke == "true"
		rowDef.Stroke = &value
	}
	if height, ok := row.Attribute("height"); ok {
		if parsed, valid := templateload.ParseLengthValue(height); valid && parsed > 0 {
			rowDef.Height = parsed
		}
	}
	for _, child := range cells {
		cell, err := tableCellFromNode(child)
		if err != nil {
			return err
		}
		rowDef.Cells = append(rowDef.Cells, l.CellDefFromTableCell(cell, isHeader))
	}
	tableDef.Rows = append(tableDef.Rows, rowDef)
	return nil
}

func columnsFromCells(cells []pdfdom.PDFNode) ([]ColumnDef, error) {
	columns := make([]ColumnDef, 0, min(len(cells), maxTableColumns))
	for _, child := range cells {
		cell, err := tableCellFromNode(child)
		if err != nil {
			return nil, err
		}
		column := columnDefFromCell(cell)
		span := 1
		if raw, ok := cell.Attribute("colspan"); ok {
			scanIntAttribute(raw, &span)
		}
		span = normalizedColspan(span)
		if span > maxTableColumns-len(columns) {
			return nil, fmt.Errorf("table column count exceeds maximum %d (colspan %d)", maxTableColumns, span)
		}
		if span > 1 {
			column.Width /= float64(span)
			column.WidthPct /= float64(span)
			column.MinWidth /= float64(span)
			column.MaxWidth /= float64(span)
		}
		for range span {
			columns = append(columns, column)
		}
	}
	return columns, nil
}

// CellDefFromTableCell builds a CellDef from an HTML table cell element.
func (l *LayoutPDF) CellDefFromTableCell(cellElem pdfdom.PDFElementNode, isHeader bool) CellDef {
	cell := CellDef{}
	explicitNormalWeight := applyCellFontAndColors(&cell, cellElem)
	applyCellDimensions(&cell, cellElem)
	explicitAlign := applyCellAlignment(&cell, cellElem, isHeader)
	if colspan, ok := cellElem.Attribute("colspan"); ok {
		scanIntAttribute(colspan, &cell.Colspan)
	}
	if _, ok := cellElem.(*pdfdom.ElemTh); ok && !explicitNormalWeight {
		cell.Bold = true
	}
	if l.applyCellValue(&cell, cellElem, isHeader && !explicitNormalWeight) {
		return cell
	}
	l.applyCellText(&cell, cellElem, explicitAlign)
	return cell
}

func applyCellFontAndColors(cell *CellDef, elem pdfdom.PDFElementNode) bool {
	cell.FontFace = firstTrimmedAttribute(elem, "fontFace", "font-face")
	cell.FontStyle = firstTrimmedAttribute(elem, "fontStyle", "font-style")
	explicitNormalWeight := false
	if normalized, ok := templateload.NormalizeCSSFontWeight(firstTrimmedAttribute(elem, "font-weight")); ok {
		if normalized == cssFontWeightBold {
			cell.FontStyle = strings.TrimSpace(cell.FontStyle + " " + cssFontWeightBold)
		} else {
			explicitNormalWeight = true
		}
	}
	cell.FontColor = firstTrimmedAttribute(elem, "fontColor", "font-color")
	cell.Background = firstTrimmedAttribute(elem, "fill", "backgroundColor", "background-color")
	applyCellBorder(cell, elem)
	return explicitNormalWeight
}

func applyCellBorder(cell *CellDef, elem pdfdom.PDFElementNode) {
	borders := parseBoxBorders(elem)
	cell.Borders = borders
	cell.BorderColor = borders.All.Color
	cell.BorderStyle = borders.All.Style
	cell.BorderWidth = borders.All.Width
	cell.BorderWidthSet = borders.All.WidthSet
}

func applyCellDimensions(cell *CellDef, elem pdfdom.PDFElementNode) {
	cell.FontSize = parseTableFloat(firstTrimmedAttribute(elem, "fontSize", "font-size"))
	applyCellLineHeight(cell, firstTrimmedAttribute(elem, "lineHeight", "line-height"))
	cell.TextDecoration = strings.ToLower(firstTrimmedAttribute(elem, "textDecoration", "text-decoration"))
	cell.TextTransform = strings.ToLower(firstTrimmedAttribute(elem, "textTransform", "text-transform"))
	cell.LetterSpacing = htmlLengthToFloat(elem, "letterSpacing", "letter-spacing")
	top, right, bottom, left := parsePaddingBox(elem)
	if raw, ok := elem.Attribute("padding"); ok {
		if _, _, _, _, valid := templateload.ParseBoxShorthand(raw); valid {
			cell.PaddingTopSet, cell.PaddingRightSet, cell.PaddingBottomSet, cell.PaddingLeftSet = true, true, true, true
		}
	}
	if hasValidSidePadding(elem, "paddingTop", "padding-top") {
		cell.PaddingTopSet = true
	}
	if hasValidSidePadding(elem, "paddingRight", "padding-right") {
		cell.PaddingRightSet = true
	}
	if hasValidSidePadding(elem, "paddingBottom", "padding-bottom") {
		cell.PaddingBottomSet = true
	}
	if hasValidSidePadding(elem, "paddingLeft", "padding-left") {
		cell.PaddingLeftSet = true
	}
	cell.PaddingTop, cell.PaddingRight, cell.PaddingBottom, cell.PaddingLeft = top, right, bottom, left
}

func hasValidSidePadding(elem pdfdom.PDFElementNode, camel, kebab string) bool {
	for _, key := range [...]string{camel, kebab} {
		if raw, ok := elem.Attribute(key); ok {
			if v, valid := templateload.ParseLengthValue(raw); valid && v >= 0 {
				return true
			}
		}
	}
	return false
}

func hasCSSLengthUnit(trimmed string) bool {
	for _, suffix := range []string{"pt", "px", "mm", "cm", "in"} {
		if strings.HasSuffix(trimmed, suffix) {
			return true
		}
	}
	return false
}

func applyCellLineHeight(cell *CellDef, raw string) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "normal" {
		return
	}
	if pctRaw, isPct := strings.CutSuffix(trimmed, "%"); isPct {
		if v, ok := templateload.ParseLengthValue(pctRaw); ok && v > 0 {
			cell.LineHeight = v / percentScale
			cell.LineHeightPt = 0
		}
		return
	}
	v, ok := templateload.ParseLengthValue(trimmed)
	if !ok || v <= 0 {
		return
	}
	if hasCSSLengthUnit(trimmed) {
		cell.LineHeightPt = v
		return
	}
	cell.LineHeight = v
	cell.LineHeightPt = 0
}

func applyCellAlignment(cell *CellDef, elem pdfdom.PDFElementNode, isHeader bool) bool {
	whiteSpace := firstTrimmedAttribute(elem, "whiteSpace", "white-space")
	cell.NoWrap = strings.EqualFold(whiteSpace, "nowrap")
	cell.VAlign = strings.ToLower(firstTrimmedAttribute(elem, "verticalAlign", "vertical-align"))
	if align, ok := elem.Attribute("align"); ok {
		cell.Align = tableAlignFromAttr(align)
		return true
	}
	if isHeader {
		cell.Align = "C"
	}
	return false
}

func (l *LayoutPDF) applyCellValue(cell *CellDef, elem pdfdom.PDFElementNode, isHeader bool) bool {
	for _, child := range elem.ElementChildren() {
		switch value := child.(type) {
		case *pdfdom.ElemCurrencyValue:
			cell.Text = value.Format(l.Formatter)
		case *pdfdom.ElemDateValue:
			cell.Text = value.Format(l.Formatter)
		case *pdfdom.ElemDurationValue:
			cell.Text = value.Format(l.Formatter)
		case *pdfdom.ElemManDaysValue:
			cell.Text = value.Format(l.Formatter)
		default:
			continue
		}
		cell.Bold = cell.Bold || isHeader
		return true
	}
	return false
}

func (l *LayoutPDF) applyCellText(cell *CellDef, elem pdfdom.PDFElementNode, explicitAlign bool) {
	var textChildren []*pdfdom.PDFTextNode
	for _, child := range elem.ElementChildren() {
		if textNode, ok := child.(*pdfdom.PDFTextNode); ok {
			textChildren = append(textChildren, textNode)
		}
	}
	if len(textChildren) == 0 {
		return
	}
	cell.Text = l.ResolvePDFTextNode(textChildren[0])
	applyMainCellTextStyle(cell, textChildren[0].Style, explicitAlign)
	if len(textChildren) == 2 {
		cell.SubText = l.ResolvePDFTextNode(textChildren[1])
		applySubCellTextStyle(cell, textChildren[1].Style)
	} else if len(textChildren) > 2 {
		var subBuf strings.Builder
		for idx := 1; idx < len(textChildren); idx++ {
			if idx > 1 {
				subBuf.WriteByte('\n')
			}
			subBuf.WriteString(l.ResolvePDFTextNode(textChildren[idx]))
		}
		cell.SubText = subBuf.String()
		applySubCellTextStyle(cell, textChildren[1].Style)
	}
}

func applyMainCellTextStyle(cell *CellDef, style *pdfdom.PDFTextStyle, explicitAlign bool) {
	if style == nil {
		return
	}
	applyMainCellFontStyle(cell, style, explicitAlign)
	applyMainCellTypography(cell, style)
	if style.BackgroundColor != "" {
		cell.BadgeBackground = style.BackgroundColor
		cell.BadgeRadius = style.BorderRadius
		cell.BadgePaddingX = max(style.PaddingLeft, style.PaddingRight)
		cell.BadgePaddingY = max(style.PaddingTop, style.PaddingBottom)
	}
}

func applyMainCellFontStyle(cell *CellDef, style *pdfdom.PDFTextStyle, explicitAlign bool) {
	if style.FontFace != "" {
		cell.FontFace = style.FontFace
	}
	if style.FontStyle != "" {
		cell.FontStyle = style.FontStyle
	}
	if style.FontColor != "" {
		cell.FontColor = style.FontColor
	}
	if style.FontSize > 0 {
		cell.FontSize = style.FontSize
	}
	if style.Align != "" && !explicitAlign {
		cell.Align = textAlignToTableAlign(style.Align)
	}
	cell.Bold = cell.Bold || strings.Contains(style.FontStyle, "B")
	cell.Small = style.FontSize > 0 && style.FontSize <= defaultSmallFontSize
}

func applyMainCellTypography(cell *CellDef, style *pdfdom.PDFTextStyle) {
	if style.LineHeight > 0 {
		cell.LineHeight = style.LineHeight
		cell.LineHeightPt = 0
	}
	if style.LineHeightPt > 0 {
		cell.LineHeightPt = style.LineHeightPt
	}
	if style.TextDecoration != "" {
		cell.TextDecoration = style.TextDecoration
	}
	if style.TextTransform != "" {
		cell.TextTransform = style.TextTransform
	}
	if style.LetterSpacingSet {
		cell.LetterSpacing = style.LetterSpacing
	}
}

func applySubCellTextStyle(cell *CellDef, style *pdfdom.PDFTextStyle) {
	if style != nil {
		cell.SubFontFace, cell.SubFontStyle, cell.SubFontColor, cell.SubFontSize = style.FontFace, style.FontStyle, style.FontColor, style.FontSize
	}
}
