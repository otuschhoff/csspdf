package format

import (
	"math"
	"strings"
	"testing"

	"github.com/otuschhoff/csspdf/internal/i18n"
)

func TestFormatCurrency_UsesSymbolForISOCode_DE(t *testing.T) {
	i18nInst, err := i18n.New("de")
	if err != nil {
		t.Fatalf("i18n.New returned error: %v", err)
	}
	f := New(i18nInst, "EUR")
	got := f.FormatCurrency(1234.56)
	if !strings.Contains(got, "\u20ac") {
		t.Fatalf("expected EUR to render with euro symbol, got %q", got)
	}
}

func TestFormatCurrency_RoundsUsingCurrencyMinorUnits(t *testing.T) {
	testCases := []struct {
		name     string
		locale   string
		currency string
		value    float64
		want     string
	}{
		{name: "positive carry", locale: "en", currency: "CHF", value: 1.999, want: "CHF 2.00"},
		{name: "negative carry", locale: "en", currency: "USD", value: -1.999, want: "$ -2.00"},
		{name: "grouping carry", locale: "en", currency: "EUR", value: 999.999, want: "€ 1,000.00"},
		{name: "zero minor units", locale: "en", currency: "JPY", value: 12.6, want: "¥ 13"},
		{name: "three minor units", locale: "en", currency: "KWD", value: 1.2346, want: "KWD 1.235"},
		{name: "german placement", locale: "de", currency: "EUR", value: 1234.56, want: "1.234,56 €"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			formatter := newTestFormatter(t, testCase.locale, testCase.currency)
			if got := formatter.FormatCurrency(testCase.value); got != testCase.want {
				t.Fatalf("FormatCurrency(%v) = %q, want %q", testCase.value, got, testCase.want)
			}
		})
	}
}

func TestFormatFloat_RoundingAndSpecialValues(t *testing.T) {
	formatter := newTestFormatter(t, "en", "EUR")
	testCases := []struct {
		name     string
		value    float64
		decimals int
		want     string
	}{
		{name: "carry", value: 1.999, decimals: 2, want: "2.00"},
		{name: "negative", value: -1.999, decimals: 2, want: "-2.00"},
		{name: "zero decimals round up", value: 1.5, decimals: 0, want: "2"},
		{name: "zero decimals round down", value: 1.4, decimals: 0, want: "1"},
		{name: "negative zero suppressed", value: -0.004, decimals: 2, want: "0.00"},
		{name: "nan", value: math.NaN(), decimals: 2, want: "NaN"},
		{name: "positive infinity", value: math.Inf(1), decimals: 2, want: "+Inf"},
		{name: "negative infinity", value: math.Inf(-1), decimals: 2, want: "-Inf"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := formatter.FormatFloat(testCase.value, testCase.decimals); got != testCase.want {
				t.Fatalf("FormatFloat(%v, %d) = %q, want %q", testCase.value, testCase.decimals, got, testCase.want)
			}
		})
	}
}

func newTestFormatter(t *testing.T, locale, currency string) *Formatter {
	t.Helper()
	i18nInst, err := i18n.NewFromSource(locale, map[string]any{
		"_floatSeparator": map[string]any{"en": ".", "de": ","},
		"_kiloSeparator":  map[string]any{"en": ",", "de": "."},
	})
	if err != nil {
		t.Fatalf("i18n.NewFromSource returned error: %v", err)
	}
	return New(i18nInst, currency)
}

func TestFormatCurrency_UnknownCodeFallsBackToCode(t *testing.T) {
	i18nInst, err := i18n.New("en")
	if err != nil {
		t.Fatalf("i18n.New returned error: %v", err)
	}
	f := New(i18nInst, "XYZ")
	got := f.FormatCurrency(1234.56)
	if !strings.HasPrefix(got, "XYZ ") {
		t.Fatalf("expected unknown code to be preserved, got %q", got)
	}
}

func TestFormatDurationRoundingNegativeAndSpecialValues(t *testing.T) {
	f := New(nil, "EUR")
	cases := []struct {
		hours float64
		want  string
	}{
		{0, "0:00"},
		{1.15, "1:09"},   // 0.15 * 60 = 8.999999999999998 in IEEE 754; must round to 09
		{1.9999, "2:00"}, // minute rollover into next hour
		{-1.5, "-1:30"},  // negative sign only once
		{-0.001, "0:00"}, // negative zero rounds cleanly
		{math.NaN(), "NaN"},
		{math.Inf(1), "+Inf"},
		{math.Inf(-1), "-Inf"},
	}
	for _, tc := range cases {
		if got := f.FormatDuration(tc.hours); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.hours, got, tc.want)
		}
	}
}

