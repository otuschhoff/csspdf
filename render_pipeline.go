package csspdf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/otuschhoff/csspdf/internal/flowrender"
	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/pdfrender"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func emitArtifactContext(ctx context.Context, artifact *renderArtifact, out io.Writer, outputLimit int64) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("render canceled before emission: %w", err)
		}
	}
	if artifact == nil || artifact.layout == nil || artifact.layout.PDF == nil {
		return errors.New("render artifact PDF layout is nil")
	}
	if out == nil {
		return errors.New("output writer is required")
	}
	remaining := outputLimit
	if outputLimit <= 0 {
		remaining = math.MaxInt64
	}
	limited := &budgetWriter{writer: out, remaining: remaining, limit: outputLimit, stage: "PDF output bytes", ctx: ctx}
	if err := artifact.layout.PDF.Output(limited); err != nil {
		return fmt.Errorf("failed to output PDF: %w", err)
	}
	return nil
}

type flowRenderEnv struct {
	limits            RenderLimits
	complexity        *flowrender.ComplexityBudget
	prepared          *flowrender.PreparedFlow
	layout            *pdfrender.LayoutPDF
	assets            Assets
	source            map[string]any
	input             RenderInput
	warnf             func(string, ...any)
	pageNumberDefined bool
}

func (env *flowRenderEnv) resolvedWarnf() func(string, ...any) {
	if env.warnf != nil {
		return env.warnf
	}
	return warningFunc(&env.input)
}

func renderMainFlow(renderCtx context.Context, limits RenderLimits, complexity *flowrender.ComplexityBudget, layout *pdfrender.LayoutPDF, assets Assets, source map[string]any, input *RenderInput) error {
	if source != nil {
		normalized, err := asJSONObject(source)
		if err != nil {
			return err
		}
		source = normalized
	}
	prepared, err := flowrender.PrepareFlow(templateSourcesInRenderOrder(assets), assets.CSS)
	if err != nil {
		return fmt.Errorf("prepare main flow: %w", err)
	}
	return renderMainFlowPrepared(renderCtx, &flowRenderEnv{
		limits:     limits,
		complexity: complexity,
		prepared:   prepared,
		layout:     layout,
		assets:     assets,
		source:     source,
		input:      *input,
		warnf:      warningFunc(input),
	})
}

func renderMainFlowPrepared(renderCtx context.Context, env *flowRenderEnv) error {
	tctx := &transformContext{
		Layout: env.layout,
		Source: env.source,
		Input:  env.input,
		Limits: env.limits,
	}
	for _, section := range env.assets.Flow.MainFlow {
		if err := renderMainFlowSection(renderCtx, env, section, tctx); err != nil {
			return err
		}
	}
	return nil
}

func renderMainFlowSection(renderCtx context.Context, env *flowRenderEnv, section Section, tctx *transformContext) error {
	if err := renderCtx.Err(); err != nil {
		return fmt.Errorf("render canceled before section %q: %w", section.Template, err)
	}
	jsonData, err := buildSectionJSONPayload(renderCtx, section, tctx)
	if err != nil {
		return err
	}
	funcs, staticFuncs := buildSectionFuncMap(&env.input, strings.TrimSpace(env.input.DefaultLocale), requiredString(jsonData, "locale"))

	elements, err := env.prepared.Build(renderCtx, section.Template, jsonData, funcs, flowrender.BuildOptions{
		MaxTemplateOutputBytes: env.limits.TemplateOutputBytes, MaxNodes: env.limits.Nodes, MaxDepth: env.limits.Depth, MaxRows: env.limits.Rows, Complexity: env.complexity,
		AllowInvalidAttributes: env.input.AllowPartialRender, StaticFuncs: staticFuncs, Warnf: env.resolvedWarnf(),
	})
	if err != nil {
		return classifySectionBuildError(section.Template, err)
	}
	if err := pdfrender.RenderDocTemplateFlow(renderCtx, env.layout, elements); err != nil {
		if pageLimit, ok := errors.AsType[*pdfrender.PageLimitError](err); ok {
			return &BudgetError{Stage: "pages", Limit: int64(pageLimit.Limit), Actual: int64(pageLimit.Requested)}
		}
		return &fatalFlowRenderError{err: &DiagnosticError{Code: DiagnosticLayout, Stage: "layout", Section: section.Template, Err: err}}
	}
	return nil
}

