package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/i18n"
	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

const (
	defaultRunningElementHeight = 52.0
	defaultMarginBoxFontSize    = 8.0
	marginBoxEdgeInset          = 4.0
	defaultMarginBoxColor       = "#333333"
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
		if !r.ContentNone && len(r.ContentTokens) > 0 {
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
// into a reusable gofpdf.Template and stamps only that newly registered element
// on the current page when matched by a margin box.
func (l *LayoutPDF) RegisterRunningElementTemplate(ctx context.Context, name string, elem pdfdom.PDFElementNode) error {
	if l == nil || l.PDF == nil {
		return errors.New("layout PDF is not initialized")
	}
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
	height := floatAttributeOrDefault(elem, "height", defaultRunningElementHeight, true)
	safeName := "RUNNING-" + strings.ToUpper(key)
	var templateErr error
	tpl := l.PDF.CreateTemplateCustomNamed(
		gofpdf.PointType{}, gofpdf.SizeType{Wd: width, Ht: height}, safeName,
		func(t *gofpdf.Tpl) {
			templateErr = l.renderRunningFooterChildren(ctx, t, elem.ElementChildren(), width, name, l.I18n)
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
	l.renderPageElementMarginBox(l.PDF.PageNo(), key)
	return nil
}

func (l *LayoutPDF) renderPageElementMarginBoxes(page int) {
	l.renderPageElementMarginBox(page, "")
}

func (l *LayoutPDF) renderPageElementMarginBox(page int, onlyElement string) {
	if len(l.pageMarginBoxes) == 0 || len(l.runningTemplates) == 0 {
		return
	}
	for _, rule := range l.resolvedMarginBoxesForPage(page) {
		if rule.ContentNone || rule.ElementName == "" {
			continue
		}
		if onlyElement != "" && rule.ElementName != onlyElement {
			continue
		}
		entry, ok := l.runningTemplates[rule.ElementName]
		if !ok || entry.tpl == nil || entry.size.Wd <= 0 || entry.size.Ht <= 0 {
			continue
		}
		x, y := l.marginBoxOrigin(rule.Slot, entry.size.Wd, entry.size.Ht, rule.TextAlign)
		l.PDF.UseTemplateScaled(entry.tpl, gofpdf.PointType{X: x, Y: y}, entry.size)
	}
}

func (l *LayoutPDF) renderPageTextMarginBoxes(page, total int) {
	if len(l.pageMarginBoxes) == 0 {
		return
	}
	for _, rule := range l.resolvedMarginBoxesForPage(page) {
		if rule.ContentNone || len(rule.ContentTokens) == 0 {
			continue
		}
		text := rule.EvaluateContent(page, total)
		if text == "" {
			continue
		}
		l.drawTextMarginBoxRule(rule, text)
	}
}

func (l *LayoutPDF) drawTextMarginBoxRule(rule templateload.PageMarginBoxRule, text string) {
	fontSize := rule.FontSize
	if fontSize <= 0 {
		fontSize = defaultMarginBoxFontSize
	}
	style := marginBoxFontStyle(rule.FontWeight, rule.FontStyle)
	l.PDF.SetFont(normalizeCSSFontFamily(rule.FontFace), style, fontSize)
	if !l.PDF.CurrentFontIsUTF8() {
		text = encodePDFTextLatin1(text)
	}
	tw := l.PDF.GetStringWidth(text)
	boxW := tw + rule.PaddingLeft + rule.PaddingRight
	boxH := fontSize*defaultLineHeightRatio + rule.PaddingTop + rule.PaddingBottom
	x, y := l.marginBoxOrigin(rule.Slot, boxW, boxH, rule.TextAlign)
	if strings.TrimSpace(rule.BackgroundColor) != "" {
		drawBoxFill(l.PDF, hexToRGB, x, y, boxW, boxH, rule.BackgroundColor, 0)
	}
	r, g, b := hexToRGB(firstNonEmpty(rule.Color, defaultMarginBoxColor))
	l.PDF.SetTextColor(r, g, b)
	l.PDF.Text(x+rule.PaddingLeft, y+rule.PaddingTop+fontSize, text)
	l.drawMarginBoxBorders(rule, x, y, boxW, boxH)
}

func marginBoxFontStyle(weight, fontStyle string) string {
	style := ""
	if normalized, ok := templateload.NormalizeCSSFontWeight(weight); ok && normalized == cssFontWeightBold {
		style += "B"
	} else if strings.Contains(weight, cssFontWeightBold) {
		style += "B"
	}
	if strings.Contains(fontStyle, "italic") || strings.Contains(fontStyle, "oblique") {
		style += "I"
	}
	return style
}

func (l *LayoutPDF) drawMarginBoxBorders(rule templateload.PageMarginBoxRule, x, y, width, height float64) {
	if rule.BorderTop != "" {
		side := parseBorderSideShorthand(rule.BorderTop)
		drawPerSideBorder(l.PDF, hexToRGB, x, y, x+width, y, side)
	}
	if rule.BorderBottom != "" {
		side := parseBorderSideShorthand(rule.BorderBottom)
		drawPerSideBorder(l.PDF, hexToRGB, x, y+height, x+width, y+height, side)
	}
}

const (
	slotIdxTopLeft = iota
	slotIdxTopCenter
	slotIdxTopRight
	slotIdxBottomLeft
	slotIdxBottomCenter
	slotIdxBottomRight
	marginBoxSlotCount
)

func marginBoxSlotIndex(slot templateload.PageMarginBox) (int, bool) {
	switch slot {
	case templateload.MarginBoxTopLeft:
		return slotIdxTopLeft, true
	case templateload.MarginBoxTopCenter:
		return slotIdxTopCenter, true
	case templateload.MarginBoxTopRight:
		return slotIdxTopRight, true
	case templateload.MarginBoxBottomLeft:
		return slotIdxBottomLeft, true
	case templateload.MarginBoxBottomCenter:
		return slotIdxBottomCenter, true
	case templateload.MarginBoxBottomRight:
		return slotIdxBottomRight, true
	default:
		return 0, false
	}
}

func (l *LayoutPDF) resolvedMarginBoxesForPage(page int) []templateload.PageMarginBoxRule {
	var slots [marginBoxSlotCount]templateload.PageMarginBoxRule
	var occupied [marginBoxSlotCount]bool
	count := collectPageMarginSlotPass(&slots, &occupied, l.pageMarginBoxes, false)
	if page == 1 {
		count += collectPageMarginSlotPass(&slots, &occupied, l.pageMarginBoxes, true)
	}
	out := make([]templateload.PageMarginBoxRule, 0, count)
	for idx := range marginBoxSlotCount {
		if occupied[idx] {
			out = append(out, slots[idx])
		}
	}
	return out
}

func collectPageMarginSlotPass(
	slots *[marginBoxSlotCount]templateload.PageMarginBoxRule,
	occupied *[marginBoxSlotCount]bool,
	rules []templateload.PageMarginBoxRule,
	wantFirstPage bool,
) int {
	added := 0
	for _, r := range rules {
		if r.FirstPageOnly != wantFirstPage {
			continue
		}
		if idx, ok := marginBoxSlotIndex(r.Slot); ok {
			if !occupied[idx] {
				occupied[idx] = true
				added++
			}
			slots[idx] = r
		}
	}
	return added
}

func (l *LayoutPDF) marginBoxOrigin(slot templateload.PageMarginBox, width, height float64, textAlign string) (float64, float64) {
	leftX := l.currentMargins.Left
	rightX := l.pageWidth - l.currentMargins.Right
	contentW := rightX - leftX

	x := marginBoxHorizontalX(slot, leftX, rightX, contentW, width, textAlign)
	if x < 0 {
		x = 0
	}

	var y float64
	switch slot {
	case templateload.MarginBoxTopLeft, templateload.MarginBoxTopCenter, templateload.MarginBoxTopRight:
		y = (l.currentMargins.Top - height) / 2
		if y < marginBoxEdgeInset {
			y = marginBoxEdgeInset
		}
	case templateload.MarginBoxBottomLeft, templateload.MarginBoxBottomCenter, templateload.MarginBoxBottomRight:
		y = l.pageHeight - l.currentMargins.Bottom + (l.currentMargins.Bottom-height)/2
		if y+height > l.pageHeight-marginBoxEdgeInset {
			y = l.pageHeight - height - marginBoxEdgeInset
		}
		if y < 0 {
			y = 0
		}
	}
	return x, y
}

func marginBoxHorizontalX(slot templateload.PageMarginBox, leftX, rightX, contentW, width float64, textAlign string) float64 {
	switch textAlign {
	case cssAlignLeft:
		return leftX
	case cssAlignRight:
		return rightX - width
	case cssAlignCenter:
		return leftX + (contentW-width)/2
	}
	switch slot {
	case templateload.MarginBoxTopLeft, templateload.MarginBoxBottomLeft:
		return leftX
	case templateload.MarginBoxTopRight, templateload.MarginBoxBottomRight:
		return rightX - width
	case templateload.MarginBoxTopCenter, templateload.MarginBoxBottomCenter:
		return leftX + (contentW-width)/2
	default:
		return leftX + (contentW-width)/2
	}
}

func (l *LayoutPDF) SetRunningFooterTemplateFromElement(ctx context.Context, name string, footerElem pdfdom.PDFElementNode) error {
	if l == nil || l.PDF == nil {
		return errors.New("layout PDF is not initialized")
	}
	if footerElem == nil {
		return errors.New("running footer element is nil")
	}
	width := floatAttributeOrDefault(footerElem, "width", l.pageWidth, true)
	height := floatAttributeOrDefault(footerElem, "height", defaultRunningElementHeight, true)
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
			templateErr = l.renderRunningFooterChildren(ctx, t, footerElem.ElementChildren(), width, name, l.I18n)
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

func (l *LayoutPDF) renderRunningFooterChildren(ctx context.Context, t *gofpdf.Tpl, children []pdfdom.PDFNode, width float64, name string, translations *i18n.I18n) error {
	engine := l.newTextEngine(&t.Fpdf, translations)
	currentY := 0.0
	for _, child := range children {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("running footer %q canceled: %w", name, err)
			}
		}
		nextY, err := l.renderRunningFooterChild(ctx, t, engine, child, currentY, width, name)
		if err != nil {
			return err
		}
		currentY = nextY
	}
	return nil
}

func (l *LayoutPDF) renderRunningFooterChild(ctx context.Context, t *gofpdf.Tpl, engine *PDFTextEngine, child pdfdom.PDFNode, currentY, width float64, name string) (float64, error) {
	element, ok := child.(pdfdom.PDFElementNode)
	if !ok || isDisplayNone(element) {
		return currentY, nil
	}
	x, y, childWidth, absolute := resolveFlowPlacementWith(element, 0, currentY, width, width)
	if useTemplate, ok := element.(*pdfdom.ElemUseTemplate); ok {
		height, err := l.renderRunningFooterUseTemplate(t, useTemplate, x, y, absolute, name)
		if err != nil {
			return currentY, err
		}
		if !absolute {
			return currentY + height, nil
		}
		return currentY, nil
	}
	metrics, err := engine.RenderInBox(ctx, element, &pdfdom.PDFTextBox{X: x, Y: y, Width: childWidth, Fit: pdfdom.TextFitWrap})
	if err != nil {
		return currentY, fmt.Errorf("running footer %q: failed to render child: %w", name, err)
	}
	if !absolute {
		return currentY + metrics.Height, nil
	}
	return currentY, nil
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
