package svgpdf

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/otuschhoff/gofpdf"
)

type svgTextRun struct {
	text  string
	dx    float64
	dy    float64
	style renderStyle
}

type svgTextChunk struct {
	x, y   float64
	anchor string
	runs   []svgTextRun
}

const maxTextCoordListEntries = 1024

type svgCoordList struct {
	first    float64
	rest     []float64
	hasFirst bool
}

type svgTextPosAttrs struct {
	x, y, dx, dy svgCoordList
}

func (p *svgTextPosAttrs) hasPerCharRest() bool {
	return len(p.x.rest) > 0 || len(p.y.rest) > 0 || len(p.dx.rest) > 0 || len(p.dy.rest) > 0
}

func isCoordListRuneSep(r rune) bool {
	return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
}

func parseUserCoordList(raw string, ref, fontSize float64) svgCoordList {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return svgCoordList{}
	}
	if !strings.ContainsAny(trimmed, ", \t\r\n") {
		v, ok := parseUserCoordWithFont(trimmed, ref, fontSize)
		return svgCoordList{first: v, hasFirst: ok}
	}
	var out svgCoordList
	for tok := range strings.FieldsFuncSeq(trimmed, isCoordListRuneSep) {
		v, ok := parseUserCoordWithFont(tok, ref, fontSize)
		if !ok {
			break
		}
		if !out.hasFirst {
			out.first = v
			out.hasFirst = true
			continue
		}
		if len(out.rest) >= maxTextCoordListEntries {
			break
		}
		out.rest = append(out.rest, v)
	}
	return out
}

func parseSVGTextPosAttrs(node *Node, refW, refH, fontSize float64) svgTextPosAttrs {
	return svgTextPosAttrs{
		x:  parseUserCoordList(node.Attrs["x"], refW, fontSize),
		y:  parseUserCoordList(node.Attrs["y"], refH, fontSize),
		dx: parseUserCoordList(node.Attrs["dx"], refW, fontSize),
		dy: parseUserCoordList(node.Attrs["dy"], refH, fontSize),
	}
}

func (r *renderer) renderText(node *Node, style *renderStyle, refW, refH float64) error {
	pos := parseSVGTextPosAttrs(node, refW, refH, style.fontSize)

	if len(node.Children) == 0 {
		if !pos.hasPerCharRest() {
			if text := collapseSVGWhitespace(node.Text, true, true); text != "" {
				r.drawAnchoredTextRun(text, pos.x.first+pos.dx.first, pos.y.first+pos.dy.first, style.textAnchor, style)
			}
			return nil
		}
		curChunk := svgTextChunk{x: pos.x.first, y: pos.y.first, anchor: style.textAnchor}
		r.appendLeafTextWithCoordLists(&curChunk, node.Text, &pos, style)
		r.flushSVGTextChunk(&curChunk)
		return nil
	}

	curChunk := svgTextChunk{x: pos.x.first + pos.dx.first, y: pos.y.first + pos.dy.first, anchor: style.textAnchor}
	if err := r.appendTextChildrenToChunk(&curChunk, node.Children, style, 0, 0, refW, refH); err != nil {
		return err
	}
	r.flushSVGTextChunk(&curChunk)
	return nil
}

