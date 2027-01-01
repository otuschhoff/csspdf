package csspdf

import (
	"bytes"
	"context"
	htmltmpl "html/template"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/otuschhoff/csspdf/internal/format"
	"github.com/otuschhoff/csspdf/internal/i18n"
	"github.com/otuschhoff/csspdf/internal/pdfdom"
	"github.com/otuschhoff/csspdf/internal/pdfdump"
	"github.com/otuschhoff/csspdf/internal/pdfrender"
	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

func TestLayeredCSS_ParserMappedPropertyOverrideOrder(t *testing.T) {
	assets := Assets{
		HTML: `{{define "doc"}}<div id="x">Hello</div>{{end}}{{define "page-number"}}<div>{{.Page}}</div>{{end}}`,
		CSSLayers: []CSSLayer{
			{Name: "base", CSS: "#x { font-size: 10; color: #111111; }"},
			{Name: "doc", CSS: "#x { font-size: 12; color: #222222; }"},
		},
		CSS: "#x { font-size: 14; color: #333333; }",
		Flow: Flow{
			MainFlow:   []Section{{Template: "doc", Transformer: "generic"}},
			PageNumber: Section{Template: "page-number", Transformer: "generic"},
		},
	}

	effectiveCSS, err := effectiveTemplateCSS(assets)
	if err != nil {
		t.Fatalf("effectiveTemplateCSS returned error: %v", err)
	}

	elements, err := pdfdom.ParseHTMLDocFlow(`<div id="x">Hello</div>`, effectiveCSS)
	if err != nil {
		t.Fatalf("ParseHTMLDocFlow returned error: %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("expected one root element, got %d", len(elements))
	}
	fontSize, ok := elements[0].Attribute("font-size")
	if !ok {
		t.Fatalf("expected font-size attribute to be mapped")
	}
	fontColor, ok := elements[0].Attribute("font-color")
	if !ok {
		t.Fatalf("expected font-color attribute to be mapped")
	}
	if fontSize != "14" {
		t.Fatalf("expected final font-size override to be 14, got %q", fontSize)
	}
	if fontColor != "#333333" {
		t.Fatalf("expected final font-color override to be #333333, got %q", fontColor)
	}
}

func TestRender_UsesContextFuncFactoryNow(t *testing.T) {
	assets := minimalAssets()
	assets.HTML = `{{define "doc"}}<div>{{fmtNow}}</div>{{end}}{{define "page-number"}}<div>{{.Page}}</div>{{end}}`
	fixed := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	called := false
	_, err := RenderToBytes(RenderInput{
		Assets:              assets,
		DefaultLocale:       "en",
		DefaultCurrencyCode: "EUR",
		Now: func() time.Time {
			return fixed
		},
		FuncMapFactoryEx: func(ctx FuncContext) htmltmpl.FuncMap {
			called = true
			return htmltmpl.FuncMap{
				"fmtNow": func() string { return ctx.Now().Format(time.RFC3339) },
			}
		},
	})
	if err != nil {
		t.Fatalf("RenderToBytes returned error: %v", err)
	}
	if !called {
		t.Fatalf("expected context function factory to be called")
	}
}

func TestRenderToFile_RequiresPath(t *testing.T) {
	err := RenderToFile(RenderInput{Assets: minimalAssets()}, "")
	if err == nil || !strings.Contains(err.Error(), "output path is required") {
		t.Fatalf("expected output path validation error, got %v", err)
	}
}

func TestRenderToFile_PreservesExistingDestinationOnRenderFailure(t *testing.T) {
	dir := t.TempDir()
	outputPath := filepath.Join(dir, "document.pdf")
	original := []byte("existing output")
	if err := os.WriteFile(outputPath, original, 0o600); err != nil {
		t.Fatalf("write existing destination: %v", err)
	}

	err := RenderToFile(RenderInput{Assets: Assets{}}, outputPath)
	if err == nil {
		t.Fatalf("expected render failure")
	}
	//nolint:gosec // outputPath is inside test-owned t.TempDir()
	got, readErr := os.ReadFile(outputPath)
	if readErr != nil {
		t.Fatalf("read existing destination: %v", readErr)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("destination changed after render failure: got %q", got)
	}
	assertNoAtomicOutputTemps(t, dir)
}

func TestRenderToFile_AtomicallyReplacesDestinationAndPreservesMode(t *testing.T) {
	dir := t.TempDir()
	outputPath := filepath.Join(dir, "document.pdf")
	//nolint:gosec // test intentionally uses 0o640 to verify destination mode preservation
	if err := os.WriteFile(outputPath, []byte("old"), 0o640); err != nil {
		t.Fatalf("write existing destination: %v", err)
	}

	err := RenderToFile(RenderInput{
		Assets:              minimalAssets(),
		DefaultLocale:       "en",
		DefaultCurrencyCode: "EUR",
	}, outputPath)
	if err != nil {
		t.Fatalf("RenderToFile returned error: %v", err)
	}
	//nolint:gosec // outputPath is inside test-owned t.TempDir()
	got, readErr := os.ReadFile(outputPath)
	if readErr != nil {
		t.Fatalf("read replaced destination: %v", readErr)
	}
	if !bytes.HasPrefix(got, []byte("%PDF")) {
		t.Fatalf("expected PDF output, got %q", got)
	}
	info, statErr := os.Stat(outputPath)
	if statErr != nil {
		t.Fatalf("stat replaced destination: %v", statErr)
	}
	if runtime.GOOS != "windows" {
		if gotMode := info.Mode().Perm(); gotMode != 0o640 {
			t.Fatalf("destination mode = %o, want 640", gotMode)
		}
	}
	assertNoAtomicOutputTemps(t, dir)
}

func TestRenderToFile_NewDestinationIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix permission bits")
	}
	outputPath := filepath.Join(t.TempDir(), "document.pdf")
	err := RenderToFile(RenderInput{Assets: minimalAssets()}, outputPath)
	if err != nil {
		t.Fatalf("RenderToFile returned error: %v", err)
	}
	info, statErr := os.Stat(outputPath)
	if statErr != nil {
		t.Fatalf("stat output: %v", statErr)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("new output mode = %o, want 600", got)
	}
}

