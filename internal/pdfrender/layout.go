package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/format"
	"github.com/otuschhoff/csspdf/internal/i18n"
	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

// LayoutPDF holds the shared PDF document and pre-built templates used by all
// standalone rendering subcommands. Build one with NewLayoutPDF; use the
// exported methods to compose pages.
type LayoutPDF struct {
	PDF                   *gofpdf.Fpdf
	Formatter             *format.Formatter
	I18n                  *i18n.I18n
	imageSearchDirs       []string
	imageLoader           ImageLoader
	strictRenderErrors    bool
	tableRenderer         *TableRenderer
	warningf              func(format string, args ...any)
	pageNumRenderer       func(l *LayoutPDF, page, pageCount int)
	deferFlowPageNum      bool
	currentPage           int
	totalPages            int
	flowCursorY           float64
	flowBottomMargin      float64
	flowCursorValid       bool
	pageWidth             float64
	pageHeight            float64
	currentMargins        templateload.PageMargins
	defaultPage           templateload.PageSettings
	firstPage             templateload.PageSettings
	runningFooterTemplate gofpdf.Template
	runningFooterSize     gofpdf.SizeType
	runningTemplates      map[string]runningTemplateEntry
	pageMarginBoxes       []templateload.PageMarginBoxRule
	userTemplates         map[string]gofpdf.Template
	templateFactories     map[string]TemplateFactory
	namedTemplates        map[string]gofpdf.Template
	maxPages              int
	svgLimits             svgpdf.Limits
	svgDocCache           *SVGDocCache
}

// NewLayoutPDF creates a LayoutPDF from page settings and locale/format helpers.
func NewLayoutPDF(defaultPage, firstPage templateload.PageSettings, i18nInst *i18n.I18n, formatter *format.Formatter) (*LayoutPDF, error) {
	return NewLayoutPDFWithOptions(context.Background(), defaultPage, firstPage, i18nInst, formatter, LayoutOptions{})
}

// NewLayoutPDFWithOptions creates a LayoutPDF and applies optional profile
// configuration such as custom font registrations.
func NewLayoutPDFWithOptions(ctx context.Context, defaultPage, firstPage templateload.PageSettings, i18nInst *i18n.I18n, formatter *format.Formatter, options LayoutOptions) (*LayoutPDF, error) {
	if err := validatePageSettings("default page", defaultPage); err != nil {
		return nil, err
	}
	if err := validatePageSettings("first page", firstPage); err != nil {
		return nil, err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("initialize PDF layout: %w", err)
		}
	}
	pdf := gofpdf.New("P", "pt", "A4", "")
	pdf.SetCatalogSort(true)
	if !options.MetadataTime.IsZero() {
		pdf.SetCreationDate(options.MetadataTime)
		pdf.SetModificationDate(options.MetadataTime)
	}
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPageFormat("P", gofpdf.SizeType{Wd: firstPage.Width, Ht: firstPage.Height})

	if options.MaxPages < 0 {
		return nil, errors.New("maximum pages must not be negative")
	}
	if err := loadDefaultFontSet(pdf, options.FontRegistrations); err != nil {
		return nil, err
	}

	tableRenderer := NewTableRenderer(pdf, formatter)

	return &LayoutPDF{
		PDF:                pdf,
		Formatter:          formatter,
		I18n:               i18nInst,
		imageSearchDirs:    append([]string(nil), options.ImageSearchDirs...),
		imageLoader:        options.ImageLoader,
		strictRenderErrors: options.StrictRenderErrors,
		tableRenderer:      tableRenderer,
		warningf:           defaultLayoutWarningf,
		pageWidth:          firstPage.Width,
		pageHeight:         firstPage.Height,
		currentMargins:     firstPage.Margins,
		defaultPage:        defaultPage,
		firstPage:          firstPage,
		templateFactories:  normalizedTemplateFactories(options.TemplateFactories),
		maxPages:           options.MaxPages,
		svgLimits:          options.SVGLimits,
		svgDocCache:        options.SVGDocCache,
	}, nil
}