func buildSectionJSONPayload(ctx context.Context, section Section, tctx *transformContext) (map[string]any, error) {
	payload, err := transformSectionPayload(ctx, section, tctx)
	if err != nil {
		if _, ok := errors.AsType[*DiagnosticError](err); ok {
			return nil, err
		}
		return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "payload", Section: section.Template, Err: err}
	}
	jsonData, err := normalizeSectionPayload(payload)
	if err != nil {
		return nil, &DiagnosticError{Code: DiagnosticTemplate, Stage: "payload", Section: section.Template, Err: err}
	}
	return jsonData, nil
}

func classifySectionBuildError(sectionName string, err error) error {
	if budgetErr, ok := asFlowBuildBudgetError(err); ok {
		return budgetErr
	}
	return &DiagnosticError{Code: diagnosticCode(err, DiagnosticTemplate), Stage: "template", Section: sectionName, Err: err}
}

func asFlowBuildBudgetError(err error) (*BudgetError, bool) {
	if outputLimit, ok := errors.AsType[*templateload.OutputLimitError](err); ok {
		return &BudgetError{Stage: "template output bytes", Limit: outputLimit.Limit, Actual: outputLimit.Actual}, true
	}
	if complexityLimit, ok := errors.AsType[*flowrender.ComplexityLimitError](err); ok {
		return &BudgetError{Stage: complexityLimit.Kind, Limit: int64(complexityLimit.Limit), Actual: int64(complexityLimit.Actual)}, true
	}
	return nil, false
}

func pageNumberTemplateFlowElements(renderCtx context.Context, limits RenderLimits, complexity *flowrender.ComplexityBudget, layout *pdfrender.LayoutPDF, assets Assets, source map[string]any, page, total int, input *RenderInput) error {
	if source != nil {
		normalized, err := asJSONObject(source)
		if err != nil {
			return err
		}
		source = normalized
	}
	prepared, err := flowrender.PrepareFlow(templateSourcesInRenderOrder(assets), assets.CSS)
	if err != nil {
		return fmt.Errorf("prepare page-number flow: %w", err)
	}
	_, err = pageNumberTemplateFlowElementsPrepared(renderCtx, &flowRenderEnv{
		limits:     limits,
		complexity: complexity,
		prepared:   prepared,
		layout:     layout,
		assets:     assets,
		source:     source,
		input:      *input,
		warnf:      warningFunc(input),
	}, page, total)
	return err
}

func pageNumberTemplateFlowElementsPrepared(renderCtx context.Context, env *flowRenderEnv, page, total int) ([]pdfdom.PDFElementNode, error) {
	payload, err := transformSectionPayload(renderCtx, env.assets.Flow.PageNumber, &transformContext{
		Layout: env.layout, Source: env.source, Page: page, Total: total, Input: env.input, Limits: env.limits,
	})
	if err != nil {
		return nil, err
	}
	data, err := normalizeSectionPayload(payload)
	if err != nil {
		return nil, err
	}
	funcs, staticFuncs := buildSectionFuncMap(&env.input, env.layout.I18n.Locale(), requiredString(data, "locale"))

	elements, err := env.prepared.Build(renderCtx, env.assets.Flow.PageNumber.Template, data, funcs, flowrender.BuildOptions{
		MaxTemplateOutputBytes: env.limits.TemplateOutputBytes, MaxNodes: env.limits.Nodes, MaxDepth: env.limits.Depth, MaxRows: env.limits.Rows, Complexity: env.complexity,
		AllowInvalidAttributes: env.input.AllowPartialRender, StaticFuncs: staticFuncs, Warnf: env.resolvedWarnf(),
	})
	if err != nil {
		if budgetErr, ok := asFlowBuildBudgetError(err); ok {
			return nil, budgetErr
		}
		return nil, fmt.Errorf("build page-number template %q: %w", env.assets.Flow.PageNumber.Template, err)
	}
	return elements, nil
}
