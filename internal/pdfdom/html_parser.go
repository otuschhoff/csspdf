package pdfdom

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

// ParseHTMLTableElem parses an HTML fragment containing a <table> element and
// maps it to the same ElemTable / Elem* node tree used by the PDF rendering
// pipeline. cssStyle is applied before parsing (may be empty).
//
// Mapping rules:
//
//	<table>               → ElemTable       (all attributes forwarded)
//	<colgroup>            → ElemColgroup
//	<col>                 → ElemCol         (width attribute forwarded)
//	<thead>               → ElemThead
//	<tbody>               → ElemTbody
//	<tr>                  → ElemTr          (fill, stroke, height forwarded)
//	<td>                  → ElemTd          (align, colspan forwarded)
//	<th>                  → ElemTh          (align, colspan forwarded)
//	<span>                → PDFTextNode     (font-style/face/size/color/align
//	                                         become PDFTextStyle fields)
//	<currency-value>      → ElemCurrencyValue  ("v" attr → Value float64)
//	<date-value>          → ElemDateValue      ("value" attr → Value string;
//	                                             "long" attr forwarded)
//	<duration-value>      → ElemDurationValue  ("v" attr → Value float64)
//	<man-days-value>      → ElemManDaysValue   ("v" attr → Value float64;
//	                                             "unit" attr forwarded)
//
// Attribute name normalisation (HTML kebab-case → Elem* camelCase):
//
//	row-height-min → rowHeightMin
//
// Inside <td>, the first non-empty child is added inline (Add); each
// subsequent child is added with a preceding line break (AddLine), matching
// the main-text / sub-text rendering idiom.
func ParseHTMLTableElem(htmlStr, cssStyle string) (*ElemTable, error) {
	// Wrap in a minimal document to give the parser a well-defined context.
	doc, err := tmpl.ParseStyledFragment(htmlStr, cssStyle)
	if err != nil {
		return nil, fmt.Errorf("parse styled table fragment: %w", err)
	}

	tableNode := tmpl.FindFirst(doc, "table")
	if tableNode == nil {
		return nil, errors.New("no <table> element found in HTML fragment")
	}

	return htmlBuildTable(tableNode, ParseOptions{})
}

// ParseHTMLSectionElem parses an HTML fragment containing a
// <div id="intro"> element with <span>, <div> and <br> children and maps it
// to an ElemDiv. cssStyle is applied before parsing (may be empty).
func ParseHTMLSectionElem(htmlStr, cssStyle string) (*ElemDiv, error) {
	doc, err := tmpl.ParseStyledFragment(htmlStr, cssStyle)
	if err != nil {
		return nil, fmt.Errorf("parse styled section fragment: %w", err)
	}

	introNode := tmpl.FindFirstByID(doc, "div", "intro")
	if introNode == nil {
		return nil, errors.New("no <div id=\"intro\"> element found in HTML fragment")
	}

	return htmlBuildSectionDiv(introNode, ParseOptions{})
}

// ParseHTMLDocFlow parses an HTML fragment into top-level renderable elements
// in source order. cssStyle is applied before parsing (may be empty).
// Supported root-level tags are <div>, <footer>, <p>, <table>, <img>, and
// headings <h1>..<h3>.
func ParseHTMLDocFlow(htmlStr, cssStyle string) ([]PDFElementNode, error) {
	doc, err := tmpl.ParseStyledFragment(htmlStr, cssStyle)
	if err != nil {
		return nil, fmt.Errorf("parse styled doc flow fragment: %w", err)
	}
	return parseHTMLDocFlow(doc, ParseOptions{})
}

func htmlBuildRootElement(node *html.Node, options ParseOptions) (PDFElementNode, bool, error) {
	var element PDFElementNode
	var err error
	switch node.Data {
	case tagDiv, "header", "footer", "section", "article", "main", "aside", "nav":
		element, err = htmlBuildSectionDiv(node, options)
	case "p":
		element, err = htmlBuildParagraph(node, nil, options)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		element, err = htmlBuildHeadingWithInherited(node, nil, options)
	case "ul", "ol":
		element, err = htmlBuildBlockList(node, nil, options)
	case "table":
		element, err = htmlBuildTable(node, options)
	case tagImg:
		element = htmlBuildImage(node)
	case tagSVG:
		element, err = htmlBuildSVG(node)
	case tagUseTemplate:
		element = htmlBuildUseTemplate(node)
	case "create-template":
		element, err = htmlBuildCreateTemplate(node, options)
	default:
		return nil, false, nil
	}
	return element, true, err
}