func (l *LayoutPDF) newTextEngine(pdf *gofpdf.Fpdf, i18n Translator) *PDFTextEngine {
	engine := NewPDFTextEngine(pdf, i18n)
	engine.SetSVGLimits(l.svgLimits)
	engine.SetSharedSVGDocCache(l.svgDocCache)
	engine.SetValueFormatter(l.Formatter)
	engine.SetImageSearchDirs(l.imageSearchDirs)
	engine.SetImageLoader(l.imageLoader)
	engine.SetWarningFunc(l.warnf)
	return engine
}

func defaultLayoutWarningf(format string, args ...any) {
	slog.Default().Warn(fmt.Sprintf(format, args...)) //nolint:sloglint // fallback printf-style warning sink when SetWarningFunc is unset
}

// SetWarningFunc sets the warning sink used by non-fatal renderer warnings.
// Passing nil disables warning output.
func (l *LayoutPDF) SetWarningFunc(fn func(format string, args ...any)) {
	if l == nil {
		return
	}
	l.warningf = fn
}

func (l *LayoutPDF) warnf(format string, args ...any) {
	if l == nil || l.warningf == nil {
		return
	}
	l.warningf(format, args...)
}

// SetPageNumRenderer sets the callback used to render page numbers.
func (l *LayoutPDF) SetPageNumRenderer(fn func(layout *LayoutPDF, page, pageCount int)) {
	if l == nil {
		return
	}
	l.pageNumRenderer = fn
}

// SetDeferFlowPageNum controls whether page numbers are deferred until
// RenderFinalFlowPageNums.
func (l *LayoutPDF) SetDeferFlowPageNum(v bool) {
	if l == nil {
		return
	}
	l.deferFlowPageNum = v
}

// TotalPages returns the current tracked total page count.
func (l *LayoutPDF) TotalPages() int {
	if l == nil {
		return 0
	}
	return l.totalPages
}

// EnsureTotalPagesAtLeast sets the total page count to n if n is larger than
// the current tracked value.
func (l *LayoutPDF) EnsureTotalPagesAtLeast(n int) {
	if l == nil {
		return
	}
	if n > l.totalPages {
		l.totalPages = n
	}
}

// BeginPage handles pagination (AddPage on page > 1) and stamps the running
// footer template on every page.
func (l *LayoutPDF) BeginPage(ctx context.Context, page int) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("layout canceled before page %d: %w", page, err)
		}
	}
	if l.maxPages > 0 && page > l.maxPages {
		return &PageLimitError{Limit: l.maxPages, Requested: page}
	}
	settings := l.pageConfigFor(page)
	if page > 1 {
		l.PDF.AddPageFormat("P", gofpdf.SizeType{Wd: settings.Width, Ht: settings.Height})
	}
	l.pageWidth = settings.Width
	l.pageHeight = settings.Height
	l.currentMargins = settings.Margins
	l.renderRunningFooterTemplate()
	l.renderPageElementMarginBoxes(page)
	return nil
}

func (l *LayoutPDF) renderRunningFooterTemplate() {
	if l.runningFooterTemplate == nil || l.runningFooterSize.Wd <= 0 || l.runningFooterSize.Ht <= 0 {
		return
	}
	x := (l.pageWidth - l.runningFooterSize.Wd) / 2
	if x < 0 {
		x = 0
	}
	y := l.pageHeight - l.currentMargins.Bottom - l.runningFooterSize.Ht
	if y < 0 {
		y = l.pageHeight - l.runningFooterSize.Ht
	}
	if y < 0 {
		y = 0
	}
	l.PDF.UseTemplateScaled(l.runningFooterTemplate, gofpdf.PointType{X: x, Y: y}, l.runningFooterSize)
}

func (l *LayoutPDF) pageConfigFor(page int) templateload.PageSettings {
	if page == 1 {
		return l.firstPage
	}
	return l.defaultPage
}

