package csspdf

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"
)

func TestDefaultTemplateFuncMapWithContext_UsesDeterministicNow(t *testing.T) {
	fixed := time.Date(2026, 8, 1, 12, 34, 56, 0, time.UTC)
	funcs := DefaultTemplateFuncMapWithContext(FuncContext{
		DefaultLocale: "en",
		PayloadLocale: "en",
		Now: func() time.Time {
			return fixed
		},
	})

	nowFn, ok := funcs["now"].(func() time.Time)
	if !ok {
		t.Fatalf("expected now helper")
	}
	if got := nowFn(); !got.Equal(fixed) {
		t.Fatalf("unexpected now value: got %v want %v", got, fixed)
	}

	dateOrNowFn, ok := funcs["dateLocalizedOrNow"].(func(any, ...string) string)
	if !ok {
		t.Fatalf("expected dateLocalizedOrNow helper")
	}
	if got := dateOrNowFn(nil); got != "08/01/2026" {
		t.Fatalf("unexpected localized date: got %q", got)
	}
}

func TestDefaultTemplateFuncMap_ContainsGenericHelpers(t *testing.T) {
	funcs := DefaultTemplateFuncMap("en", "en")

	required := []string{"now", "formatDate", "formatDateTime", "dateLocalizedOrNow", "formatLocalizedDate", "formatLocalizedDateOrNow", "firstDate", "workWeek", "sumNumbers", "currency", "currencyCode", "currencySymbol", "currencyName"}
	for _, name := range required {
		if _, ok := funcs[name]; !ok {
			t.Fatalf("expected helper %q to exist", name)
		}
	}

	sumFn, ok := funcs["sumNumbers"].(func(any, string) float64)
	if !ok {
		t.Fatalf("expected sumNumbers helper")
	}
	rows := []any{
		map[string]any{"Hours": 2.5},
		map[string]any{"Hours": 1.5},
	}
	if got := sumFn(rows, "Hours"); got != 4.0 {
		t.Fatalf("unexpected sum: got %v", got)
	}
}

func TestDefaultTemplateFuncMap_SumNumbersAcceptsJSONAndNativeNumbers(t *testing.T) {
	funcs := DefaultTemplateFuncMap("en", "en")
	sumFn := funcs["sumNumbers"].(func(any, string) float64)
	rows := []any{
		map[string]any{"Amount": json.Number("1.25")},
		map[string]any{"Amount": int64(2)},
		map[string]any{"Amount": uint64(3)},
		map[string]any{"Amount": int8(1)},
		map[string]any{"Amount": uint16(2)},
		map[string]any{"Amount": math.NaN()},
		map[string]any{"Amount": math.Inf(1)},
		map[string]any{"Amount": json.Number("NaN")},
	}
	if got := sumFn(rows, "Amount"); got != 9.25 {
		t.Fatalf("sumNumbers returned %v, want 9.25", got)
	}
}

func TestDefaultTemplateFuncMapWithContext_CurrencyHelpers(t *testing.T) {
	funcs := DefaultTemplateFuncMapWithContext(FuncContext{DefaultCurrencyCode: "EUR"})

	currencyFn, ok := funcs["currency"].(func(...string) string)
	if !ok {
		t.Fatalf("expected currency helper")
	}
	if got := currencyFn(); got != "EUR" {
		t.Fatalf("unexpected default currency code: %q", got)
	}
	if got := currencyFn("symbol"); got != "\u20ac" {
		t.Fatalf("unexpected currency symbol: %q", got)
	}
	if got := currencyFn("name"); got != "Euro" {
		t.Fatalf("unexpected currency name: %q", got)
	}

	codeFn, ok := funcs["currencyCode"].(func() string)
	if !ok || codeFn() != "EUR" {
		t.Fatalf("expected currencyCode helper to return EUR")
	}
	symbolFn, ok := funcs["currencySymbol"].(func() string)
	if !ok || symbolFn() != "\u20ac" {
		t.Fatalf("expected currencySymbol helper to return euro sign")
	}
	nameFn, ok := funcs["currencyName"].(func() string)
	if !ok || nameFn() != "Euro" {
		t.Fatalf("expected currencyName helper to return Euro")
	}
}