// ─── helpers ─────────────────────────────────────────────────────────────────

type elementCapacityGrower interface {
	growAttributes(n int)
	growChildren(n int)
}

// htmlSetAttrs copies all attributes from an HTML node to a PDFElementNode,
// normalising hyphenated names to camelCase where needed.
func htmlSetAttrs(dst PDFElementNode, attrs []html.Attribute) {
	if len(attrs) == 0 {
		return
	}
	if grower, ok := dst.(elementCapacityGrower); ok {
		grower.growAttributes(len(attrs))
	}
	for _, a := range attrs {
		dst.SetAttribute(htmlNormaliseAttrKey(a.Key), a.Val)
	}
}

func countDirectHTMLNodes(n *html.Node, elementsOnly bool) int {
	count := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !elementsOnly || c.Type == html.ElementNode {
			count++
		}
	}
	return count
}

func htmlBuildSectionDiv(n *html.Node, options ParseOptions) (*ElemDiv, error) {
	return htmlBuildSectionDivWithInherited(n, nil, options)
}

func htmlBuildSectionDivWithInherited(n *html.Node, inherited *PDFTextStyle, options ParseOptions) (*ElemDiv, error) {
	div := NewElemDiv()
	htmlSetAttrs(div, n.Attr)
	span, err := htmlBuildSpan(n, options)
	if err != nil {
		return nil, wrapHTMLNodeError(n, err)
	}
	baseStyle := mergeDeclaredTextStyles(inherited, span.Style)
	div.growChildren(countDirectHTMLNodes(n, false))

	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if err := htmlAppendSectionChild(div, child, baseStyle, options); err != nil {
			return nil, err
		}
	}

	return div, nil
}

func htmlAppendSectionChild(div *ElemDiv, child *html.Node, style *PDFTextStyle, options ParseOptions) error {
	if child.Type == html.TextNode {
		if text := tmpl.NormaliseInlineTextNode(child.Data); text != "" {
			return div.Add(&PDFTextNode{Text: text, Style: cloneTextStyle(style)})
		}
		return nil
	}
	if child.Type != html.ElementNode {
		return nil
	}
	if handled, err := htmlAppendInlineSectionChild(div, child, style, options); handled {
		return err
	}
	element, supported, err := htmlBuildNestedBlock(child, style, options)
	if err != nil {
		return err
	}
	if supported {
		if strings.EqualFold(strings.TrimSpace(tmpl.AttrVal(child, "display")), "inline-block") {
			return div.Add(element)
		}
		return div.AddLine(element)
	}
	return nil
}

func htmlAppendInlineSectionChild(div *ElemDiv, child *html.Node, style *PDFTextStyle, options ParseOptions) (bool, error) {
	if element, supported, err := htmlBuildValueElement(child); supported {
		if err != nil {
			return true, wrapHTMLNodeError(child, err)
		}
		return true, div.Add(element)
	}
	if span, supported, err := htmlBuildSemanticInline(child, style, options); supported {
		if err != nil {
			return true, err
		}
		return true, div.Add(span)
	}
	switch child.Data {
	case tagImg:
		return true, div.Add(htmlBuildImage(child))
	case tagSVG:
		svg, err := htmlBuildSVG(child)
		if err != nil {
			return true, wrapHTMLNodeError(child, err)
		}
		return true, div.Add(svg)
	case tagUseTemplate:
		return true, div.Add(htmlBuildUseTemplate(child))
	case "br":
		return true, div.Add(NewElemBr())
	}
	return false, nil
}

func htmlBuildNestedBlock(node *html.Node, style *PDFTextStyle, options ParseOptions) (PDFElementNode, bool, error) {
	var element PDFElementNode
	var err error
	switch node.Data {
	case tagDiv, "header", "footer", "section", "article", "main", "aside", "nav":
		element, err = htmlBuildSectionDivWithInherited(node, style, options)
	case "p":
		element, err = htmlBuildParagraph(node, style, options)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		element, err = htmlBuildHeadingWithInherited(node, style, options)
	case "ul", "ol":
		element, err = htmlBuildBlockList(node, style, options)
	default:
		return nil, false, nil
	}
	return element, true, err
}