// RenderFinalFlowPageNums re-renders page numbers on all non-first pages and
// stamps CSS @page counter(page)/counter(pages) margin boxes on all pages after
// the total page count is known.
func (l *LayoutPDF) RenderFinalFlowPageNums(ctx context.Context) error {
	finalTotal := l.totalPages
	if finalTotal < 1 {
		finalTotal = l.PDF.PageNo()
	}
	for page := 1; page <= finalTotal; page++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("render page numbers canceled at page %d: %w", page, err)
			}
		}
		settings := l.pageConfigFor(page)
		l.pageWidth = settings.Width
		l.pageHeight = settings.Height
		l.currentMargins = settings.Margins
		l.PDF.SetPage(page)
		l.renderPageTextMarginBoxes(page, finalTotal)
		if page >= 2 {
			l.renderPageNum(page, finalTotal)
		}
	}
	return nil
}

func (l *LayoutPDF) renderPageNum(page, pageCount int) {
	if l.pageNumRenderer != nil {
		l.pageNumRenderer(l, page, pageCount)
		return
	}
	l.RenderPageNum(page, pageCount)
}

// PageStateSnapshot captures resolved page geometry and numbering without map allocation.
type PageStateSnapshot struct {
	PageNumber      int
	PageNumberTotal int
	Width           float64
	Height          float64
	Orientation     string
	MarginLeft      float64
	MarginRight     float64
	MarginTop       float64
	MarginBottom    float64
	ContentX        float64
	ContentY        float64
	ContentWidth    float64
	ContentHeight   float64
	ContentBottom   float64
}

// PageTemplateState resolves page/runtime metadata into a stack-allocated snapshot.
func (l *LayoutPDF) PageTemplateState(pageNumber, pageTotal int) PageStateSnapshot {
	if l == nil {
		return PageStateSnapshot{
			PageNumber:      pageNumber,
			PageNumberTotal: pageTotal,
			Orientation:     "portrait",
		}
	}
	if pageNumber <= 0 {
		pageNumber = l.PDF.PageNo()
	}
	if pageNumber <= 0 {
		pageNumber = l.currentPage
	}
	if pageNumber <= 0 {
		pageNumber = 1
	}
	if pageTotal <= 0 {
		pageTotal = l.totalPages
	}
	if pageTotal < pageNumber {
		pageTotal = pageNumber
	}
	orientation := "portrait"
	if l.pageWidth > l.pageHeight {
		orientation = "landscape"
	}
	contentX, contentY, contentW := l.CurrentFlowBox()
	contentBottom := l.CurrentFlowBottom()
	return PageStateSnapshot{
		PageNumber:      pageNumber,
		PageNumberTotal: pageTotal,
		Width:           l.pageWidth,
		Height:          l.pageHeight,
		Orientation:     orientation,
		MarginLeft:      l.currentMargins.Left,
		MarginRight:     l.currentMargins.Right,
		MarginTop:       l.currentMargins.Top,
		MarginBottom:    l.currentMargins.Bottom,
		ContentX:        contentX,
		ContentY:        contentY,
		ContentWidth:    contentW,
		ContentHeight:   max(0, contentBottom-contentY),
		ContentBottom:   contentBottom,
	}
}

// PageTemplateData returns page/runtime metadata intended for template payloads.
// Values are resolved from the current layout state and optional explicit
// pageNumber/pageTotal overrides.
func (l *LayoutPDF) PageTemplateData(pageNumber, pageTotal int) map[string]any {
	s := l.PageTemplateState(pageNumber, pageTotal)
	return map[string]any{
		"pageNumber":      s.PageNumber,
		"pageNumberTotal": s.PageNumberTotal,
		"width":           s.Width,
		"height":          s.Height,
		"orientation":     s.Orientation,
		"marginLeft":      s.MarginLeft,
		"marginRight":     s.MarginRight,
		"marginTop":       s.MarginTop,
		"marginBottom":    s.MarginBottom,
		"contentX":        s.ContentX,
		"contentY":        s.ContentY,
		"contentWidth":    s.ContentWidth,
		"contentHeight":   s.ContentHeight,
		"contentBottom":   s.ContentBottom,
	}
}

