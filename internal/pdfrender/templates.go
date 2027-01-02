// Package pdfrender lays out and renders PDF DOM elements onto gofpdf pages.
package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

// RenderCreateTemplateElement captures an element's children in a named template.
func (l *LayoutPDF) RenderCreateTemplateElement(ctx context.Context, elem *pdfdom.ElemCreateTemplate) error {
	if l == nil || l.PDF == nil {
		return errors.New("layout PDF is not initialized")
	}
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
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("create-template %q canceled: %w", name, err)
			}
		}
		childElem, ok := child.(pdfdom.PDFElementNode)
		if !ok || isDisplayNone(childElem) {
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

// TemplateByName returns the pre-built gofpdf.Template for a named slot.
func (l *LayoutPDF) TemplateByName(name string) (gofpdf.Template, error) {
	if l == nil || l.PDF == nil {
		return nil, errors.New("layout PDF is not initialized")
	}
	// User-defined templates (created by <create-template> elements) take
	// precedence over the built-in named slots.
	if l.userTemplates != nil {
		if tpl, ok := l.userTemplates[name]; ok {
			return tpl, nil
		}
	}
	key := strings.ToLower(strings.TrimSpace(name))
	if template, ok := l.namedTemplates[key]; ok {
		return template, nil
	}
	if factory, ok := l.templateFactories[key]; ok {
		template := factory(l.PDF)
		if l.namedTemplates == nil {
			l.namedTemplates = make(map[string]gofpdf.Template)
		}
		l.namedTemplates[key] = template
		return template, nil
	}
	return nil, fmt.Errorf("unknown template name %q", name)
}

func normalizedTemplateFactories(factories map[string]TemplateFactory) map[string]TemplateFactory {
	if len(factories) == 0 {
		return nil
	}
	alreadyCanonical := true
	for name, factory := range factories {
		if factory == nil || name == "" || strings.TrimSpace(name) != name || strings.ToLower(name) != name {
			alreadyCanonical = false
			break
		}
	}
	if alreadyCanonical {
		return factories
	}
	result := make(map[string]TemplateFactory, len(factories))
	for name, factory := range factories {
		if key := strings.ToLower(strings.TrimSpace(name)); key != "" && factory != nil {
			result[key] = factory
		}
	}
	return result
}

// RenderUseTemplateElement renders a <use-template> element using the named template.
// fallbackX and fallbackY are the current document-flow coordinates; they are
// used when the element does not carry explicit x or y attributes.
// Returns the rendered height, whether an explicit position was given (absolute=true
// means the caller should NOT advance the flow cursor), and any error.
func (l *LayoutPDF) RenderUseTemplateElement(elem *pdfdom.ElemUseTemplate, fallbackX, fallbackY float64) (float64, bool, error) {
	if l == nil || l.PDF == nil {
		return 0, false, errors.New("layout PDF is not initialized")
	}
	if elem == nil {
		return 0, false, errors.New("use-template element is nil")
	}

	name, ok := elem.Attribute("name")
	if !ok || strings.TrimSpace(name) == "" {
		return 0, false, errors.New("use-template missing name attribute")
	}

	x, hasX := templateElementLength(elem, "x", fallbackX)
	y, hasY := templateElementLength(elem, "y", fallbackY)
	absolute := hasX || hasY

	tpl, err := l.TemplateByName(name)
	if err != nil {
		return 0, false, err
	}

	// width and height may come from HTML attributes or from CSS (which
	// CSSDeclarationToAttr has already baked into the element's attributes).
	_, nativeSize := tpl.Size()
	width, hasWidth := templateElementLength(elem, "width", nativeSize.Wd)
	height, hasHeight := templateElementLength(elem, "height", nativeSize.Ht)
	hasExplicitSize := hasWidth || hasHeight

	// When no explicit position or size was given, let gofpdf place the
	// template at its own registered corner/size (UseTemplate). Otherwise
	// use UseTemplateScaled so the caller's coordinates are respected.
	if !absolute && !hasExplicitSize {
		l.PDF.UseTemplate(tpl)
	} else {
		l.PDF.UseTemplateScaled(
			tpl,
			gofpdf.PointType{X: x, Y: y},
			gofpdf.SizeType{Wd: width, Ht: height},
		)
	}

	return height, absolute, nil
}

func templateElementLength(elem pdfdom.PDFElementNode, name string, fallback float64) (float64, bool) {
	raw, ok := elem.Attribute(name)
	if !ok {
		return fallback, false
	}
	value, valid := templateload.ParseLengthValue(raw)
	if !valid {
		return fallback, false
	}
	return value, true
}
