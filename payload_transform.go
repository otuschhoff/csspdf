package csspdf

import (
	"bytes"
	"context"
	"fmt"
	htmltmpl "html/template"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
)

const (
	payloadKeySource = "Source"
	payloadKeyI18n   = "i18n"
	payloadKeyLocale = "locale"
	payloadKeyPage   = "page"
)

type transformContext struct {
	Layout            *pdfrender.LayoutPDF
	Source            map[string]any
	Page              int
	Total             int
	Input             RenderInput
	Limits            RenderLimits
	cachedPageValid   bool
	cachedPageState   pdfrender.PageStateSnapshot
	cachedRawPageMap  map[string]any
	cachedNormPageMap map[string]any
}

func transformSectionPayload(ctx context.Context, section Section, tctx *transformContext) (map[string]any, error) {
	switch section.Transformer {
	case defaultSectionTransformer:
		return transformGenericSection(ctx, section, tctx)
	default:
		return nil, fmt.Errorf("unknown section transformer %q", section.Transformer)
	}
}

func transformGenericSection(ctx context.Context, section Section, tctx *transformContext) (map[string]any, error) {
	payload := make(map[string]any, 6)
	if section.Payload.IncludeSource {
		payload[payloadKeySource] = tctx.Source
	}
	payload[payloadKeyPage] = buildImplicitPagePayload(tctx, sectionMutatesRootKey(section, payloadKeyPage))
	for path, value := range section.Payload.Static {
		setNestedValue(payload, path, value)
	}
	for path, runtimeExpr := range section.Payload.Runtime {
		value, rtErr := resolveRuntimeValue(runtimeExpr, tctx)
		if rtErr != nil {
			return nil, rtErr
		}
		setNestedValue(payload, path, value)
	}

	locale := resolvePayloadLocale(section.Payload.LocalePath, tctx)
	payload[payloadKeyLocale] = locale

	if tctx.Layout != nil && tctx.Layout.I18n != nil {
		i18nData, i18nErr := buildSectionI18nPayload(ctx, section, tctx, payload, locale)
		if i18nErr != nil {
			return nil, i18nErr
		}
		payload[payloadKeyI18n] = i18nData
	}
	return payload, nil
}

