package pdfrender

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/otuschhoff/gofpdf"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

const defaultSVGDocCacheCap = 128

type svgDocCacheKey struct {
	raw           string
	maxNodes      int
	maxDepth      int
	maxStyleBytes int64
}

func makeSVGDocCacheKey(raw string, limits svgpdf.Limits) svgDocCacheKey {
	return svgDocCacheKey{
		raw:           raw,
		maxNodes:      limits.MaxNodes,
		maxDepth:      limits.MaxDepth,
		maxStyleBytes: limits.MaxStyleBytes,
	}
}

type svgInflightParse struct {
	done chan struct{}
	doc  *svgpdf.Document
	err  error
}

// SVGDocCache is a bounded, concurrency-safe cache of immutable parsed SVG
// documents keyed by raw SVG markup and structural parse limits. Concurrent
// cold misses for the same key coalesce into a single parse, and once
// maxEntries is reached the oldest entry is evicted in FIFO ring order.
type SVGDocCache struct {
	mu         sync.RWMutex
	maxEntries int
	docs       map[svgDocCacheKey]*svgpdf.Document
	ring       []svgDocCacheKey
	evictIdx   int
	inflightMu sync.Mutex
	inflight   map[svgDocCacheKey]*svgInflightParse
}

// NewSVGDocCache creates a bounded SVG document cache. When maxEntries <= 0,
// a conservative default capacity is used.
func NewSVGDocCache(maxEntries int) *SVGDocCache {
	if maxEntries <= 0 {
		maxEntries = defaultSVGDocCacheCap
	}
	return &SVGDocCache{
		maxEntries: maxEntries,
		docs:       make(map[svgDocCacheKey]*svgpdf.Document),
		inflight:   make(map[svgDocCacheKey]*svgInflightParse),
	}
}

// Get returns a previously cached immutable SVG document for default limits.
func (c *SVGDocCache) Get(raw string) (*svgpdf.Document, bool) {
	return c.getWithLimits(raw, svgpdf.Limits{})
}

func (c *SVGDocCache) getWithLimits(raw string, limits svgpdf.Limits) (*svgpdf.Document, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	doc, ok := c.docs[makeSVGDocCacheKey(raw, limits)]
	c.mu.RUnlock()
	return doc, ok
}

// Put stores a parsed SVG document under default limits, evicting the oldest
// cached entry if maxEntries is reached.
func (c *SVGDocCache) Put(raw string, doc *svgpdf.Document) {
	c.putWithLimits(raw, svgpdf.Limits{}, doc)
}

func (c *SVGDocCache) putWithLimits(raw string, limits svgpdf.Limits, doc *svgpdf.Document) {
	if c == nil || doc == nil {
		return
	}
	key := makeSVGDocCacheKey(raw, limits)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.docs[key]; exists {
		c.docs[key] = doc
		return
	}
	if len(c.ring) < c.maxEntries {
		c.ring = append(c.ring, key)
		c.docs[key] = doc
		return
	}
	victim := c.ring[c.evictIdx]
	delete(c.docs, victim)
	c.ring[c.evictIdx] = key
	c.evictIdx = (c.evictIdx + 1) % c.maxEntries
	c.docs[key] = doc
}

func (c *SVGDocCache) loadOrParse(raw string, limits svgpdf.Limits, parseFn func() (*svgpdf.Document, error)) (*svgpdf.Document, error) {
	if c == nil {
		return parseFn()
	}
	if cached, ok := c.getWithLimits(raw, limits); ok {
		return cached, nil
	}
	key := makeSVGDocCacheKey(raw, limits)
	c.inflightMu.Lock()
	if cached, ok := c.getWithLimits(raw, limits); ok {
		c.inflightMu.Unlock()
		return cached, nil
	}
	if call, busy := c.inflight[key]; busy {
		c.inflightMu.Unlock()
		<-call.done
		return call.doc, call.err
	}
	call := &svgInflightParse{done: make(chan struct{})}
	c.inflight[key] = call
	c.inflightMu.Unlock()

	return c.executeInflightParse(key, limits, call, parseFn)
}