func assertNoAtomicOutputTemps(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".document.pdf.tmp-*"))
	if err != nil {
		t.Fatalf("glob temporary outputs: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary outputs were not cleaned up: %v", matches)
	}
}

func minimalI18nSourceForLocale(locale string) map[string]any {
	return map[string]any{
		"_floatSeparator": map[string]any{locale: "."},
		"_kiloSeparator":  map[string]any{locale: ","},
		"invoice": map[string]any{
			"title": map[string]any{locale: "Invoice"},
		},
	}
}

func TestRender_I18nSource_Object(t *testing.T) {
	_, err := RenderToBytes(RenderInput{
		Assets:              minimalAssets(),
		DefaultLocale:       "zz",
		DefaultCurrencyCode: "EUR",
		I18nSource:          JSONSource{Object: minimalI18nSourceForLocale("zz")},
	})
	if err != nil {
		t.Fatalf("expected render to succeed with object i18n source: %v", err)
	}
}

func TestRender_I18nSource_Text(t *testing.T) {
	_, err := RenderToBytes(RenderInput{
		Assets:              minimalAssets(),
		DefaultLocale:       "yy",
		DefaultCurrencyCode: "EUR",
		I18nSource:          JSONSource{Text: `{"_floatSeparator":{"yy":"."},"_kiloSeparator":{"yy":","},"invoice":{"title":{"yy":"Invoice"}}}`},
	})
	if err != nil {
		t.Fatalf("expected render to succeed with text i18n source: %v", err)
	}
}

func TestRender_I18nSource_FilePath(t *testing.T) {
	tempDir := t.TempDir()
	filePath := tempDir + "/i18n.json"
	content := `{"_floatSeparator":{"xx":"."},"_kiloSeparator":{"xx":","},"invoice":{"title":{"xx":"Invoice"}}}`
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("failed to write temp i18n file: %v", err)
	}

	_, err := RenderToBytes(RenderInput{
		Assets:              minimalAssets(),
		DefaultLocale:       "xx",
		DefaultCurrencyCode: "EUR",
		I18nSource:          JSONSource{FilePath: filePath},
	})
	if err != nil {
		t.Fatalf("expected render to succeed with file i18n source: %v", err)
	}
}

func TestRender_I18nSource_FSPath(t *testing.T) {
	fs := fstest.MapFS{
		"cfg/i18n.json": &fstest.MapFile{Data: []byte(`{"_floatSeparator":{"xy":"."},"_kiloSeparator":{"xy":","},"invoice":{"title":{"xy":"Invoice"}}}`)},
	}

	_, err := RenderToBytes(RenderInput{
		Assets:              minimalAssets(),
		DefaultLocale:       "xy",
		DefaultCurrencyCode: "EUR",
		I18nSource:          JSONSource{FS: fs, FSPath: "cfg/i18n.json"},
	})
	if err != nil {
		t.Fatalf("expected render to succeed with fs i18n source: %v", err)
	}
}