func TestDefaultTemplateFuncMapWithContext_FormatLocalizedDateStyles(t *testing.T) {
	funcs := DefaultTemplateFuncMapWithContext(FuncContext{DefaultLocale: "en", PayloadLocale: "en"})
	formatFn, ok := funcs["formatLocalizedDate"].(func(any, string, ...string) string)
	if !ok {
		t.Fatalf("expected formatLocalizedDate helper")
	}

	date := time.Date(2026, 7, 31, 16, 15, 0, 0, time.UTC)

	if got := formatFn(date, "written-month", "de"); got != "Juli" {
		t.Fatalf("unexpected german month format: %q", got)
	}
	if got := formatFn(date, "local", "en"); got != "July 31 2026" {
		t.Fatalf("unexpected english local format: %q", got)
	}
	if got := formatFn(date, "local", "de"); got != "31. Juli 2026" {
		t.Fatalf("unexpected german local format: %q", got)
	}
	if got := formatFn(date, "layout:2006-01-02", "en"); got != "2026-07-31" {
		t.Fatalf("unexpected custom layout format: %q", got)
	}
	if got := formatFn("2026-07", "written-month", "de"); got != "Juli" {
		t.Fatalf("unexpected YYYY-MM month format: %q", got)
	}
}

func TestDefaultTemplateFuncMap_CompareJSONNumbers(t *testing.T) {
	assets := Assets{
		HTML: `{{define "document"}}<div>{{if gt .Source.Failed 0}}FAIL{{else}}PASS{{end}}|{{if eq .Source.Total 8}}EIGHT{{end}}|{{if le .Source.Failed 0}}ZERO{{end}}|{{if ne .Source.Name "other"}}OK{{end}}</div>{{end}}`,
		CSS: `@page { size: A4; margin: 20pt; }
body { font-family: Helvetica; font-size: 10pt; }`,
		Flow: Flow{
			MainFlow: []Section{{
				Template:    "document",
				Transformer: "generic",
				Payload:     PayloadConfig{IncludeSource: true},
			}},
		},
	}

	pdfBytes, err := RenderToBytes(RenderInput{
		Assets: assets,
		SourceData: map[string]any{
			"Failed": 0,
			"Total":  8,
			"Name":   "restore",
		},
	})
	if err != nil {
		t.Fatalf("RenderToBytes with json.Number comparisons failed: %v", err)
	}
	if len(pdfBytes) == 0 {
		t.Fatalf("expected non-empty PDF output")
	}
}

