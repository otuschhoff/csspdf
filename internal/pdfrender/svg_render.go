package pdfrender

import (
	"fmt"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
)

func (e *PDFTextEngine) layoutSvgNode(node *pdfdom.ElemSvg, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	style := parentStyle.Merge(node.ElementStyle())
	doc, err := svgpdf.ParseString(node.RawMarkup, svgpdf.DefaultLimits())
	if err != nil {
		return nil, PDFTextMetrics{}, fmt.Errorf("parse inline svg: %w", err)
	}
	width, height, marginTop, marginBottom, err := resolveSvgDimensions(node, doc, box.Width)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}

	align := TextAlignLeft
	if raw, ok := node.Attribute("align"); ok {
		align = htmlNormaliseTextAlign(raw)
	}
	x := alignedX(align, box.X, box.Width, width)
	y := box.Y + marginTop

	plan := &textPlan{
		style:      style,
		box:        PDFTextBox{X: x, Y: y, Width: width, Height: height, Fit: box.Fit},
		lineHeight: style.FontSize * style.LineHeight,
		metrics:    PDFTextMetrics{Width: width, Height: marginTop + height + marginBottom, LineCount: 1},
		children:   []*textPlan{},
		svgDoc:     doc,
		svgWidth:   width,
		svgHeight:  height,
	}
	return plan, plan.metrics, nil
}

func resolveSvgDimensions(node *pdfdom.ElemSvg, doc *svgpdf.Document, availableWidth float64) (float64, float64, float64, float64, error) {
	intrinsicW, intrinsicH := doc.IntrinsicSize()
	aspect := 1.0
	if intrinsicW > 0 && intrinsicH > 0 {
		aspect = intrinsicW / intrinsicH
	}

	width := htmlLengthToFloat(node, "width")
	height := htmlLengthToFloat(node, "height")
	switch {
	case width > 0 && height > 0:
		// Both dimensions explicitly specified via HTML/CSS.
	case width > 0:
		height = width / aspect
	case height > 0:
		width = height * aspect
	default:
		width, height = intrinsicW, intrinsicH
		if availableWidth > 0 && width > availableWidth {
			width = availableWidth
			height = width / aspect
		}
	}

	if width <= 0 || height <= 0 {
		return 0, 0, 0, 0, fmt.Errorf("svg resolved to non-positive dimensions: %.2fx%.2f", width, height)
	}

	marginTop := htmlLengthToFloat(node, "marginTop", "margin-top")
	marginBottom := htmlLengthToFloat(node, "marginBottom", "margin-bottom")
	return width, height, marginTop, marginBottom, nil
}

func (e *PDFTextEngine) renderPlanSvg(plan *textPlan, shiftY float64) {
	if plan.svgDoc == nil || plan.svgWidth <= 0 || plan.svgHeight <= 0 {
		return
	}
	e.svgSeq++
	opts := svgpdf.Options{
		Limits:       svgpdf.DefaultLimits(),
		TemplateName: fmt.Sprintf("InlineSVG-%d", e.svgSeq),
		DefaultFont:  svgpdf.FontSelection{Family: e.defaultStyle.FontFace, Style: e.defaultStyle.FontStyle},
		ResolveFont:  svgFontResolver(e.defaultStyle),
		ImageLoader:  svgImageLoader(e.imageLoader),
	}
	if err := svgpdf.RenderToBox(e.pdf, plan.svgDoc, plan.box.X, plan.box.Y+shiftY, plan.svgWidth, plan.svgHeight, opts); err != nil {
		if e.pdf.Error() == nil {
			e.pdf.SetError(err)
		}
	}
}

func svgFontResolver(defaultStyle PDFTextStyle) svgpdf.FontResolver {
	baseFamily := defaultStyle.FontFace
	if baseFamily == "" {
		baseFamily = "Helvetica"
	}
	return func(family, weight, style string) (svgpdf.FontSelection, bool) {
		pdfStyle := svgFontStyleCode(weight, style)
		if isCorePDFFont(baseFamily) {
			return svgpdf.FontSelection{Family: baseFamily, Style: pdfStyle}, true
		}
		return svgpdf.FontSelection{Family: baseFamily, Style: defaultStyle.FontStyle}, true
	}
}

func svgFontStyleCode(weight, style string) string {
	bold := weight == "bold" || weight == "bolder" || weight == "700" || weight == "800" || weight == "900"
	italic := style == "italic" || style == "oblique"
	switch {
	case bold && italic:
		return "BI"
	case bold:
		return "B"
	case italic:
		return "I"
	default:
		return ""
	}
}
func svgImageLoader(loader ImageLoader) svgpdf.ImageLoader {
	if loader == nil {
		return nil
	}
	return func(href string) (svgpdf.ImageResource, error) {
		res, err := loader(href)
		if err != nil {
			return svgpdf.ImageResource{}, err
		}
		return svgpdf.ImageResource{Name: res.Name, Type: res.Type, Data: res.Data}, nil
	}
}

func isCorePDFFont(family string) bool {
	switch strings.ToLower(strings.TrimSpace(family)) {
	case "helvetica", "arial", "courier", "times":
		return true
	default:
		return false
	}
}