func sectionMutatesRootKey(section Section, rootKey string) bool {
	prefix := rootKey + "."
	for path := range section.Payload.Static {
		if path == rootKey || strings.HasPrefix(path, prefix) {
			return true
		}
	}
	for path := range section.Payload.Runtime {
		if path == rootKey || strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func buildSectionI18nPayload(ctx context.Context, section Section, tctx *transformContext, payload map[string]any, locale string) (map[string]any, error) {
	vars := extractStringVarsFromSourcePaths(tctx.Source, section.Payload.I18nVars)
	i18nData := tctx.Layout.I18n.ReadOnlyTemplateData(vars)
	if !tctx.Input.EnableI18nTemplateMacros {
		return i18nData, nil
	}
	macroPayload, err := normalizeSectionPayload(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to normalize macro payload: %w", err)
	}
	funcs := buildFuncMap(&tctx.Input, strings.TrimSpace(tctx.Input.DefaultLocale), locale)
	rendered, err := renderI18nTemplateNodeWithOptions(ctx, i18nData, funcs, map[string]any{
		payloadKeySource: tctx.Source, "Payload": macroPayload, payloadKeyLocale: locale,
	}, tctx.Limits.TemplateOutputBytes)
	if err != nil {
		return nil, &DiagnosticError{Code: diagnosticCode(err, DiagnosticTemplate), Stage: "i18n-template", Section: section.Template, Err: fmt.Errorf("%w: %w", errI18nMacroExpansion, err)}
	}
	renderedMap, ok := rendered.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected rendered i18n payload type %T", rendered)
	}
	return renderedMap, nil
}

func buildImplicitPagePayload(ctx *transformContext, mutable bool) map[string]any {
	if ctx.Layout != nil {
		if mutable {
			return ctx.Layout.PageTemplateData(ctx.Page, ctx.Total)
		}
		state := ctx.Layout.PageTemplateState(ctx.Page, ctx.Total)
		if ctx.cachedPageValid && ctx.cachedPageState == state && ctx.cachedRawPageMap != nil {
			return ctx.cachedRawPageMap
		}
		raw := ctx.Layout.PageTemplateData(ctx.Page, ctx.Total)
		ctx.cachedPageValid = true
		ctx.cachedPageState = state
		ctx.cachedRawPageMap = raw
		ctx.cachedNormPageMap = nil
		return raw
	}
	orientation := strings.ToLower(strings.TrimSpace(ctx.Input.PageOrientation))
	if orientation == "" {
		orientation = PageOrientationPortrait
	}
	return map[string]any{
		"pageNumber": ctx.Page, "pageNumberTotal": ctx.Total, "width": ctx.Input.PageWidth,
		"height": ctx.Input.PageHeight, "orientation": orientation, "marginLeft": 0.0,
		"marginRight": 0.0, "marginTop": 0.0, "marginBottom": 0.0, "contentX": 0.0,
		"contentY": 0.0, "contentWidth": 0.0, "contentHeight": 0.0, "contentBottom": 0.0,
	}
}

func (ctx *transformContext) normalizePayload(payload map[string]any, section Section) (map[string]any, error) {
	if ctx == nil || ctx.Layout == nil || sectionMutatesRootKey(section, payloadKeyPage) || !ctx.cachedPageValid {
		return normalizeSectionPayload(payload)
	}
	if ctx.cachedNormPageMap == nil {
		normPage, err := normalizePageSnapshot(ctx.cachedPageState)
		if err != nil {
			return nil, err
		}
		ctx.cachedNormPageMap = normPage
	}
	out := make(map[string]any, len(payload))
	for key, val := range payload {
		switch key {
		case payloadKeyPage:
			out[key] = ctx.cachedNormPageMap
		case payloadKeySource, payloadKeyI18n, payloadKeyLocale:
			out[key] = val
		default:
			norm, err := normalizeJSONValue(val)
			if err != nil {
				return nil, err
			}
			out[key] = norm
		}
	}
	return out, nil
}

const pagePayloadFieldCount = 14

func normalizePageSnapshot(s pdfrender.PageStateSnapshot) (map[string]any, error) {
	out := make(map[string]any, pagePayloadFieldCount)
	out["pageNumber"] = jsonNumInt(s.PageNumber)
	out["pageNumberTotal"] = jsonNumInt(s.PageNumberTotal)
	out["orientation"] = s.Orientation
	for _, entry := range [...]struct {
		key string
		val float64
	}{
		{"width", s.Width},
		{"height", s.Height},
		{"marginLeft", s.MarginLeft},
		{"marginRight", s.MarginRight},
		{"marginTop", s.MarginTop},
		{"marginBottom", s.MarginBottom},
		{"contentX", s.ContentX},
		{"contentY", s.ContentY},
		{"contentWidth", s.ContentWidth},
		{"contentHeight", s.ContentHeight},
		{"contentBottom", s.ContentBottom},
	} {
		num, err := jsonNumberFloat(entry.val)
		if err != nil {
			return nil, err
		}
		out[entry.key] = num
	}
	return out, nil
}

func renderI18nTemplateNodeWithOptions(ctx context.Context, node any, funcs htmltmpl.FuncMap, data any, maxBytes int64) (any, error) {
	remaining := maxBytes
	return renderI18nTemplateNodeAtPath(ctx, node, funcs, data, "root", &remaining, maxBytes)
}

func renderI18nTemplateNodeAtPath(ctx context.Context, node any, funcs htmltmpl.FuncMap, data any, path string, remaining *int64, limit int64) (any, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("render i18n template at %s: %w", path, err)
		}
	}
	switch typed := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for _, key := range slices.Sorted(maps.Keys(typed)) {
			rendered, err := renderI18nTemplateNodeAtPath(ctx, typed[key], funcs, data, path+"."+key, remaining, limit)
			if err != nil {
				return nil, err
			}
			out[key] = rendered
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for index, value := range typed {
			rendered, err := renderI18nTemplateNodeAtPath(ctx, value, funcs, data, fmt.Sprintf("%s[%d]", path, index), remaining, limit)
			if err != nil {
				return nil, err
			}
			out[index] = rendered
		}
		return out, nil
	case string:
		return renderI18nTemplateString(ctx, typed, funcs, data, path, remaining, limit)
	default:
		return typed, nil
	}
}

