package flowrender

import (
	"context"
	"fmt"
	htmltmpl "html/template"
	"strings"
	"testing"

	"github.com/otuschhoff/csspdf/internal/pdfdom"
)

func TestPreparedFlowBuildAppliesSpanErrorPolicy(t *testing.T) {
	prepared, err := PrepareFlow([]string{`{{define "doc"}}<div><span font-size="invalid">text</span></div>{{end}}`}, "")
	if err != nil {
		t.Fatal(err)
	}
	options := BuildOptions{MaxTemplateOutputBytes: 1024, MaxNodes: 100, MaxDepth: 10}
	if _, buildErr := prepared.Build(context.Background(), "doc", nil, nil, options); buildErr == nil || !strings.Contains(buildErr.Error(), "invalid span attribute") {
		t.Fatalf("expected strict span error, got %v", buildErr)
	}

	var warnings []string
	options.AllowInvalidAttributes = true
	options.Warnf = func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	}
	elements, err := prepared.Build(context.Background(), "doc", nil, nil, options)
	if err != nil {
		t.Fatalf("legacy build returned error: %v", err)
	}
	if len(elements) != 1 || len(warnings) != 1 || !strings.Contains(warnings[0], "invalid span attribute") {
		t.Fatalf("unexpected legacy result: elements=%d warnings=%q", len(elements), warnings)
	}
}

func TestPreparedFlowReusesTemplateAndStylesheetParsing(t *testing.T) {
	prepared, err := PrepareFlow([]string{`{{define "doc"}}<div>{{value}}</div>{{end}}`}, `div { color: #123456; }`)
	if err != nil {
		t.Fatal(err)
	}
	options := BuildOptions{MaxTemplateOutputBytes: 1024, MaxNodes: 100, MaxDepth: 10}
	for _, value := range []string{"first", "second"} {
		elements, err := prepared.Build(context.Background(), "doc", nil, htmltmpl.FuncMap{"value": func() string { return value }}, options)
		if err != nil {
			t.Fatal(err)
		}
		color, hasColor := elements[0].Attribute("font-color")
		if len(elements) != 1 || !hasColor || color != "#123456" {
			t.Fatalf("expected prepared CSS on one element, got %#v", elements)
		}
		children := elements[0].ElementChildren()
		if len(children) != 1 || children[0].(*pdfdom.PDFTextNode).Text != value {
			t.Fatalf("expected current template function value %q, got %#v", value, children)
		}
	}
	stats := prepared.Stats()
	if stats.TemplateParses != 1 || stats.StylesheetParses != 1 {
		t.Fatalf("expected one template and stylesheet parse, got %+v", stats)
	}
}

func TestPreparedFlowConcurrentBuildDoesNotCorruptCache(t *testing.T) {
	prepared, err := PrepareFlow([]string{`{{define "doc"}}<div>{{value}}</div>{{end}}`}, `div { color: #123456; }`)
	if err != nil {
		t.Fatal(err)
	}
	options := BuildOptions{MaxTemplateOutputBytes: 1024, MaxNodes: 100, MaxDepth: 10}
	errors := make(chan error, 8)
	for index := range 8 {
		go func() {
			var funcs htmltmpl.FuncMap
			if index%2 == 0 {
				funcs = htmltmpl.FuncMap{"value": func() string { return fmt.Sprintf("value-%d", index) }}
			} else {
				funcs = htmltmpl.FuncMap{"value": func() (string, error) { return fmt.Sprintf("value-%d", index), nil }}
			}
			elements, buildErr := prepared.Build(context.Background(), "doc", nil, funcs, options)
			if buildErr != nil {
				errors <- buildErr
				return
			}
			children := elements[0].ElementChildren()
			if len(children) != 1 || children[0].(*pdfdom.PDFTextNode).Text != fmt.Sprintf("value-%d", index) {
				errors <- fmt.Errorf("build %d returned unexpected children: %#v", index, children)
				return
			}
			errors <- nil
		}()
	}
	for range 8 {
		if err := <-errors; err != nil {
			t.Fatal(err)
		}
	}
	stats := prepared.Stats()
	if stats.TemplateParses != 2 || stats.StylesheetParses != 1 {
		t.Fatalf("expected two function-map variants and one stylesheet parse, got %+v", stats)
	}

	var nilPrepared *PreparedFlow
	if _, err := nilPrepared.Build(context.Background(), "doc", nil, nil, options); err == nil {
		t.Fatal("expected error when calling Build on nil *PreparedFlow")
	}
	if s := nilPrepared.Stats(); s != (PreparationStats{}) {
		t.Fatalf("nil *PreparedFlow.Stats() = %+v, want zero", s)
	}
	if _, err := nilPrepared.WarmTemplates(nil, true, "doc"); err == nil {
		t.Fatal("expected error from nil *PreparedFlow.WarmTemplates")
	}
}

