package svgpdf

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

type pathSample struct {
	x, y float64
	dist float64
}

func (r *renderer) renderTextPath(node *Node, style *renderStyle, refW, refH float64) error {
	samples, ok := r.resolveTextPathSamples(node, refW, refH)
	if !ok {
		return nil
	}
	totalLen := samples[len(samples)-1].dist
	text := collectTextPathContent(node)
	if text == "" || totalLen <= 0 || !isFiniteFloat(totalLen) {
		return nil
	}

	fillCol, alpha, hasFill := resolveEffectivePaint(style.fill, style.color, style.opacity, style.fillOpacity)
	if !hasFill {
		return nil
	}

	r.selectFont(style)
	r.tpl.SetTextColor(int(fillCol.R), int(fillCol.G), int(fillCol.B))
	encoded := encodeSVGTextForFont(r.tpl, text)

	offset := resolveTextPathOffset(node.Attrs["startoffset"], totalLen, r.tpl.GetStringWidth(encoded), style.fontSize, style.textAnchor)
	return r.drawRunesAlongPath(encoded, samples, totalLen, offset, alpha)
}

func (r *renderer) resolveTextPathSamples(node *Node, refW, refH float64) ([]pathSample, bool) {
	refID := fragmentID(node.href())
	target, ok := r.doc.DefsByID[refID]
	if refID == "" || !ok {
		return nil, false
	}
	segs, ok, err := buildShapeSegments(target, r.limits.MaxPathCommands, refW, refH)
	if err != nil || !ok || len(segs) == 0 {
		return nil, false
	}
	if rawT := target.Attrs["transform"]; rawT != "" {
		if m, hasT := ParseTransform(rawT); hasT && !m.IsIdentity() {
			segs = transformSegments(segs, m)
		}
	}
	samples := flattenSegments(segs)
	return samples, len(samples) >= 2
}

func collectTextPathContent(node *Node) string {
	var buf strings.Builder
	appendTextPathSubtree(&buf, node)
	return collapseSVGWhitespace(buf.String(), true, true)
}

func appendTextPathSubtree(buf *strings.Builder, node *Node) {
	if len(node.Children) == 0 {
		buf.WriteString(node.Text)
		return
	}
	for _, c := range node.Children {
		switch c.Tag {
		case svgTagTextRun:
			buf.WriteString(c.Text)
		case svgTagTspan:
			appendTextPathSubtree(buf, c)
		}
	}
}

const textPathSegmentEpsilon = 1e-9

func resolveTextPathOffset(rawOffset string, totalLen, textWidth, fontSize float64, textAnchor string) float64 {
	offset := 0.0
	if rawOffset != "" {
		if v, ok := parseUserCoordWithFont(rawOffset, totalLen, fontSize); ok {
			offset = v
		}
	}
	switch textAnchor {
	case textAnchorMiddle:
		offset -= textWidth / 2
	case textAnchorEnd:
		offset -= textWidth
	}
	return offset
}

func (r *renderer) drawRunesAlongPath(text string, samples []pathSample, totalLen, offset, alpha float64) error {
	if alpha < opaqueAlphaThreshold {
		r.tpl.TransformBegin()
		r.tpl.SetAlpha(alpha, blendModeNormal)
		defer r.tpl.TransformEnd()
	}
	isUTF8 := r.tpl.CurrentFontIsUTF8()
	pos := offset
	for idx := 0; idx < len(text); {
		if err := r.ctxErr(); err != nil {
			return err
		}
		step := 1
		if isUTF8 {
			_, step = utf8.DecodeRuneInString(text[idx:])
		}
		glyph := text[idx : idx+step]
		idx += step
		w := r.tpl.GetStringWidth(glyph)
		mid := pos + w/2
		pos += w
		if mid < 0 || mid > totalLen {
			continue
		}
		px, py, angleDeg := samplePathAt(samples, mid)
		m := translateMatrix(px, py).Mul(rotateMatrix(angleDeg))
		if !m.isFinite() {
			continue
		}
		r.tpl.TransformBegin()
		r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
		r.tpl.Text(-w/2, 0, glyph)
		r.tpl.TransformEnd()
	}
	return nil
}

func flattenSegments(segs []pathSegment) []pathSample {
	samples := make([]pathSample, 0, len(segs)*4)
	var curX, curY, subX, subY, dist float64
	hasCur := false

	addPt := func(x, y float64) {
		if hasCur {
			dist += math.Hypot(x-curX, y-curY)
		}
		samples = append(samples, pathSample{x: x, y: y, dist: dist})
		curX, curY = x, y
		hasCur = true
	}

	for _, s := range segs {
		switch s.kind {
		case segMove:
			subX, subY = s.x, s.y
			curX, curY = s.x, s.y
			hasCur = true
			samples = append(samples, pathSample{x: s.x, y: s.y, dist: dist})
		case segLine:
			addPt(s.x, s.y)
		case segCubic:
			if hasCur {
				appendCubicSamples(curX, curY, s, addPt)
			}
		case segClose:
			if hasCur && (curX != subX || curY != subY) {
				addPt(subX, subY)
			}
		}
	}
	return samples
}

func appendCubicSamples(x0, y0 float64, s pathSegment, addPt func(x, y float64)) {
	const steps = 16
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		bx, by := evalCubicBezier(x0, y0, s.x0, s.y0, s.x1, s.y1, s.x, s.y, t)
		addPt(bx, by)
	}
}

func evalCubicBezier(x0, y0, x1, y1, x2, y2, x3, y3, t float64) (float64, float64) {
	u := 1 - t
	u2, t2 := u*u, t*t
	u3, t3 := u2*u, t2*t
	x := u3*x0 + 3*u2*t*x1 + 3*u*t2*x2 + t3*x3
	y := u3*y0 + 3*u2*t*y1 + 3*u*t2*y2 + t3*y3
	return x, y
}

func samplePathAt(samples []pathSample, d float64) (float64, float64, float64) {
	if len(samples) < 2 {
		last := samples[len(samples)-1]
		return last.x, last.y, 0
	}
	idx := sort.Search(len(samples)-1, func(i int) bool {
		return d <= samples[i+1].dist
	}) + 1
	if idx >= len(samples) {
		idx = len(samples) - 1
	}
	a, b := samples[idx-1], samples[idx]
	segLen := b.dist - a.dist
	if segLen <= textPathSegmentEpsilon {
		return b.x, b.y, 0
	}
	t := clampUnit((d - a.dist) / segLen)
	x := a.x + (b.x-a.x)*t
	y := a.y + (b.y-a.y)*t
	angle := math.Atan2(b.y-a.y, b.x-a.x) * degreesPerHalfTurn / math.Pi
	return x, y, angle
}
