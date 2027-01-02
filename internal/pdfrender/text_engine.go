package pdfrender

import (
	"context"
	"errors"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
)

type (
	Translator   = pdfdom.Translator
	PDFTextStyle = pdfdom.PDFTextStyle
	PDFTextBox   = pdfdom.PDFTextBox
	TextAlign    = pdfdom.TextAlign
)

const (
	TextAlignLeft   = pdfdom.TextAlignLeft
	TextAlignCenter = pdfdom.TextAlignCenter
	TextAlignRight  = pdfdom.TextAlignRight
	TextFitClip     = pdfdom.TextFitClip
	TextFitWrap     = pdfdom.TextFitWrap
)

type (
	PDFNode         = pdfdom.PDFNode
	PDFDocumentNode = pdfdom.PDFDocumentNode
	PDFElementNode  = pdfdom.PDFElementNode
	PDFTextNode     = pdfdom.PDFTextNode
	ElemBr          = pdfdom.ElemBr
	ElemImg         = pdfdom.ElemImg
	ElemSVG         = pdfdom.ElemSVG
)

// PDFTextMetrics contains calculated dimensions and rendering metadata.
type PDFTextMetrics struct {
	Width      float64
	Height     float64
	LineCount  int
	WasClipped bool
}

type svgTemplateKey struct {
	fontFace  string
	fontStyle string
	raw       string
}

// PDFTextEngine hides low-level PDF calls and renders declarative PDFNode trees.
type PDFTextEngine struct {
	pdf             *gofpdf.Fpdf
	i18n            Translator
	formatter       pdfdom.ValueFormatter
	defaultStyle    PDFTextStyle
	glyphs          FontGlyphRegistry
	imageSearchDirs []string
	svgSeq          int
	svgLimits       svgpdf.Limits
	svgDocCache     map[string]*svgpdf.Document
	sharedSVGDocs   *SVGDocCache
	svgTplCache     map[svgTemplateKey]gofpdf.Template
	imageLoader     ImageLoader
	warningf        func(format string, args ...any)
	fontSet         bool
	fontPage        int
	fontFace        string
	fontStyle       string
	fontSize        float64
}

func NewPDFTextEngine(pdf *gofpdf.Fpdf, i18n Translator) *PDFTextEngine {
	return &PDFTextEngine{
		pdf:  pdf,
		i18n: i18n,
		defaultStyle: PDFTextStyle{
			FontFace:   defaultTableFontFace,
			FontSize:   defaultTableFontSize,
			FontColor:  defaultTextColorHex,
			Align:      TextAlignLeft,
			LineHeight: defaultLineHeightRatio,
		},
		svgDocCache: make(map[string]*svgpdf.Document),
		svgTplCache: make(map[svgTemplateKey]gofpdf.Template),
	}
}

func (e *PDFTextEngine) SetSVGLimits(limits svgpdf.Limits) {
	if e == nil {
		return
	}
	e.svgLimits = limits
}

func (e *PDFTextEngine) SetSharedSVGDocCache(cache *SVGDocCache) {
	if e == nil {
		return
	}
	e.sharedSVGDocs = cache
}

func (e *PDFTextEngine) SetImageSearchDirs(paths []string) {
	if e == nil {
		return
	}
	e.imageSearchDirs = append([]string(nil), paths...)
}

func (e *PDFTextEngine) SetImageLoader(loader ImageLoader) {
	e.imageLoader = loader
}

func (e *PDFTextEngine) SetWarningFunc(fn func(format string, args ...any)) {
	if e == nil {
		return
	}
	e.warningf = fn
}

func (e *PDFTextEngine) SetDefaultStyle(style PDFTextStyle) {
	e.defaultStyle = ensureTextStyleDefaults(style)
}

func (e *PDFTextEngine) SetValueFormatter(formatter pdfdom.ValueFormatter) {
	e.formatter = formatter
}

func (e *PDFTextEngine) GlyphRegistry() *FontGlyphRegistry {
	if e == nil {
		return nil
	}
	return &e.glyphs
}

