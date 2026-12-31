package csspdf

import (
	"context"
	"errors"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

func configurePageNumberRenderer(ctx context.Context, env flowRenderEnv, warnf func(string, ...any)) func() error {
	var renderErr error
	if env.layout.HasPageCounterMarginBoxes() {
		if names, err := extractDefinedTemplateNames(templateSourcesInRenderOrder(env.assets)); err == nil {
			defined := false
			for _, n := range names {
				if n == env.assets.Flow.PageNumber.Template {
					defined = true
					break
				}
			}
			if !defined {
				env.layout.SetPageNumRenderer(func(*pdfrender.LayoutPDF, int, int) {})
				return func() error { return nil }
			}
		}
	}
	env.layout.SetPageNumRenderer(func(layout *pdfrender.LayoutPDF, page, pageCount int) {
		if page <= 1 {
			return
		}
		pageEnv := env
		pageEnv.layout = layout
		elements, err := pageNumberTemplateFlowElementsPrepared(ctx, pageEnv, page, pageCount)
		if err != nil {
			if (!env.input.AllowPartialRender || isOperationalBoundaryError(err)) && renderErr == nil {
				renderErr = &DiagnosticError{Code: diagnosticCode(err, DiagnosticTemplate), Stage: "page-number-template", Section: env.assets.Flow.PageNumber.Template, Page: page, Err: err}
			}
			warnf("failed to render page-number template: %v", err)
			return
		}
		if err := pdfrender.RenderDocTemplateOverlay(layout, elements); err != nil {
			if !env.input.AllowPartialRender && renderErr == nil {
				renderErr = &DiagnosticError{Code: DiagnosticLayout, Stage: "page-number-layout", Section: env.assets.Flow.PageNumber.Template, Page: page, Err: err}
			}
			warnf("failed to render page-number template flow on page %d/%d: %v", page, pageCount, err)
		}
	})
	return func() error { return renderErr }
}

func handleMainFlowError(err error, input RenderInput, warnf func(string, ...any)) error {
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