func (c *SVGDocCache) executeInflightParse(key svgDocCacheKey, limits svgpdf.Limits, call *svgInflightParse, parseFn func() (*svgpdf.Document, error)) (*svgpdf.Document, error) {
	func() {
		defer func() {
			if r := recover(); r != nil {
				if panicErr, ok := r.(error); ok {
					call.err = fmt.Errorf("panic parsing inline svg: %w", panicErr)
				} else {
					call.err = fmt.Errorf("panic parsing inline svg: %v", r)
				}
			}
			c.inflightMu.Lock()
			delete(c.inflight, key)
			close(call.done)
			c.inflightMu.Unlock()
		}()
		call.doc, call.err = parseFn()
		if call.err == nil && call.doc != nil {
			c.putWithLimits(key.raw, limits, call.doc)
		}
	}()
	return call.doc, call.err
}

// Len returns the number of cached SVG documents.
func (c *SVGDocCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	n := len(c.docs)
	c.mu.RUnlock()
	return n
}

func (e *PDFTextEngine) layoutSVGNode(node *pdfdom.ElemSVG, parentStyle PDFTextStyle, box PDFTextBox) (*textPlan, PDFTextMetrics, error) {
	if isDisplayNone(node) {
		return &textPlan{style: parentStyle, box: box, children: []*textPlan{}}, PDFTextMetrics{}, nil
	}
	style := parentStyle.Merge(node.ElementStyle())
	doc, err := e.parseSVGCached(node.RawMarkup)
	if err != nil {
		return nil, PDFTextMetrics{}, fmt.Errorf("parse inline svg: %w", err)
	}
	width, height, marginTop, marginBottom, err := resolveSVGDimensions(node, doc, box.Width)
	if err != nil {
		return nil, PDFTextMetrics{}, err
	}

	align := TextAlignLeft
	if raw, ok := node.Attribute("align"); ok {
		align = pdfdom.NormaliseTextAlign(raw)
	}
	x := alignedX(align, box.X, box.Width, width)
	y := box.Y + marginTop

	plan := &textPlan{
		style:      style,
		box:        PDFTextBox{X: x, Y: y, Width: width, Height: height, Fit: box.Fit},
		lineHeight: resolvedLineHeight(style),
		metrics:    PDFTextMetrics{Width: width, Height: marginTop + height + marginBottom, LineCount: 1},
		children:   []*textPlan{},
		svgRaw:     node.RawMarkup,
		svgDoc:     doc,
		svgWidth:   width,
		svgHeight:  height,
	}
	return plan, plan.metrics, nil
}

func (e *PDFTextEngine) parseSVGCached(raw string) (*svgpdf.Document, error) {
	if e.svgDocCache != nil {
		if cached, ok := e.svgDocCache[raw]; ok {
			return cached, nil
		}
	}
	doc, err := e.sharedSVGDocs.loadOrParse(raw, e.svgLimits, func() (*svgpdf.Document, error) {
		parsed, parseErr := svgpdf.ParseString(raw, e.svgLimits)
		if parseErr != nil {
			return nil, fmt.Errorf("parse inline svg: %w", parseErr)
		}
		return parsed, nil
	})
	if err != nil {
		return nil, err
	}
	if e.svgDocCache == nil {
		e.svgDocCache = make(map[string]*svgpdf.Document)
	}
	e.svgDocCache[raw] = doc
	return doc, nil
}

func resolveSVGDimensions(node *pdfdom.ElemSVG, doc *svgpdf.Document, availableWidth float64) (float64, float64, float64, float64, error) {
	intrinsicW, intrinsicH := doc.IntrinsicSize()
	aspect := 1.0
	if intrinsicW > 0 && intrinsicH > 0 {
		aspect = intrinsicW / intrinsicH
	}

	width := htmlLengthToFloat(node, "width")
	height := htmlLengthToFloat(node, "height")
	switch {
	case width > 0 && height > 0:
		// Both dimensions explicitly specified via HTML/CSS.
	case width > 0:
		height = width / aspect
	case height > 0:
		width = height * aspect
	default:
		width, height = intrinsicW, intrinsicH
		if availableWidth > 0 && width > availableWidth {
			width = availableWidth
			height = width / aspect
		}
	}

	width, height = clampDimensionsProportional(
		width, height,
		htmlLengthToFloat(node, "maxWidth", "max-width"),
		htmlLengthToFloat(node, "maxHeight", "max-height"),
	)

	if width <= 0 || height <= 0 {
		return 0, 0, 0, 0, fmt.Errorf("svg resolved to non-positive dimensions: %.2fx%.2f", width, height)
	}

	marginTop := htmlLengthToFloat(node, "marginTop", "margin-top")
	marginBottom := htmlLengthToFloat(node, "marginBottom", "margin-bottom")
	return width, height, marginTop, marginBottom, nil
}