func (e *PDFTextEngine) Measure(node PDFNode) (PDFTextMetrics, error) {
	return e.MeasureInBox(node, nil)
}

func (e *PDFTextEngine) MeasureInBox(node PDFNode, box *PDFTextBox) (PDFTextMetrics, error) {
	if e == nil || e.pdf == nil {
		return PDFTextMetrics{}, errors.New("pdf text engine is not initialized")
	}
	if node == nil {
		return PDFTextMetrics{}, errors.New("node cannot be nil")
	}
	e.fontSet = false
	_, metrics, err := e.layoutNode(node, e.defaultStyle, resolveBox(box))
	return metrics, err
}

func (e *PDFTextEngine) Render(ctx context.Context, node PDFNode) (PDFTextMetrics, error) {
	return e.RenderInBox(ctx, node, nil)
}

func (e *PDFTextEngine) RenderInBox(ctx context.Context, node PDFNode, box *PDFTextBox) (PDFTextMetrics, error) {
	if e == nil || e.pdf == nil {
		return PDFTextMetrics{}, errors.New("pdf text engine is not initialized")
	}
	if node == nil {
		return PDFTextMetrics{}, errors.New("node cannot be nil")
	}
	e.fontSet = false
	planned, metrics, err := e.layoutNode(node, e.defaultStyle, resolveBox(box))
	if err != nil {
		return PDFTextMetrics{}, err
	}
	e.fontSet = false
	if err := e.renderPlan(ctx, planned); err != nil {
		return PDFTextMetrics{}, err
	}
	return metrics, nil
}

type textPlan struct {
	style            PDFTextStyle
	box              PDFTextBox
	lines            []string
	lineHeight       float64
	metrics          PDFTextMetrics
	children         []*textPlan
	imagePath        string
	imageData        []byte
	imageType        string
	imageWidth       float64
	svgRaw           string
	svgDoc           *svgpdf.Document
	svgWidth         float64
	svgHeight        float64
	imageHeight      float64
	backgroundColor  string
	backgroundHeight float64
	backgroundWidth  float64
	borders          boxBorders
}

func (e *PDFTextEngine) layoutNode(node PDFNode, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	switch n := node.(type) {
	case *PDFDocumentNode:
		return e.layoutContainerNode(n.Style, n.Children, n.ChildLineBreaks, parentStyle, box)
	case *ElemBr:
		return &textPlan{
			style:      parentStyle,
			box:        box,
			lines:      nil,
			lineHeight: resolvedLineHeight(parentStyle),
			metrics:    PDFTextMetrics{},
			children:   []*textPlan{},
		}, PDFTextMetrics{}, nil
	case *ElemImg:
		return e.layoutImageNode(n, parentStyle, box)
	case *ElemSVG:
		return e.layoutSVGNode(n, parentStyle, box)
	case *pdfdom.ElemCurrencyValue:
		return e.layoutValueNode(n.Format(e.formatter), n.ElementStyle(), parentStyle, box)
	case *pdfdom.ElemDateValue:
		return e.layoutValueNode(n.Format(e.formatter), n.ElementStyle(), parentStyle, box)
	case *pdfdom.ElemDurationValue:
		return e.layoutValueNode(n.Format(e.formatter), n.ElementStyle(), parentStyle, box)
	case *pdfdom.ElemManDaysValue:
		return e.layoutValueNode(n.Format(e.formatter), n.ElementStyle(), parentStyle, box)
	case PDFElementNode:
		if strings.TrimSpace(n.ElementType()) == "" {
			return nil, PDFTextMetrics{}, errors.New("PDFElementNode type must be set")
		}
		return e.layoutElementNode(n, parentStyle, box)
	case *PDFTextNode:
		return e.layoutTextNode(n, parentStyle, box)
	default:
		return nil, PDFTextMetrics{}, errors.New("unsupported PDF node type")
	}
}

func (e *PDFTextEngine) layoutValueNode(text string, nodeStyle *PDFTextStyle, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	return e.layoutTextNode(&PDFTextNode{Text: text, Style: nodeStyle}, parentStyle, box)
}

