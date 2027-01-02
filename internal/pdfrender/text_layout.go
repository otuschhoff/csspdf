package pdfrender

import (
	"math"
	"strings"
)

func (e *PDFTextEngine) layoutChildren(plan *textPlan, style PDFTextStyle, box PDFTextBox, children []PDFNode, childLineBreaks []bool, baseWidth, baseHeight, lastLineWidth float64, baseLineCount int, baseClipped bool) (PDFTextMetrics, error) {
	lineHeight := resolvedLineHeight(style)
	state := childLayoutState{childY: box.Y + baseHeight, inlineY: box.Y, inlineX: box.X + lastLineWidth, maxWidth: baseWidth, totalHeight: baseHeight, lineCount: baseLineCount, clipped: baseClipped}
	if baseLineCount > 0 {
		state.inlineY = box.Y + float64(baseLineCount-1)*lineHeight
	}
	for index, child := range children {
		if child == nil {
			continue
		}
		if _, ok := child.(*ElemBr); ok {
			state.consumeBreak(box, lineHeight)
			continue
		}
		lineBreak := index < len(childLineBreaks) && childLineBreaks[index]
		childBox := state.inheritedBox(box, lineBreak)
		childPlan, childMetrics, err := e.layoutNode(child, style, childBox)
		if err != nil {
			return PDFTextMetrics{}, err
		}
		plan.children = append(plan.children, childPlan)
		state.consumeMetrics(box, childBox, childMetrics, lineBreak)
	}
	return state.metrics(), nil
}

type childLayoutState struct {
	childY, inlineY, inlineX, maxWidth, totalHeight float64
	lineCount                                       int
	clipped                                         bool
}

func (state *childLayoutState) consumeBreak(box PDFTextBox, lineHeight float64) {
	state.childY = max(state.childY, state.inlineY+lineHeight)
	state.totalHeight = max(state.totalHeight, state.childY-box.Y)
	state.inlineY, state.inlineX = state.childY, box.X
}

func (state *childLayoutState) inheritedBox(parent PDFTextBox, lineBreak bool) PDFTextBox {
	box := PDFTextBox{Fit: parent.Fit}
	if lineBreak {
		box.X, box.Y = parent.X, state.childY
	} else {
		box.X, box.Y = state.inlineX, state.inlineY
	}
	if parent.Width > 0 {
		box.Width = max(0, parent.Width-(box.X-parent.X))
	}
	if parent.Height > 0 {
		box.Height = max(0, parent.Height-(box.Y-parent.Y))
	}
	return box
}

func (state *childLayoutState) consumeMetrics(parent, childBox PDFTextBox, metrics PDFTextMetrics, lineBreak bool) {
	if lineBreak {
		state.childY += metrics.Height
		state.totalHeight += metrics.Height
		state.inlineY, state.inlineX = state.childY, parent.X
	} else {
		state.inlineX += metrics.Width
		state.totalHeight = max(state.totalHeight, childBox.Y+metrics.Height-parent.Y)
		state.childY = parent.Y + state.totalHeight
	}
	state.lineCount += metrics.LineCount
	state.maxWidth = max(state.maxWidth, childBox.X-parent.X+metrics.Width)
	state.clipped = state.clipped || metrics.WasClipped
}

func (state *childLayoutState) metrics() PDFTextMetrics {
	return PDFTextMetrics{Width: state.maxWidth, Height: state.totalHeight, LineCount: state.lineCount, WasClipped: state.clipped}
}

func (e *PDFTextEngine) layoutTextLines(text string, style PDFTextStyle, box PDFTextBox) ([]string, float64, bool) {
	if text == "" {
		return []string{""}, 0, false
	}

	var lines []string
	wasClipped := false
	if !strings.ContainsRune(text, '\n') {
		lines, wasClipped = e.layoutTextSegment(text, style, box)
	} else {
		segments := strings.Split(text, "\n")
		lines = make([]string, 0, len(segments))
		for _, segment := range segments {
			segmentLines, clipped := e.layoutTextSegment(segment, style, box)
			lines = append(lines, segmentLines...)
			wasClipped = wasClipped || clipped
		}
	}

	lineHeight := resolvedLineHeight(style)
	if len(lines) > 0 && box.Height > 0 && lineHeight > 0 {
		ratio := math.Floor(box.Height / lineHeight)
		if ratio >= 0 && ratio < float64(len(lines)) {
			lines = lines[:int(ratio)]
			wasClipped = true
		}
	}

	maxW := 0.0
	for _, ln := range lines {
		maxW = max(maxW, e.measureLineWidth(ln, style))
	}
	return lines, maxW, wasClipped
}

func (e *PDFTextEngine) layoutTextSegment(segment string, style PDFTextStyle, box PDFTextBox) ([]string, bool) {
	if segment == "" {
		return []string{""}, false
	}
	if box.Width <= 0 {
		return []string{segment}, false
	}
	if box.Fit == TextFitClip {
		clipped, changed := e.clipToWidth(segment, box.Width, style.LetterSpacing)
		return []string{clipped}, changed
	}
	if box.Fit != TextFitWrap {
		return []string{segment}, false
	}
	if style.LetterSpacing != 0 {
		return wrapSpacedTextSegment(e.pdf, segment, box.Width, style.LetterSpacing), false
	}
	if fitsSingleUnspacedLine(e.pdf, segment, box.Width) {
		return []string{segment}, false
	}
	if e.pdf.CurrentFontIsUTF8() {
		lines := e.pdf.SplitText(segment, box.Width)
		if len(lines) == 0 {
			return []string{""}, false
		}
		return lines, false
	}
	byteLines := e.pdf.SplitLines([]byte(segment), box.Width)
	if len(byteLines) == 0 {
		return []string{""}, false
	}
	lines := make([]string, len(byteLines))
	for index, line := range byteLines {
		lines[index] = string(line)
	}
	return lines, false
}
