package flowrender

import (
	"context"
	"errors"
	"fmt"
	htmltmpl "html/template"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

type funcSigEntry struct {
	name string
	typ  reflect.Type
}

type cachedFuncTemplate struct {
	entries   []funcSigEntry
	templates *templateload.PreparedTemplates
}

func newCachedFuncTemplate(funcs htmltmpl.FuncMap, templates *templateload.PreparedTemplates) *cachedFuncTemplate {
	entries := make([]funcSigEntry, 0, len(funcs))
	for name, fn := range funcs {
		entries = append(entries, funcSigEntry{name: name, typ: reflect.TypeOf(fn)})
	}
	return &cachedFuncTemplate{entries: entries, templates: templates}
}

func (c *cachedFuncTemplate) matches(funcs htmltmpl.FuncMap) bool {
	if len(funcs) != len(c.entries) {
		return false
	}
	for _, entry := range c.entries {
		fn, ok := funcs[entry.name]
		if !ok || reflect.TypeOf(fn) != entry.typ {
			return false
		}
	}
	return true
}

// PreparedFlow caches immutable parsing work for one render or a shared
// CompiledAssets instance. All methods are safe for concurrent use.
type PreparedFlow struct {
	templateSources  []string
	stylesheet       *templateload.PreparedStylesheet
	staticTemplates  atomic.Pointer[templateload.PreparedTemplates]
	primaryTemplates atomic.Pointer[cachedFuncTemplate]
	mu               sync.RWMutex
	templates        map[string]*templateload.PreparedTemplates
	templateParses   int
	stylesheetParses int
}

// PreparationStats reports parsing performed during this prepared flow's
// lifetime.
type PreparationStats struct {
	TemplateParses   int
	StylesheetParses int
}

// PrepareFlow parses reusable template and stylesheet inputs.
func PrepareFlow(templateSources []string, cssStyle string) (*PreparedFlow, error) {
	stylesheet, err := templateload.PrepareStylesheet(cssStyle)
	if err != nil {
		return nil, fmt.Errorf("prepare flow stylesheet: %w", err)
	}
	return PrepareFlowWithStylesheet(templateSources, stylesheet), nil
}

// PrepareFlowWithStylesheet constructs a PreparedFlow from an already-compiled
// stylesheet so callers that already parsed CSS for @page rules do not parse
// the stylesheet a second time.
func PrepareFlowWithStylesheet(templateSources []string, stylesheet *templateload.PreparedStylesheet) *PreparedFlow {
	return &PreparedFlow{
		templateSources:  append([]string(nil), templateSources...),
		stylesheet:       stylesheet,
		templates:        make(map[string]*templateload.PreparedTemplates),
		stylesheetParses: 1,
	}
}

// Build executes one flow section using the prepared inputs.
func (prepared *PreparedFlow) Build(ctx context.Context, templateName string, data any, funcs htmltmpl.FuncMap, options BuildOptions) ([]pdfdom.PDFElementNode, error) {
	if prepared == nil {
		return nil, errors.New("prepared flow is nil")
	}
	templates, err := prepared.templatesFor(funcs, options.StaticFuncs)
	if err != nil {
		return nil, err
	}
	htmlString, err := templates.Execute(ctx, templateName, data, funcs, templateload.ExecuteOptions{
		MaxOutputBytes: options.MaxTemplateOutputBytes,
		StaticFuncs:    options.StaticFuncs,
	})
	if err != nil {
		if limitErr, ok := errors.AsType[*templateload.OutputLimitError](err); ok {
			return nil, limitErr
		}
		return nil, fmt.Errorf("execute %s template: %w", templateName, err)
	}
	elements, err := pdfdom.ParseHTMLDocFlowPreparedWithOptions(htmlString, prepared.stylesheet, pdfdom.ParseOptions{
		AllowInvalidSpanAttributes: options.AllowInvalidAttributes,
		Warnf:                      options.Warnf,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to parse %s template flow: %w", templateName, err)
	}
	if err := validateComplexity(elements, options); err != nil {
		return nil, err
	}
	return elements, nil
}

// Stats returns preparation counts. More than one template parse indicates
// that renders used distinct function-map signatures.
func (prepared *PreparedFlow) Stats() PreparationStats {
	if prepared == nil {
		return PreparationStats{}
	}
	prepared.mu.RLock()
	defer prepared.mu.RUnlock()
	return PreparationStats{TemplateParses: prepared.templateParses, StylesheetParses: prepared.stylesheetParses}
}

// WarmTemplates parses and caches the template set for funcs ahead of render
// execution and reports whether namedTemplate is defined in that set.
func (prepared *PreparedFlow) WarmTemplates(funcs htmltmpl.FuncMap, staticFuncs bool, namedTemplate string) (bool, error) {
	if prepared == nil {
		return false, errors.New("prepared flow is nil")
	}
	templates, err := prepared.templatesFor(funcs, staticFuncs)
	if err != nil {
		return false, err
	}
	return templates.HasTemplate(namedTemplate), nil
}

func (prepared *PreparedFlow) templatesFor(funcs htmltmpl.FuncMap, staticFuncs bool) (*templateload.PreparedTemplates, error) {
	if staticFuncs {
		if templates := prepared.staticTemplates.Load(); templates != nil {
			return templates, nil
		}
	}
	if primary := prepared.primaryTemplates.Load(); primary != nil && primary.matches(funcs) {
		return primary.templates, nil
	}
	key := funcMapSignature(funcs)
	prepared.mu.RLock()
	if templates := prepared.templates[key]; templates != nil {
		prepared.mu.RUnlock()
		prepared.cacheFastPath(funcs, templates, staticFuncs)
		return templates, nil
	}
	prepared.mu.RUnlock()

	prepared.mu.Lock()
	defer prepared.mu.Unlock()
	if templates := prepared.templates[key]; templates != nil {
		prepared.cacheFastPath(funcs, templates, staticFuncs)
		return templates, nil
	}
	templates, err := templateload.PrepareTemplates(prepared.templateSources, funcs)
	if err != nil {
		return nil, fmt.Errorf("prepare flow templates: %w", err)
	}
	prepared.templates[key] = templates
	prepared.templateParses++
	prepared.cacheFastPath(funcs, templates, staticFuncs)
	return templates, nil
}

func (prepared *PreparedFlow) cacheFastPath(funcs htmltmpl.FuncMap, templates *templateload.PreparedTemplates, staticFuncs bool) {
	if staticFuncs {
		prepared.staticTemplates.CompareAndSwap(nil, templates)
	}
	if prepared.primaryTemplates.Load() == nil {
		prepared.primaryTemplates.CompareAndSwap(nil, newCachedFuncTemplate(funcs, templates))
	}
}

func funcMapSignature(funcs htmltmpl.FuncMap) string {
	parts := make([]string, 0, len(funcs))
	for name, function := range funcs {
		functionType := reflect.TypeOf(function)
		typeName := "<nil>"
		if functionType != nil {
			typeName = functionType.String()
		}
		parts = append(parts, name+":"+typeName)
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}
