package pdfdom

import (
	"bytes"
	"fmt"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func htmlBuildSvg(n *html.Node) (*ElemSvg, error) {
	var buf bytes.Buffer
	if err := html.Render(&buf, n); err != nil {
		return nil, fmt.Errorf("serialize svg node: %w", err)
	}
	svg := NewElemSvg(buf.String())
	htmlSetAttrs(svg, n.Attr)
	return svg, nil
}

func htmlBuildUseTemplate(n *html.Node) *ElemUseTemplate {
	elem := NewElemUseTemplate()
	htmlSetAttrs(elem, n.Attr)
	return elem
}

// htmlBuildCreateTemplate parses a <create-template> node into an
// ElemCreateTemplate whose children are the renderable content of the template.
func htmlBuildCreateTemplate(n *html.Node, options ParseOptions) (*ElemCreateTemplate, error) {
	elem := NewElemCreateTemplate()
	htmlSetAttrs(elem, n.Attr)
	for _, child := range tmpl.ElemChildren(n) {
		var content PDFElementNode
		var err error
		switch child.Data {
		case "div", "footer":
			content, err = htmlBuildSectionDiv(child, options)
		case "p":
			content, err = htmlBuildParagraph(child, nil, options)
		case "h1", "h2", "h3":
			content, err = htmlBuildHeadingWithInherited(child, nil, options)
		case "table":
			content, err = htmlBuildTable(child, options)
		case "img":
			content = htmlBuildImage(child)
		case "svg":
			content, err = htmlBuildSvg(child)
		case "use-template":
			content = htmlBuildUseTemplate(child)
		default:
			continue
		}
		if err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
		if err := elem.Add(content); err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
	}
	return elem, nil
}
