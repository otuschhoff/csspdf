package svgpdf

import (
	"fmt"
	"math"
	"strings"
)

func parsePatternNode(node *Node) *Pattern {
	p := &Pattern{
		ID:           node.ID,
		Href:         fragmentID(node.href()),
		Units:        strings.TrimSpace(node.Attrs["patternunits"]),
		ContentUnits: strings.TrimSpace(node.Attrs["patterncontentunits"]),
		ViewBox:      parseViewBox(node.Attrs["viewbox"]),
		AspectRatio:  parsePreserveAspectRatio(node.Attrs["preserveaspectratio"]),
		Children:     node.Children,
	}
	if p.Units == "" {
		p.Units = "objectBoundingBox"
	}
	if p.ContentUnits == "" {
		p.ContentUnits = "userSpaceOnUse"
	}
	if rawT := node.Attrs["patterntransform"]; rawT != "" {
		if m, ok := ParseTransform(rawT); ok {
			p.Transform = m
			p.HasTransform = true
		}
	}
	p.X, p.HasX = parseGradientCoord(node.Attrs["x"])
	p.Y, p.HasY = parseGradientCoord(node.Attrs["y"])
	p.Width, p.HasWidth = parseGradientCoord(node.Attrs["width"])
	p.Height, p.HasHeight = parseGradientCoord(node.Attrs["height"])
	return p
}

func (doc *Document) resolvePattern(id string) (*Pattern, bool) {
	if doc == nil {
		return nil, false
	}
	visited := make(map[string]struct{})
	var chain []*Pattern
	for cur := id; cur != ""; {
		if _, seen := visited[cur]; seen {
			break
		}
		visited[cur] = struct{}{}
		p, ok := doc.Patterns[cur]
		if !ok {
			break
		}
		chain = append(chain, p)
		cur = p.Href
	}
	if len(chain) == 0 {
		return nil, false
	}
	merged := *chain[0]
	for i := 1; i < len(chain); i++ {
		mergePatternParent(&merged, chain[i])
	}
	return &merged, true
}

func mergePatternParent(dst, src *Pattern) {
	if len(dst.Children) == 0 && len(src.Children) > 0 {
		dst.Children = src.Children
	}
	if !dst.ViewBox.Valid && src.ViewBox.Valid {
		dst.ViewBox = src.ViewBox
		dst.AspectRatio = src.AspectRatio
	}
	if !dst.HasTransform && src.HasTransform {
		dst.Transform = src.Transform
		dst.HasTransform = true
	}
	mergeOptionalFloat(&dst.X, &dst.HasX, src.X, src.HasX)
	mergeOptionalFloat(&dst.Y, &dst.HasY, src.Y, src.HasY)
	mergeOptionalFloat(&dst.Width, &dst.HasWidth, src.Width, src.HasWidth)
	mergeOptionalFloat(&dst.Height, &dst.HasHeight, src.Height, src.HasHeight)
}

func (r *renderer) fillWithPattern(segs []pathSegment, patID string, style renderStyle, depth int) error {
	pat, ok := r.doc.resolvePattern(patID)
	if !ok || len(pat.Children) == 0 {
		return nil
	}
	if _, active := r.activeUseIDs["pattern:"+patID]; active {
		return fmt.Errorf("svg <pattern> cycle detected for #%s", patID)
	}
	bounds := segmentsBounds(segs)
	tileX, tileY, tileW, tileH := resolvePatternTile(pat, bounds)
	if !bounds.Valid || bounds.width() <= 0 || bounds.height() <= 0 || tileW <= 0 || tileH <= 0 {
		return nil
	}

	r.activeUseIDs["pattern:"+patID] = struct{}{}
	defer delete(r.activeUseIDs, "pattern:"+patID)

	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()

	if alpha := clampUnit(style.opacity * style.fillOpacity); alpha < 0.999 {
		r.tpl.SetAlpha(alpha, "Normal")
	}
	emitClipPathOp(r.tpl, segs, style.fillRule == "evenodd")

	if pat.HasTransform && !pat.Transform.IsIdentity() {
		r.tpl.Transform(pat.Transform.ToPDFTransform(r.pageH, r.unitScale))
	}
	return r.renderPatternTiles(pat, bounds, tileX, tileY, tileW, tileH, style, depth)
}