func TestRenderEnhancedReportCSSFeatures(t *testing.T) {
	cssText := `
@page { size: A4 landscape; margin: 24pt; }
body { font-family: Helvetica; font-size: 9pt; }
.banner { background-color: #0F2B46; border-radius: 6pt; padding: 10pt; }
.heading { font-size: 11pt; font-weight: bold; border-bottom: 1.5pt solid #1D5B8F; break-after: avoid; margin-top: 8pt; margin-bottom: 4pt; }
.kpi { width: 100%; border: none; padding: 6pt; }
.kpi td { border-left: 3pt solid #059669; background-color: #F4F7FA; vertical-align: middle; }
.kpi-label { font-size: 7pt; color: #64748B; }
.kpi-val { font-size: 14pt; font-weight: bold; color: #059669; }
.badge { background-color: #059669; color: #FFFFFF; font-weight: bold; border-radius: 4pt; padding: 4pt; }
.data { width: 100%; padding: 4pt; }
.data tbody tr:nth-child(even) { background-color: #F8FAFC; }
.data td { border-bottom: 0.5pt solid #CBD5E1; vertical-align: middle; }
`
	diags, err := AnalyzeCSSSupport(cssText)
	if err != nil {
		t.Fatalf("AnalyzeCSSSupport error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("unexpected unsupported CSS diagnostics: %v", diags)
	}

	htmlText := `{{define "doc"}}
<div class="banner">Header</div>
<table class="kpi"><tbody><tr>
  <td><div class="kpi-label">PASSED</div><div class="kpi-val">8</div></td>
  <td><div class="badge">PASS</div></td>
</tr></tbody></table>
<div class="heading">Section 1</div>
<table class="data"><thead><tr><th style="width:20%">Case</th><th style="width:80%">Path</th></tr></thead><tbody>
  <tr><td>cifs_1</td><td>/a/very/long/unspaced/path/that/must/wrap/cleanly</td></tr>
  <tr><td>cifs_2</td><td>/second/row/zebra</td></tr>
</tbody></table>
{{end}}`

	pdfBytes, err := RenderToBytes(RenderInput{
		Assets: Assets{
			HTML: htmlText,
			CSS:  cssText,
			Flow: Flow{MainFlow: []Section{{
				Template:    "doc",
				Transformer: "generic",
				Payload:     PayloadConfig{IncludeSource: true},
			}}},
		},
		SourceData: map[string]any{"ok": true},
	})
	if err != nil {
		t.Fatalf("RenderToBytes failed: %v", err)
	}
	if len(pdfBytes) == 0 {
		t.Fatalf("expected non-empty PDF")
	}
	if !bytes.Contains(pdfBytes, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("expected @page { size: A4 landscape } to produce 841.89x595.28 MediaBox")
	}
}

func TestDateHelpersSupportBCP47LocalesAndTimePointersAndBudgetWriterOverflow(t *testing.T) {
	funcs := DefaultTemplateFuncMap("de-DE", "de-DE")
	formatDate := funcs["formatDate"].(func(any, ...string) string)
	formatDateTime := funcs["formatDateTime"].(func(any, ...string) string)
	sample := time.Date(2026, time.March, 5, 14, 30, 0, 0, time.UTC)

	if got := formatDate(&sample); got != "5. März 2026" {
		t.Fatalf("formatDate(*time.Time, de-DE) = %q, want %q", got, "5. März 2026")
	}
	if got := formatDateTime(&sample, "DE_AT"); got != "05. März 2026 14:30" {
		t.Fatalf("formatDateTime(*time.Time, DE_AT) = %q, want %q", got, "05. März 2026 14:30")
	}
	var nilTime *time.Time
	if got := formatDate(nilTime); got != "" {
		t.Fatalf("formatDate(nil *time.Time) = %q, want empty", got)
	}

	// budgetWriter must not overflow int64 when limit is math.MaxInt64.
	bw := &budgetWriter{limit: math.MaxInt64, remaining: 2, stage: "test"}
	_, err := bw.Write([]byte("12345"))
	if err == nil {
		t.Fatal("expected BudgetError when write exceeds remaining budget")
	}
	budgetErr, ok := errors.AsType[*BudgetError](err)
	if !ok || budgetErr.Actual != math.MaxInt64 {
		t.Fatalf("BudgetError = %#v, want Actual == math.MaxInt64", err)
	}

	// FormatLocalizedTime honors case-insensitive/padded "layout:" prefix and BCP-47 German tags.
	if got := FormatLocalizedTime(sample, "de-DE", "  LAYOUT: 2006-01-02 "); got != "2026-03-05" {
		t.Fatalf("FormatLocalizedTime(LAYOUT:) = %q, want 2026-03-05", got)
	}
	if got := FormatLocalizedTime(sample, "de-DE", "short"); got != "05.03.2026" {
		t.Fatalf("FormatLocalizedTime(de-DE, short) = %q, want 05.03.2026", got)
	}
	if got := FormatLocalizedTime(sample, "DE_AT", "datetime"); got != "05. März 2026 14:30" {
		t.Fatalf("FormatLocalizedTime(DE_AT, datetime) = %q, want 05. März 2026 14:30", got)
	}
	if got := FormatLocalizedTime(sample, "de-CH", "local"); got != "05. März 2026" {
		t.Fatalf("FormatLocalizedTime(de-CH, local) = %q, want 05. März 2026", got)
	}

	// runWithPanicRecovery preserves wrapped error causes for error panics and handles nil BudgetError.
	sentinel := errors.New("boom-sentinel")
	recErr := runWithPanicRecovery(func() error { panic(sentinel) })
	if !errors.Is(recErr, sentinel) {
		t.Fatalf("runWithPanicRecovery did not preserve error panic cause: %v", recErr)
	}
	var nilBudget *BudgetError
	if nilBudget.Error() != "" || nilBudget.Is(ErrLimitExceeded) {
		t.Fatal("nil *BudgetError returned non-empty error or matched ErrLimitExceeded")
	}
}

func TestSumNumbersSupportsTypedMapSlicesDottedPathsAndOverflowGuard(t *testing.T) {
	t.Parallel()

	funcs := DefaultTemplateFuncMap("en", "en")
	sumNumbers := funcs["sumNumbers"].(func(any, string) float64)

	typedRows := []map[string]any{
		{"pricing": map[string]any{"net": 12.5}},
		{"pricing": map[string]any{"net": json.Number("7.25")}},
		{"pricing": map[string]any{"net": "ignored"}},
	}
	if got := sumNumbers(typedRows, "pricing.net"); got != 19.75 {
		t.Fatalf("sumNumbers([]map[string]any, pricing.net) = %v, want 19.75", got)
	}

	overflowRows := []map[string]any{
		{"v": math.MaxFloat64},
		{"v": math.MaxFloat64},
	}
	if got := sumNumbers(overflowRows, "v"); math.IsInf(got, 0) || math.IsNaN(got) || got != math.MaxFloat64 {
		t.Fatalf("sumNumbers overflow = %v, want finite %v", got, math.MaxFloat64)
	}
}
