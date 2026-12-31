package pdfrender

import (
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/i18n"
	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

type runningTemplateEntry struct {
	tpl  gofpdf.Template
	size gofpdf.SizeType
}

// SetPageMarginBoxes configures parsed CSS @page margin-box rules (@top-*, @bottom-*).
func (l *LayoutPDF) SetPageMarginBoxes(rules []templateload.PageMarginBoxRule) {
	if l == nil {
		return
	}
	l.pageMarginBoxes = append([]templateload.PageMarginBoxRule(nil), rules...)
}

// HasPageCounterMarginBoxes reports whether any configured @page margin box
// renders text or page counters via CSS content:.
func (l *LayoutPDF) HasPageCounterMarginBoxes() bool {
	if l == nil {
		return false
	}
	for _, r := range l.pageMarginBoxes {
		if len(r.ContentTokens) > 0 {
			return true
		}
	}
	return false
}

func (l *LayoutPDF) hasMarginBoxForElement(name string) bool {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, r := range l.pageMarginBoxes {
		if r.ElementName == want {
			return true
		}
	}
	return false
}

// RegisterRunningElementTemplate compiles an element with position:running(name)
// into a reusable gofpdf.Template and stamps it on the current page if matched by a margin box.
func (l *LayoutPDF) RegisterRunningElementTemplate(name string, elem pdfdom.PDFElementNode) error {
	if elem == nil {
		return errors.New("running element is nil")
	}
	key := strings.ToLower(strings.TrimSpace(name))
	_, _, contentW := l.CurrentFlowBox()
	defaultW := contentW
	if defaultW <= 0 {
		defaultW = l.pageWidth
	}
	width := floatAttributeOrDefault(elem, "width", defaultW, true)
	height := floatAttributeOrDefault(elem, "height", 52, true)
	safeName := "RUNNING-" + strings.ToUpper(key)
	var templateErr error
	tpl := l.PDF.CreateTemplateCustomNamed(
		gofpdf.PointType{}, gofpdf.SizeType{Wd: width, Ht: height}, safeName,
		func(t *gofpdf.Tpl) {
			templateErr = l.renderRunningFooterChildren(t, elem.ElementChildren(), width, name, l.I18n)
		},
	)
	if templateErr != nil {
		return templateErr
	}
	if l.runningTemplates == nil {
		l.runningTemplates = make(map[string]runningTemplateEntry)
	}
	l.runningTemplates[key] = runningTemplateEntry{
		tpl:  tpl,
		size: gofpdf.SizeType{Wd: width, Ht: height},
	}
	l.renderPageElementMarginBoxes(l.PDF.PageNo())
	return nil
}

func (l *LayoutPDF) renderPageElementMarginBoxes(page int) {
	if len(l.pageMarginBoxes) == 0 || len(l.runningTemplates) == 0 {
		return
	}
	for _, rule := range l.resolvedMarginBoxesForPage(page) {
		if rule.ElementName == "" {
			continue
		}
		entry, ok := l.runningTemplates[rule.ElementName]
		if !ok || entry.tpl == nil || entry.size.Wd <= 0 || entry.size.Ht <= 0 {
			continue
		}
		x, y := l.marginBoxOrigin(rule.Slot, entry.size.Wd, entry.size.Ht)
		l.PDF.UseTemplateScaled(entry.tpl, gofpdf.PointType{X: x, Y: y}, entry.size)
	}
}

func (l *LayoutPDF) renderPageTextMarginBoxes(page, total int) {
	if len(l.pageMarginBoxes) == 0 {
		return
	}
	for _, rule := range l.resolvedMarginBoxesForPage(page) {
		if len(rule.ContentTokens) == 0 {
			continue
		}
		text := rule.EvaluateContent(page, total)
		if text == "" {
			continue
		}
		fontSize := rule.FontSize
		if fontSize <= 0 {
			fontSize = 8
		}
		face := rule.FontFace
		if face == "" {
			face = "Helvetica"
		}
		style := ""
		if strings.Contains(rule.FontWeight, "bold") || rule.FontWeight == "700" {
			style += "B"
		}
		if strings.Contains(rule.FontStyle, "italic") || strings.Contains(rule.FontStyle, "oblique") {
			style += "I"
		}
		l.PDF.SetFont(normalizeTableFontFace(face), style, fontSize)
		r, g, b := hexToRGB(firstNonEmpty(rule.Color, "#333333"))
		l.PDF.SetTextColor(r, g, b)
		if !l.PDF.CurrentFontIsUTF8() {
			text = encodePDFTextLatin1(text)
		}
		tw := l.PDF.GetStringWidth(text)
		boxH := fontSize * 1.2
		x, y := l.marginBoxOrigin(rule.Slot, tw, boxH)
		l.PDF.Text(x, y+fontSize, text)
	}
}

func (l *LayoutPDF) resolvedMarginBoxesForPage(page int) []templateload.PageMarginBoxRule {
	bySlot := make(map[templateload.PageMarginBox]templateload.PageMarginBoxRule, len(l.pageMarginBoxes))
	for _, r := range l.pageMarginBoxes {
		if !r.FirstPageOnly {
			bySlot[r.Slot] = r
		}
	}
	if page == 1 {
		for _, r := range l.pageMarginBoxes {
			if r.FirstPageOnly {
				bySlot[r.Slot] = r
			}
		}
	}
	order := []templateload.PageMarginBox{
		templateload.MarginBoxTopLeft,
		templateload.MarginBoxTopCenter,
		templateload.MarginBoxTopRight,
		templateload.MarginBoxBottomLeft,
		templateload.MarginBoxBottomCenter,
		templateload.MarginBoxBottomRight,
	}
	out := make([]templateload.PageMarginBoxRule, 0, len(bySlot))
	for _, slot := range order {
		if r, ok := bySlot[slot]; ok {
			out = append(out, r)
		}
	}
	return out
}

func (l *LayoutPDF) marginBoxOrigin(slot templateload.PageMarginBox, width, height float64) (float64, float64) {
	leftX := l.currentMargins.Left
	rightX := l.pageWidth - l.currentMargins.Right
	contentW := rightX - leftX

	var x, y float64
	switch slot {
	case templateload.MarginBoxTopLeft, templateload.MarginBoxBottomLeft:
		x = leftX
	case templateload.MarginBoxTopRight, templateload.MarginBoxBottomRight:
		x = rightX - width
	default:
		x = leftX + (contentW-width)/2
	}
	if x < 0 {
		x = 0
	}

	switch slot {
	case templateload.MarginBoxTopLeft, templateload.MarginBoxTopCenter, templateload.MarginBoxTopRight:
		y = (l.currentMargins.Top - height) / 2
		if y < 4 {
			y = 4
		}
	default:
		y = l.pageHeight - l.currentMargins.Bottom + (l.currentMargins.Bottom-height)/2
		if y+height > l.pageHeight-4 {
			y = l.pageHeight - height - 4
		}
		if y < 0 {
			y = 0
		}
	}
	return x, y
}

func (l *LayoutPDF) SetRunningFooterTemplateFromElement(name string, footerElem pdfdom.PDFElementNode) error {
	if footerElem == nil {
		return errors.New("running footer element is nil")
	}
	width := floatAttributeOrDefault(footerElem, "width", l.pageWidth, true)
	height := floatAttributeOrDefault(footerElem, "height", 52, true)
	safeName := strings.ToUpper(strings.TrimSpace(name))
	if safeName == "" {
		safeName = "RUNNING-FOOTER"
	} else {
		safeName = "RUNNING-" + safeName
	}
	var templateErr error
	template := l.PDF.CreateTemplateCustomNamed(
		gofpdf.PointType{}, gofpdf.SizeType{Wd: width, Ht: height}, safeName,
		func(t *gofpdf.Tpl) {
			templateErr = l.renderRunningFooterChildren(t, footerElem.ElementChildren(), width, name, l.I18n)
		},
	)
	if templateErr != nil {
		return templateErr
	}
	l.runningFooterTemplate = template
	l.runningFooterSize = gofpdf.SizeType{Wd: width, Ht: height}
	l.renderRunningFooterTemplate()
	return nil
}

func (l *LayoutPDF) renderRunningFooterChildren(t *gofpdf.Tpl, children []pdfdom.PDFNode, width float64, name string, translations *i18n.I18n) error {
	engine := l.newTextEngine(&t.Fpdf, translations)
	currentY := 0.0
	for _, child := range children {
		element, ok := child.(pdfdom.PDFElementNode)
		if !ok {
			continue
		}
		x, y, childWidth, absolute := resolveFlowPlacementWith(element, 0, currentY, width, width)
		if useTemplate, ok := element.(*pdfdom.ElemUseTemplate); ok {
			height, err := l.renderRunningFooterUseTemplate(t, useTemplate, x, y, absolute, name)
			if err != nil {
				return err
			}
			if !absolute {
				currentY += height
			}
			continue
		}
		metrics, err := engine.RenderInBox(element, &pdfdom.PDFTextBox{X: x, Y: y, Width: childWidth, Fit: pdfdom.TextFitWrap})
		if err != nil {
			return fmt.Errorf("running footer %q: failed to render child: %w", name, err)
		}
		if !absolute {
			currentY += metrics.Height
		}
	}
	return nil
}

func (l *LayoutPDF) renderRunningFooterUseTemplate(t *gofpdf.Tpl, element *pdfdom.ElemUseTemplate, x, y float64, absolute bool, footerName string) (float64, error) {
	name, ok := element.Attribute("name")
	if !ok || strings.TrimSpace(name) == "" {
		return 0, nil
	}
	template, err := l.TemplateByName(name)
	if err != nil {
		return 0, fmt.Errorf("running footer %q: %w", footerName, err)
	}
	_, nativeSize := template.Size()
	width := floatAttributeOrDefault(element, "width", nativeSize.Wd, true)
	height := floatAttributeOrDefault(element, "height", nativeSize.Ht, true)
	if !absolute && width == nativeSize.Wd && height == nativeSize.Ht {
		t.UseTemplate(template)
	} else {
		t.UseTemplateScaled(template, gofpdf.PointType{X: x, Y: y}, gofpdf.SizeType{Wd: width, Ht: height})
	}
	return height, nil
}
