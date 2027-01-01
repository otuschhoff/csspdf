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