const (
	defaultPageNumGrayMain  = 0x22
	defaultPageNumGrayTotal = 0x66
	defaultPageNumOffsetX   = 98.0
	defaultPageNumTotalX    = 89.0
	defaultPageNumY         = 43.0
)

// RenderPageNum draws the current/total page number in the top-right corner.
// It is a no-op on page 1.
func (l *LayoutPDF) RenderPageNum(page, pageCount int) {
	if page <= 1 {
		return
	}
	l.PDF.SetTextColor(defaultPageNumGrayMain, defaultPageNumGrayMain, defaultPageNumGrayMain)
	l.PDF.SetFont(defaultTableFontFace, "", defaultTableFontSize)
	l.PDF.Text(l.pageWidth-defaultPageNumOffsetX, defaultPageNumY, fmt.Sprintf("%d ", page))
	l.PDF.SetTextColor(defaultPageNumGrayTotal, defaultPageNumGrayTotal, defaultPageNumGrayTotal)
	l.PDF.SetFont(defaultTableFontFace, "", defaultSmallFontSize)
	l.PDF.Text(l.pageWidth-defaultPageNumTotalX, defaultPageNumY, fmt.Sprintf("/ %d", pageCount))
}

// resolveFlowPlacementWith is the pure-function core of placement resolution.
// pageW is the reference page/container width used for right-edge calculations.
func resolveFlowPlacementWith(node pdfdom.PDFElementNode, flowX, flowY, flowW, pageW float64) (float64, float64, float64, bool) {
	x := flowX
	y := flowY
	width := flowW

	positionRaw, hasPosition := node.Attribute("position")
	if !hasPosition || !strings.EqualFold(strings.TrimSpace(positionRaw), "absolute") {
		return x, y, width, false
	}

	absolute := true

	left, hasLeft := parseOptionalLength(node, "left")
	right, hasRight := parseOptionalLength(node, "right")
	top, hasTop := parseOptionalLength(node, "top")
	declaredWidth := htmlLengthToFloat(node, "width")

	if hasTop && top >= 0 {
		y = top
	}

	if declaredWidth > 0 {
		width = declaredWidth
	} else if hasLeft && left >= 0 && hasRight && right >= 0 {
		width = max(1, pageW-left-right)
	}

	if hasLeft && left >= 0 {
		x = left
	} else if hasRight && right >= 0 {
		x = pageW - right - width
	}

	return x, y, width, absolute
}

func parseOptionalLength(node pdfdom.PDFElementNode, key string) (float64, bool) {
	raw, ok := node.Attribute(key)
	if !ok {
		return 0, false
	}
	return templateload.ParseLengthValue(raw)
}

// ResolveFlowPlacement determines the final position and width of a flow element,
// applying absolute positioning when declared.
func (l *LayoutPDF) ResolveFlowPlacement(node pdfdom.PDFElementNode, flowX, flowY, flowW float64) (float64, float64, float64, bool) {
	return resolveFlowPlacementWith(node, flowX, flowY, flowW, l.pageWidth)
}

// resolveAbsoluteBottomY anchors an absolute element to pageH - bottom - elemH
// per CSS Positioned Layout Level 3 §3 when bottom is non-negative and top is unset.
func resolveAbsoluteBottomY(node pdfdom.PDFElementNode, yPos, elemH, pageH float64) float64 {
	if _, hasTop := parseOptionalLength(node, "top"); hasTop {
		return yPos
	}
	if bottom, hasBottom := parseOptionalLength(node, "bottom"); hasBottom && bottom >= 0 {
		return pageH - bottom - elemH
	}
	return yPos
}
