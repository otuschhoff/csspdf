package csspdf_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/otuschhoff/csspdf"
	"github.com/otuschhoff/csspdf/internal/pdfdump"
	"github.com/otuschhoff/csspdf/internal/templating"
)

func TestNewCSSFeaturesAnalyzeAndRender(t *testing.T) {
	t.Parallel()

	cssText := `
@page {
  size: A4;
  margin: 44pt 40pt 44pt 40pt;
  @top-left { content: "CUSTOMS INVOICE"; font-size: 8pt; font-weight: bold; color: #333333; }
  @top-right { content: "Page " counter(page) " of " counter(pages); font-size: 8pt; color: #333333; }
  @bottom-left { content: element(legal-footer); }
  @bottom-right { content: counter(page) "/" counter(pages); font-size: 7.5pt; color: #555555; }
}

body {
  font-family: Helvetica, Arial, sans-serif;
  font-size: 9pt;
  line-height: 1.35;
  color: #111111;
}

footer.legal {
  position: running(legal-footer);
  width: 340pt;
  height: 22pt;
  font-size: 7.5pt;
  color: #444444;
}

.letterhead {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12pt;
  margin-bottom: 12pt;
}

.logo-svg {
  max-width: 90pt;
  max-height: 30pt;
}

.heading {
  font-weight: bold;
  text-transform: uppercase;
  letter-spacing: 0.6pt;
  margin-left: 4pt;
  margin-right: 4pt;
}

.inline-pill {
  display: inline-block;
  padding: 2pt 6pt;
  border: 0.6pt solid #111111;
}

.hidden-note {
  display: none;
}

.total-banner {
  margin: 10pt auto;
  text-align: center;
  font-weight: bold;
  text-decoration: underline;
  text-transform: uppercase;
}

table.invoice {
  width: 100%;
  border-collapse: collapse;
  border-spacing: 0;
  margin: 8pt 0;
}

table.invoice th {
  border-top: 0.8pt solid #111111;
  border-bottom: 0.8pt solid #111111;
  padding: 4pt;
  text-transform: uppercase;
  letter-spacing: 0.3pt;
  text-align: left;
}

table.invoice td {
  padding: 4pt;
  line-height: 1.3;
  text-decoration: none;
}

.page2 {
  break-before: page;
}
`

	// 1. Verify zero CSS001 diagnostics on all newly supported properties and @page margin boxes.
	diags, err := csspdf.AnalyzeCSSSupport(cssText)
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 CSS001 diagnostics, got: %+v", diags)
	}

	// 2. Verify @page margin-box parsing.
	boxes := templating.ParsePageMarginBoxes(cssText)
	if len(boxes) != 4 {
		t.Fatalf("expected 4 @page margin boxes, got %d: %+v", len(boxes), boxes)
	}

	// 3. Render a 2-page PDF via CompiledAssets and verify all features render deterministically.
	htmlTemplate := `{{define "document"}}
<footer class="legal"><div>Company Registry · Tax ID DE000000000</div></footer>
<div class="letterhead">
  <div width="260pt">
    <div class="heading">commercial invoice</div>
    <div class="inline-pill">Ref 887</div>
    <div class="inline-pill">USD</div>
  </div>
  <svg class="logo-svg" viewBox="0 0 200 60" width="200" height="60"><rect x="0" y="0" width="200" height="60" fill="#243447"/></svg>
</div>
<div class="hidden-note">SECRET_HIDDEN_TEXT</div>
<table class="invoice">
  <thead>
    <tr><th>Pos.</th><th>Item</th><th>Qty</th></tr>
  </thead>
  <tbody>
    <tr><td>1</td><td>Power Supply</td><td>2 pcs</td></tr>
  </tbody>
</table>
<div class="total-banner">total usd 20.00</div>
<div class="page2">Second Page Content</div>
{{end}}`

	fixedTime := func() time.Time { return time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) }

	compiled, err := csspdf.CompileAssets(csspdf.RenderInput{
		Assets: csspdf.Assets{
			HTML: htmlTemplate,
			CSS:  cssText,
			Flow: csspdf.Flow{
				MainFlow: []csspdf.Section{{
					Template:    "document",
					Transformer: "generic",
					Payload:     csspdf.PayloadConfig{IncludeSource: true},
				}},
			},
		},
		Now: fixedTime,
	})
	if err != nil {
		t.Fatalf("CompileAssets failed: %v", err)
	}

	var buf bytes.Buffer
	if err := compiled.RenderToWriterContext(context.Background(), map[string]any{"ok": true}, &buf); err != nil {
		t.Fatalf("RenderToWriterContext failed: %v", err)
	}
	pdfBytes := buf.Bytes()
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("expected valid PDF header")
	}

	// Dump decompressed PDF content streams to verify text-transform, counters, and display:none.
	tmpPDF := filepath.Join(t.TempDir(), "features.pdf")
	if err := os.WriteFile(tmpPDF, pdfBytes, 0o600); err != nil {
		t.Fatalf("write temp pdf: %v", err)
	}
	var dumpOut bytes.Buffer
	if err := pdfdump.DumpPDFTo(tmpPDF, &dumpOut, pdfdump.Limits{InputBytes: 4 << 20, DecompressedBytes: 4 << 20}); err != nil {
		t.Fatalf("pdfdump failed: %v", err)
	}
	dumped := dumpOut.String()

	if strings.Contains(dumped, "SECRET_HIDDEN_TEXT") {
		t.Errorf("display:none element text leaked into PDF output")
	}
	if !strings.Contains(dumped, "TOTAL USD 20.00") {
		t.Errorf("expected text-transform:uppercase 'TOTAL USD 20.00' in PDF output")
	}
	if !strings.Contains(dumped, "Page 1 of 2") || !strings.Contains(dumped, "Page 2 of 2") {
		t.Errorf("expected @top-right counter(page)/counter(pages) 'Page 1 of 2' and 'Page 2 of 2' in PDF output")
	}
	if !strings.Contains(dumped, "1/2") || !strings.Contains(dumped, "2/2") {
		t.Errorf("expected @bottom-right '1/2' and '2/2' in PDF output")
	}
	if !strings.Contains(dumped, "Company Registry") {
		t.Errorf("expected @bottom-left running element 'Company Registry' in PDF output")
	}
}

