package svgpdf

import "strings"

func parseMaskNode(node *Node) *Mask {
	m := &Mask{
		ID:       node.ID,
		Units:    strings.TrimSpace(node.Attrs["maskunits"]),
		Children: node.Children,
	}
	if m.Units == "" {
		m.Units = unitsObjectBoundingBox
	}
	x, hasX := parseGradientCoord(node.Attrs["x"])
	y, hasY := parseGradientCoord(node.Attrs["y"])
	w, hasW := parseGradientCoord(node.Attrs["width"])
	h, hasH := parseGradientCoord(node.Attrs["height"])
	if hasW && hasH && w > 0 && h > 0 {
		m.X, m.Y, m.Width, m.Height = x, y, w, h
		m.HasRect = true
		if !hasX {
			m.X = 0
		}
		if !hasY {
			m.Y = 0
		}
	}
	return m
}

// applyMask approximates an SVG <mask> natively as a PDF vector clip path
// using the mask's visible (non-black) geometry shapes.
func (r *renderer) applyMask(mask *Mask, refW, refH float64) {
	if mask == nil {
		return
	}
	if mask.HasRect && strings.EqualFold(mask.Units, unitsUserSpaceOnUse) {
		r.tpl.Rect(mask.X, mask.Y, mask.Width, mask.Height, "")
		r.tpl.RawWriteStr("W n")
	}

	emitted := false
	for _, child := range mask.Children {
		if r.emitMaskChild(child, refW, refH) {
			emitted = true
		}
	}
	if emitted {
		r.tpl.RawWriteStr("W n")
	}
}

func (r *renderer) emitMaskChild(child *Node, refW, refH float64) bool {
	if !maskChildVisible(child) {
		return false
	}
	segs, ok, err := buildShapeSegments(child, r.limits.MaxPathCommands, refW, refH)
	if err != nil || !ok || len(segs) == 0 {
		return false
	}
	if rawT := child.Attrs["transform"]; rawT != "" {
		if m, hasT := ParseTransform(rawT); hasT && !m.IsIdentity() {
			segs = transformSegments(segs, m)
		}
	}
	emitPathSegments(r.tpl, segs)
	return true
}

func maskChildVisible(child *Node) bool {
	if child == nil || strings.EqualFold(child.prop("display"), "none") {
		return false
	}
	rawFill := child.prop("fill")
	if rawFill == "" {
		return true
	}
	p, ok := parsePaint(rawFill)
	if !ok || p.Kind == PaintNone {
		return false
	}
	if p.Kind == PaintColor {
		// In SVG luminance masks, pure black (#000) masks out completely.
		return p.Color.A > 0 && (p.Color.R > 0 || p.Color.G > 0 || p.Color.B > 0)
	}
	return true
}

func (r *renderer) applyClipPath(cp *ClipPath, target *Node, refW, refH float64) {
	childRefW, childRefH, bboxMatrix, ok := r.resolveClipCoordinateSpace(cp, target, refW, refH)
	if !ok {
		return
	}
	emitted := false
	evenOdd := false
	for _, child := range cp.Children {
		segs, childEvenOdd, hasSegs := r.buildClipChildSegments(child, childRefW, childRefH, bboxMatrix)
		if !hasSegs {
			continue
		}
		evenOdd = evenOdd || childEvenOdd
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

func (r *renderer) resolveClipCoordinateSpace(cp *ClipPath, target *Node, refW, refH float64) (float64, float64, Matrix, bool) {
	if !strings.EqualFold(cp.Units, unitsObjectBoundingBox) {
		return refW, refH, IdentityMatrix(), true
	}
	bounds := r.nodeLocalBounds(target, refW, refH)
	if !bounds.Valid || bounds.width() <= 0 || bounds.height() <= 0 {
		return 0, 0, Matrix{}, false
	}
	m := translateMatrix(bounds.MinX, bounds.MinY).Mul(scaleMatrix(bounds.width(), bounds.height()))
	if !m.isFinite() {
		return 0, 0, Matrix{}, false
	}
	return 1, 1, m, true
}

func (r *renderer) buildClipChildSegments(child *Node, refW, refH float64, bboxMatrix Matrix) ([]pathSegment, bool, bool) {
	if !clipChildVisible(child) {
		return nil, false, false
	}
	segs, ok, err := buildShapeSegments(child, r.limits.MaxPathCommands, refW, refH)
	if err != nil || !ok || len(segs) == 0 {
		return nil, false, false
	}
	if rawT := child.Attrs["transform"]; rawT != "" {
		if m, hasT := ParseTransform(rawT); hasT && !m.IsIdentity() {
			segs = transformSegments(segs, m)
		}
	}
	if !bboxMatrix.IsIdentity() {
		segs = transformSegments(segs, bboxMatrix)
	}
	return segs, strings.EqualFold(child.prop("clip-rule"), fillRuleEvenOdd), true
}

func clipChildVisible(child *Node) bool {
	if child == nil || strings.EqualFold(child.prop("display"), "none") {
		return false
	}
	vis := strings.ToLower(child.prop("visibility"))
	return vis != "hidden" && vis != "collapse"
}

func (r *renderer) nodeLocalBounds(node *Node, refW, refH float64) Rect {
	if node == nil {
		return Rect{}
	}
	if segs, ok, err := buildShapeSegments(node, r.limits.MaxPathCommands, refW, refH); err == nil && ok && len(segs) > 0 {
		return segmentsBounds(segs)
	}
	if node.Tag == "image" || node.Tag == "svg" {
		x, _ := parseUserCoord(node.Attrs["x"], refW)
		y, _ := parseUserCoord(node.Attrs["y"], refH)
		w, okW := parseUserCoord(node.Attrs["width"], refW)
		h, okH := parseUserCoord(node.Attrs["height"], refH)
		if okW && okH && w > 0 && h > 0 {
			return Rect{MinX: x, MinY: y, MaxX: x + w, MaxY: y + h, Valid: true}
		}
	}
	var union Rect
	for _, ch := range node.Children {
		cb := r.nodeLocalBounds(ch, refW, refH)
		if !cb.Valid {
			continue
		}
		if rawT := ch.Attrs["transform"]; rawT != "" {
			if m, hasT := ParseTransform(rawT); hasT && !m.IsIdentity() {
				x1, y1 := m.Apply(cb.MinX, cb.MinY)
				x2, y2 := m.Apply(cb.MaxX, cb.MinY)
				x3, y3 := m.Apply(cb.MaxX, cb.MaxY)
				x4, y4 := m.Apply(cb.MinX, cb.MaxY)
				cb = Rect{}
				cb.includePoint(x1, y1)
				cb.includePoint(x2, y2)
				cb.includePoint(x3, y3)
				cb.includePoint(x4, y4)
			}
		}
		union.includePoint(cb.MinX, cb.MinY)
		union.includePoint(cb.MaxX, cb.MaxY)
	}
	return union
}
