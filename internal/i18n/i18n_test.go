package i18n

import (
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestNewProvidesLocaleSpecificSeparators(t *testing.T) {
	tests := []struct {
		locale, decimal, thousands string
	}{
		{locale: "en", decimal: ".", thousands: ","},
		{locale: "de", decimal: ",", thousands: "."},
	}
	for _, test := range tests {
		t.Run(test.locale, func(t *testing.T) {
			translations, err := New(test.locale)
			if err != nil {
				t.Fatal(err)
			}
			if translations.Locale() != test.locale || translations.FloatSeparator() != test.decimal || translations.KiloSeparator() != test.thousands {
				t.Fatalf("unexpected locale settings: locale=%q decimal=%q thousands=%q", translations.Locale(), translations.FloatSeparator(), translations.KiloSeparator())
			}
		})
	}
}

func TestNewFromSourceFlattensTranslationsAndAppliesVariables(t *testing.T) {
	translations, err := NewFromSource("en", map[string]any{
		"invoice": map[string]any{
			"title": map[string]any{"en": "Invoice", "de": "Rechnung"},
			"hello": map[string]any{"en": "Hello {{name}}"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := translations.TWithVars("invoice.hello", map[string]string{"name": "Ada"}); got != "Hello Ada" {
		t.Fatalf("translated value = %q", got)
	}
	want := map[string]any{"invoice": map[string]any{"title": "Invoice", "hello": "Hello Ada"}}
	if got := translations.TemplateData(map[string]string{"name": "Ada"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("template data = %#v, want %#v", got, want)
	}
	if got := translations.T("missing.key"); got != "missing.key" {
		t.Fatalf("missing translation = %q", got)
	}
}

func TestNewFromSourceRejectsInvalidLocaleLeaf(t *testing.T) {
	_, err := NewFromSource("en", map[string]any{"title": map[string]any{"en": 42}})
	if err == nil || !strings.Contains(err.Error(), `key "title" locale "en" is not a string`) {
		t.Fatalf("expected contextual locale error, got %v", err)
	}
}

func TestNewFromSourceFallsBackToLocaleSeparatorsAndSinglePassVars(t *testing.T) {
	de, err := NewFromSource("de", map[string]any{
		"msg": map[string]any{"de": "{{a}} and {{b}}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if de.FloatSeparator() != "," || de.KiloSeparator() != "." {
		t.Fatalf("de fallback separators = (%q, %q), want (\",\", \".\")", de.FloatSeparator(), de.KiloSeparator())
	}
	// Single-pass replacement prevents transitive expansion when a value contains "{{b}}".
	got := de.TWithVars("msg", map[string]string{"a": "{{b}}", "b": "SECOND"})
	if got != "{{b}} and SECOND" {
		t.Fatalf("single-pass TWithVars = %q, want %q", got, "{{b}} and SECOND")
	}

	var nilInst *I18n
	if nilInst.T("k") != "k" || nilInst.Locale() != "" || nilInst.FloatSeparator() != "." || nilInst.KiloSeparator() != "," || len(nilInst.TemplateData(nil)) != 0 {
		t.Fatalf("nil *I18n returned unexpected values")
	}

	// BCP-47/POSIX locale tags inherit base language translations and German separators.
	deAT, err := NewFromSource("de-AT", map[string]any{
		"title": map[string]any{"de": "Rechnung", "en": "Invoice"},
	})
	if err != nil {
		t.Fatalf("NewFromSource(de-AT) failed: %v", err)
	}
	if deAT.T("title") != "Rechnung" || deAT.FloatSeparator() != "," || deAT.KiloSeparator() != "." {
		t.Fatalf("de-AT fallback = (%q, %q, %q), want (Rechnung, ',', '.')", deAT.T("title"), deAT.FloatSeparator(), deAT.KiloSeparator())
	}
}

func TestBCP47CaseInsensitiveLookupAndConcurrentReadOnlyTemplateData(t *testing.T) {
	t.Parallel()

	source := map[string]any{
		"greeting": map[string]any{"en-US": "Hello {{user}}", "de": "Hallo {{user}}", "FR": "Bonjour"},
	}
	upperDE, err := NewFromSource("DE", source)
	if err != nil || upperDE.T("greeting") != "Hallo {{user}}" {
		t.Fatalf("NewFromSource(DE) = (%q, %v), want Hallo {{user}}", upperDE.T("greeting"), err)
	}
	enUnderscore, err := NewFromSource("en_us", source)
	if err != nil || enUnderscore.T("greeting") != "Hello {{user}}" {
		t.Fatalf("NewFromSource(en_us) = (%q, %v), want Hello {{user}}", enUnderscore.T("greeting"), err)
	}
	frCA, err := NewFromSource("fr_CA", source)
	if err != nil || frCA.T("greeting") != "Bonjour" {
		t.Fatalf("NewFromSource(fr_CA) = (%q, %v), want Bonjour", frCA.T("greeting"), err)
	}

	var nilInst *I18n
	if nilInst.ReadOnlyTemplateData(nil) != nil {
		t.Fatal("expected nil *I18n.ReadOnlyTemplateData(nil) to return nil")
	}

	const workers = 16
	results := make([]map[string]any, workers)
	var wg sync.WaitGroup
	for idx := range workers {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			results[slot] = enUnderscore.ReadOnlyTemplateData(nil)
		}(idx)
	}
	wg.Wait()

	basePtr := reflect.ValueOf(results[0]).Pointer()
	for idx := 1; idx < workers; idx++ {
		if reflect.ValueOf(results[idx]).Pointer() != basePtr {
			t.Fatalf("worker %d did not share ReadOnlyTemplateData map instance", idx)
		}
	}
	withVars := enUnderscore.ReadOnlyTemplateData(map[string]string{"user": "Ada"})
	if withVars["greeting"] != "Hello Ada" || results[0]["greeting"] != "Hello {{user}}" {
		t.Fatalf("ReadOnlyTemplateData(vars) mutated or misformatted data: vars=%#v static=%#v", withVars, results[0])
	}
}

func TestDefaultNewSharesImmutableSeparatorTablesWithMinimalAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(100, func() {
		inst, err := New("de-AT")
		if err != nil || inst == nil {
			t.Fatalf("New(de-AT) = (%v, %v)", inst, err)
		}
		data := inst.ReadOnlyTemplateData(nil)
		if data["_floatSeparator"] != "," || data["_kiloSeparator"] != "." {
			t.Fatalf("unexpected de-AT static template data: %#v", data)
		}
	})
	if allocs > 1 {
		t.Fatalf("i18n.New + ReadOnlyTemplateData(nil) allocs = %v, want <= 1", allocs)
	}
	enInst, err := New("en")
	if err != nil {
		t.Fatalf("New(en) failed: %v", err)
	}
	freshCopy := enInst.TemplateData(nil)
	freshCopy["_floatSeparator"] = "MUTATED"
	if enInst.ReadOnlyTemplateData(nil)["_floatSeparator"] != "." {
		t.Fatal("mutating TemplateData(nil) corrupted shared defaultENTemplateData")
	}
}