func emitClipPathOp(t interface {
	MoveTo(x, y float64)
	LineTo(x, y float64)
	CurveBezierCubicTo(cx0, cy0, cx1, cy1, x, y float64)
	ClosePath()
	RawWriteStr(str string)
}, segs []pathSegment, evenOdd bool,
) {
	for _, s := range segs {
		switch s.kind {
		case segMove:
			t.MoveTo(s.x, s.y)
		case segLine:
			t.LineTo(s.x, s.y)
		case segCubic:
			t.CurveBezierCubicTo(s.x0, s.y0, s.x1, s.y1, s.x, s.y)
		case segClose:
			t.ClosePath()
		}
	}
	if evenOdd {
		t.RawWriteStr("W* n")
		return
	}
	t.RawWriteStr("W n")
}

func resolvePatternTile(pat *Pattern, bounds Rect) (float64, float64, float64, float64) {
	if strings.EqualFold(pat.Units, "userSpaceOnUse") {
		return pat.X, pat.Y, pat.Width, pat.Height
	}
	return bounds.MinX + pat.X*bounds.width(),
		bounds.MinY + pat.Y*bounds.height(),
		pat.Width * bounds.width(),
		pat.Height * bounds.height()
}

func (r *renderer) renderPatternTiles(pat *Pattern, bounds Rect, tileX, tileY, tileW, tileH float64, style renderStyle, depth int) error {
	startCol := int(math.Floor((bounds.MinX - tileX) / tileW))
	endCol := int(math.Ceil((bounds.MaxX - tileX) / tileW))
	startRow := int(math.Floor((bounds.MinY - tileY) / tileH))
	endRow := int(math.Ceil((bounds.MaxY - tileY) / tileH))

	tileStyle := defaultRenderStyle()
	tileStyle.color = style.color
	refW, refH := tileW, tileH
	var contentTransform Matrix
	switch {
	case pat.ViewBox.Valid:
		contentTransform = computeViewBoxTransform(pat.ViewBox, pat.AspectRatio, tileW, tileH)
		refW, refH = pat.ViewBox.Width, pat.ViewBox.Height
	case strings.EqualFold(pat.ContentUnits, "objectBoundingBox"):
		contentTransform = scaleMatrix(bounds.width(), bounds.height())
		refW, refH = 1, 1
	default:
		contentTransform = IdentityMatrix()
	}

	tiles := 0
	for row := startRow; row < endRow; row++ {
		for col := startCol; col < endCol; col++ {
			tiles++
			if tiles > r.limits.MaxPatternTiles {
				r.warnf("svg <pattern> #%s tile count capped at %d", pat.ID, r.limits.MaxPatternTiles)
				return nil
			}
			ox := tileX + float64(col)*tileW
			oy := tileY + float64(row)*tileH
			if err := r.renderSingleTile(pat.Children, ox, oy, tileW, tileH, contentTransform, tileStyle, refW, refH, depth); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *renderer) renderSingleTile(children []*Node, ox, oy, tileW, tileH float64, contentTransform Matrix, tileStyle renderStyle, refW, refH float64, depth int) error {
	r.tpl.ClipRect(ox, oy, tileW, tileH, false)
	defer r.tpl.ClipEnd()

	m := translateMatrix(ox, oy).Mul(contentTransform)
	if !m.IsIdentity() {
		r.tpl.TransformBegin()
		r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
		defer r.tpl.TransformEnd()
	}
	return r.renderChildren(children, tileStyle, refW, refH, depth+1)
}
