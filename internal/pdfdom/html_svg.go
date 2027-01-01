package pdfdom

import (
	"bytes"
	"fmt"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func htmlBuildSVG(n *html.Node) (*ElemSVG, error) {
	var buf bytes.Buffer
	if err := html.Render(&buf, n); err != nil {
		return nil, fmt.Errorf("serialize svg node: %w", err)
	}
	svg := NewElemSVG(buf.String())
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
		if child.Data == "create-template" {
			continue
		}
		content, supported, err := htmlBuildRootElement(child, options)
		if err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
		if !supported {
			continue
		}
		if err := elem.Add(content); err != nil {
			return nil, wrapHTMLNodeError(child, err)
		}
	}
	return elem, nil
}
