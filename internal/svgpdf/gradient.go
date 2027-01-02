package svgpdf

import (
	"math"
	"slices"
	"strings"

	"github.com/otuschhoff/gofpdf"
)

// resolveGradient resolves href inheritance for a gradient definition, with
// cycle protection.
func (doc *Document) resolveGradient(id string) (*Gradient, bool) {
	if doc == nil {
		return nil, false
	}
	visited := make(map[string]struct{})
	var chain []*Gradient
	curID := id
	for curID != "" {
		if _, seen := visited[curID]; seen {
			break
		}
		visited[curID] = struct{}{}
		g, ok := doc.Gradients[curID]
		if !ok {
			break
		}
		chain = append(chain, g)
		curID = g.Href
	}
	if len(chain) == 0 {
		return nil, false
	}
	merged := mergeGradientChain(chain)
	return merged, true
}

func mergeGradientChain(chain []*Gradient) *Gradient {
	base := *chain[0]
	for i := 1; i < len(chain); i++ {
		parent := chain[i]
		if base.Units == "" && parent.Units != "" {
			base.Units = parent.Units
		}
		if len(base.Stops) == 0 && len(parent.Stops) > 0 {
			base.Stops = parent.Stops
		}
		if !base.HasTransform && parent.HasTransform {
			base.Transform = parent.Transform
			base.HasTransform = true
		}
		mergeGradientCoords(&base, parent)
	}
	if base.Units == "" {
		base.Units = unitsObjectBoundingBox
	}
	return &base
}

func mergeGradientCoords(dst, src *Gradient) {
	mergeOptionalFloat(&dst.X1, &dst.HasX1, src.X1, src.HasX1)
	mergeOptionalFloat(&dst.Y1, &dst.HasY1, src.Y1, src.HasY1)
	mergeOptionalFloat(&dst.X2, &dst.HasX2, src.X2, src.HasX2)
	mergeOptionalFloat(&dst.Y2, &dst.HasY2, src.Y2, src.HasY2)
	mergeOptionalFloat(&dst.CX, &dst.HasCX, src.CX, src.HasCX)
	mergeOptionalFloat(&dst.CY, &dst.HasCY, src.CY, src.HasCY)
	mergeOptionalFloat(&dst.R, &dst.HasR, src.R, src.HasR)
	mergeOptionalFloat(&dst.FX, &dst.HasFX, src.FX, src.HasFX)
	mergeOptionalFloat(&dst.FY, &dst.HasFY, src.FY, src.HasFY)
}

func mergeOptionalFloat(dst *float64, dstHas *bool, src float64, srcHas bool) {
	if !*dstHas && srcHas {
		*dst = src
		*dstHas = true
	}
}

func resolveStopColor(s GradientStop, currentColor Color) Color {
	if s.CurrentColor {
		return currentColor
	}
	return s.Color
}

func buildColorStops(stops []GradientStop, currentColor Color) []gofpdf.ColorStop {
	if len(stops) == 0 {
		return nil
	}
	// Per SVG 1.1 §13.2.4, gradient stops are not reordered; instead each stop's
	// offset is clamped upward to be >= all preceding stop offsets, preserving
	// hard-edge color transitions.
	clamped := slices.Clone(stops)
	maxOffset := 0.0
	for i := range clamped {
		off := clamped[i].Offset
		if math.IsNaN(off) || off < 0 {
			off = 0
		} else if off > 1 {
			off = 1
		}
		if off < maxOffset {
			clamped[i].Offset = maxOffset
		} else {
			clamped[i].Offset = off
			maxOffset = off
		}
	}
	out := make([]gofpdf.ColorStop, 0, len(clamped)+2)
	if clamped[0].Offset > 0 {
		first := resolveStopColor(clamped[0], currentColor)
		out = append(out, gofpdf.ColorStop{Position: 0, R: int(first.R), G: int(first.G), B: int(first.B)})
	}
	for _, s := range clamped {
		col := resolveStopColor(s, currentColor)
		out = append(out, gofpdf.ColorStop{Position: s.Offset, R: int(col.R), G: int(col.G), B: int(col.B)})
	}
	if clamped[len(clamped)-1].Offset < 1 {
		last := resolveStopColor(clamped[len(clamped)-1], currentColor)
		out = append(out, gofpdf.ColorStop{Position: 1, R: int(last.R), G: int(last.G), B: int(last.B)})
	}
	if len(out) == 1 {
		out = append(out, gofpdf.ColorStop{Position: 1, R: out[0].R, G: out[0].G, B: out[0].B})
	}
	return out
}

func effectiveGradientAlpha(stops []GradientStop, currentColor Color, baseAlpha float64) float64 {
	if len(stops) == 0 || baseAlpha <= 0 {
		return 0
	}
	firstCol := resolveStopColor(stops[0], currentColor)
	firstAlpha := clampUnit(stops[0].Opacity * firstCol.A)
	maxAlpha := firstAlpha
	uniform := true
	for _, s := range stops[1:] {
		col := resolveStopColor(s, currentColor)
		sa := clampUnit(s.Opacity * col.A)
		if sa > maxAlpha {
			maxAlpha = sa
		}
		if math.Abs(sa-firstAlpha) >= alphaMatchEpsilon {
			uniform = false
		}
	}
	if maxAlpha <= 0 {
		return 0
	}
	if uniform {
		return clampUnit(baseAlpha * firstAlpha)
	}
	return baseAlpha
}