func TestTransformGenericSection_InjectsImplicitPageObject(t *testing.T) {
	i18nInst, err := i18n.New("en")
	if err != nil {
		t.Fatalf("failed to create i18n instance: %v", err)
	}
	formatter := format.New(i18nInst, "EUR")
	pageSettings := templateload.PageSettings{
		Width:  595.28,
		Height: 841.89,
		Margins: templateload.PageMargins{
			Top:    90,
			Right:  55,
			Bottom: 20,
			Left:   55,
		},
	}
	layout, err := pdfrender.NewLayoutPDF(pageSettings, pageSettings, i18nInst, formatter)
	if err != nil {
		t.Fatalf("failed to create layout: %v", err)
	}
	layout.StartFlow()
	if err = layout.BeginPage(context.Background(), 1); err != nil {
		t.Fatalf("failed to begin page: %v", err)
	}
	layout.EnsureTotalPagesAtLeast(3)

	section := Section{
		Template:    "doc",
		Transformer: "generic",
		Payload: PayloadConfig{
			IncludeSource: true,
		},
	}
	payload, err := transformGenericSection(context.Background(), section, &transformContext{
		Layout: layout,
		Source: map[string]any{"locale": "en"},
		Page:   2,
		Total:  3,
		Input:  RenderInput{PageOrientation: "portrait"},
	})
	if err != nil {
		t.Fatalf("transformGenericSection returned error: %v", err)
	}

	page, ok := payload["page"].(map[string]any)
	if !ok {
		t.Fatalf("expected payload.page map, got %T", payload["page"])
	}
	if got := page["pageNumber"]; got != 2 {
		t.Fatalf("expected page.pageNumber=2, got %v", got)
	}
	if got := page["pageNumberTotal"]; got != 3 {
		t.Fatalf("expected page.pageNumberTotal=3, got %v", got)
	}
	if got := page["orientation"]; got != "portrait" {
		t.Fatalf("expected page.orientation=portrait, got %v", got)
	}
	if got := page["marginLeft"]; got != 55.0 {
		t.Fatalf("expected page.marginLeft=55, got %v", got)
	}
	if got := page["marginRight"]; got != 55.0 {
		t.Fatalf("expected page.marginRight=55, got %v", got)
	}
	if got := page["width"]; got != 595.28 {
		t.Fatalf("expected page.width=595.28, got %v", got)
	}
}

func TestRender_BreakInsideAvoidKeepsSectionAndTableTogether(t *testing.T) {
	cssText := `
@page { size: A4; margin-top: 20pt; margin-right: 20pt; margin-bottom: 20pt; margin-left: 20pt; }
body { font-family: Helvetica; font-size: 9pt; }
.spacer { width: 100%; row-height-min: 620pt; }
.section-title { font-size: 11pt; font-weight: bold; break-after: avoid; margin-top: 8pt; margin-bottom: 4pt; }
.keep-table { width: 100%; row-height-min: 30pt; break-inside: avoid; }
`
	diags, err := AnalyzeCSSSupport(cssText)
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport failed: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("unexpected CSS diagnostics: %v", diags)
	}

	htmlText := `{{define "doc"}}
<table class="spacer"><tbody><tr><td>LEAD_BLOCK</td></tr></tbody></table>
<div class="section-title">SECTION_KEEP_HEADING</div>
<table class="keep-table">
  <thead><tr><th>COL</th></tr></thead>
  <tbody>
    <tr><td>ROW_ALPHA</td></tr>
    <tr><td>ROW_BETA</td></tr>
    <tr><td>ROW_GAMMA</td></tr>
    <tr><td>ROW_DELTA</td></tr>
    <tr><td>ROW_EPSILON</td></tr>
    <tr><td>ROW_ZETA</td></tr>
  </tbody>
</table>
{{end}}{{define "page-number"}}<div>page</div>{{end}}`

	pdfBytes, err := RenderToBytes(RenderInput{
		Assets: Assets{
			HTML: htmlText,
			CSS:  cssText,
			Flow: Flow{
				MainFlow:   []Section{{Template: "doc", Transformer: "generic"}},
				PageNumber: Section{Template: "page-number", Transformer: "generic"},
			},
		},
		DefaultLocale:       "en",
		DefaultCurrencyCode: "EUR",
	})
	if err != nil {
		t.Fatalf("RenderToBytes failed: %v", err)
	}

	pdfPath := filepath.Join(t.TempDir(), "keep.pdf")
	if err := os.WriteFile(pdfPath, pdfBytes, 0o600); err != nil {
		t.Fatalf("write keep.pdf: %v", err)
	}
	var dump bytes.Buffer
	if err := pdfdump.DumpPDFTo(pdfPath, &dump, pdfdump.Limits{InputBytes: 1 << 20, DecompressedBytes: 1 << 20}); err != nil {
		t.Fatalf("DumpPDFTo failed: %v", err)
	}
	objects := strings.Split(dump.String(), "OBJECT: ")
	var leadStream, keepStream string
	for _, obj := range objects {
		if strings.Contains(obj, "LEAD_BLOCK") {
			leadStream = obj
		}
		if strings.Contains(obj, "SECTION_KEEP_HEADING") {
			keepStream = obj
		}
	}
	if leadStream == "" || keepStream == "" {
		t.Fatalf("expected both LEAD_BLOCK and SECTION_KEEP_HEADING streams in dump")
	}
	if leadStream == keepStream {
		t.Fatalf("expected SECTION_KEEP_HEADING to move to page 2 away from LEAD_BLOCK")
	}
	for _, want := range []string{"SECTION_KEEP_HEADING", "ROW_ALPHA", "ROW_ZETA"} {
		if !strings.Contains(keepStream, want) {
			t.Fatalf("expected %q on the same page stream as SECTION_KEEP_HEADING:\n%s", want, keepStream)
		}
	}
}
