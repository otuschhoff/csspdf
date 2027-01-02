package csspdf

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestCloneFlow_DeepCopiesMutablePayloadConfiguration(t *testing.T) {
	original := Flow{MainFlow: []Section{{
		Template:    "doc",
		Transformer: "generic",
		Payload: PayloadConfig{
			Runtime:  map[string]string{"layout.width": "flow.tableWidth"},
			I18nVars: map[string]string{"name": "customer.name"},
			Static: map[string]any{
				"metadata": map[string]any{"labels": []any{"original"}},
			},
		},
	}}}
	cloned := cloneFlow(original)
	cloned.MainFlow[0].Payload.Runtime["layout.width"] = "page.number"
	cloned.MainFlow[0].Payload.I18nVars["name"] = "other.name"
	cloned.MainFlow[0].Payload.Static["metadata"].(map[string]any)["labels"].([]any)[0] = "changed"

	if reflect.DeepEqual(original, cloned) {
		t.Fatalf("expected modified clone to differ")
	}
	if got := original.MainFlow[0].Payload.Runtime["layout.width"]; got != "flow.tableWidth" {
		t.Fatalf("original runtime map changed: %q", got)
	}
	if got := original.MainFlow[0].Payload.Static["metadata"].(map[string]any)["labels"].([]any)[0]; got != "original" {
		t.Fatalf("original nested static value changed: %v", got)
	}
}

func TestNormalizeJSONValueMatchesDecodeJSONAndRejectsNonFinite(t *testing.T) {
	type customItem struct {
		Title string `json:"title"`
		Count int    `json:"count"`
	}
	input := map[string]any{
		"nil":    nil,
		"bool":   true,
		"str":    "ok",
		"i8":     int8(-8),
		"i16":    int16(-16),
		"i32":    int32(-32),
		"i64":    int64(-64),
		"u":      uint(7),
		"u8":     uint8(8),
		"u16":    uint16(16),
		"u32":    uint32(32),
		"u64":    uint64(math.MaxUint64),
		"f32":    float32(1.5),
		"f64":    2.75,
		"arr":    []any{int(42), "x"},
		"struct": customItem{Title: "Widget", Count: 3},
	}
	got, err := normalizeJSONValue(input)
	if err != nil {
		t.Fatalf("normalizeJSONValue failed: %v", err)
	}
	gotMap, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", got)
	}
	if gotMap["u64"] != json.Number("18446744073709551615") || gotMap["f64"] != json.Number("2.75") {
		t.Fatalf("unexpected normalized numbers: u64=%#v f64=%#v", gotMap["u64"], gotMap["f64"])
	}
	structMap, ok := gotMap["struct"].(map[string]any)
	if !ok || structMap["title"] != "Widget" || structMap["count"] != json.Number("3") {
		t.Fatalf("unexpected normalized struct: %#v", gotMap["struct"])
	}

	for _, bad := range []any{math.NaN(), math.Inf(1), math.Inf(-1), map[string]any{"x": math.NaN()}, []any{math.Inf(1)}, func() {}} {
		if _, badErr := normalizeJSONValue(bad); badErr == nil {
			t.Errorf("expected normalizeJSONValue to reject %T (%v)", bad, bad)
		}
	}
}

func TestJSONNumberFloatParityAndSourceMapFastPath(t *testing.T) {
	for _, sample := range []float64{0, math.Copysign(0, -1), 1, -42.5, 1e6, 1e20, 1e21, 1e-6, 1e-7, 123456789.125} {
		got, err := jsonNumberFloat(sample)
		if err != nil {
			t.Fatalf("jsonNumberFloat(%v) failed: %v", sample, err)
		}
		rawJSON, mErr := json.Marshal(sample)
		if mErr != nil {
			t.Fatalf("json.Marshal(%v) failed: %v", sample, mErr)
		}
		if string(got) != string(rawJSON) {
			t.Errorf("jsonNumberFloat(%v) = %q, want encoding/json %q", sample, got, rawJSON)
		}
	}
	if n, _ := jsonNumberFloat(1e6); string(n) != "1000000" {
		t.Fatalf("expected 1e6 to format as integer-compatible 1000000, got %q", n)
	}

	// Fast path normalizes map[string]any, sanitizes invalid UTF-8 to U+FFFD,
	// falls back on custom structs, rejects bad json.Number, and enforces exact limit.
	src := map[string]any{
		"badUTF8": "ok\xffend",
		"amount":  float64(1000000),
		"count":   42,
		"items":   []any{true, nil, json.Number("9.5")},
	}
	norm, err := asJSONObjectWithLimit(src, 4096)
	if err != nil {
		t.Fatalf("asJSONObjectWithLimit(fast path) failed: %v", err)
	}
	if norm["badUTF8"] != "ok\ufffdend" || norm["amount"] != json.Number("1000000") || norm["count"] != json.Number("42") {
		t.Fatalf("unexpected fast-path normalized map: %#v", norm)
	}

	if _, badNumErr := asJSONObjectWithLimit(map[string]any{"n": json.Number("not-a-number")}, 4096); badNumErr == nil {
		t.Fatal("expected invalid json.Number literal to fail")
	}

	bigMap := map[string]any{"payload": "0123456789abcdef"}
	rawBig, _ := json.Marshal(bigMap)
	_, limitErr := asJSONObjectWithLimit(bigMap, 10)
	budgetErr, ok := errors.AsType[*BudgetError](limitErr)
	if !ok || budgetErr.Stage != "source data bytes" || budgetErr.Limit != 10 || budgetErr.Actual != int64(len(rawBig)) {
		t.Fatalf("unexpected BudgetError: got=%+v err=%v wantActual=%d", budgetErr, limitErr, len(rawBig))
	}
}