func (e *PDFTextEngine) layoutContainerNode(nodeStyle *PDFTextStyle, children []PDFNode, childLineBreaks []bool, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	style := parentStyle.Merge(nodeStyle)
	lineHeight := resolvedLineHeight(style)

	plan := &textPlan{
		style:      style,
		box:        box,
		lines:      nil,
		lineHeight: lineHeight,
		metrics:    PDFTextMetrics{},
		children:   []*textPlan{},
	}

	metrics, err := e.layoutChildren(plan, style, box, children, childLineBreaks, 0, 0, 0, 0, false)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}
	plan.metrics = metrics
	return plan, metrics, nil
}

func (e *PDFTextEngine) layoutImageNode(node *ElemImg, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	if isDisplayNone(node) {
		return &textPlan{style: parentStyle, box: box, children: []*textPlan{}}, PDFTextMetrics{}, nil
	}
	style := parentStyle.Merge(node.ElementStyle())
	path, width, height, marginTop, marginBottom, err := resolveImageElement(node, box.Width, e.imageSearchDirs, e.imageLoader != nil)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}
	imageType := imageTypeFromPath(path)
	var imageData []byte
	if e.imageLoader != nil {
		resource, loadErr := e.imageLoader(path)
		if loadErr != nil {
			return nil, PDFTextMetrics{}, loadErr
		}
		path = resource.Name
		imageType = resource.Type
		imageData = resource.Data
		if resource.IntrinsicWidth > 0 && resource.IntrinsicHeight > 0 {
			width, height = resolveIntrinsicImageDimensions(node, float64(resource.IntrinsicWidth), float64(resource.IntrinsicHeight), box.Width)
		}
	}

	align := TextAlignLeft
	if raw, ok := node.Attribute("align"); ok {
		align = pdfdom.NormaliseTextAlign(raw)
	}
	x := alignedX(align, box.X, box.Width, width)
	y := box.Y + marginTop

	plan := &textPlan{
		style:       style,
		box:         PDFTextBox{X: x, Y: y, Width: width, Height: height, Fit: box.Fit},
		lineHeight:  resolvedLineHeight(style),
		metrics:     PDFTextMetrics{Width: width, Height: marginTop + height + marginBottom, LineCount: 1},
		children:    []*textPlan{},
		imagePath:   path,
		imageData:   imageData,
		imageType:   imageType,
		imageWidth:  width,
		imageHeight: height,
	}
	return plan, plan.metrics, nil
}

func (e *PDFTextEngine) layoutElementNode(node PDFElementNode, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	displayVal := strings.ToLower(firstElementAttribute(node, "display"))
	if displayVal == cssKeywordNone {
		return &textPlan{style: parentStyle, box: box, children: []*textPlan{}}, PDFTextMetrics{}, nil
	}
	style := parentStyle.Merge(node.ElementStyle())
	spacing := elementSpacingFor(node, style)
	outerBox := applyHorizontalSpacing(node, spacing, box)
	outerBox.Y += spacing.marginTop
	if outerBox.Height > 0 {
		outerBox.Height = max(0, outerBox.Height-spacing.marginTop-spacing.marginBottom)
	}
	if maxH := htmlLengthToFloat(node, "maxHeight", "max-height"); maxH > 0 && (outerBox.Height <= 0 || outerBox.Height > maxH) {
		outerBox.Height = maxH
	}
	innerBox := spacing.inset(outerBox)

	var (
		plan           *textPlan
		contentMetrics PDFTextMetrics
		err            error
	)
	if displayVal == "flex" {
		plan, contentMetrics, err = e.layoutFlexContainer(node, parentStyle, innerBox)
	} else {
		plan, contentMetrics, err = e.layoutContainerNode(node.ElementStyle(), node.ElementChildren(), node.ElementChildLineBreaks(), parentStyle, innerBox)
	}
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}

	applyElementDecoration(plan, node)
	plan.box = outerBox
	plan.backgroundWidth = outerBox.Width
	if plan.backgroundWidth <= 0 {
		plan.backgroundWidth = contentMetrics.Width + spacing.paddingLeft + spacing.paddingRight
	}
	plan.backgroundHeight = contentMetrics.Height + spacing.paddingTop + spacing.paddingBottom
	totalMetrics := contentMetrics
	totalMetrics.Width += spacing.marginLeft + spacing.marginRight + spacing.paddingLeft + spacing.paddingRight
	totalMetrics.Height += spacing.marginTop + spacing.marginBottom + spacing.paddingTop + spacing.paddingBottom
	return plan, totalMetrics, nil
}