func TestPreparedFlowStaticFastPathAndWarmTemplates(t *testing.T) {
	t.Parallel()

	staticFuncs := htmltmpl.FuncMap{"upper": strings.ToUpper}
	prepared, err := PrepareFlow(
		[]string{`{{define "doc"}}<div>{{upper .Name}}</div>{{end}}`},
		`div { color: #112233; }`,
	)
	if err != nil {
		t.Fatalf("PrepareFlow failed: %v", err)
	}
	hasDoc, err := prepared.WarmTemplates(staticFuncs, true, "doc")
	if err != nil || !hasDoc {
		t.Fatalf("WarmTemplates(doc) = (%v, %v), want (true, nil)", hasDoc, err)
	}
	hasMissing, err := prepared.WarmTemplates(staticFuncs, true, "page-number")
	if err != nil || hasMissing {
		t.Fatalf("WarmTemplates(page-number) = (%v, %v), want (false, nil)", hasMissing, err)
	}

	errs := make(chan error, 8)
	for i := range 8 {
		go func(id int) {
			elems, bErr := prepared.Build(
				context.Background(),
				"doc",
				map[string]any{"Name": fmt.Sprintf("w%d", id)},
				staticFuncs,
				BuildOptions{MaxTemplateOutputBytes: 1024, MaxNodes: 50, MaxDepth: 10, StaticFuncs: true},
			)
			if bErr != nil {
				errs <- bErr
				return
			}
			got := elems[0].ElementChildren()[0].(*pdfdom.PDFTextNode).Text
			if want := fmt.Sprintf("W%d", id); got != want {
				errs <- fmt.Errorf("got %q, want %q", got, want)
				return
			}
			errs <- nil
		}(i)
	}
	for range 8 {
		if wErr := <-errs; wErr != nil {
			t.Fatal(wErr)
		}
	}
	if stats := prepared.Stats(); stats.TemplateParses != 1 || stats.StylesheetParses != 1 {
		t.Fatalf("Stats() = %+v, want 1 template parse and 1 stylesheet parse", stats)
	}
}

func TestPreparedFlowPrimaryDynamicFuncSignatureZeroAllocLookup(t *testing.T) {
	prepared, err := PrepareFlow(
		[]string{`{{define "doc"}}<div>{{greet}}</div>{{end}}`},
		"",
	)
	if err != nil {
		t.Fatalf("PrepareFlow failed: %v", err)
	}
	fnA := htmltmpl.FuncMap{"greet": func() string { return "A" }}
	fnB := htmltmpl.FuncMap{"greet": func() string { return "B" }}
	if _, wErr := prepared.WarmTemplates(fnA, false, "doc"); wErr != nil {
		t.Fatalf("WarmTemplates failed: %v", wErr)
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, tErr := prepared.templatesFor(fnB, false); tErr != nil {
			t.Fatal(tErr)
		}
	})
	if allocs != 0 {
		t.Fatalf("templatesFor(matching dynamic FuncMap) allocs = %v, want 0", allocs)
	}
	if stats := prepared.Stats(); stats.TemplateParses != 1 {
		t.Fatalf("TemplateParses = %d, want 1", stats.TemplateParses)
	}
}