func (r *renderer) appendTextChildrenToChunk(curChunk *svgTextChunk, children []*Node, parentStyle *renderStyle, initDX, initDY, refW, refH float64) error {
	refDiag := math.Hypot(refW, refH) / math.Sqrt2
	pendingDX, pendingDY := initDX, initDY
	for _, child := range children {
		if child.Tag == svgTagTextRun {
			curChunk.runs = append(curChunk.runs, svgTextRun{text: child.Text, dx: pendingDX, dy: pendingDY, style: *parentStyle})
			pendingDX, pendingDY = 0, 0
			continue
		}
		spanStyle := inheritStyle(parentStyle, child, refDiag)
		if spanStyle.displayNone || spanStyle.hidden {
			continue
		}
		if child.Tag == svgTagTextPath {
			curX, curY := r.flushSVGTextChunk(curChunk)
			*curChunk = svgTextChunk{x: curX + pendingDX, y: curY + pendingDY, anchor: parentStyle.textAnchor}
			pendingDX, pendingDY = 0, 0
			if err := r.renderTextPath(child, &spanStyle, refW, refH); err != nil {
				return err
			}
			continue
		}
		if child.Tag == svgTagTspan {
			if pendingDX != 0 || pendingDY != 0 {
				curChunk.runs = append(curChunk.runs, svgTextRun{dx: pendingDX, dy: pendingDY, style: *parentStyle})
				pendingDX, pendingDY = 0, 0
			}
			if err := r.appendTspanToChunk(curChunk, child, &spanStyle, refW, refH); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *renderer) appendTspanToChunk(curChunk *svgTextChunk, child *Node, spanStyle *renderStyle, refW, refH float64) error {
	pos := parseSVGTextPosAttrs(child, refW, refH, spanStyle.fontSize)
	if pos.x.hasFirst || pos.y.hasFirst {
		endX, endY := r.flushSVGTextChunk(curChunk)
		tx, ty := endX, endY
		if pos.x.hasFirst {
			tx = pos.x.first
		}
		if pos.y.hasFirst {
			ty = pos.y.first
		}
		*curChunk = svgTextChunk{x: tx, y: ty, anchor: spanStyle.textAnchor}
	}
	if len(child.Children) == 0 {
		if !pos.hasPerCharRest() {
			curChunk.runs = append(curChunk.runs, svgTextRun{text: child.Text, dx: pos.dx.first, dy: pos.dy.first, style: *spanStyle})
			return nil
		}
		r.appendLeafTextWithCoordLists(curChunk, child.Text, &pos, spanStyle)
		return nil
	}
	return r.appendTextChildrenToChunk(curChunk, child.Children, spanStyle, pos.dx.first, pos.dy.first, refW, refH)
}

func (r *renderer) appendLeafTextWithCoordLists(curChunk *svgTextChunk, rawText string, pos *svgTextPosAttrs, style *renderStyle) {
	collapsed := collapseSVGWhitespace(rawText, chunkEndsWithSpace(curChunk), false)
	if collapsed == "" {
		if pos.dx.first != 0 || pos.dy.first != 0 {
			curChunk.runs = append(curChunk.runs, svgTextRun{dx: pos.dx.first, dy: pos.dy.first, style: *style})
		}
		return
	}
	charIdx := 0
	for byteIdx := 0; byteIdx < len(collapsed); {
		_, width := utf8.DecodeRuneInString(collapsed[byteIdx:])
		if charIdx == 0 {
			curChunk.runs = append(curChunk.runs, svgTextRun{
				text:  collapsed[byteIdx : byteIdx+width],
				dx:    pos.dx.first,
				dy:    pos.dy.first,
				style: *style,
			})
		} else if !r.appendIndexedGlyphCoord(curChunk, collapsed, byteIdx, width, charIdx-1, pos, style) {
			break
		}
		byteIdx += width
		charIdx++
	}
}

func (r *renderer) appendIndexedGlyphCoord(curChunk *svgTextChunk, collapsed string, byteIdx, width, restIdx int, pos *svgTextPosAttrs, style *renderStyle) bool {
	hasX := restIdx < len(pos.x.rest)
	hasY := restIdx < len(pos.y.rest)
	hasDX := restIdx < len(pos.dx.rest)
	hasDY := restIdx < len(pos.dy.rest)
	if !hasX && !hasY && !hasDX && !hasDY {
		last := &curChunk.runs[len(curChunk.runs)-1]
		last.text += collapsed[byteIdx:]
		return false
	}
	if hasX || hasY {
		endX, endY := r.flushSVGTextChunk(curChunk)
		nx, ny := endX, endY
		if hasX {
			nx = pos.x.rest[restIdx]
		}
		if hasY {
			ny = pos.y.rest[restIdx]
		}
		*curChunk = svgTextChunk{x: nx, y: ny, anchor: style.textAnchor}
	}
	curChunk.runs = append(curChunk.runs, svgTextRun{
		text:  collapsed[byteIdx : byteIdx+width],
		dx:    coordRestAt(pos.dx.rest, restIdx),
		dy:    coordRestAt(pos.dy.rest, restIdx),
		style: *style,
	})
	return true
}

func coordRestAt(rest []float64, idx int) float64 {
	if idx < len(rest) {
		return rest[idx]
	}
	return 0
}

func chunkEndsWithSpace(chunk *svgTextChunk) bool {
	for i := range slices.Backward(chunk.runs) {
		if chunk.runs[i].text != "" {
			return strings.HasSuffix(chunk.runs[i].text, " ")
		}
	}
	return true
}

func (r *renderer) flushSVGTextChunk(chunk *svgTextChunk) (float64, float64) {
	if len(chunk.runs) == 0 {
		return chunk.x, chunk.y
	}
	prevSpace := true
	lastNonEmpty := -1
	for i := range chunk.runs {
		collapsed := collapseSVGWhitespace(chunk.runs[i].text, prevSpace, false)
		chunk.runs[i].text = collapsed
		if collapsed != "" {
			prevSpace = strings.HasSuffix(collapsed, " ")
			lastNonEmpty = i
		}
	}
	if lastNonEmpty >= 0 {
		t := chunk.runs[lastNonEmpty].text
		if strings.HasSuffix(t, " ") {
			chunk.runs[lastNonEmpty].text = t[:len(t)-1]
		}
	}

	totalWidth := 0.0
	widths := make([]float64, len(chunk.runs))
	for i := range chunk.runs {
		run := &chunk.runs[i]
		totalWidth += run.dx
		if run.text != "" {
			r.selectFont(&run.style)
			encoded := encodeSVGTextForFont(r.tpl, run.text)
			widths[i] = r.tpl.GetStringWidth(encoded)
			totalWidth += widths[i]
		}
	}
	curX, curY := chunk.x, chunk.y
	switch chunk.anchor {
	case textAnchorMiddle:
		curX -= totalWidth / 2
	case textAnchorEnd:
		curX -= totalWidth
	}
	for i := range chunk.runs {
		run := &chunk.runs[i]
		curX += run.dx
		curY += run.dy
		if run.text != "" {
			r.drawAnchoredTextRun(run.text, curX, curY, textAnchorStart, &run.style)
			curX += widths[i]
		}
	}
	chunk.runs = chunk.runs[:0]
	return curX, curY
}

func collapseSVGWhitespace(s string, trimStart, trimEnd bool) string {
	if s == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(s))
	prevSpace := trimStart
	for i := range len(s) {
		ch := s[i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			if !prevSpace {
				out.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		out.WriteByte(ch)
		prevSpace = false
	}
	res := out.String()
	if trimEnd && len(res) > 0 && res[len(res)-1] == ' ' {
		res = res[:len(res)-1]
	}
	return res
}

func (r *renderer) drawAnchoredTextRun(text string, x, y float64, anchor string, style *renderStyle) {
	fillCol, ok := resolvePaintColor(style.fill, style.color)
	if !ok {
		return
	}
	alpha := clampUnit(style.opacity * style.fillOpacity * fillCol.A)
	if alpha <= 0 {
		return
	}

	r.tpl.TransformBegin()
	defer r.tpl.TransformEnd()
	if alpha < opaqueAlphaThreshold {
		r.tpl.SetAlpha(alpha, blendModeNormal)
	}
	r.selectFont(style)
	r.tpl.SetTextColor(int(fillCol.R), int(fillCol.G), int(fillCol.B))
	encoded := encodeSVGTextForFont(r.tpl, text)

	drawX := x
	if anchor == textAnchorMiddle || anchor == textAnchorEnd {
		width := r.tpl.GetStringWidth(encoded)
		if anchor == textAnchorMiddle {
			drawX = x - width/2
		} else {
			drawX = x - width
		}
	}
	r.tpl.Text(drawX, y, encoded)
}

func encodeSVGTextForFont(tpl *gofpdf.Tpl, text string) string {
	if text == "" || tpl.CurrentFontIsUTF8() || isSVGASCII(text) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		switch {
		case r >= 0 && r <= 0xFF:
			b.WriteByte(byte(r))
		default:
			if cp := svgCP1252ByRune[r]; cp != 0 {
				b.WriteByte(cp)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

func isSVGASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

//nolint:gochecknoglobals,mnd // read-only Windows-1252 (CP-1252) code-point table for built-in PDF core fonts
var svgCP1252ByRune = map[rune]byte{
	0x20AC: 0x80,
	0x201A: 0x82,
	0x0192: 0x83,
	0x201E: 0x84,
	0x2026: 0x85,
	0x2020: 0x86,
	0x2021: 0x87,
	0x02C6: 0x88,
	0x2030: 0x89,
	0x0160: 0x8A,
	0x2039: 0x8B,
	0x0152: 0x8C,
	0x017D: 0x8E,
	0x2018: 0x91,
	0x2019: 0x92,
	0x201C: 0x93,
	0x201D: 0x94,
	0x2022: 0x95,
	0x2013: 0x96,
	0x2014: 0x97,
	0x02DC: 0x98,
	0x2122: 0x99,
	0x0161: 0x9A,
	0x203A: 0x9B,
	0x0153: 0x9C,
	0x017E: 0x9E,
	0x0178: 0x9F,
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
