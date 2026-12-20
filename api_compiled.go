package csspdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/otuschhoff/csspdf/internal/flowrender"
	"github.com/otuschhoff/csspdf/internal/format"
	"github.com/otuschhoff/csspdf/internal/pdfrender"
	"github.com/otuschhoff/csspdf/internal/svgpdf"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

// CompiledAssets holds pre-parsed templates, CSS selectors, @page settings, and
// resolved font registrations so a single template/stylesheet configuration can
// be rendered concurrently across many payloads without repeating compilation.
type CompiledAssets struct {
	input       RenderInput
	limits      RenderLimits
	assets      Assets
	prepared    *flowrender.PreparedFlow
	fonts       []pdfrender.FontRegistration
	defaultPage templateload.PageSettings
	firstPage   templateload.PageSettings
}

// CompileAssets compiles HTML templates, CSS rules, @page settings, and fonts
// once for concurrent reuse.
func CompileAssets(input RenderInput) (*CompiledAssets, error) {
	return CompileAssetsContext(context.Background(), input)
}

// CompileAssetsContext compiles HTML templates, CSS rules, @page settings, and
// fonts once with cancellation support for concurrent reuse.
func CompileAssetsContext(ctx context.Context, input RenderInput) (*CompiledAssets, error) {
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
	builder := &artifactBuilder{ctx: ctx, input: input, limits: limits, warnf: warningFunc(input)}
	assets, err := builder.prepareAssets()
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
	}
	fonts, err := resolveLayoutFontRegistrations(ctx, input, limits)
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
	}
	width, height, err := resolvePageDimensions(input)
	if err != nil {
		return nil, diagnostic(diagnosticCode(err, DiagnosticInvalidInput), "preparation", err)
	}
	defaults := templateload.PageSettings{Width: width, Height: height, Margins: toInternalPageMargins(input.DefaultMargins)}
	defaultPage, firstPage, err := templateload.ParseCSSPageSettings(assets.CSS, defaults, templateload.ParseLengthValue)
	if err != nil {
		return nil, diagnostic(DiagnosticTemplate, "preparation", fmt.Errorf("failed to parse @page settings from template CSS: %w", err))
	}
	setPageDimensions(&defaultPage, width, height)
	setPageDimensions(&firstPage, width, height)

	prepared, err := flowrender.PrepareFlow(templateSourcesInRenderOrder(assets), assets.CSS)
	if err != nil {
		return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "flow-preparation", Err: err}
	}
	return &CompiledAssets{
		input:       input,
		limits:      limits,
		assets:      assets,
		prepared:    prepared,
		fonts:       fonts,
		defaultPage: defaultPage,
		firstPage:   firstPage,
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
	builder := &artifactBuilder{ctx: ctx, input: input, limits: c.limits, warnf: warningFunc(input)}

	locale := defaultString(input.DefaultLocale, DefaultLocale)
	currencyCode := defaultString(input.DefaultCurrencyCode, DefaultCurrencyCode)
	i18nInst, err := resolveI18nInputContext(ctx, locale, input, c.limits)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize i18n: %w", err)
	}
	var metadataTime time.Time
	if input.Now != nil {
		metadataTime = input.Now()
	}
	layout, err := pdfrender.NewLayoutPDFWithOptions(c.defaultPage, c.firstPage, i18nInst, format.New(i18nInst, currencyCode), pdfrender.LayoutOptions{
		FontRegistrations: c.fonts, ImageSearchDirs: resolveImageSearchDirs(input),
		ImageLoader: confinedImageLoader(ctx, input, c.limits), StrictRenderErrors: !input.AllowPartialRender,
		Context: ctx, MaxPages: c.limits.Pages,
		SVGLimits: svgpdf.Limits{
			MaxNodes:       c.limits.Nodes,
			MaxDepth:       c.limits.Depth,
			MaxImageBytes:  c.limits.ImageBytes,
			MaxImagePixels: c.limits.ImagePixels,
		},
		TemplateFactories: legacyProfileTemplateFactories(), MetadataTime: metadataTime,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize PDF layout: %w", err)
	}
	sourceObj, err := builder.prepareSourceData(c.assets)
	if err != nil {
		return nil, err
	}
	return builder.renderArtifactWithPrepared(layout, c.assets, c.prepared, sourceObj)
}
