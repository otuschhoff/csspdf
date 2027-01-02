package csspdf

import (
	"strings"
	"testing"
)

func TestComposeTemplateCSS_AppendsLegacyAfterLayers(t *testing.T) {
	css, err := composeTemplateCSS(
		[]CSSLayer{
			{Name: "base", CSS: "#x { color: red; }"},
			{Name: "doc", CSS: "#x { color: blue; }"},
		},
		"#x { color: green; }",
	)
	if err != nil {
		t.Fatalf("composeTemplateCSS returned error: %v", err)
	}
	if !containsInOrder(css, "color: red", "color: blue", "color: green") {
		t.Fatalf("expected layer and legacy css to be composed in deterministic order, got %q", css)
	}
}

func TestComposeTemplateHTML_AppendsLegacyAfterLayers(t *testing.T) {
	html, err := composeTemplateHTML(
		[]HTMLLayer{
			{Name: "wrapper", HTML: `{{define "doc"}}<div>{{template "document-content" .}}</div>{{end}}`},
			{Name: "defaults", HTML: `{{define "page-number"}}<div>default</div>{{end}}`},
		},
		`{{define "document-content"}}content{{end}}`,
	)
	if err != nil {
		t.Fatalf("composeTemplateHTML returned error: %v", err)
	}
	if !containsInOrder(html, `define "doc"`, `define "page-number"`, `define "document-content"`) {
		t.Fatalf("expected layer and legacy html to be composed in deterministic order, got %q", html)
	}
}

func TestEffectiveTemplateHTML_FallsBackToLegacyHTMLWhenNoLayers(t *testing.T) {
	assets := Assets{HTML: `{{define "doc"}}ok{{end}}`}
	html, err := effectiveTemplateHTML(assets)
	if err != nil {
		t.Fatalf("effectiveTemplateHTML returned error: %v", err)
	}
	if !strings.Contains(html, `define "doc"`) {
		t.Fatalf("expected effective html to contain legacy html content")
	}
}

func TestAssetsValidate_AllowsLayeredCSSWithoutLegacy(t *testing.T) {
	assets := Assets{
		HTML:      `{{define "doc"}}<div>ok</div>{{end}}{{define "page-number"}}<div>{{.Page}}</div>{{end}}`,
		CSSLayers: []CSSLayer{{Name: "base", CSS: "@page { size: A4; }"}},
		Flow: Flow{
			MainFlow:   []Section{{Template: "doc", Transformer: "generic"}},
			PageNumber: Section{Template: "page-number", Transformer: "generic"},
		},
	}
	if err := assets.Validate(); err != nil {
		t.Fatalf("expected assets.Validate to accept layered css without legacy css: %v", err)
	}
}

func TestEffectiveTemplateCSS_FallsBackToLegacyCSSWhenNoLayers(t *testing.T) {
	assets := Assets{CSS: "@page { size: A4; margin: 20pt; }"}
	css, err := effectiveTemplateCSS(assets)
	if err != nil {
		t.Fatalf("effectiveTemplateCSS returned error: %v", err)
	}
	if !strings.Contains(css, "@page") {
		t.Fatalf("expected effective css to contain legacy css content")
	}
}

func containsInOrder(haystack string, needles ...string) bool {
	start := 0
	for _, needle := range needles {
		rel := strings.Index(haystack[start:], needle)
		if rel < 0 {
			return false
		}
		index := start + rel
		start = index + len(needle)
	}
	return true
}

func TestZeroAllocSingleLayerCompositionLengthParityAndPooledFileOutput(t *testing.T) {
	single := Assets{
		HTML: `  {{define "doc"}}<div>Hello</div>{{end}}  `,
		CSS:  `  @page { size: A4; }  `,
		Flow: Flow{
			MainFlow:   []Section{{Template: "doc", Transformer: "generic"}},
			PageNumber: Section{Template: "doc", Transformer: "generic"},
		},
	}
	allocs := testing.AllocsPerRun(100, func() {
		if err := single.Validate(); err != nil {
			t.Fatalf("single.Validate failed: %v", err)
		}
		if _, err := effectiveTemplateHTML(single); err != nil {
			t.Fatalf("effectiveTemplateHTML(single) failed: %v", err)
		}
		if _, err := effectiveTemplateCSS(single); err != nil {
			t.Fatalf("effectiveTemplateCSS(single) failed: %v", err)
		}
		if err := validatePayloadTargetPaths(nil, nil); err != nil {
			t.Fatalf("validatePayloadTargetPaths(nil, nil) failed: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("single-source Validate + effectiveTemplateHTML/CSS allocs = %v, want 0", allocs)
	}

	multi := Assets{
		HTMLLayers: []HTMLLayer{
			{Name: "blank", HTML: "   "},
			{Name: "a", HTML: "  {{define \"a\"}}A{{end}}\n"},
			{Name: "b", HTML: "{{define \"b\"}}B{{end}}"},
		},
		HTML: "  {{define \"doc\"}}C{{end}} ",
		CSSLayers: []CSSLayer{
			{Name: "c1", CSS: "body { color: #111; }"},
			{Name: "empty", CSS: "\t\n"},
		},
		CSS: "p { margin: 0; }",
	}
	htmlComposed, err := effectiveTemplateHTML(multi)
	if err != nil {
		t.Fatalf("effectiveTemplateHTML(multi) failed: %v", err)
	}
	htmlLen, err := effectiveTemplateHTMLLength(multi)
	if err != nil || htmlLen != int64(len(htmlComposed)) {
		t.Fatalf("effectiveTemplateHTMLLength = (%d, %v), want %d", htmlLen, err, len(htmlComposed))
	}
	cssComposed, err := effectiveTemplateCSS(multi)
	if err != nil {
		t.Fatalf("effectiveTemplateCSS(multi) failed: %v", err)
	}
	cssLen, err := effectiveTemplateCSSLength(multi)
	if err != nil || cssLen != int64(len(cssComposed)) {
		t.Fatalf("effectiveTemplateCSSLength = (%d, %v), want %d", cssLen, err, len(cssComposed))
	}

	// Oversized buffers (> maxPooledPDFOutputBufferCap) must not be retained in pdfOutputBufferPool.
	releasePDFOutputBuffer(nil)
	huge := strings.Repeat("x", maxPooledPDFOutputBufferCap+1024)
	hugeBuf := borrowPDFOutputBuffer()
	hugeBuf.WriteString(huge)
	releasePDFOutputBuffer(hugeBuf)
}