func TestCSSConformityEndToEndEdgeCasesAndConcurrency(t *testing.T) {
	t.Parallel()

	cssText := `
/* @page { @top-center { content: "COMMENTED_OUT"; } } */
@page {
  size: A4;
  margin: 44pt 40pt 44pt 40pt;
  /* } brace inside comment must not close @page */
  @top-left {
    content: "RUNNING HEADER";
    font-family: "Helvetica", Arial, sans-serif;
    font-size: 8pt;
    border-bottom: 0.5pt solid #888888;
    padding-bottom: 2pt;
  }
  @top-right { content: "P" counter(page, decimal) "/" counter(pages); font-size: 8pt; }
  @bottom-left { content: element(hdr-note); }
  @bottom-right { content: element(ftr-note); }
}
@page :first {
  @top-left { content: none; }
}
@page landscape {
  @top-center { content: "NAMED_PAGE_IGNORED"; }
}
.run-left { position: running(hdr-note); width: 200pt; height: 18pt; font-size: 7.5pt; }
.run-right { position: running(ftr-note); width: 200pt; height: 18pt; font-size: 7.5pt; }
.spaced-latin1 { font-family: Helvetica, sans-serif; font-size: 10pt; letter-spacing: 0.8pt; text-decoration: underline line-through; }
.flex-row { display: flex; justify-content: space-evenly; align-items: center; gap: 8pt; }
.box-card { width: 120pt; padding: 4pt 8pt 6pt 10pt; margin: 6pt auto; }
table.sep { width: 100%; border-collapse: separate; border-spacing: 4pt; }
table.sep td { border: 0.5pt solid #333333; padding: 3pt 6pt; line-height: 14pt; letter-spacing: 0.4pt; text-transform: capitalize; }
.p2 { break-before: page; }
`
	htmlTemplate := `{{define "document"}}
<header class="run-left"><div>Left Note</div></header>
<footer class="run-right"><div>Right Note</div></footer>
<div class="spaced-latin1">März € {{.Source.Amount}}</div>
<div class="flex-row">
  <div class="box-card">Alpha</div>
  <div class="box-card">Beta</div>
</div>
<table class="sep">
  <tbody><tr><td>first item</td><td>münchen € 42</td></tr></tbody>
</table>
<div class="p2">Page Two Body</div>
{{end}}`

	fixedTime := func() time.Time { return time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) }
	compiled, err := csspdf.CompileAssets(csspdf.RenderInput{
		Assets: csspdf.Assets{
			HTML: htmlTemplate,
			CSS:  cssText,
			Flow: csspdf.Flow{
				MainFlow: []csspdf.Section{{
					Template:    "document",
					Transformer: "generic",
					Payload:     csspdf.PayloadConfig{IncludeSource: true},
				}},
			},
		},
		Now: fixedTime,
	})
	if err != nil {
		t.Fatalf("CompileAssets failed: %v", err)
	}

	// Render concurrently from multiple goroutines to exercise shared PreparedFlow RWMutex.
	const workers = 6
	results := make(chan []byte, workers)
	errs := make(chan error, workers)
	for i := range workers {
		go func(idx int) {
			out, rErr := compiled.RenderToBytesContext(context.Background(), map[string]any{"Amount": 100 + idx})
			if rErr != nil {
				errs <- rErr
				return
			}
			results <- out
		}(i)
	}
	outputs := make([][]byte, 0, workers)
	for range workers {
		select {
		case rErr := <-errs:
			t.Fatalf("concurrent RenderToBytesContext failed: %v", rErr)
		case out := <-results:
			outputs = append(outputs, out)
		}
	}

	tmpDir := t.TempDir()
	var dumped string
	for idx, out := range outputs {
		tmpPDF := filepath.Join(tmpDir, fmt.Sprintf("conformity-%d.pdf", idx))
		if err := os.WriteFile(tmpPDF, out, 0o600); err != nil {
			t.Fatalf("write temp pdf %d: %v", idx, err)
		}
		var dumpOut bytes.Buffer
		if err := pdfdump.DumpPDFTo(tmpPDF, &dumpOut, pdfdump.Limits{InputBytes: 4 << 20, DecompressedBytes: 4 << 20}); err != nil {
			t.Fatalf("pdfdump failed for worker output %d: %v", idx, err)
		}
		if idx == 0 {
			dumped = dumpOut.String()
		}
	}

	if strings.Contains(dumped, "COMMENTED_OUT") || strings.Contains(dumped, "NAMED_PAGE_IGNORED") {
		t.Errorf("commented or named @page margin box leaked into PDF")
	}
	// RUNNING HEADER must appear once (only page 2, suppressed by @page :first content:none).
	if count := strings.Count(dumped, "RUNNING HEADER"); count != 1 {
		t.Errorf("expected RUNNING HEADER once (page 2 only), found %d occurrences", count)
	}
	if !strings.Contains(dumped, "P1/2") || !strings.Contains(dumped, "P2/2") {
		t.Errorf("expected P1/2 and P2/2 counters in PDF output")
	}
	if strings.Contains(dumped, "\xef\xbf\xbd") {
		t.Errorf("non-ASCII Latin-1 text with letter-spacing corrupted with UTF-8 replacement bytes")
	}
}
