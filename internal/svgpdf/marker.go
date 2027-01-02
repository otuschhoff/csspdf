package svgpdf

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	defaultMarkerSize    = 3.0
	markerTangentEpsilon = 1e-6
)

func parseMarkerNode(node *Node) *Marker {
	m := &Marker{
		ID:           node.ID,
		Units:        strings.TrimSpace(node.Attrs["markerunits"]),
		Orient:       strings.TrimSpace(node.Attrs["orient"]),
		MarkerWidth:  defaultMarkerSize,
		MarkerHeight: defaultMarkerSize,
		ViewBox:      parseViewBox(node.Attrs["viewbox"]),
		AspectRatio:  parsePreserveAspectRatio(node.Attrs["preserveaspectratio"]),
		Children:     node.Children,
	}
	if m.Units == "" {
		m.Units = "strokeWidth"
	}
	if v, ok := parseUserCoord(node.Attrs["refx"], m.ViewBox.Width); ok {
		m.RefX = v
	}
	if v, ok := parseUserCoord(node.Attrs["refy"], m.ViewBox.Height); ok {
		m.RefY = v
	}
	if rawW := strings.TrimSpace(node.Attrs["markerwidth"]); rawW != "" {
		if v, ok := parseUserCoord(rawW, 0); !ok || v <= 0 {
			m.Disabled = true
		} else {
			m.MarkerWidth = v
		}
	}
	if rawH := strings.TrimSpace(node.Attrs["markerheight"]); rawH != "" {
		if v, ok := parseUserCoord(rawH, 0); !ok || v <= 0 {
			m.Disabled = true
		} else {
			m.MarkerHeight = v
		}
	}
	return m
}

type markerVertex struct {
	x, y     float64
	inAngle  float64
	outAngle float64
	hasIn    bool
	hasOut   bool
}

func (r *renderer) renderShapeMarkers(tag string, segs []pathSegment, style *renderStyle, depth int) error {
	if !supportsMarkers(tag) || !hasAnyMarker(style) {
		return nil
	}
	verts := extractMarkerVertices(segs)
	if len(verts) == 0 {
		return nil
	}
	if style.markerStart != "" {
		if err := r.drawMarkerAt(style.markerStart, verts[0], true, style, depth); err != nil {
			return err
		}
	}
	if style.markerMid != "" {
		for i := 1; i < len(verts)-1; i++ {
			if err := r.ctxErr(); err != nil {
				return err
			}
			if err := r.drawMarkerAt(style.markerMid, verts[i], false, style, depth); err != nil {
				return err
			}
		}
	}
	if len(verts) >= 2 && style.markerEnd != "" {
		return r.drawMarkerAt(style.markerEnd, verts[len(verts)-1], false, style, depth)
	}
	return nil
}

func hasAnyMarker(style *renderStyle) bool {
	return style.markerStart != "" || style.markerMid != "" || style.markerEnd != ""
}

func supportsMarkers(tag string) bool {
	return tag == "path" || tag == "line" || tag == "polyline" || tag == "polygon"
}

func extractMarkerVertices(segs []pathSegment) []markerVertex {
	var verts []markerVertex
	var curX, curY, subX, subY float64
	subStartIdx := -1
	hasCur := false

	for _, s := range segs {
		switch s.kind {
		case segMove:
			curX, curY = s.x, s.y
			subX, subY = s.x, s.y
			hasCur = true
			subStartIdx = len(verts)
			verts = append(verts, markerVertex{x: s.x, y: s.y})
		case segLine:
			if hasCur {
				angle := math.Atan2(s.y-curY, s.x-curX) * degreesPerHalfTurn / math.Pi
				verts = appendSegmentVertex(verts, s.x, s.y, angle, angle)
				curX, curY = s.x, s.y
			}
		case segCubic:
			if hasCur {
				outA := cubicStartTangent(curX, curY, s)
				inA := cubicEndTangent(curX, curY, s)
				verts = appendSegmentVertex(verts, s.x, s.y, outA, inA)
				curX, curY = s.x, s.y
			}
		case segClose:
			if hasCur {
				verts = closeSubpathMarkerVertices(verts, subStartIdx, curX, curY, subX, subY)
				curX, curY = subX, subY
			}
		}
	}
	return verts
}

func closeSubpathMarkerVertices(verts []markerVertex, subStartIdx int, curX, curY, subX, subY float64) []markerVertex {
	if curX != subX || curY != subY {
		angle := math.Atan2(subY-curY, subX-curX) * degreesPerHalfTurn / math.Pi
		verts = appendSegmentVertex(verts, subX, subY, angle, angle)
	}
	if subStartIdx >= 0 && len(verts) > subStartIdx+1 {
		lastIdx := len(verts) - 1
		if verts[lastIdx].hasIn {
			verts[subStartIdx].inAngle = verts[lastIdx].inAngle
			verts[subStartIdx].hasIn = true
		}
		if verts[subStartIdx].hasOut {
			verts[lastIdx].outAngle = verts[subStartIdx].outAngle
			verts[lastIdx].hasOut = true
		}
	}
	return verts
}

