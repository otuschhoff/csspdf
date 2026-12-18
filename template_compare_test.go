package csspdf

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTemplateCompareFunctions(t *testing.T) {
	t.Parallel()

	lt, err := templateLess(json.Number("2"), json.Number("5"))
	if err != nil || !lt {
		t.Fatalf("templateLess(2, 5) = %v, %v", lt, err)
	}
	ltFloat, err := templateLess(json.Number("1.5"), float64(2.5))
	if err != nil || !ltFloat {
		t.Fatalf("templateLess(1.5, 2.5) = %v, %v", ltFloat, err)
	}
	ltStr, err := templateLess("alpha", "beta")
	if err != nil || !ltStr {
		t.Fatalf("templateLess(alpha, beta) = %v, %v", ltStr, err)
	}

	ge, err := templateGreaterOrEqual(json.Number("10.5"), json.Number("10.5"))
	if err != nil || !ge {
		t.Fatalf("templateGreaterOrEqual(10.5, 10.5) = %v, %v", ge, err)
	}
	geStr, err := templateGreaterOrEqual("zeta", "alpha")
	if err != nil || !geStr {
		t.Fatalf("templateGreaterOrEqual(zeta, alpha) = %v, %v", geStr, err)
	}
	geUint, err := templateGreaterOrEqual(uint(9), int(3))
	if err != nil || !geUint {
		t.Fatalf("templateGreaterOrEqual(uint 9, int 3) = %v, %v", geUint, err)
	}

	if _, err := templateLess(json.Number("not-a-number"), 1); err == nil {
		t.Fatal("expected error for invalid json.Number")
	}
	if _, err := templateLess("text", 1); err == nil {
		t.Fatal("expected error comparing string and int")
	}
	if cmp := compareFloat64(1.0, 2.0); cmp != -1 {
		t.Fatalf("compareFloat64(1, 2) = %d, want -1", cmp)
	}
	if cmp := compareFloat64(2.0, 1.0); cmp != 1 {
		t.Fatalf("compareFloat64(2, 1) = %d, want 1", cmp)
	}
	if cmp := compareFloat64(2.0, 2.0); cmp != 0 {
		t.Fatalf("compareFloat64(2, 2) = %d, want 0", cmp)
	}
}

func TestTemplateDateHelpers(t *testing.T) {
	t.Parallel()

	d := time.Date(2026, 12, 18, 14, 30, 0, 0, time.UTC)
	if got := firstTemplateDate("", d); got != d {
		t.Fatalf("firstTemplateDate = %v, want %v", got, d)
	}
	if got := formatTemplateWorkWeek(d); got == "" {
		t.Fatal("expected non-empty work week string")
	}
	if got := formatTemplateDateTime(d, "en"); got == "" {
		t.Fatal("expected non-empty formatted date time")
	}
}