func renderI18nTemplateString(ctx context.Context, value string, funcs htmltmpl.FuncMap, data any, path string, remaining *int64, limit int64) (string, error) {
	if !strings.Contains(value, "{{") {
		return chargeI18nPlainStringBudget(value, path, remaining, limit)
	}
	tmpl := htmltmpl.New("i18n-value").Option("missingkey=error")
	if len(funcs) > 0 {
		tmpl = tmpl.Funcs(funcs)
	}
	parsed, err := tmpl.Parse(value)
	if err != nil {
		return "", &i18nTemplateValueError{Path: path, Err: fmt.Errorf("failed to parse i18n template value: %w", err)}
	}
	var buf bytes.Buffer
	writer := &budgetWriter{writer: &buf, remaining: *remaining, limit: limit, stage: "i18n template output bytes", ctx: ctx}
	if limit <= 0 {
		writer.remaining = math.MaxInt64
	}
	if err := parsed.Execute(writer, data); err != nil {
		return "", &i18nTemplateValueError{Path: path, Err: fmt.Errorf("failed to execute i18n template value: %w", err)}
	}
	if limit > 0 {
		*remaining = writer.remaining
	}
	return buf.String(), nil
}

func chargeI18nPlainStringBudget(value, path string, remaining *int64, limit int64) (string, error) {
	if limit <= 0 {
		return value, nil
	}
	size := int64(len(value))
	if size <= *remaining {
		*remaining -= size
		return value, nil
	}
	writtenSoFar := limit - *remaining
	actual := int64(math.MaxInt64)
	if size <= math.MaxInt64-writtenSoFar {
		actual = writtenSoFar + size
	}
	return "", &i18nTemplateValueError{Path: path, Err: &BudgetError{Stage: "i18n template output bytes", Limit: limit, Actual: actual}}
}

func resolvePayloadLocale(localePath string, ctx *transformContext) string {
	if ctx.Source != nil && strings.TrimSpace(localePath) != "" {
		if locale, ok := getStringAtPath(ctx.Source, localePath); ok {
			return locale
		}
	}
	if ctx.Layout != nil && ctx.Layout.I18n != nil {
		if locale := strings.TrimSpace(ctx.Layout.I18n.Locale()); locale != "" {
			return locale
		}
	}
	if ctx.Source != nil {
		if locale, ok := getStringAtPath(ctx.Source, "locale"); ok {
			return locale
		}
	}
	return DefaultLocale
}

func resolveRuntimeValue(expr string, ctx *transformContext) (any, error) {
	switch {
	case expr == "flow.tableWidth":
		if ctx.Layout == nil {
			return nil, fmt.Errorf("runtime value %q requires layout", expr)
		}
		_, _, width := ctx.Layout.CurrentFlowBox()
		return width, nil
	case strings.HasPrefix(expr, "flow.remainingWidth:"):
		if ctx.Layout == nil {
			return nil, fmt.Errorf("runtime value %q requires layout", expr)
		}
		_, _, width := ctx.Layout.CurrentFlowBox()
		for part := range strings.SplitSeq(strings.TrimPrefix(expr, "flow.remainingWidth:"), ",") {
			value := strings.TrimSpace(part)
			if value == "" {
				continue
			}
			number, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid remaining width part %q in %q: %w", value, expr, err)
			}
			if math.IsNaN(number) || math.IsInf(number, 0) {
				return nil, fmt.Errorf("invalid remaining width part %q in %q: offset must be finite", value, expr)
			}
			width -= number
		}
		return width, nil
	case expr == "page.number":
		return ctx.Page, nil
	case expr == "page.total":
		return ctx.Total, nil
	default:
		return nil, fmt.Errorf("unknown runtime value expression %q", expr)
	}
}

func setNestedValue(target map[string]any, path string, value any) {
	current := target
	rem := path
	for {
		dotIdx := strings.IndexByte(rem, '.')
		if dotIdx < 0 {
			current[rem] = value
			return
		}
		part := rem[:dotIdx]
		rem = rem[dotIdx+1:]
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
}

func getValueAtPath(root map[string]any, path string) (any, bool) {
	current := any(root)
	for part := range strings.SplitSeq(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func getStringAtPath(root map[string]any, path string) (string, bool) {
	value, ok := getValueAtPath(root, path)
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	return text, ok && text != ""
}

func extractStringVarsFromSourcePaths(source map[string]any, paths map[string]string) map[string]string {
	if len(paths) == 0 || source == nil {
		return nil
	}
	vars := make(map[string]string, len(paths))
	for name, path := range paths {
		if value, ok := getStringAtPath(source, path); ok {
			vars[name] = value
		}
	}
	if len(vars) == 0 {
		return nil
	}
	return vars
}