func applyElementDecoration(plan *textPlan, node PDFElementNode) {
	plan.backgroundColor = firstElementAttribute(node, "backgroundColor", "background-color")
	plan.borders = parseBoxBorders(node)
}

func firstElementAttribute(node PDFElementNode, names ...string) string {
	for _, name := range names {
		if value, ok := node.Attribute(name); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (e *PDFTextEngine) layoutTextNode(node *PDFTextNode, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	style := withoutBoxStyle(parentStyle).Merge(node.Style)
	e.applyFont(style)

	contentBox := insetTextPaddingBox(box, style)
	resolvedText := applyTextTransform(e.resolveText(node), style.TextTransform)
	encodedText := resolvedText
	if !e.pdf.CurrentFontIsUTF8() {
		encodedText = encodePDFTextLatin1(resolvedText)
	}
	e.glyphs.Record(style.FontFace, resolvedText)

	lines, textWidth, wasClipped := e.layoutTextLines(encodedText, style, contentBox)
	lineHeight := resolvedLineHeight(style)
	textHeight := lineHeight * float64(len(lines))
	lastLineWidth := textWidth
	if len(lines) > 1 {
		lastLineWidth = e.measureLineWidth(lines[len(lines)-1], style)
	}

	plan := &textPlan{
		style:      style,
		box:        box,
		lines:      lines,
		lineHeight: lineHeight,
		children:   []*textPlan{},
	}
	metrics, err := e.layoutChildren(plan, withoutBoxStyle(style), contentBox, node.Children, node.ChildLineBreaks, textWidth, textHeight, lastLineWidth, len(lines), wasClipped)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}
	if metrics.LineCount > 0 || metrics.Width > 0 || metrics.Height > 0 {
		metrics.Width += style.PaddingLeft + style.PaddingRight
		metrics.Height += style.PaddingTop + style.PaddingBottom
	}
	plan.metrics = metrics
	applySpanDecoration(plan, style, metrics)
	return plan, metrics, nil
}

func withoutBoxStyle(style PDFTextStyle) PDFTextStyle {
	style.BackgroundColor = ""
	style.BorderColor = ""
	style.BorderStyle = ""
	style.BorderWidth = 0
	style.BorderRadius = 0
	style.PaddingTop = 0
	style.PaddingRight = 0
	style.PaddingBottom = 0
	style.PaddingLeft = 0
	return style
}

func insetTextPaddingBox(box PDFTextBox, style PDFTextStyle) PDFTextBox {
	inset := box
	inset.X += style.PaddingLeft
	inset.Y += style.PaddingTop
	if inset.Width > 0 {
		inset.Width = max(0, inset.Width-style.PaddingLeft-style.PaddingRight)
	}
	if inset.Height > 0 {
		inset.Height = max(0, inset.Height-style.PaddingTop-style.PaddingBottom)
	}
	return inset
}

func applySpanDecoration(plan *textPlan, style PDFTextStyle, metrics PDFTextMetrics) {
	plan.borders.Radius = style.BorderRadius
	if bg := strings.TrimSpace(style.BackgroundColor); bg != "" {
		plan.backgroundColor = bg
		plan.backgroundWidth = metrics.Width
		plan.backgroundHeight = metrics.Height
	}
	borderStyle := strings.ToLower(strings.TrimSpace(style.BorderStyle))
	if borderStyle != "" && borderStyle != cssKeywordNone {
		plan.borders.All = borderSide{
			Width:    style.BorderWidth,
			WidthSet: style.BorderWidth > 0,
			Style:    borderStyle,
			Color:    strings.TrimSpace(style.BorderColor),
		}
		plan.backgroundWidth = metrics.Width
		plan.backgroundHeight = metrics.Height
	}
}