func htmlBuildValueElement(node *html.Node) (PDFElementNode, bool, error) {
	var element PDFElementNode
	var err error
	switch node.Data {
	case "currency-value":
		element, err = htmlBuildCurrencyValue(node)
	case "date-value":
		element = htmlBuildDateValue(node)
	case "duration-value":
		element, err = htmlBuildDurationValue(node)
	case "man-days-value":
		element, err = htmlBuildManDaysValue(node)
	default:
		return nil, false, nil
	}
	return element, true, err
}

func htmlBuildImage(n *html.Node) *ElemImg {
	img := NewElemImg()
	htmlSetAttrs(img, n.Attr)
	return img
}

func htmlBuildHeadingWithInherited(n *html.Node, inherited *PDFTextStyle, options ParseOptions) (PDFElementNode, error) {
	var heading PDFElementNode
	switch n.Data {
	case "h1":
		heading = NewElemH1()
	case "h2":
		heading = NewElemH2()
	case "h3":
		heading = NewElemH3()
	case "h4":
		h := NewElemH3()
		h.style.FontSize = defaultH4FontSize
		heading = h
	case "h5":
		h := NewElemH3()
		h.style.FontSize = defaultH5FontSize
		heading = h
	case "h6":
		h := NewElemH3()
		h.style.FontSize = defaultH6FontSize
		heading = h
	default:
		return nil, fmt.Errorf("unsupported heading element: <%s>", n.Data)
	}

	htmlSetAttrs(heading, n.Attr)
	span, err := htmlBuildSpan(n, options)
	if err != nil {
		return nil, wrapHTMLNodeError(n, err)
	}
	baseStyle := mergeDeclaredTextStyles(inherited, span.Style)
	hasInline := false

	for child := n.FirstChild; child != nil; child = child.NextSibling {
		added, err := htmlAppendHeadingChild(heading, child, baseStyle, options)
		if err != nil {
			return nil, err
		}
		hasInline = hasInline || added
	}

	if !hasInline {
		baseText := strings.TrimSpace(tmpl.CollectText(n))
		if baseText != "" {
			if err := heading.Add(&PDFTextNode{Text: baseText, Style: cloneTextStyle(baseStyle)}); err != nil {
				return nil, fmt.Errorf("append heading text: %w", err)
			}
		}
	}

	return heading, nil
}

func addHeadingChild(heading PDFElementNode, child PDFNode) (bool, error) {
	if err := heading.Add(child); err != nil {
		return true, fmt.Errorf("append heading child: %w", err)
	}
	return true, nil
}

func htmlAppendHeadingChild(heading PDFElementNode, child *html.Node, style *PDFTextStyle, options ParseOptions) (bool, error) {
	if child.Type == html.TextNode {
		text := tmpl.NormaliseInlineTextNode(child.Data)
		if text == "" {
			return false, nil
		}
		return addHeadingChild(heading, &PDFTextNode{Text: text, Style: cloneTextStyle(style)})
	}
	if child.Type != html.ElementNode {
		return false, nil
	}
	if element, supported, err := htmlBuildValueElement(child); supported {
		if err != nil {
			return false, err
		}
		return addHeadingChild(heading, element)
	}
	if span, supported, err := htmlBuildSemanticInline(child, style, options); supported {
		if err != nil {
			return false, err
		}
		return addHeadingChild(heading, span)
	}
	switch child.Data {
	case tagSVG:
		svg, err := htmlBuildSVG(child)
		if err != nil {
			return false, wrapHTMLNodeError(child, err)
		}
		return addHeadingChild(heading, svg)
	case tagImg:
		return addHeadingChild(heading, htmlBuildImage(child))
	case "br":
		return addHeadingChild(heading, NewElemBr())
	}
	return false, nil
}

func htmlBuildParagraph(n *html.Node, inherited *PDFTextStyle, options ParseOptions) (*ElemDiv, error) {
	paragraph := NewElemDiv()
	htmlSetAttrs(paragraph, n.Attr)

	span, err := htmlBuildSpan(n, options)
	if err != nil {
		return nil, wrapHTMLNodeError(n, err)
	}
	baseStyle := mergeDeclaredTextStyles(inherited, span.Style)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if err := htmlAppendParagraphChild(paragraph, child, baseStyle, options); err != nil {
			return nil, err
		}
	}

	if len(paragraph.ElementChildren()) == 0 {
		baseText := strings.TrimSpace(tmpl.CollectText(n))
		if baseText != "" {
			if err := paragraph.Add(&PDFTextNode{Text: baseText, Style: cloneTextStyle(baseStyle)}); err != nil {
				return nil, err
			}
		}
	}

	return paragraph, nil
}

