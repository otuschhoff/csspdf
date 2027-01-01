package svgpdf

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

// CreateTemplate compiles a parsed SVG Document into a gofpdf Form XObject
// Template sized to the document's intrinsic dimensions.
func CreateTemplate(ctx context.Context, pdf *gofpdf.Fpdf, doc *Document, opts Options) (gofpdf.Template, error) {
	if pdf == nil {
		return nil, errors.New("pdf document is nil")
	}
	if doc == nil || doc.Root == nil {
		return nil, errors.New("svg document is nil")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("svg render canceled: %w", err)
		}
	}
	tplW, tplH := doc.IntrinsicSize()
	if tplW <= 0 || tplH <= 0 {
		return nil, fmt.Errorf("svg intrinsic size must be positive: %.2fx%.2f", tplW, tplH)
	}
	name := strings.TrimSpace(opts.TemplateName)
	if name == "" {
		name = "SVG"
	}

	var renderErr error
	tpl := pdf.CreateTemplateCustomNamed(
		gofpdf.PointType{X: 0, Y: 0},
		gofpdf.SizeType{Wd: tplW, Ht: tplH},
		name,
		func(t *gofpdf.Tpl) {
			renderErr = renderIntoTemplate(ctx, t, doc, tplW, tplH, opts)
		},
	)
	if renderErr != nil {
		return nil, renderErr
	}
	if err := pdf.Error(); err != nil {
		return nil, fmt.Errorf("gofpdf svg template error: %w", err)
	}
	return tpl, nil
}

// RenderToBox renders a parsed SVG Document into the target rectangle on pdf
// as a native vector Form XObject.
func RenderToBox(ctx context.Context, pdf *gofpdf.Fpdf, doc *Document, x, y, w, h float64, opts Options) error {
	if w <= 0 || h <= 0 {
		return nil
	}
	tpl, err := CreateTemplate(ctx, pdf, doc, opts)
	if err != nil {
		return err
	}
	pdf.UseTemplateScaled(tpl, gofpdf.PointType{X: x, Y: y}, gofpdf.SizeType{Wd: w, Ht: h})
	if err := pdf.Error(); err != nil {
		return fmt.Errorf("gofpdf place svg template: %w", err)
	}
	return nil
}

type renderer struct {
	tpl           *gofpdf.Tpl
	doc           *Document
	opts          Options
	limits        Limits
	checkCancel   func() error
	pageH         float64
	unitScale     float64
	useExpansions int
	imageSeq      int
	activeUseIDs  map[string]struct{}
}

func renderIntoTemplate(ctx context.Context, t *gofpdf.Tpl, doc *Document, tplW, tplH float64, opts Options) error {
	_, pageH := t.GetPageSize()
	ptUnit := t.PointToUnitConvert(1.0)
	unitScale := 1.0
	if ptUnit > 0 {
		unitScale = 1.0 / ptUnit
	}
	var checkCancel func() error
	if ctx != nil {
		checkCancel = ctx.Err
	}
	r := &renderer{
		tpl:          t,
		doc:          doc,
		opts:         opts,
		limits:       opts.Limits.withDefaults(),
		checkCancel:  checkCancel,
		pageH:        pageH,
		unitScale:    unitScale,
		activeUseIDs: make(map[string]struct{}),
	}

	t.ClipRect(0, 0, tplW, tplH, false)
	defer t.ClipEnd()

	vbTransform := computeViewBoxTransform(doc.ViewBox, doc.AspectRatio, tplW, tplH)
	refW, refH := tplW, tplH
	if doc.ViewBox.Valid {
		refW, refH = doc.ViewBox.Width, doc.ViewBox.Height
	}
	defaultStyle := defaultRenderStyle()
	rootStyle := inheritStyle(&defaultStyle, doc.Root, math.Hypot(refW, refH)/math.Sqrt2)
	if rootStyle.displayNone {
		return nil
	}

	if !vbTransform.IsIdentity() {
		t.TransformBegin()
		t.Transform(vbTransform.ToPDFTransform(r.pageH, r.unitScale))
		defer t.TransformEnd()
	}

	return r.renderChildren(doc.Root.Children, &rootStyle, refW, refH, 1)
}

