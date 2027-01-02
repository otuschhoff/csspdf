package csspdf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/otuschhoff/csspdf/internal/flowrender"
	"github.com/otuschhoff/csspdf/internal/format"
	"github.com/otuschhoff/csspdf/internal/i18n"
	"github.com/otuschhoff/csspdf/internal/pdfrender"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

type renderArtifact struct {
	layout *pdfrender.LayoutPDF
}

type artifactBuilder struct {
	input  RenderInput
	limits RenderLimits
	warnf  func(string, ...any)
}

func buildArtifactContext(ctx context.Context, input *RenderInput, limits RenderLimits) (*renderArtifact, error) {
	builder := &artifactBuilder{input: *input, limits: limits, warnf: warningFunc(input)}
	assets, cssBundle, err := builder.prepareAssets(ctx)
	if err != nil {
		return nil, err
	}
	fonts, err := resolveLayoutFontRegistrations(ctx, input, limits)
	if err != nil {
		return nil, err
	}
	layout, err := builder.prepareLayout(ctx, cssBundle, fonts)
	if err != nil {
		return nil, err
	}
	sourceData, err := builder.prepareSourceData(assets)
	if err != nil {
		return nil, err
	}
	return builder.renderArtifact(ctx, layout, assets, cssBundle, sourceData)
}

func (b *artifactBuilder) prepareAssets(ctx context.Context) (Assets, *templateload.CSSBundle, error) {
	assets, err := resolveRenderAssetsContext(ctx, &b.input, b.limits)
	if err != nil {
		return Assets{}, nil, err
	}
	if err = validateCombinedSourceBudgets(assets, b.limits.SourceBytes); err != nil {
		return Assets{}, nil, err
	}
	effectiveHTML, err := effectiveTemplateHTML(assets)
	if err != nil {
		return Assets{}, nil, err
	}
	effectiveCSS, err := effectiveTemplateCSS(assets)
	if err != nil {
		return Assets{}, nil, err
	}
	if err = validateSourceSize("template HTML source bytes", effectiveHTML, b.limits.SourceBytes); err != nil {
		return Assets{}, nil, err
	}
	if err = validateSourceSize("template CSS source bytes", effectiveCSS, b.limits.SourceBytes); err != nil {
		return Assets{}, nil, err
	}
	b.warnResolvedCSS(ctx, assets)
	cssBundle, err := b.analyzeAndParseCSS(ctx, assets, effectiveCSS)
	if err != nil {
		return Assets{}, nil, err
	}
	assets.CSS = effectiveCSS
	return assets, cssBundle, nil
}

func (b *artifactBuilder) analyzeAndParseCSS(ctx context.Context, assets Assets, effectiveCSS string) (*templateload.CSSBundle, error) {
	if len(assets.CSSLayers) == 0 {
		bundle, err := templateload.ParseCSSBundle(effectiveCSS)
		if err != nil {
			return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "css-analysis", Layer: "legacy", Err: fmt.Errorf("analyze CSS support: %w", err)}
		}
		b.emitCSSSupportDiagnostics(ctx, bundle.SupportDiagnostics(), "legacy")
		return bundle, nil
	}
	for _, layer := range assets.CSSLayers {
		if err := b.warnUnsupportedCSSSource(ctx, layer.CSS, layer.Name); err != nil {
			return nil, err
		}
	}
	if err := b.warnUnsupportedCSSSource(ctx, assets.CSS, "legacy"); err != nil {
		return nil, err
	}
	bundle, err := templateload.ParseCSSBundle(effectiveCSS)
	if err != nil {
		return nil, &DiagnosticError{
			Code:  DiagnosticTemplate,
			Stage: "preparation",
			Err:   fmt.Errorf("failed to parse @page settings from template CSS: %w", err),
		}
	}
	return bundle, nil
}

func (b *artifactBuilder) warnUnsupportedCSSSource(ctx context.Context, cssText, layer string) error {
	diagnostics, err := AnalyzeCSSSupport(cssText)
	if err != nil {
		return &DiagnosticError{Code: DiagnosticTemplate, Stage: "css-analysis", Layer: layer, Err: err}
	}
	b.emitCSSSupportDiagnostics(ctx, diagnostics, layer)
	return nil
}

