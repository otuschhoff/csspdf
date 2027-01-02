package pdfdom

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func htmlBuildSemanticInline(n *html.Node, inherited *PDFTextStyle, options ParseOptions) (*PDFTextNode, bool, error) {
	switch n.Data {
	case tagSpan, "strong", "b", "em", "i", "u", "s", "del", "ins", "code":
	default:
		return nil, false, nil
	}
	span, err := htmlBuildSpanWithInherited(n, inherited, options)
	if err != nil {
		return nil, true, wrapHTMLNodeError(n, err)
	}
	applySemanticInlineTrait(span, n)
	hasElementChild := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			hasElementChild = true
			break
		}
	}
	if hasElementChild {
		span.Text = ""
		if err := htmlAppendNestedInlineChildren(span, n, span.Style, options); err != nil {
			return nil, true, err
		}
	}
	return span, true, nil
}

func applySemanticInlineTrait(span *PDFTextNode, n *html.Node) {
	switch n.Data {
	case "strong", "b":
		if tmpl.AttrVal(n, "font-weight") == "" {
			ensureInlineFontFlag(span, "B")
		}
	case "em", "i":
		if tmpl.AttrVal(n, "font-style") == "" {
			ensureInlineFontFlag(span, "I")
		}
	case "u", "ins":
		ensureInlineTextDecoration(span, n, "underline")
	case "s", "del":
		ensureInlineTextDecoration(span, n, "line-through")
	case "code":
		if tmpl.AttrVal(n, "font-face") == "" && tmpl.AttrVal(n, "fontFace") == "" {
			if span.Style == nil {
				span.Style = &PDFTextStyle{}
			}
			span.Style.FontFace = "Courier"
		}
	}
}

func ensureInlineTextDecoration(span *PDFTextNode, n *html.Node, decoration string) {
	if tmpl.AttrVal(n, "text-decoration") != "" || tmpl.AttrVal(n, "textDecoration") != "" {
		return
	}
	if span.Style == nil {
		span.Style = &PDFTextStyle{}
	}
	span.Style.TextDecoration = decoration
}

func ensureInlineFontFlag(span *PDFTextNode, flag string) {
	if span.Style == nil {
		span.Style = &PDFTextStyle{}
	}
	if !strings.Contains(span.Style.FontStyle, flag) {
		span.Style.FontStyle += flag
	}
	span.Style.FontStyleSet = true
}

func htmlAppendNestedInlineChildren(dst *PDFTextNode, parent *html.Node, style *PDFTextStyle, options ParseOptions) error {
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			if text := tmpl.NormaliseInlineTextNode(child.Data); text != "" {
				dst.Add(&PDFTextNode{Text: text, Style: cloneTextStyle(style)})
			}
			continue
		}
		if child.Type == html.ElementNode {
			if err := appendNestedInlineElement(dst, child, style, options); err != nil {
				return err
			}
		}
	}
	return nil
}

func appendNestedInlineElement(dst *PDFTextNode, child *html.Node, style *PDFTextStyle, options ParseOptions) error {
	if elem, supported, err := htmlBuildValueElement(child); supported {
		if err != nil {
			return wrapHTMLNodeError(child, err)
		}
		dst.Add(elem)
		return nil
	}
	if inlineNode, supported, err := htmlBuildSemanticInline(child, style, options); supported {
		if err != nil {
			return err
		}
		dst.Add(inlineNode)
		return nil
	}
	if child.Data == "br" {
		dst.Add(NewElemBr())
	}
	return nil
}

func resolveOrderedListCounter(olNode *html.Node, liCount int) (int, int) {
	reversed := hasHTMLAttr(olNode, "reversed")
	step := 1
	if reversed {
		step = -1
	}
	if rawStart := strings.TrimSpace(tmpl.AttrVal(olNode, "start")); rawStart != "" {
		if parsed, err := strconv.Atoi(rawStart); err == nil {
			return parsed, step
		}
	}
	if reversed {
		return liCount, step
	}
	return 1, step
}

func nextListItemOrdinal(liNode *html.Node, nextOrdinal *int, step int) int {
	if rawVal := strings.TrimSpace(tmpl.AttrVal(liNode, "value")); rawVal != "" {
		if parsed, err := strconv.Atoi(rawVal); err == nil {
			*nextOrdinal = parsed + step
			return parsed
		}
	}
	cur := *nextOrdinal
	*nextOrdinal += step
	return cur
}

func hasHTMLAttr(n *html.Node, key string) bool {
	if n == nil {
		return false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

func countListItems(n *html.Node) int {
	count := 0
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && child.Data == "li" {
			count++
		}
	}
	return count
}

func htmlBuildBlockList(n *html.Node, inherited *PDFTextStyle, options ParseOptions) (*ElemDiv, error) {
	ordered := n.Data == "ol"
	listDiv := NewElemDiv()
	htmlSetAttrs(listDiv, n.Attr)
	span, err := htmlBuildSpan(n, options)
	if err != nil {
		return nil, wrapHTMLNodeError(n, err)
	}
	listStyle := mergeDeclaredTextStyles(inherited, span.Style)

	liCount := countListItems(n)
	listDiv.growChildren(liCount)
	nextOrd, step := resolveOrderedListCounter(n, liCount)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "li" {
			continue
		}
		marker := "• "
		if ordered {
			marker = strconv.Itoa(nextListItemOrdinal(child, &nextOrd, step)) + ". "
		}
		liDiv, liErr := htmlBuildBlockListItem(child, marker, listStyle, options)
		if liErr != nil {
			return nil, liErr
		}
		if len(liDiv.ElementChildren()) == 0 {
			continue
		}
		if err := listDiv.AddLine(liDiv); err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
	}
	return listDiv, nil
}

func htmlBuildBlockListItem(li *html.Node, marker string, inherited *PDFTextStyle, options ParseOptions) (*ElemDiv, error) {
	itemDiv := NewElemDiv()
	htmlSetAttrs(itemDiv, li.Attr)
	span, err := htmlBuildSpan(li, options)
	if err != nil {
		return nil, wrapHTMLNodeError(li, err)
	}
	itemStyle := mergeDeclaredTextStyles(inherited, span.Style)

	var contentChildren []*html.Node
	hasContent := false
	for c := li.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode && tmpl.NormaliseInlineTextNode(c.Data) != "" {
			hasContent = true
		} else if c.Type == html.ElementNode {
			hasContent = true
		}
		contentChildren = append(contentChildren, c)
	}
	if !hasContent {
		return itemDiv, nil
	}
	if err := itemDiv.Add(&PDFTextNode{Text: marker, Style: cloneTextStyle(itemStyle)}); err != nil {
		return nil, wrapHTMLNodeError(li, err)
	}
	for _, c := range contentChildren {
		if err := htmlAppendSectionChild(itemDiv, c, itemStyle, options); err != nil {
			return nil, err
		}
	}
	return itemDiv, nil
}