func (r *renderer) renderChildren(children []*Node, style *renderStyle, refW, refH float64, depth int) error {
	for _, child := range children {
		if err := r.renderNode(child, style, refW, refH, depth); err != nil {
			return err
		}
	}
	return nil
}

func (r *renderer) ctxErr() error {
	if r.checkCancel == nil {
		return nil
	}
	if err := r.checkCancel(); err != nil {
		return fmt.Errorf("svg render canceled: %w", err)
	}
	return nil
}

func (r *renderer) renderNode(node *Node, parentStyle *renderStyle, refW, refH float64, depth int) error {
	if node == nil || isNonRenderedSVGTag(node.Tag) {
		return nil
	}
	if err := r.ctxErr(); err != nil {
		return err
	}
	if depth > r.limits.MaxDepth {
		return fmt.Errorf("svg render depth limit exceeded: limit=%d", r.limits.MaxDepth)
	}

	refDiag := math.Hypot(refW, refH) / math.Sqrt2
	style := inheritStyle(parentStyle, node, refDiag)
	if style.displayNone {
		return nil
	}

	if r.pushNodeTransform(node) {
		defer r.tpl.TransformEnd()
	}

	if clipID, ok := parseURLRef(node.prop("clip-path")); ok {
		if cp, exists := r.doc.ClipPaths[clipID]; exists {
			r.tpl.TransformBegin()
			defer r.tpl.TransformEnd()
			r.applyClipPath(cp, refW, refH)
		}
	}

	if maskID, ok := parseURLRef(node.prop("mask")); ok {
		if mask, exists := r.doc.Masks[maskID]; exists {
			r.tpl.TransformBegin()
			defer r.tpl.TransformEnd()
			r.applyMask(mask, refW, refH)
		}
	}

	return r.dispatchNode(node, &style, refW, refH, depth)
}

func (r *renderer) pushNodeTransform(node *Node) bool {
	rawT := node.Attrs["transform"]
	if rawT == "" {
		return false
	}
	m, ok := ParseTransform(rawT)
	if !ok || m.IsIdentity() {
		return false
	}
	r.tpl.TransformBegin()
	r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
	return true
}

func (r *renderer) dispatchNode(node *Node, style *renderStyle, refW, refH float64, depth int) error {
	switch node.Tag {
	case "g", "a":
		return r.renderChildren(node.Children, style, refW, refH, depth+1)
	case "svg":
		return r.renderNestedSVG(node, style, refW, refH, depth+1)
	case "use":
		return r.renderUse(node, style, refW, refH, depth+1)
	case "image":
		return r.renderImage(node, style, refW, refH)
	case "text":
		if !style.hidden {
			return r.renderText(node, style, refW, refH)
		}
		return nil
	case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		return r.renderShape(node, style, refW, refH, depth)
	default:
		r.warnf("unsupported SVG element <%s> ignored", node.Tag)
		return nil
	}
}

func isNonRenderedSVGTag(tag string) bool {
	switch tag {
	case "defs", "lineargradient", "radialgradient", "stop", "clippath",
		"pattern", "marker", "mask",
		"title", "desc", "metadata", "style", "symbol":
		return true
	default:
		return false
	}
}

func (r *renderer) renderNestedSVG(node *Node, style *renderStyle, refW, refH float64, depth int) error {
	x, _ := parseUserCoord(node.Attrs["x"], refW)
	y, _ := parseUserCoord(node.Attrs["y"], refH)
	w, hasW := parseUserCoord(node.Attrs["width"], refW)
	h, hasH := parseUserCoord(node.Attrs["height"], refH)
	if !hasW || w <= 0 {
		w = refW
	}
	if !hasH || h <= 0 {
		h = refH
	}
	vb := parseViewBox(node.Attrs["viewbox"])
	par := parsePreserveAspectRatio(node.Attrs["preserveaspectratio"])

	r.tpl.ClipRect(x, y, w, h, false)
	defer r.tpl.ClipEnd()

	m := translateMatrix(x, y)
	childRefW, childRefH := w, h
	if vb.Valid {
		m = m.Mul(computeViewBoxTransform(vb, par, w, h))
		childRefW, childRefH = vb.Width, vb.Height
	}
	if !m.IsIdentity() {
		r.tpl.TransformBegin()
		r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
		defer r.tpl.TransformEnd()
	}
	return r.renderChildren(node.Children, style, childRefW, childRefH, depth)
}

