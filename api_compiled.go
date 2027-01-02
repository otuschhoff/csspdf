package csspdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/otuschhoff/csspdf/internal/flowrender"
	"github.com/otuschhoff/csspdf/internal/i18n"
	"github.com/otuschhoff/csspdf/internal/pdfrender"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

// CompiledAssets holds pre-parsed templates, CSS selectors, @page settings,
// i18n translations, and resolved font registrations so a single
// template/stylesheet configuration can be rendered concurrently across many
// payloads without repeating compilation.
type CompiledAssets struct {
	input             RenderInput
	limits            RenderLimits
	assets            Assets
	prepared          *flowrender.PreparedFlow
	fonts             []pdfrender.FontRegistration
	i18n              *i18n.I18n
	defaultPage       templateload.PageSettings
	firstPage         templateload.PageSettings
	marginBoxes       []templateload.PageMarginBoxRule
	pageNumberDefined bool
	svgDocCache       *pdfrender.SVGDocCache
	imageCache        *imageResourceCache
	warnf             func(string, ...any)
}

// CompileAssets compiles HTML templates, CSS rules, @page settings, i18n, and
// fonts once for concurrent reuse.
func CompileAssets(input RenderInput) (*CompiledAssets, error) { //nolint:gocritic // public API value parameter preserved for compatibility
	return CompileAssetsContext(context.Background(), input)
}

// CompileAssetsContext compiles HTML templates, CSS rules, @page settings,
// i18n, and fonts once with cancellation support for concurrent reuse.
func CompileAssetsContext(ctx context.Context, input RenderInput) (*CompiledAssets, error) { //nolint:gocritic // public API value parameter preserved for compatibility
	if ctx == nil {
		return nil, errors.New("compile context is required")
	}
	limits, err := normalizeRenderLimits(input.Limits)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, fmt.Errorf("compile canceled: %w", err)
	}
	var compiled *CompiledAssets
	if recErr := runWithPanicRecovery(func() error {
		var buildErr error
		compiled, buildErr = compileAssetsInternal(ctx, &input, limits)
		return buildErr
	}); recErr != nil {
		return nil, recErr
	}
	return compiled, nil
}

func compileAssetsInternal(ctx context.Context, input *RenderInput, limits RenderLimits) (*CompiledAssets, error) {
	warnf := warningFunc(input)
	builder := &artifactBuilder{input: *input, limits: limits, warnf: warnf}
	assets, cssBundle, err := builder.prepareAssets(ctx)
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
	}
	fonts, err := resolveLayoutFontRegistrations(ctx, input, limits)
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
	}
	defaultPage, firstPage, err := resolveEffectivePageSettingsFromBundle(input, cssBundle)
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
	}

	locale := defaultString(input.DefaultLocale, DefaultLocale)
	i18nInst, err := resolveI18nInputContext(ctx, locale, input, limits)
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", fmt.Errorf("failed to initialize i18n: %w", err))
	}

	stylesheet, err := cssBundle.CompileStylesheet()
	if err != nil {
		return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "flow-preparation", Err: fmt.Errorf("prepare flow stylesheet: %w", err)}
	}
	prepared := flowrender.PrepareFlowWithStylesheet(templateSourcesInRenderOrder(assets), stylesheet)
	funcs, staticFuncs := buildSectionFuncMap(input, locale, locale)
	pageNumberDefined, warmErr := prepared.WarmTemplates(funcs, staticFuncs, assets.Flow.PageNumber.Template)
	if warmErr != nil {
		if !input.AllowPartialRender {
			return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "flow-preparation", Err: warmErr}
		}
		pageNumberDefined = isPageNumberTemplateDefined(assets)
	}
	return &CompiledAssets{
		input:             *input,
		limits:            limits,
		assets:            assets,
		prepared:          prepared,
		fonts:             fonts,
		i18n:              i18nInst,
		defaultPage:       defaultPage,
		firstPage:         firstPage,
		marginBoxes:       cssBundle.MarginBoxes,
		pageNumberDefined: pageNumberDefined,
		svgDocCache:       pdfrender.NewSVGDocCache(0),
		imageCache:        newImageResourceCacheForResolver(input.ResourceResolver),
		warnf:             warnf,
	}, nil
}

// RenderToWriterContext renders sourceData using pre-compiled assets and writes
// the resulting PDF to out. It is safe to call concurrently from multiple
// goroutines.
func (c *CompiledAssets) RenderToWriterContext(ctx context.Context, sourceData any, out io.Writer) error {
	if c == nil {
		return errors.New("compiled assets cannot be nil")
	}
	if out == nil {
		return errors.New("output writer is required")
	}
	if ctx == nil {
		return errors.New("render context is required")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("render canceled before preparation: %w", err)
	}
	return runWithPanicRecovery(func() error {
		artifact, err := c.buildArtifact(ctx, sourceData)
		if err != nil {
			return diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("render canceled before emission: %w", ctxErr)
		}
		if emitErr := emitArtifactContext(ctx, artifact, out, c.limits.OutputBytes); emitErr != nil {
			return diagnostic(diagnosticCode(emitErr, DiagnosticOutput), "emission", emitErr)
		}
		return nil
	})
}

// RenderToBytesContext renders sourceData using pre-compiled assets and returns
// the resulting PDF bytes. It is safe to call concurrently from multiple
// goroutines.
func (c *CompiledAssets) RenderToBytesContext(ctx context.Context, sourceData any) ([]byte, error) {
	var buf bytes.Buffer
	if err := c.RenderToWriterContext(ctx, sourceData, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (c *CompiledAssets) buildArtifact(ctx context.Context, sourceData any) (*renderArtifact, error) {
	input := c.input
	input.SourceData = sourceData
	warnf := c.warnf
	if warnf == nil {
		warnf = warningFunc(&input)
	}
	builder := &artifactBuilder{input: input, limits: c.limits, warnf: warnf}

	layout, err := newRenderLayout(ctx, &input, c.limits, c.defaultPage, c.firstPage, c.i18n, c.fonts, c.svgDocCache, c.imageCache)
	if err != nil {
		return nil, err
	}
	if len(c.marginBoxes) > 0 {
		layout.SetPageMarginBoxes(c.marginBoxes)
	}
	sourceObj, err := builder.prepareSourceData(c.assets)
	if err != nil {
		return nil, err
	}
	return builder.renderArtifactWithPrepared(ctx, layout, c.assets, c.prepared, sourceObj, c.pageNumberDefined)
}