func appendSegmentVertex(verts []markerVertex, x, y, outAngle, inAngle float64) []markerVertex {
	if len(verts) > 0 {
		verts[len(verts)-1].outAngle = outAngle
		verts[len(verts)-1].hasOut = true
	}
	return append(verts, markerVertex{x: x, y: y, inAngle: inAngle, hasIn: true})
}

func cubicStartTangent(x0, y0 float64, s pathSegment) float64 {
	dx, dy := s.x0-x0, s.y0-y0
	if math.Hypot(dx, dy) < markerTangentEpsilon {
		dx, dy = s.x1-x0, s.y1-y0
	}
	if math.Hypot(dx, dy) < markerTangentEpsilon {
		dx, dy = s.x-x0, s.y-y0
	}
	return math.Atan2(dy, dx) * degreesPerHalfTurn / math.Pi
}

func cubicEndTangent(x0, y0 float64, s pathSegment) float64 {
	dx, dy := s.x-s.x1, s.y-s.y1
	if math.Hypot(dx, dy) < markerTangentEpsilon {
		dx, dy = s.x-s.x0, s.y-s.y0
	}
	if math.Hypot(dx, dy) < markerTangentEpsilon {
		dx, dy = s.x-x0, s.y-y0
	}
	return math.Atan2(dy, dx) * degreesPerHalfTurn / math.Pi
}

func (r *renderer) drawMarkerAt(id string, v markerVertex, isStart bool, style *renderStyle, depth int) error {
	mk, ok := r.doc.Markers[id]
	if !ok || mk.Disabled {
		return nil
	}
	if _, active := r.activeUseIDs["marker:"+id]; active {
		return fmt.Errorf("svg <marker> cycle detected for #%s", id)
	}
	r.useExpansions++
	if r.useExpansions > r.limits.MaxUseExpansions {
		return fmt.Errorf("svg expansion limit exceeded: limit=%d", r.limits.MaxUseExpansions)
	}
	r.activeUseIDs["marker:"+id] = struct{}{}
	defer delete(r.activeUseIDs, "marker:"+id)

	angle := resolveMarkerAngle(mk.Orient, v, isStart)
	scale := 1.0
	if !strings.EqualFold(mk.Units, "userSpaceOnUse") {
		scale = style.strokeWidth
		if scale <= 0 {
			return nil
		}
	}

	m := translateMatrix(v.x, v.y).Mul(rotateMatrix(angle)).Mul(scaleMatrix(scale, scale))
	refW, refH := mk.MarkerWidth, mk.MarkerHeight
	if mk.ViewBox.Valid {
		vbM := computeViewBoxTransform(mk.ViewBox, mk.AspectRatio, mk.MarkerWidth, mk.MarkerHeight)
		rx, ry := vbM.Apply(mk.RefX, mk.RefY)
		m = m.Mul(translateMatrix(-rx, -ry)).Mul(vbM)
		refW, refH = mk.ViewBox.Width, mk.ViewBox.Height
	} else {
		m = m.Mul(translateMatrix(-mk.RefX, -mk.RefY))
	}
	if !m.isFinite() {
		return nil
	}

	r.tpl.TransformBegin()
	r.tpl.Transform(m.ToPDFTransform(r.pageH, r.unitScale))
	defer r.tpl.TransformEnd()

	markerStyle := defaultRenderStyle()
	markerStyle.color = style.color
	markerStyle.opacity = style.opacity
	return r.renderChildren(mk.Children, &markerStyle, refW, refH, depth+1)
}

const (
	degreesPerTurn = 360.0
	gradiansPerDeg = 0.9
)

func resolveMarkerAngle(orient string, v markerVertex, isStart bool) float64 {
	lower := strings.ToLower(strings.TrimSpace(orient))
	if lower == "auto" || lower == "auto-start-reverse" {
		angle := vertexBisectorAngle(v)
		if isStart && lower == "auto-start-reverse" {
			angle += degreesPerHalfTurn
		}
		return angle
	}
	if lower == "" {
		return 0
	}
	scale := 1.0
	clean := lower
	switch {
	case strings.HasSuffix(lower, "grad"):
		clean = strings.TrimSuffix(lower, "grad")
		scale = gradiansPerDeg
	case strings.HasSuffix(lower, "turn"):
		clean = strings.TrimSuffix(lower, "turn")
		scale = degreesPerTurn
	case strings.HasSuffix(lower, "deg"):
		clean = strings.TrimSuffix(lower, "deg")
	case strings.HasSuffix(lower, "rad"):
		clean = strings.TrimSuffix(lower, "rad")
		scale = degreesPerHalfTurn / math.Pi
	}
	if val, err := strconv.ParseFloat(strings.TrimSpace(clean), 64); err == nil && isFiniteFloat(val) {
		if deg := val * scale; isFiniteFloat(deg) {
			return deg
		}
	}
	return 0
}

func vertexBisectorAngle(v markerVertex) float64 {
	if v.hasIn && v.hasOut {
		r1 := v.inAngle * math.Pi / degreesPerHalfTurn
		r2 := v.outAngle * math.Pi / degreesPerHalfTurn
		return math.Atan2(math.Sin(r1)+math.Sin(r2), math.Cos(r1)+math.Cos(r2)) * degreesPerHalfTurn / math.Pi
	}
	if v.hasOut {
		return v.outAngle
	}
	if v.hasIn {
		return v.inAngle
	}
	return 0
}
