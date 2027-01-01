package csspdf

import (
	"encoding/json"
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
