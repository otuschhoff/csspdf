package svgpdf

import (
	"fmt"
	"math"
)

// bezierKappa is the standard 4-segment cubic Bezier approximation constant
// for a 90-degree circular arc: 4*(sqrt(2)-1)/3.
const bezierKappa = 0.5522847498307936

// buildShapeSegments converts any Tier-1 SVG shape node into normalized path
// segments in the element's local user coordinate space.
func buildShapeSegments(node *Node, maxPathCmds int, refW, refH float64) ([]pathSegment, bool, error) {
	switch node.Tag {
	case "path":
		segs, err := parsePathData(node.Attrs["d"], maxPathCmds)
		return segs, true, err
	case "rect":
		return buildRectSegments(node, refW, refH), true, nil
	case "circle":
		return buildCircleSegments(node, refW, refH), true, nil
	case "ellipse":
		return buildEllipseSegments(node, refW, refH), true, nil
	case "line":
		return buildLineSegments(node, refW, refH), true, nil
	case "polyline":
		segs, err := buildPolySegments(node.Attrs["points"], false, maxPathCmds)
		return segs, true, err
	case "polygon":
		segs, err := buildPolySegments(node.Attrs["points"], true, maxPathCmds)
		return segs, true, err
	default:
		return nil, false, nil
	}
}

func buildRectSegments(node *Node, refW, refH float64) []pathSegment {
	x, _ := parseUserCoord(node.Attrs["x"], refW)
	y, _ := parseUserCoord(node.Attrs["y"], refH)
	w, okW := parseUserCoord(node.Attrs["width"], refW)
	h, okH := parseUserCoord(node.Attrs["height"], refH)
	if !okW || !okH || w <= 0 || h <= 0 {
		return nil
	}
	rx, hasRX := parseUserCoord(node.Attrs["rx"], refW)
	ry, hasRY := parseUserCoord(node.Attrs["ry"], refH)
	hasRX = hasRX && rx >= 0
	hasRY = hasRY && ry >= 0
	if hasRX && !hasRY {
		ry = rx
	} else if hasRY && !hasRX {
		rx = ry
	}
	rx = math.Min(math.Max(0, rx), w/2)
	ry = math.Min(math.Max(0, ry), h/2)
	if rx == 0 || ry == 0 {
		return []pathSegment{
			{kind: segMove, x: x, y: y},
			{kind: segLine, x: x + w, y: y},
			{kind: segLine, x: x + w, y: y + h},
			{kind: segLine, x: x, y: y + h},
			{kind: segClose},
		}
	}
	return buildRoundedRectSegments(x, y, w, h, rx, ry)
}

func buildRoundedRectSegments(x, y, w, h, rx, ry float64) []pathSegment {
	kx, ky := rx*bezierKappa, ry*bezierKappa
	return []pathSegment{
		{kind: segMove, x: x + rx, y: y},
		{kind: segLine, x: x + w - rx, y: y},
		{kind: segCubic, x0: x + w - rx + kx, y0: y, x1: x + w, y1: y + ry - ky, x: x + w, y: y + ry},
		{kind: segLine, x: x + w, y: y + h - ry},
		{kind: segCubic, x0: x + w, y0: y + h - ry + ky, x1: x + w - rx + kx, y1: y + h, x: x + w - rx, y: y + h},
		{kind: segLine, x: x + rx, y: y + h},
		{kind: segCubic, x0: x + rx - kx, y0: y + h, x1: x, y1: y + h - ry + ky, x: x, y: y + h - ry},
		{kind: segLine, x: x, y: y + ry},
		{kind: segCubic, x0: x, y0: y + ry - ky, x1: x + rx - kx, y1: y, x: x + rx, y: y},
		{kind: segClose},
	}
}

func buildCircleSegments(node *Node, refW, refH float64) []pathSegment {
	cx, _ := parseUserCoord(node.Attrs["cx"], refW)
	cy, _ := parseUserCoord(node.Attrs["cy"], refH)
	diag := math.Hypot(refW, refH) / math.Sqrt2
	r, ok := parseUserCoord(node.Attrs["r"], diag)
	if !ok || r <= 0 {
		return nil
	}
	return buildEllipsePath(cx, cy, r, r)
}

