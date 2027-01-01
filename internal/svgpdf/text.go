package svgpdf

import (
	"math"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

func (r *renderer) renderText(node *Node, style *renderStyle, refW, refH float64) error {
	x, _ := parseUserCoord(node.Attrs["x"], refW)
	y, _ := parseUserCoord(node.Attrs["y"], refH)
	dx, _ := parseUserCoord(node.Attrs["dx"], refW)
	dy, _ := parseUserCoord(node.Attrs["dy"], refH)
	curX, curY := x+dx, y+dy

	if text := strings.TrimSpace(node.Text); text != "" {
		curX = r.drawTextRun(text, curX, curY, style)
	}
	for _, child := range node.Children {
		refDiag := math.Hypot(refW, refH) / math.Sqrt2
		spanStyle := inheritStyle(style, child, refDiag)
		if spanStyle.displayNone || spanStyle.hidden {
			continue
		}
		if child.Tag == "textpath" {
			if err := r.renderTextPath(child, &spanStyle, refW, refH); err != nil {
				return err
			}
			continue
		}
		if child.Tag != "tspan" {
			continue
		}
		if tx, ok := parseUserCoord(child.Attrs["x"], refW); ok {
			curX = tx
		}
		if ty, ok := parseUserCoord(child.Attrs["y"], refH); ok {
			curY = ty
		}
		sdx, _ := parseUserCoord(child.Attrs["dx"], refW)
		sdy, _ := parseUserCoord(child.Attrs["dy"], refH)
		curX += sdx
		curY += sdy
		if text := strings.TrimSpace(child.Text); text != "" {
			curX = r.drawTextRun(text, curX, curY, &spanStyle)
		}
	}
	return nil
}

func (r *renderer) drawTextRun(text string, x, y float64, style *renderStyle) float64 {
	fillCol, ok := resolvePaintColor(style.fill, style.color)
	if !ok {
		return x
	}
	alpha := clampUnit(style.opacity * style.fillOpacity * fillCol.A)
	if alpha <= 0 {
		return x
	}

	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()
	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	r.selectFont(style)
	r.tpl.SetTextColor(int(fillCol.R), int(fillCol.G), int(fillCol.B))

	width := r.tpl.GetStringWidth(text)
	drawX := x
	switch style.textAnchor {
	case "middle":
		drawX = x - width/2
	case "end":
		drawX = x - width
	}
	r.tpl.Text(drawX, y, text)
	return drawX + width
}

func (r *renderer) selectFont(style *renderStyle) {
	sel := r.opts.DefaultFont
	if r.opts.ResolveFont != nil {
		if resolved, ok := r.opts.ResolveFont(style.fontFamily, style.fontWeight, style.fontStyle); ok {
			sel = resolved
		}
	}
	if sel.Family == "" {
		sel.Family = "Helvetica"
	}
	r.tpl.SetFont(sel.Family, sel.Style, style.fontSize)
}

func (r *renderer) warnf(format string, args ...any) {
	if r.opts.Warnf != nil {
		r.opts.Warnf(format, args...)
	}
}

func emitPathSegments(t *gofpdf.Tpl, segs []pathSegment) {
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
}

func emitClipPath(t *gofpdf.Tpl, segs []pathSegment, evenOdd bool) {
	emitPathSegments(t, segs)
	if evenOdd {
		t.RawWriteStr("W* n")
		return
	}
	t.RawWriteStr("W n")
}

func transformSegments(segs []pathSegment, m Matrix) []pathSegment {
	out := make([]pathSegment, len(segs))
	for i, s := range segs {
		s2 := s
		switch s.kind {
		case segMove, segLine:
			s2.x, s2.y = m.Apply(s.x, s.y)
		case segCubic:
			s2.x0, s2.y0 = m.Apply(s.x0, s.y0)
			s2.x1, s2.y1 = m.Apply(s.x1, s.y1)
			s2.x, s2.y = m.Apply(s.x, s.y)
		case segClose:
			// Close segment has no coordinates to transform.
		}
		out[i] = s2
	}
	return out
}