func TestFormatterNilSafetyAndFallbackSeparators(t *testing.T) {
	var nilFmt *Formatter
	if got := nilFmt.FormatCurrency(1234.5); got != "\u20ac 1,234.50" {
		t.Fatalf("nil Formatter.FormatCurrency = %q", got)
	}
	if got := nilFmt.FormatDate("2026-03-02", false); got != "03/02/2026" {
		t.Fatalf("nil Formatter.FormatDate = %q", got)
	}

	// Formatter backed by NewFromSource without explicit separator keys.
	deI18n, err := i18n.NewFromSource("de", map[string]any{"hello": map[string]any{"de": "Hallo"}})
	if err != nil {
		t.Fatal(err)
	}
	deFmt := New(deI18n, "EUR")
	if got := deFmt.FormatCurrency(1234.56); got != "1.234,56 \u20ac" {
		t.Fatalf("de FormatCurrency without explicit separator keys = %q, want %q", got, "1.234,56 €")
	}
	if got := deFmt.FormatDate("2026-03-02", true); got != "2. M\u00e4rz 2026" {
		t.Fatalf("de FormatDate long = %q", got)
	}
	if got := deFmt.FormatWorkWeek("2026-03-01"); got != "9.7" {
		t.Fatalf("FormatWorkWeek Sunday = %q, want 9.7", got)
	}

	// BCP-47 German locale tags (de-DE, de_AT) and extreme finite duration overflow protection.
	deDE, err := i18n.New("de-DE")
	if err != nil {
		t.Fatal(err)
	}
	deDEFmt := New(deDE, "EUR")
	if got := deDEFmt.FormatCurrency(1234.56); got != "1.234,56 \u20ac" {
		t.Fatalf("de-DE FormatCurrency = %q, want 1.234,56 €", got)
	}
	if got := deDEFmt.FormatDate("2026-03-02", false); got != "02.03.2026" {
		t.Fatalf("de-DE FormatDate short = %q, want 02.03.2026", got)
	}
	if got := deDEFmt.FormatDuration(1e20); got != "+Inf" {
		t.Fatalf("FormatDuration(1e20) = %q, want +Inf", got)
	}
	if got := deDEFmt.FormatDuration(-1e20); got != "-Inf" {
		t.Fatalf("FormatDuration(-1e20) = %q, want -Inf", got)
	}
}

func TestFormatFloatCapDecimalsISO4217MinorUnitsAndRFC3339Dates(t *testing.T) {
	t.Parallel()

	enFmt := newTestFormatter(t, "en", "EUR")
	// Extreme decimal precision must be capped at maxFormatDecimals (100) to prevent multi-GB OOM.
	capped := enFmt.FormatFloat(1.5, 1_000_000_000)
	if len(capped) != 1+1+maxFormatDecimals || !strings.HasPrefix(capped, "1.500") {
		t.Fatalf("FormatFloat(1.5, 1e9) len=%d prefix=%q, want len=%d", len(capped), capped[:min(8, len(capped))], 2+maxFormatDecimals)
	}

	// ISO-4217 0-decimal and 3-decimal currencies.
	for _, tc := range []struct {
		code  string
		value float64
		want  string
	}{
		{"KRW", 99.6, "KRW 100"},
		{"ISK", 42.2, "ISK 42"},
		{"OMR", 3.14159, "OMR 3.142"},
		{"JOD", 1.0004, "JOD 1.000"},
	} {
		f := newTestFormatter(t, "en", tc.code)
		if got := f.FormatCurrency(tc.value); got != tc.want {
			t.Fatalf("FormatCurrency(%s, %v) = %q, want %q", tc.code, tc.value, got, tc.want)
		}
	}

	// RFC-3339 timestamps and surrounding whitespace in FormatDate, FormatWorkWeek, and ParseDate.
	if got := enFmt.FormatDate("  2026-03-02T14:30:00.123Z  ", true); got != "March 2, 2026" {
		t.Fatalf("FormatDate(RFC3339Nano) = %q, want March 2, 2026", got)
	}
	if got := enFmt.FormatWorkWeek(" 2026-03-01T23:59:59Z "); got != "9.7" {
		t.Fatalf("FormatWorkWeek(RFC3339) = %q, want 9.7", got)
	}
	if parsed, err := ParseDate(" 02.03.2026 "); err != nil || parsed.Year() != 2026 {
		t.Fatalf("ParseDate(02.03.2026) = (%v, %v), want 2026", parsed, err)
	}
}