func (b *artifactBuilder) emitCSSSupportDiagnostics(ctx context.Context, diagnostics []CSSSupportDiagnostic, layer string) {
	for _, diagnostic := range diagnostics {
		warnStructured(
			ctx, &b.input, b.warnf, "unsupported CSS property ignored",
			[]slog.Attr{
				slog.String("code", diagnostic.Code),
				slog.String("layer", layer),
				slog.String("property", diagnostic.Property),
				slog.String("selector", diagnostic.Selector),
			},
			"%s layer=%s property=%s selector=%s", diagnostic.Code, layer, diagnostic.Property, diagnostic.Selector,
		)
	}
}

func (b *artifactBuilder) warnResolvedCSS(ctx context.Context, assets Assets) {
	hasLayers := len(assets.CSSLayers) > 0
	hasLegacy := strings.TrimSpace(assets.CSS) != ""
	if hasLayers {
		order := formatResolvedCSSLayers(assets.CSSLayers, hasLegacy)
		warnStructured(
			ctx, &b.input, b.warnf, "resolved CSS layer order",
			[]slog.Attr{slog.String("order", order)},
			"resolved CSS layer order (low->high): %s", order,
		)
	}
	if hasLayers && hasLegacy {
		warnStructured(
			ctx, &b.input, b.warnf, "CSSLayers and legacy CSS both set",
			[]slog.Attr{slog.Bool("legacy_final_layer", true)},
			"both CSSLayers and legacy CSS are set; legacy CSS is applied as the final implicit layer",
		)
	}
}

func (b *artifactBuilder) prepareLayout(ctx context.Context, cssBundle *templateload.CSSBundle, fonts []pdfrender.FontRegistration) (*pdfrender.LayoutPDF, error) {
	defaultPage, firstPage, err := resolveEffectivePageSettingsFromBundle(&b.input, cssBundle)
	if err != nil {
		return nil, err
	}
	locale := defaultString(b.input.DefaultLocale, DefaultLocale)
	i18nInst, err := resolveI18nInputContext(ctx, locale, &b.input, b.limits)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize i18n: %w", err)
	}
	layout, err := newRenderLayout(ctx, &b.input, b.limits, defaultPage, firstPage, i18nInst, fonts, nil, nil)
	if err != nil {
		return nil, err
	}
	if len(cssBundle.MarginBoxes) > 0 {
		layout.SetPageMarginBoxes(cssBundle.MarginBoxes)
	}
	return layout, nil
}

func newRenderLayout(ctx context.Context, input *RenderInput, limits RenderLimits, defaultPage, firstPage templateload.PageSettings, i18nInst *i18n.I18n, fonts []pdfrender.FontRegistration, svgCache *pdfrender.SVGDocCache, imgCache *imageResourceCache) (*pdfrender.LayoutPDF, error) {
	currencyCode := defaultString(input.DefaultCurrencyCode, DefaultCurrencyCode)
	var metadataTime time.Time
	if input.Now != nil {
		metadataTime = input.Now()
	}
	layout, err := pdfrender.NewLayoutPDFWithOptions(ctx, defaultPage, firstPage, i18nInst, format.New(i18nInst, currencyCode), pdfrender.LayoutOptions{
		FontRegistrations: fonts, ImageSearchDirs: resolveImageSearchDirs(input),
		ImageLoader: boundedImageLoaderWithCache(ctx, input, limits, imgCache), StrictRenderErrors: !input.AllowPartialRender,
		MaxPages: limits.Pages,
		SVGLimits: svgpdf.Limits{
			MaxNodes:       limits.Nodes,
			MaxDepth:       limits.Depth,
			MaxImageBytes:  limits.ImageBytes,
			MaxImagePixels: limits.ImagePixels,
		},
		SVGDocCache:       svgCache,
		TemplateFactories: legacyProfileTemplateFactories(), MetadataTime: metadataTime,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize PDF layout: %w", err)
	}
	return layout, nil
}

func defaultString(value, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}

func (b *artifactBuilder) prepareSourceData(assets Assets) (map[string]any, error) {
	source := b.input.SourceData
	if source == nil {
		source = assets.SourceData
	}
	if source == nil {
		return nil, errors.New("source data is required")
	}
	data, err := asJSONObjectWithLimit(source, b.limits.SourceBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to build source JSON payload: %w", err)
	}
	return data, nil
}

func (b *artifactBuilder) renderArtifact(ctx context.Context, layout *pdfrender.LayoutPDF, assets Assets, cssBundle *templateload.CSSBundle, sourceData map[string]any) (*renderArtifact, error) {
	stylesheet, err := cssBundle.CompileStylesheet()
	if err != nil {
		return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "flow-preparation", Err: fmt.Errorf("prepare flow stylesheet: %w", err)}
	}
	prepared := flowrender.PrepareFlowWithStylesheet(templateSourcesInRenderOrder(assets), stylesheet)
	var pageNumDefined bool
	if layout.HasPageCounterMarginBoxes() {
		pageNumDefined = isPageNumberTemplateDefined(assets)
	}
	return b.renderArtifactWithPrepared(ctx, layout, assets, prepared, sourceData, pageNumDefined)
}

