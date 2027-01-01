package pdfrender

import (
	"context"
	"fmt"
	"strings"

	limitmarker "github.com/otuschhoff/csspdf/internal/limit"
	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

type PageLimitError struct {
	Limit     int
	Requested int
}

func (e *PageLimitError) Error() string {
	return fmt.Sprintf("page limit exceeded: limit=%d requested=%d", e.Limit, e.Requested)
}

func (e *PageLimitError) Is(target error) bool {
	return target == limitmarker.ErrExceeded
}

// CurrentFlowBox returns the current page's content box origin and width.
func (l *LayoutPDF) CurrentFlowBox() (float64, float64, float64) {
	x := l.currentMargins.Left
	y := l.currentMargins.Top
	width := l.pageWidth - l.currentMargins.Left - l.currentMargins.Right
	return x, y, width
}

// CurrentFlowBottom returns the y coordinate of the bottom of the content area.
func (l *LayoutPDF) CurrentFlowBottom() float64 {
	return l.pageHeight - l.currentMargins.Bottom
}

// StartFlow initialises page tracking and persistent normal-flow state.
func (l *LayoutPDF) StartFlow() {
	l.currentPage = 1
	l.totalPages = 1
	l.flowCursorY = 0
	l.flowBottomMargin = 0
	l.flowCursorValid = false
}

// NextFlowPage advances to the next page in the flow.
func (l *LayoutPDF) NextFlowPage(ctx context.Context) error {
	if l.currentPage < 1 {
		l.currentPage = 1
	}
	nextPage := l.currentPage + 1
	if err := l.BeginPage(ctx, nextPage); err != nil {
		return err
	}
	l.currentPage = nextPage
	if l.currentPage > l.totalPages {
		l.totalPages = l.currentPage
	}
	if !l.deferFlowPageNum {
		l.renderPageNum(l.currentPage, l.totalPages)
	}
	return nil
}

// ShouldBreakPageBefore reports whether node carries a break-before:page attribute.
func ShouldBreakPageBefore(node pdfdom.PDFElementNode) bool {
	value := flowBreakValue(node, "breakBefore")
	if value == "" {
		value = flowBreakValue(node, "break-before")
	}
	return value == "page"
}

// ShouldBreakPageAfter reports whether node carries a break-after:page attribute.
func ShouldBreakPageAfter(node pdfdom.PDFElementNode) bool {
	value := flowBreakValue(node, "breakAfter")
	if value == "" {
		value = flowBreakValue(node, "break-after")
	}
	return value == "page"
}

// ShouldAvoidBreakAfter reports whether node carries a break-after:avoid attribute.
func ShouldAvoidBreakAfter(node pdfdom.PDFElementNode) bool {
	value := flowBreakValue(node, "breakAfter")
	if value == "" {
		value = flowBreakValue(node, "break-after")
	}
	return value == "avoid"
}

// ShouldAvoidBreakInside reports whether node carries a break-inside:avoid attribute.
func ShouldAvoidBreakInside(node pdfdom.PDFElementNode) bool {
	value := flowBreakValue(node, "breakInside")
	if value == "" {
		value = flowBreakValue(node, "break-inside")
	}
	return value == "avoid"
}

func flowBreakValue(node pdfdom.PDFElementNode, attr string) string {
	if node == nil {
		return ""
	}
	if value, ok := node.Attribute(attr); ok {
		return strings.ToLower(strings.TrimSpace(value))
	}
	return ""
}

func (l *LayoutPDF) recoverableRenderError(message string, err error, args ...any) error {
	args = append(args, err)
	if l.strictRenderErrors {
		return fmt.Errorf(message+": %w", args...)
	}
	l.warnf(message+": %v", args...)
	return nil
}
