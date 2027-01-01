package csspdf

import (
	"context"
	"errors"
	"slices"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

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
		warnf("failed to render page-number template: %v", err)
		if !env.input.AllowPartialRender || isOperationalBoundaryError(err) {
			return &DiagnosticError{Code: diagnosticCode(err, DiagnosticTemplate), Stage: "page-number-template", Section: env.assets.Flow.PageNumber.Template, Page: page, Err: err}
		}
		return nil
	}
	if err := pdfrender.RenderDocTemplateOverlay(ctx, layout, elements); err != nil {
		warnf("failed to render page-number template flow on page %d/%d: %v", page, pageCount, err)
		if !env.input.AllowPartialRender {
			return &DiagnosticError{Code: DiagnosticLayout, Stage: "page-number-layout", Section: env.assets.Flow.PageNumber.Template, Page: page, Err: err}
		}
	}
	return nil
}

func handleMainFlowError(err error, input *RenderInput, warnf func(string, ...any)) error {
	if isOperationalBoundaryError(err) {
		return err
	}
	if fatalErr, ok := errors.AsType[*fatalFlowRenderError](err); ok {
		return fatalErr
	}
	if !input.AllowPartialRender || errors.Is(err, errI18nMacroExpansion) {
		return err
	}
	warnf("%v", err)
	return nil
}

func isOperationalBoundaryError(err error) bool {
	return errors.Is(err, ErrLimitExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