func htmlAppendParagraphChild(paragraph *ElemDiv, child *html.Node, style *PDFTextStyle, options ParseOptions) error {
	if child.Type == html.TextNode {
		if text := tmpl.NormaliseInlineTextNode(child.Data); text != "" {
			return paragraph.Add(&PDFTextNode{Text: text, Style: cloneTextStyle(style)})
		}
		return nil
	}
	if child.Type != html.ElementNode {
		return nil
	}
	return htmlAppendParagraphElem(paragraph, child, style, options)
}

func htmlAppendParagraphElem(paragraph *ElemDiv, child *html.Node, style *PDFTextStyle, options ParseOptions) error {
	if element, supported, err := htmlBuildValueElement(child); supported {
		if err != nil {
			return wrapHTMLNodeError(child, err)
		}
		return paragraph.Add(element)
	}
	if span, supported, err := htmlBuildSemanticInline(child, style, options); supported {
		if err != nil {
			return err
		}
		return paragraph.Add(span)
	}
	switch child.Data {
	case tagImg:
		return paragraph.Add(htmlBuildImage(child))
	case tagSVG:
		svg, err := htmlBuildSVG(child)
		if err != nil {
			return wrapHTMLNodeError(child, err)
		}
		return paragraph.Add(svg)
	case "br":
		return paragraph.Add(NewElemBr())
	case tagUseTemplate:
		return paragraph.Add(htmlBuildUseTemplate(child))
	}
	return nil
}

const (
	maxNodeSnippetLen   = 160
	nodeSnippetEllipsis = "..."
)

func wrapHTMLNodeError(n *html.Node, err error) error {
	return fmt.Errorf("%w in %s", err, htmlNodeSnippet(n))
}

func htmlNodeSnippet(n *html.Node) string {
	if n == nil {
		return "<unknown-node>"
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, n); err != nil {
		return fmt.Sprintf("<%s>", n.Data)
	}
	snippet := strings.TrimSpace(buf.String())
	if len(snippet) > maxNodeSnippetLen {
		snippet = snippet[:maxNodeSnippetLen-len(nodeSnippetEllipsis)] + nodeSnippetEllipsis
	}
	return snippet
}

func htmlBuildSpanWithInherited(n *html.Node, inherited *PDFTextStyle, options ParseOptions) (*PDFTextNode, error) {
	span, err := htmlBuildSpan(n, options)
	if err != nil {
		return nil, err
	}
	span.Style = mergeDeclaredTextStyles(inherited, span.Style)
	return span, nil
}

func mergeDeclaredTextStyles(base, override *PDFTextStyle) *PDFTextStyle {
	if base == nil && override == nil {
		return nil
	}

	merged := PDFTextStyle{}
	if base != nil {
		applyBaseTextStyle(&merged, base)
	}
	if override != nil {
		mergeTextTypography(&merged, override)
		mergeTextBoxStyle(&merged, override)
	}

	if emptyTextStyle(&merged) {
		return nil
	}

	return &merged
}

func applyBaseTextStyle(target, source *PDFTextStyle) {
	target.FontFace, target.FontStyle, target.FontStyleSet = source.FontFace, source.FontStyle, source.FontStyleSet
	target.FontSize, target.FontColor, target.Align, target.LineHeight = source.FontSize, source.FontColor, source.Align, source.LineHeight
	target.LineHeightPt = source.LineHeightPt
	target.TextDecoration = source.TextDecoration
	target.TextTransform = source.TextTransform
	target.LetterSpacing, target.LetterSpacingSet = source.LetterSpacing, source.LetterSpacingSet
}

func cloneTextStyle(style *PDFTextStyle) *PDFTextStyle {
	if style == nil {
		return nil
	}
	cloned := *style
	return &cloned
}

func htmlNormaliseFontStyle(value string) string {
	var out strings.Builder
	for part := range strings.FieldsSeq(strings.ToLower(value)) {
		switch part {
		case "normal":
			continue
		case "bold", "b":
			out.WriteByte('B')
		case "italic", "oblique", "i":
			out.WriteByte('I')
		case "underline", "u":
			out.WriteByte('U')
		default:
			if w, ok := tmpl.NormalizeCSSFontWeight(part); ok {
				if w == "bold" {
					out.WriteByte('B')
				}
				continue
			}
			if strings.Trim(part, "biu") == "" {
				out.WriteString(strings.ToUpper(part))
			}
		}
	}
	return out.String()
}
