package pdfrender

import (
	"fmt"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func firstTrimmedAttribute(elem pdfdom.PDFElementNode, names ...string) string {
	for _, name := range names {
		if value, ok := elem.Attribute(name); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func parseTableWidthAttr(node pdfdom.PDFElementNode, availableWidth float64) (float64, error) {
	value, ok := node.Attribute("width")
	if !ok {
		return 0, fmt.Errorf("missing required width attribute on %s", node.ElementType())
	}
	raw := strings.TrimSpace(value)
	if strings.HasSuffix(raw, "%") {
		percentage, valid := parsePositivePercent(raw)
		if !valid {
			return 0, fmt.Errorf("invalid width percentage on %s: %q", node.ElementType(), value)
		}
		if availableWidth <= 0 {
			return 0, fmt.Errorf("cannot resolve width %q on %s without positive available width", value, node.ElementType())
		}
		return availableWidth * percentage / percentScale, nil
	}
	parsed, valid := templateload.ParseLengthValue(raw)
	if !valid || parsed <= 0 {
		return 0, fmt.Errorf("invalid width attribute on %s: %q", node.ElementType(), value)
	}
	return parsed, nil
}

func newInvalidColWidthError(column *pdfdom.ElemCol, columnIndex int, widthValue string) error {
	line, marker := highlightHTMLAttribute(column, "width")
	if marker == "" {
		marker = "       ^"
	}
	return fmt.Errorf("invalid <col> width in table colgroup at column %d: got %q (expected a numeric width in points, or omit width for a flexible column)\n%s\n%s", columnIndex, widthValue, line, marker)
}

func highlightHTMLAttribute(node pdfdom.PDFElementNode, attributeName string) (string, string) {
	base := renderElementOpenTag(node)
	if strings.TrimSpace(attributeName) == "" {
		return "  " + base, ""
	}
	needle := attributeName + "=\""
	index := strings.Index(base, needle)
	if index < 0 {
		return "  " + base, ""
	}
	start := index + len(needle)
	endOffset := strings.Index(base[start:], "\"")
	if endOffset < 0 {
		return "  " + base, ""
	}
	end := start + endOffset
	length := max(end-start, 1)
	line := "  " + base
	marker := "  " + strings.Repeat(" ", start) + strings.Repeat("^", length)
	return line, marker
}

func renderElementOpenTag(node pdfdom.PDFElementNode) string {
	if node == nil {
		return "<unknown>"
	}
	var builder strings.Builder
	builder.WriteByte('<')
	builder.WriteString(node.ElementType())
	for _, attribute := range node.ElementAttributes() {
		fmt.Fprintf(&builder, " %s=\"%s\"", attribute.Name, attribute.Value)
	}
	builder.WriteByte('>')
	return builder.String()
}

func parseOptionalLayoutLengthAttr(node pdfdom.PDFElementNode, attribute string) (float64, bool, error) {
	value, ok := node.Attribute(attribute)
	if !ok || strings.TrimSpace(value) == "" {
		return 0, false, nil
	}
	parsed, valid := templateload.ParseLengthValue(value)
	if !valid || parsed < 0 {
		return 0, false, fmt.Errorf("invalid %s attribute on %s: %q", attribute, node.ElementType(), value)
	}
	return parsed, true, nil
}

func tableCellFromNode(node pdfdom.PDFNode) (pdfdom.PDFElementNode, error) {
	switch cell := node.(type) {
	case *pdfdom.ElemTd:
		return cell, nil
	case *pdfdom.ElemTh:
		return cell, nil
	default:
		return nil, fmt.Errorf("table row contains non-cell child %T", node)
	}
}

func columnDefFromCell(cell pdfdom.PDFElementNode) ColumnDef {
	column := ColumnDef{}
	if width, ok := cell.Attribute("width"); ok {
		parseColumnWidthAttr(width, &column)
	}
	if align, ok := cell.Attribute("align"); ok {
		column.Align = tableAlignFromAttr(align)
	}
	return column
}

func parseColumnWidthAttr(raw string, column *ColumnDef) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasSuffix(trimmed, "%") {
		if pct, valid := parsePositivePercent(trimmed); valid {
			column.WidthPct = pct
		}
		return
	}
	if v, ok := templateload.ParseLengthValue(trimmed); ok && v > 0 {
		column.Width = v
	}
}

// scanFloatAttribute leaves target unchanged when raw has no leading number.
func scanFloatAttribute(raw string, target *float64) {
	var parsed float64
	if _, err := fmt.Sscanf(raw, "%f", &parsed); err == nil {
		*target = parsed
	}
}

// scanIntAttribute leaves target unchanged when raw has no leading integer.
func scanIntAttribute(raw string, target *int) {
	var parsed int
	if _, err := fmt.Sscanf(raw, "%d", &parsed); err == nil {
		*target = parsed
	}
}

func (l *LayoutPDF) ResolvePDFTextNode(node *pdfdom.PDFTextNode) string {
	if node == nil {
		return ""
	}
	base := l.resolveLeafPDFText(node)
	if len(node.Children) == 0 {
		return base
	}
	var buf strings.Builder
	buf.WriteString(base)
	for idx, child := range node.Children {
		childText, ok := child.(*pdfdom.PDFTextNode)
		if !ok {
			continue
		}
		if idx < len(node.ChildLineBreaks) && node.ChildLineBreaks[idx] && buf.Len() > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(l.ResolvePDFTextNode(childText))
	}
	return buf.String()
}

func (l *LayoutPDF) resolveLeafPDFText(node *pdfdom.PDFTextNode) string {
	if node.I18nKey == "" {
		return node.Text
	}
	if l == nil || l.I18n == nil {
		if node.Text != "" {
			return node.Text
		}
		return node.I18nKey
	}
	if len(node.I18nVars) > 0 {
		return l.I18n.TWithVars(node.I18nKey, node.I18nVars)
	}
	return l.I18n.T(node.I18nKey)
}

func textAlignToTableAlign(align pdfdom.TextAlign) string {
	switch align {
	case pdfdom.TextAlignCenter:
		return "C"
	case pdfdom.TextAlignRight:
		return "R"
	case pdfdom.TextAlignLeft:
		return "L"
	default:
		return "L"
	}
}

func tableAlignFromAttr(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case cssAlignCenter, "c":
		return "C"
	case cssAlignRight, "r":
		return "R"
	default:
		return "L"
	}
}
