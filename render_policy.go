package csspdf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

var errI18nMacroExpansion = errors.New("i18n macro expansion failed")

type i18nTemplateValueError struct {
	Path string
	Err  error
}

func (e *i18nTemplateValueError) Error() string {
	return fmt.Sprintf("path %s: %v", e.Path, e.Err)
}

func (e *i18nTemplateValueError) Unwrap() error {
	return e.Err
}

type fatalFlowRenderError struct {
	err error
}

func (e *fatalFlowRenderError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *fatalFlowRenderError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func isPageNumberTemplateDefined(assets Assets) bool {
	names, err := extractDefinedTemplateNames(templateSourcesInRenderOrder(assets))
	if err != nil {
		return true
	}
	return slices.Contains(names, assets.Flow.PageNumber.Template)
}

func configurePageNumberRenderer(ctx context.Context, env *flowRenderEnv, warnf func(string, ...any)) func() error {
	if env.layout.HasPageCounterMarginBoxes() && !env.pageNumberDefined {
		env.layout.SetPageNumRenderer(func(*pdfrender.LayoutPDF, int, int) {})
		return func() error { return nil }
	}
	var renderErr error
	env.layout.SetPageNumRenderer(func(layout *pdfrender.LayoutPDF, page, pageCount int) {
		if page <= 1 {
			return
		}
		if err := renderPageNumberOverlay(ctx, env, layout, page, pageCount, warnf); err != nil && renderErr == nil {
			renderErr = err
		}
	})
	return func() error { return renderErr }
}

func renderPageNumberOverlay(ctx context.Context, env *flowRenderEnv, layout *pdfrender.LayoutPDF, page, pageCount int, warnf func(string, ...any)) error {
	pageEnv := *env
	pageEnv.layout = layout
	elements, err := pageNumberTemplateFlowElementsPrepared(ctx, &pageEnv, page, pageCount)
	if err != nil {
		warnStructured(
			ctx, &env.input, warnf, "failed to render page-number template",
			[]slog.Attr{
				slog.String("template", env.assets.Flow.PageNumber.Template),
				slog.Int("page", page),
				slog.Int("page_count", pageCount),
				slog.Any("err", err),
			},
			"failed to render page-number template: %v", err,
		)
		if !env.input.AllowPartialRender || isOperationalBoundaryError(err) {
			return &DiagnosticError{Code: diagnosticCode(err, DiagnosticTemplate), Stage: "page-number-template", Section: env.assets.Flow.PageNumber.Template, Page: page, Err: err}
		}
		return nil
	}
	if err := pdfrender.RenderDocTemplateOverlay(ctx, layout, elements); err != nil {
		warnStructured(
			ctx, &env.input, warnf, "failed to render page-number template flow",
			[]slog.Attr{
				slog.String("template", env.assets.Flow.PageNumber.Template),
				slog.Int("page", page),
				slog.Int("page_count", pageCount),
				slog.Any("err", err),
			},
			"failed to render page-number template flow on page %d/%d: %v", page, pageCount, err,
		)
		if !env.input.AllowPartialRender || isOperationalBoundaryError(err) {
			return &DiagnosticError{Code: diagnosticCode(err, DiagnosticLayout), Stage: "page-number-layout", Section: env.assets.Flow.PageNumber.Template, Page: page, Err: err}
		}
	}
	return nil
}

func handleMainFlowError(ctx context.Context, err error, input *RenderInput, warnf func(string, ...any)) error {
	if isOperationalBoundaryError(err) {
		return err
	}
	if fatalErr, ok := errors.AsType[*fatalFlowRenderError](err); ok {
		return fatalErr
	}
	if !input.AllowPartialRender || errors.Is(err, errI18nMacroExpansion) {
		return err
	}
	warnStructured(ctx, input, warnf, "main flow partial render warning", []slog.Attr{slog.Any("err", err)}, "%v", err)
	return nil
}

func isOperationalBoundaryError(err error) bool {
	return errors.Is(err, ErrLimitExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