func (r *renderer) renderUse(node *Node, style *renderStyle, refW, refH float64, depth int) error {
	id := fragmentID(node.href())
	if id == "" {
		return nil
	}
	target, ok := r.doc.DefsByID[id]
	if !ok {
		return nil
	}
	if _, active := r.activeUseIDs[id]; active {
		return fmt.Errorf("svg <use> cycle detected for #%s", id)
	}
	if len(r.activeUseIDs) >= r.limits.MaxUseDepth {
		return fmt.Errorf("svg <use> nesting limit exceeded: limit=%d", r.limits.MaxUseDepth)
	}
	r.useExpansions++
	if r.useExpansions > r.limits.MaxUseExpansions {
		return fmt.Errorf("svg <use> expansion limit exceeded: limit=%d", r.limits.MaxUseExpansions)
	}

	r.activeUseIDs[id] = struct{}{}
	defer delete(r.activeUseIDs, id)

	x, _ := parseUserCoord(node.Attrs["x"], refW)
	y, _ := parseUserCoord(node.Attrs["y"], refH)
	if x != 0 || y != 0 {
		r.tpl.TransformBegin()
		r.tpl.Transform(translateMatrix(x, y).ToPDFTransform(r.pageH, r.unitScale))
		defer r.tpl.TransformEnd()
	}
	if target.Tag == "symbol" {
		return r.renderSymbolUse(node, target, style, refW, refH, depth)
	}
	return r.renderNode(target, style, refW, refH, depth)
}

func (r *renderer) renderSymbolUse(useNode, sym *Node, style *renderStyle, refW, refH float64, depth int) error {
	w, hasW := parseUserCoord(useNode.Attrs["width"], refW)
	h, hasH := parseUserCoord(useNode.Attrs["height"], refH)
	vb := parseViewBox(sym.Attrs["viewbox"])
	par := parsePreserveAspectRatio(sym.Attrs["preserveaspectratio"])
	if !hasW || w <= 0 {
		w = fallbackSymbolDim(vb.Valid, vb.Width, refW)
	}
	if !hasH || h <= 0 {
		h = fallbackSymbolDim(vb.Valid, vb.Height, refH)
	}
	r.tpl.ClipRect(0, 0, w, h, false)
	defer r.tpl.ClipEnd()

	childRefW, childRefH := w, h
	if vb.Valid {
		m := computeViewBoxTransform(vb, par, w, h)
		if !m.IsIdentity() {
			r.tpl.TransformBegin()
			r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
			defer r.tpl.TransformEnd()
		}
		childRefW, childRefH = vb.Width, vb.Height
	}
	return r.renderChildren(sym.Children, style, childRefW, childRefH, depth)
}

func fallbackSymbolDim(hasVB bool, vbDim, refDim float64) float64 {
	if hasVB && vbDim > 0 {
		return vbDim
	}
	return refDim
}

func (r *renderer) applyClipPath(cp *ClipPath, refW, refH float64) {
	emitted := false
	evenOdd := false
	for _, child := range cp.Children {
		segs, ok, err := buildShapeSegments(child, r.limits.MaxPathCommands, refW, refH)
		if err != nil || !ok || len(segs) == 0 {
			continue
		}
		if rawT := child.Attrs["transform"]; rawT != "" {
			if m, hasT := ParseTransform(rawT); hasT && !m.IsIdentity() {
				segs = transformSegments(segs, m)
			}
		}
		if strings.EqualFold(child.prop("clip-rule"), "evenodd") {
			evenOdd = true
		}
		emitPathSegments(r.tpl, segs)
		emitted = true
	}
	if !emitted {
		return
	}
	if evenOdd {
		r.tpl.RawWriteStr("W* n")
	} else {
		r.tpl.RawWriteStr("W n")
	}
}