func (r *renderer) fillWithGradient(segs []pathSegment, gradID string, style *renderStyle) {
	grad, ok := r.doc.resolveGradient(gradID)
	if !ok || len(grad.Stops) == 0 {
		return
	}
	bounds := segmentsBounds(segs)
	if !bounds.Valid || bounds.width() <= 0 || bounds.height() <= 0 {
		return
	}
	alpha := effectiveGradientAlpha(grad.Stops, style.color, clampUnit(style.opacity*style.fillOpacity))
	if alpha <= 0 {
		return
	}
	stops := buildColorStops(grad.Stops, style.color)
	if len(stops) < 2 {
		return
	}

	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()

	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	emitClipPath(r.tpl, segs, style.fillRule == fillRuleEvenOdd)

	if grad.Kind == GradientLinear {
		r.emitLinearGradient(grad, bounds, stops)
		return
	}
	r.emitRadialGradient(grad, bounds, stops)
}

func (r *renderer) emitLinearGradient(grad *Gradient, bounds Rect, stops []gofpdf.ColorStop) {
	x1, y1, x2, y2 := 0.0, 0.0, 1.0, 0.0
	if grad.HasX1 {
		x1 = grad.X1
	}
	if grad.HasY1 {
		y1 = grad.Y1
	}
	if grad.HasX2 {
		x2 = grad.X2
	}
	if grad.HasY2 {
		y2 = grad.Y2
	}
	if strings.EqualFold(grad.Units, unitsUserSpaceOnUse) {
		if grad.HasTransform {
			x1, y1 = grad.Transform.Apply(x1, y1)
			x2, y2 = grad.Transform.Apply(x2, y2)
		}
		x1 = (x1 - bounds.MinX) / bounds.width()
		y1 = (y1 - bounds.MinY) / bounds.height()
		x2 = (x2 - bounds.MinX) / bounds.width()
		y2 = (y2 - bounds.MinY) / bounds.height()
	} else if grad.HasTransform {
		x1, y1 = grad.Transform.Apply(x1, y1)
		x2, y2 = grad.Transform.Apply(x2, y2)
	}
	// gofpdf gradient normalized coordinates have (0,0) at lower-left and (1,1) at upper-right.
	if !allFiniteFloats(x1, y1, x2, y2) {
		return
	}
	if len(stops) == 2 {
		r.tpl.LinearGradient(
			bounds.MinX, bounds.MinY, bounds.width(), bounds.height(),
			stops[0].R, stops[0].G, stops[0].B,
			stops[1].R, stops[1].G, stops[1].B,
			x1, 1.0-y1, x2, 1.0-y2,
		)
		return
	}
	r.tpl.LinearGradientMultiStop(
		bounds.MinX, bounds.MinY, bounds.width(), bounds.height(),
		stops,
		x1, 1.0-y1, x2, 1.0-y2,
	)
}

func (r *renderer) emitRadialGradient(grad *Gradient, bounds Rect, stops []gofpdf.ColorStop) {
	cx, cy, rad := 0.5, 0.5, 0.5
	if grad.HasCX {
		cx = grad.CX
	}
	if grad.HasCY {
		cy = grad.CY
	}
	if grad.HasR {
		rad = grad.R
	}
	if rad < 0 {
		return
	}
	if rad == 0 {
		// Per SVG 1.1 §13.2.3, r="0" fills the area with the final stop color.
		last := stops[len(stops)-1]
		r.tpl.SetFillColor(last.R, last.G, last.B)
		r.tpl.Rect(bounds.MinX, bounds.MinY, bounds.width(), bounds.height(), "F")
		return
	}
	fx, fy := cx, cy
	if grad.HasFX {
		fx = grad.FX
	}
	if grad.HasFY {
		fy = grad.FY
	}
	if grad.HasTransform {
		cx, cy = grad.Transform.Apply(cx, cy)
		fx, fy = grad.Transform.Apply(fx, fy)
		if scale := math.Hypot(grad.Transform.A, grad.Transform.B); scale > 0 {
			rad *= scale
		}
	}
	if strings.EqualFold(grad.Units, unitsUserSpaceOnUse) {
		maxDim := math.Max(bounds.width(), bounds.height())
		cx = (cx - bounds.MinX) / bounds.width()
		cy = (cy - bounds.MinY) / bounds.height()
		fx = (fx - bounds.MinX) / bounds.width()
		fy = (fy - bounds.MinY) / bounds.height()
		if maxDim > 0 {
			rad /= maxDim
		}
	}
	if !allFiniteFloats(cx, cy, fx, fy, rad) || rad <= 0 {
		return
	}
	if len(stops) == 2 {
		r.tpl.RadialGradient(
			bounds.MinX, bounds.MinY, bounds.width(), bounds.height(),
			stops[0].R, stops[0].G, stops[0].B,
			stops[1].R, stops[1].G, stops[1].B,
			fx, 1.0-fy, cx, 1.0-cy, rad,
		)
		return
	}
	r.tpl.RadialGradientMultiStop(
		bounds.MinX, bounds.MinY, bounds.width(), bounds.height(),
		stops,
		fx, 1.0-fy, cx, 1.0-cy, rad,
	)
}

func allFiniteFloats(values ...float64) bool {
	for _, v := range values {
		if !isFiniteFloat(v) {
			return false
		}
	}
	return true
}