func buildEllipseSegments(node *Node, refW, refH float64) []pathSegment {
	cx, _ := parseUserCoord(node.Attrs["cx"], refW)
	cy, _ := parseUserCoord(node.Attrs["cy"], refH)
	rx, okX := parseUserCoord(node.Attrs["rx"], refW)
	ry, okY := parseUserCoord(node.Attrs["ry"], refH)
	if !okX || !okY || rx <= 0 || ry <= 0 {
		return nil
	}
	return buildEllipsePath(cx, cy, rx, ry)
}

func buildEllipsePath(cx, cy, rx, ry float64) []pathSegment {
	kx, ky := rx*bezierKappa, ry*bezierKappa
	return []pathSegment{
		{kind: segMove, x: cx + rx, y: cy},
		{kind: segCubic, x0: cx + rx, y0: cy + ky, x1: cx + kx, y1: cy + ry, x: cx, y: cy + ry},
		{kind: segCubic, x0: cx - kx, y0: cy + ry, x1: cx - rx, y1: cy + ky, x: cx - rx, y: cy},
		{kind: segCubic, x0: cx - rx, y0: cy - ky, x1: cx - kx, y1: cy - ry, x: cx, y: cy - ry},
		{kind: segCubic, x0: cx + kx, y0: cy - ry, x1: cx + rx, y1: cy - ky, x: cx + rx, y: cy},
		{kind: segClose},
	}
}

func buildLineSegments(node *Node, refW, refH float64) []pathSegment {
	x1, _ := parseUserCoord(node.Attrs["x1"], refW)
	y1, _ := parseUserCoord(node.Attrs["y1"], refH)
	x2, _ := parseUserCoord(node.Attrs["x2"], refW)
	y2, _ := parseUserCoord(node.Attrs["y2"], refH)
	return []pathSegment{
		{kind: segMove, x: x1, y: y1},
		{kind: segLine, x: x2, y: y2},
	}
}

func buildPolySegments(rawPoints string, closed bool, maxPathCmds int) ([]pathSegment, error) {
	var segs []pathSegment
	i := 0
	pairCount := 0
	for i < len(rawPoints) {
		x, nextX, okX := scanPolyCoord(rawPoints, i)
		if !okX {
			break
		}
		y, nextY, okY := scanPolyCoord(rawPoints, nextX)
		if !okY {
			break
		}
		pairCount++
		if maxPathCmds > 0 && pairCount > maxPathCmds {
			return nil, fmt.Errorf("svg poly points limit exceeded: limit=%d", maxPathCmds)
		}
		if len(segs) == 0 {
			segs = make([]pathSegment, 0, 8)
			segs = append(segs, pathSegment{kind: segMove, x: x, y: y})
		} else {
			segs = append(segs, pathSegment{kind: segLine, x: x, y: y})
		}
		i = nextY
	}
	if len(segs) == 0 {
		return nil, nil
	}
	if closed {
		segs = append(segs, pathSegment{kind: segClose})
	}
	return segs, nil
}

func scanPolyCoord(s string, pos int) (float64, int, bool) {
	i := skipSeparators(s, pos)
	if i >= len(s) {
		return 0, pos, false
	}
	v, next, ok := scanFloatToken(s, i)
	if !ok {
		return 0, pos, false
	}
	if next < len(s) && !isSVGSeparator(s[next]) && s[next] != '+' && s[next] != '-' && s[next] != '.' {
		return 0, pos, false
	}
	return v, next, true
}

// segmentsBounds returns a conservative bounding box for a slice of path
// segments (including cubic Bezier control points).
func segmentsBounds(segs []pathSegment) Rect {
	var r Rect
	for _, s := range segs {
		switch s.kind {
		case segMove, segLine:
			r.includePoint(s.x, s.y)
		case segCubic:
			r.includePoint(s.x0, s.y0)
			r.includePoint(s.x1, s.y1)
			r.includePoint(s.x, s.y)
		case segClose:
			// Close segment has no coordinates.
		}
	}
	return r
}
