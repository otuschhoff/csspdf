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
	if merged.Units == "" {
		merged.Units = unitsObjectBoundingBox
	}
	if merged.ContentUnits == "" {
		merged.ContentUnits = unitsUserSpaceOnUse
	}
	return &merged, true
}

func mergePatternParent(dst, src *Pattern) {
	if dst.Units == "" && src.Units != "" {
		dst.Units = src.Units
	}
	if dst.ContentUnits == "" && src.ContentUnits != "" {
		dst.ContentUnits = src.ContentUnits
	}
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

func (r *renderer) fillWithPattern(segs []pathSegment, patID string, style *renderStyle, depth int) error {
	pat, ok := r.doc.resolvePattern(patID)
	if !ok || len(pat.Children) == 0 {
		return nil
	}
	if _, active := r.activeUseIDs["pattern:"+patID]; active {
		return fmt.Errorf("svg <pattern> cycle detected for #%s", patID)
	}
	alpha := clampUnit(style.opacity * style.fillOpacity)
	if alpha <= 0 {
		return nil
	}
	bounds := segmentsBounds(segs)
	tileX, tileY, tileW, tileH := resolvePatternTile(pat, bounds)
	tileBounds, validBounds := resolvePatternSpaceBounds(pat, bounds)
	if !validBounds || tileW <= 0 || tileH <= 0 {
		return nil
	}

	r.activeUseIDs["pattern:"+patID] = struct{}{}
	defer delete(r.activeUseIDs, "pattern:"+patID)

	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()

	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	emitClipPath(r.tpl, segs, style.fillRule == fillRuleEvenOdd)

	if pat.HasTransform && !pat.Transform.IsIdentity() {
		r.tpl.Transform(pat.Transform.ToPDFTransform(r.pageH, r.unitScale))
	}
	return r.renderPatternTiles(pat, tileBounds, bounds, tileX, tileY, tileW, tileH, style, depth)
}

func resolvePatternSpaceBounds(pat *Pattern, bounds Rect) (Rect, bool) {
	if !bounds.Valid || bounds.width() <= 0 || bounds.height() <= 0 {
		return Rect{}, false
	}
	if !pat.HasTransform || pat.Transform.IsIdentity() {
		return bounds, true
	}
	inv, invertible := pat.Transform.Inverse()
	if !invertible {
		return Rect{}, false
	}
	var out Rect
	for _, corner := range [4][2]float64{
		{bounds.MinX, bounds.MinY},
		{bounds.MaxX, bounds.MinY},
		{bounds.MaxX, bounds.MaxY},
		{bounds.MinX, bounds.MaxY},
	} {
		tx, ty := inv.Apply(corner[0], corner[1])
		if !isFiniteFloat(tx) || !isFiniteFloat(ty) {
			return Rect{}, false
		}
		out.includePoint(tx, ty)
	}
	return out, out.Valid && out.width() > 0 && out.height() > 0
}

func resolvePatternTile(pat *Pattern, bounds Rect) (float64, float64, float64, float64) {
	if strings.EqualFold(pat.Units, unitsUserSpaceOnUse) {
		return pat.X, pat.Y, pat.Width, pat.Height
	}
	return bounds.MinX + pat.X*bounds.width(),
		bounds.MinY + pat.Y*bounds.height(),
		pat.Width * bounds.width(),
		pat.Height * bounds.height()
}

func computePatternTileRange(minCoord, maxCoord, tileOrigin, tileSize float64, maxTiles int) (int, int, bool) {
	if tileSize <= 0 {
		return 0, 0, false
	}
	startF := math.Floor((minCoord - tileOrigin) / tileSize)
	endF := math.Ceil((maxCoord - tileOrigin) / tileSize)
	if math.IsNaN(startF) || math.IsInf(startF, 0) || math.IsNaN(endF) || math.IsInf(endF, 0) || startF >= endF {
		return 0, 0, false
	}
	const maxSafeInt = float64(1 << 50)
	if math.Abs(startF) > maxSafeInt || math.Abs(endF) > maxSafeInt {
		return 0, 0, false
	}
	start, end := int(startF), int(endF)
	if maxTiles > 0 && end-start > maxTiles {
		end = start + maxTiles
	}
	return start, end, true
}

func (r *renderer) renderPatternTiles(pat *Pattern, tileBounds, objBounds Rect, tileX, tileY, tileW, tileH float64, style *renderStyle, depth int) error {
	startCol, endCol, okCol := computePatternTileRange(tileBounds.MinX, tileBounds.MaxX, tileX, tileW, r.limits.MaxPatternTiles)
	startRow, endRow, okRow := computePatternTileRange(tileBounds.MinY, tileBounds.MaxY, tileY, tileH, r.limits.MaxPatternTiles)
	if !okCol || !okRow {
		return nil
	}

	tileStyle := defaultRenderStyle()
	tileStyle.color = style.color
	refW, refH := tileW, tileH
	var contentTransform Matrix
	switch {
	case pat.ViewBox.Valid:
		contentTransform = computeViewBoxTransform(pat.ViewBox, pat.AspectRatio, tileW, tileH)
		refW, refH = pat.ViewBox.Width, pat.ViewBox.Height
	case strings.EqualFold(pat.ContentUnits, unitsObjectBoundingBox):
		contentTransform = scaleMatrix(objBounds.width(), objBounds.height())
		refW, refH = 1, 1
	default:
		contentTransform = IdentityMatrix()
	}

	tiles := 0
	for row := startRow; row < endRow; row++ {
		if err := r.ctxErr(); err != nil {
			return err
		}
		for col := startCol; col < endCol; col++ {
			tiles++
			if tiles > r.limits.MaxPatternTiles {
				r.warnf("svg <pattern> #%s tile count capped at %d", pat.ID, r.limits.MaxPatternTiles)
				return nil
			}
			ox := tileX + float64(col)*tileW
			oy := tileY + float64(row)*tileH
			if err := r.renderSingleTile(pat.Children, ox, oy, tileW, tileH, contentTransform, &tileStyle, refW, refH, depth); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *renderer) renderSingleTile(children []*Node, ox, oy, tileW, tileH float64, contentTransform Matrix, tileStyle *renderStyle, refW, refH float64, depth int) error {
	r.tpl.ClipRect(ox, oy, tileW, tileH, false)
	defer r.tpl.ClipEnd()

	m := translateMatrix(ox, oy).Mul(contentTransform)
	if !m.isFinite() {
		return nil
	}
	if !m.IsIdentity() {
		r.tpl.TransformBegin()
		r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
		defer r.tpl.TransformEnd()
	}
	return r.renderChildren(children, tileStyle, refW, refH, depth+1)
}