func (e *PDFTextEngine) renderPlanSVG(ctx context.Context, plan *textPlan, shiftY float64) error {
	if plan.svgDoc == nil || plan.svgWidth <= 0 || plan.svgHeight <= 0 {
		return nil
	}
	cacheKey := svgTemplateKey{
		fontFace:  e.defaultStyle.FontFace,
		fontStyle: e.defaultStyle.FontStyle,
		raw:       plan.svgRaw,
	}
	tpl, ok := e.svgTplCache[cacheKey]
	if !ok {
		e.svgSeq++
		opts := svgpdf.Options{
			Limits:       e.svgLimits,
			TemplateName: fmt.Sprintf("InlineSVG-%d", e.svgSeq),
			DefaultFont:  svgpdf.FontSelection{Family: normalizeCSSFontFamily(e.defaultStyle.FontFace), Style: e.defaultStyle.FontStyle},
			ResolveFont:  svgFontResolver(e.defaultStyle),
			ImageLoader:  svgImageLoader(e.imageLoader),
			Warnf:        e.warningf,
		}
		var err error
		tpl, err = svgpdf.CreateTemplate(ctx, e.pdf, plan.svgDoc, opts)
		e.fontSet = false
		if err != nil {
			return fmt.Errorf("render inline svg: %w", err)
		}
		if e.svgTplCache == nil {
			e.svgTplCache = make(map[svgTemplateKey]gofpdf.Template)
		}
		e.svgTplCache[cacheKey] = tpl
	}
	e.pdf.UseTemplateScaled(tpl, gofpdf.PointType{X: plan.box.X, Y: plan.box.Y + shiftY}, gofpdf.SizeType{Wd: plan.svgWidth, Ht: plan.svgHeight})
	if err := e.pdf.Error(); err != nil {
		return fmt.Errorf("place inline svg template: %w", err)
	}
	return nil
}

func svgFontResolver(defaultStyle PDFTextStyle) svgpdf.FontResolver {
	baseFamily := normalizeCSSFontFamily(defaultStyle.FontFace)
	return func(family, weight, style string) (svgpdf.FontSelection, bool) {
		if !isCorePDFFont(baseFamily) {
			return svgpdf.FontSelection{Family: baseFamily, Style: defaultStyle.FontStyle}, true
		}
		resolvedFamily := baseFamily
		if strings.TrimSpace(family) != "" {
			if candidate := normalizeCSSFontFamily(family); isCorePDFFont(candidate) {
				resolvedFamily = candidate
			}
		}
		return svgpdf.FontSelection{Family: resolvedFamily, Style: svgFontStyleCode(weight, style)}, true
	}
}

func svgFontStyleCode(weight, style string) string {
	normalizedWeight, ok := templateload.NormalizeCSSFontWeight(weight)
	bold := ok && normalizedWeight == cssFontWeightBold
	italic := style == "italic" || style == "oblique"
	switch {
	case bold && italic:
		return "BI"
	case bold:
		return "B"
	case italic:
		return "I"
	default:
		return ""
	}
}

func svgImageLoader(loader ImageLoader) svgpdf.ImageLoader {
	if loader == nil {
		return nil
	}
	return func(href string) (svgpdf.ImageResource, error) {
		res, err := loader(href)
		if err != nil {
			return svgpdf.ImageResource{}, err
		}
		return svgpdf.ImageResource{
			Name:   res.Name,
			Type:   res.Type,
			Data:   res.Data,
			Width:  res.IntrinsicWidth,
			Height: res.IntrinsicHeight,
		}, nil
	}
}

func isCorePDFFont(family string) bool {
	switch strings.ToLower(strings.TrimSpace(family)) {
	case "helvetica", "arial", "courier", "times":
		return true
	default:
		return false
	}
}