func (b *artifactBuilder) renderArtifactWithPrepared(ctx context.Context, layout *pdfrender.LayoutPDF, assets Assets, prepared *flowrender.PreparedFlow, sourceData map[string]any, pageNumDefined bool) (*renderArtifact, error) {
	layout.SetWarningFunc(b.warnf)
	layout.StartFlow()
	layout.SetDeferFlowPageNum(true)
	complexity := &flowrender.ComplexityBudget{}
	env := &flowRenderEnv{
		limits:            b.limits,
		complexity:        complexity,
		prepared:          prepared,
		layout:            layout,
		assets:            assets,
		source:            sourceData,
		input:             b.input,
		warnf:             b.warnf,
		pageNumberDefined: pageNumDefined,
	}
	pageNumberRenderError := configurePageNumberRenderer(ctx, env, b.warnf)
	if err := layout.BeginPage(ctx, 1); err != nil {
		return nil, fmt.Errorf("begin first PDF page: %w", err)
	}
	if err := renderMainFlowPrepared(ctx, env); err != nil {
		if policyErr := handleMainFlowError(ctx, err, &b.input, b.warnf); policyErr != nil {
			return nil, policyErr
		}
	}
	if layout.TotalPages() < layout.PDF.PageNo() {
		layout.EnsureTotalPagesAtLeast(layout.PDF.PageNo())
	}
	if err := layout.RenderFinalFlowPageNums(ctx); err != nil {
		return nil, fmt.Errorf("render final page numbers: %w", err)
	}
	if err := pageNumberRenderError(); err != nil {
		return nil, err
	}
	return &renderArtifact{layout: layout}, nil
}

func validateCombinedSourceBudgets(assets Assets, limit int64) error {
	if actual, exceeded := combinedHTMLSourceBytes(assets, limit); exceeded {
		return &BudgetError{Stage: "template HTML source bytes", Limit: limit, Actual: actual}
	}
	if actual, exceeded := combinedCSSSourceBytes(assets, limit); exceeded {
		return &BudgetError{Stage: "template CSS source bytes", Limit: limit, Actual: actual}
	}
	return nil
}

func validateSourceSize(stage, source string, limit int64) error {
	if int64(len(source)) > limit {
		return &BudgetError{Stage: stage, Limit: limit, Actual: int64(len(source))}
	}
	return nil
}

func combinedHTMLSourceBytes(assets Assets, limit int64) (int64, bool) {
	var total int64
	for _, layer := range assets.HTMLLayers {
		total = addSaturatedInt64(total, int64(len(layer.HTML)))
	}
	total = addSaturatedInt64(total, int64(len(assets.HTML)))
	return total, total > limit
}

func combinedCSSSourceBytes(assets Assets, limit int64) (int64, bool) {
	var total int64
	for _, layer := range assets.CSSLayers {
		total = addSaturatedInt64(total, int64(len(layer.CSS)))
	}
	total = addSaturatedInt64(total, int64(len(assets.CSS)))
	return total, total > limit
}

func addSaturatedInt64(a, b int64) int64 {
	if b > math.MaxInt64-a {
		return math.MaxInt64
	}
	return a + b
}

func formatResolvedCSSLayers(layers []CSSLayer, hasLegacyCSS bool) string {
	if len(layers) == 0 {
		if hasLegacyCSS {
			return "legacy-css"
		}
		return "none"
	}
	parts := make([]string, 0, len(layers)+1)
	for idx, layer := range layers {
		name := strings.TrimSpace(layer.Name)
		if name == "" {
			name = fmt.Sprintf("layer-%d", idx+1)
		}
		parts = append(parts, name)
	}
	if hasLegacyCSS {
		parts = append(parts, "legacy-css")
	}
	return strings.Join(parts, " -> ")
}
