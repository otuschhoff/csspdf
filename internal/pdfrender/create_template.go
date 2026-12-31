// Package pdfrender lays out and renders PDF DOM elements onto gofpdf pages.
package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

// RenderCreateTemplateElement captures an element's children in a named template.
func (l *LayoutPDF) RenderCreateTemplateElement(ctx context.Context, elem *pdfdom.ElemCreateTemplate) error {
	if elem == nil {
		return errors.New("create-template element is nil")
	}
	name, ok := elem.Attribute("name")
	if !ok || strings.TrimSpace(name) == "" {
		return errors.New("create-template missing name attribute")
	}

	x := floatAttributeOrDefault(elem, "x", 0, false)
	y := floatAttributeOrDefault(elem, "y", 0, false)
	width := floatAttributeOrDefault(elem, "width", 0, false)
	height := floatAttributeOrDefault(elem, "height", 0, false)

	children := elem.ElementChildren()
	var templateErr error
	template := l.PDF.CreateTemplateCustomNamed(
		gofpdf.PointType{X: x, Y: y},
		gofpdf.SizeType{Wd: width, Ht: height},
		name,
		func(template *gofpdf.Tpl) {
			templateErr = l.renderTemplateChildren(ctx, template, name, children, x, y, width)
		},
	)
	if templateErr != nil {
		return templateErr
	}

	if l.userTemplates == nil {
		l.userTemplates = make(map[string]gofpdf.Template)
	}
	l.userTemplates[name] = template
	return nil
}

func (l *LayoutPDF) renderTemplateChildren(ctx context.Context, template *gofpdf.Tpl, name string, children []pdfdom.PDFNode, x, y, width float64) error {
	engine := l.newTextEngine(&template.Fpdf, l.I18n)
	currentY := y
	for _, child := range children {
		childElem, ok := child.(pdfdom.PDFElementNode)
		if !ok {
			continue
		}
		metrics, err := engine.RenderInBox(ctx, childElem, &pdfdom.PDFTextBox{
			X: x, Y: currentY, Width: width, Fit: pdfdom.TextFitWrap,
		})
		if err != nil {
			return fmt.Errorf("create-template %q: failed to render child: %w", name, err)
		}
		currentY += metrics.Height
	}
	return nil
}
