package pdfdom

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func htmlBuildTable(node *html.Node, options ParseOptions) (*ElemTable, error) {
	table := NewElemTable()
	htmlSetAttrs(table, node.Attr)
	table.growChildren(countDirectHTMLNodes(node, true))
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		var element PDFElementNode
		var err error
		switch child.Data {
		case "caption":
			if _, hasTitle := table.Attribute("title"); !hasTitle {
				if caption := tmpl.CollectDeepText(child); caption != "" {
					table.SetAttribute("title", caption)
				}
			}
			continue
		case "colgroup":
			element, err = htmlBuildColgroup(child)
		case "thead", "tbody", "tfoot":
			element, err = htmlBuildTableSection(child, options)
		case "tr":
			element, err = htmlBuildTr(child, options)
		default:
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := table.Add(element); err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
	}
	return table, nil
}

func htmlBuildColgroup(node *html.Node) (*ElemColgroup, error) {
	group := NewElemColgroup()
	group.growChildren(countDirectHTMLNodes(node, true))
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && child.Data == "col" {
			column := NewElemCol()
			htmlSetAttrs(column, child.Attr)
			if err := group.Add(column); err != nil {
				return nil, wrapHTMLNodeError(child, err)
			}
		}
	}
	return group, nil
}

func htmlBuildTableSection(node *html.Node, options ParseOptions) (PDFElementNode, error) {
	var section PDFElementNode
	switch node.Data {
	case "thead":
		thead := NewElemThead()
		thead.growChildren(countDirectHTMLNodes(node, true))
		section = thead
	case "tbody", "tfoot":
		tbody := NewElemTbody()
		tbody.growChildren(countDirectHTMLNodes(node, true))
		section = tbody
	default:
		return nil, fmt.Errorf("unsupported table section: <%s>", node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "tr" {
			continue
		}
		row, err := htmlBuildTr(child, options)
		if err != nil {
			return nil, err
		}
		if err := section.Add(row); err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
	}
	return section, nil
}

func htmlBuildTr(node *html.Node, options ParseOptions) (*ElemTr, error) {
	row := NewElemTr()
	htmlSetAttrs(row, node.Attr)
	row.growChildren(countDirectHTMLNodes(node, true))
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || (child.Data != "td" && child.Data != "th") {
			continue
		}
		cell, err := htmlBuildTableCell(child, options)
		if err != nil {
			return nil, err
		}
		if err := row.Add(cell); err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
	}
	return row, nil
}

func htmlBuildTableCell(node *html.Node, options ParseOptions) (PDFElementNode, error) {
	var cell PDFElementNode
	switch node.Data {
	case "td":
		cell = NewElemTd()
	case "th":
		cell = NewElemTh()
	default:
		return nil, fmt.Errorf("unsupported table cell element: <%s>", node.Data)
	}
	htmlSetAttrs(cell, node.Attr)
	first := true
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		content, ok, err := htmlBuildTableCellChild(child, options)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if first {
			if err := cell.Add(content); err != nil {
				return nil, wrapHTMLNodeError(child, err)
			}
			first = false
		} else {
			if err := cell.AddLine(content); err != nil {
				return nil, wrapHTMLNodeError(child, err)
			}
		}
	}
	return cell, nil
}

func htmlBuildTableCellChild(node *html.Node, options ParseOptions) (PDFNode, bool, error) {
	if node.Type == html.TextNode {
		text := strings.TrimSpace(node.Data)
		if text == "" {
			return nil, false, nil
		}
		return &PDFTextNode{Text: text}, true, nil
	}
	if node.Type != html.ElementNode {
		return nil, false, nil
	}
	return htmlBuildTableCellElem(node, options)
}

func htmlBuildTableCellElem(node *html.Node, options ParseOptions) (PDFNode, bool, error) {
	if elem, supported, err := htmlBuildValueElement(node); supported {
		return elem, true, err
	}
	if inlineNode, supported, err := htmlBuildSemanticInline(node, nil, options); supported {
		if err != nil {
			return nil, false, err
		}
		return inlineNode, true, nil
	}
	var built PDFNode
	var err error
	switch node.Data {
	case "br":
		return NewElemBr(), true, nil
	case tagSVG:
		built, err = htmlBuildSVG(node)
	case tagDiv, "p":
		built, err = htmlBuildSpan(node, options)
	case "ul", "ol":
		listNode, ok, listErr := htmlBuildTableList(node, node.Data == "ol", options)
		if listErr != nil || !ok {
			return nil, false, listErr
		}
		return listNode, true, nil
	default:
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return built, true, nil
}

func htmlBuildTableList(node *html.Node, ordered bool, options ParseOptions) (*PDFTextNode, bool, error) {
	liCount := countListItems(node)
	items := make([]string, 0, liCount)
	var itemStyle *PDFTextStyle
	nextOrd, step := resolveOrderedListCounter(node, liCount)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "li" {
			continue
		}
		ord := 0
		if ordered {
			ord = nextListItemOrdinal(child, &nextOrd, step)
		}
		text, style, err := htmlListItem(child, options)
		if err != nil {
			return nil, false, wrapHTMLNodeError(child, err)
		}
		if text == "" {
			continue
		}
		if itemStyle == nil {
			itemStyle = style
		}
		prefix := "• "
		if ordered {
			prefix = strconv.Itoa(ord) + ". "
		}
		items = append(items, prefix+text)
	}
	if len(items) == 0 {
		return nil, false, nil
	}
	return &PDFTextNode{Text: strings.Join(items, "\n"), Style: itemStyle}, true, nil
}

func htmlListItem(node *html.Node, options ParseOptions) (string, *PDFTextStyle, error) {
	if singleElem := singleInlineListChild(node); singleElem != nil {
		span, supported, err := htmlBuildSemanticInline(singleElem, nil, options)
		if err != nil {
			return "", nil, err
		}
		if supported && span != nil && len(span.Children) == 0 {
			return strings.TrimSpace(strings.TrimPrefix(span.Text, "- ")), span.Style, nil
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode {
			if _, supported, err := htmlBuildSemanticInline(child, nil, options); supported && err != nil {
				return "", nil, err
			}
		}
	}
	return strings.TrimSpace(strings.TrimPrefix(tmpl.CollectDeepText(node), "- ")), nil, nil
}

func singleInlineListChild(node *html.Node) *html.Node {
	var singleElem *html.Node
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			if strings.TrimSpace(child.Data) != "" {
				return nil
			}
			continue
		}
		if child.Type == html.ElementNode {
			if singleElem != nil {
				return nil
			}
			singleElem = child
		}
	}
	return singleElem
}