func (r *renderer) renderShape(node *Node, style *renderStyle, refW, refH float64, depth int) error {
	if style.hidden {
		return nil
	}
	segs, ok, err := buildShapeSegments(node, r.limits.MaxPathCommands, refW, refH)
	if err != nil {
		return err
	}
	if !ok || len(segs) == 0 {
		return nil
	}

	if err := r.paintShape(segs, style, depth); err != nil {
		return err
	}
	return r.renderShapeMarkers(node.Tag, segs, style, depth)
}

const alphaMatchEpsilon = 0.001

func (r *renderer) paintShape(segs []pathSegment, style *renderStyle, depth int) error {
	fillCol, fillAlpha, hasSolidFill := resolveEffectivePaint(style.fill, style.color, style.opacity, style.fillOpacity)
	strokeCol, strokeAlpha, hasStroke := resolveEffectivePaint(style.stroke, style.color, style.opacity, style.strokeOpacity)
	if style.strokeWidth <= 0 {
		hasStroke = false
	}

	if style.fill.Kind == PaintURL {
		if err := r.fillWithURL(segs, style.fill.RefID, style, depth); err != nil {
			return err
		}
		if hasStroke {
			r.strokeOnly(segs, strokeCol, strokeAlpha, style)
		}
		return nil
	}
	if hasSolidFill && hasStroke && math.Abs(fillAlpha-strokeAlpha) < alphaMatchEpsilon {
		r.fillAndStroke(segs, fillCol, strokeCol, fillAlpha, style)
		return nil
	}
	if hasSolidFill {
		r.fillOnly(segs, fillCol, fillAlpha, style.fillRule)
	}
	if hasStroke {
		r.strokeOnly(segs, strokeCol, strokeAlpha, style)
	}
	return nil
}

func (r *renderer) fillWithURL(segs []pathSegment, refID string, style *renderStyle, depth int) error {
	if _, ok := r.doc.Gradients[refID]; ok {
		r.fillWithGradient(segs, refID, style)
		return nil
	}
	if _, ok := r.doc.Patterns[refID]; ok {
		return r.fillWithPattern(segs, refID, style, depth)
	}
	return nil
}

func resolveEffectivePaint(p Paint, currentColor Color, opacity, paintOpacity float64) (Color, float64, bool) {
	col, ok := resolvePaintColor(p, currentColor)
	if !ok {
		return Color{}, 0, false
	}
	alpha := clampUnit(opacity * paintOpacity * col.A)
	if alpha <= 0 {
		return Color{}, 0, false
	}
	return col, alpha, true
}

func (r *renderer) fillAndStroke(segs []pathSegment, fillCol, strokeCol Color, alpha float64, style *renderStyle) {
	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()
	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	r.tpl.SetFillColor(int(fillCol.R), int(fillCol.G), int(fillCol.B))
	r.applyStrokeParams(strokeCol, style)
	emitPathSegments(r.tpl, segs)
	if style.fillRule == fillRuleEvenOdd {
		r.tpl.DrawPath("B*")
	} else {
		r.tpl.DrawPath("B")
	}
}

func (r *renderer) fillOnly(segs []pathSegment, fillCol Color, alpha float64, fillRule string) {
	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()
	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	r.tpl.SetFillColor(int(fillCol.R), int(fillCol.G), int(fillCol.B))
	emitPathSegments(r.tpl, segs)
	if fillRule == fillRuleEvenOdd {
		r.tpl.DrawPath("f*")
	} else {
		r.tpl.DrawPath("f")
	}
}

func (r *renderer) strokeOnly(segs []pathSegment, strokeCol Color, alpha float64, style *renderStyle) {
	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()
	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	r.applyStrokeParams(strokeCol, style)
	emitPathSegments(r.tpl, segs)
	r.tpl.DrawPath("S")
}

func (r *renderer) applyStrokeParams(strokeCol Color, style *renderStyle) {
	r.tpl.SetDrawColor(int(strokeCol.R), int(strokeCol.G), int(strokeCol.B))
	r.tpl.SetLineWidth(style.strokeWidth)
	r.tpl.SetLineCapStyle(style.lineCap)
	r.tpl.SetLineJoinStyle(style.lineJoin)
	if len(style.dashArray) > 0 {
		r.tpl.SetDashPattern(style.dashArray, style.dashOffset)
	} else {
		r.tpl.SetDashPattern([]float64{}, 0)
	}
}
