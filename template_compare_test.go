package csspdf

import (
	"encoding/json"
	"math"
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

func TestTemplateCompareIEEE754NaNAndLargeUint64(t *testing.T) {
	t.Parallel()

	nan := math.NaN()
	if eq, err := templateEqual(nan, 1.0); err != nil || eq {
		t.Fatalf("templateEqual(NaN, 1.0) = %v, %v; want false, nil", eq, err)
	}
	if eq, err := templateEqual(nan, nan); err != nil || eq {
		t.Fatalf("templateEqual(NaN, NaN) = %v, %v; want false, nil", eq, err)
	}
	if ne, err := templateNotEqual(nan, nan); err != nil || !ne {
		t.Fatalf("templateNotEqual(NaN, NaN) = %v, %v; want true, nil", ne, err)
	}
	for _, fn := range []struct {
		name string
		call func(any, any) (bool, error)
	}{
		{"lt", templateLess},
		{"le", templateLessOrEqual},
		{"gt", templateGreater},
		{"ge", templateGreaterOrEqual},
	} {
		if got, err := fn.call(nan, 1.0); err != nil || got {
			t.Errorf("%s(NaN, 1.0) = %v, %v; want false, nil", fn.name, got, err)
		}
		if got, err := fn.call(1.0, nan); err != nil || got {
			t.Errorf("%s(1.0, NaN) = %v, %v; want false, nil", fn.name, got, err)
		}
	}

	// Large uint64 values that collide under float64 rounding must stay distinct.
	a := uint64(math.MaxUint64)
	b := uint64(math.MaxUint64 - 1)
	if eq, err := templateEqual(a, b); err != nil || eq {
		t.Fatalf("templateEqual(MaxUint64, MaxUint64-1) = %v, %v; want false, nil", eq, err)
	}
	if gt, err := templateGreater(a, b); err != nil || !gt {
		t.Fatalf("templateGreater(MaxUint64, MaxUint64-1) = %v, %v; want true, nil", gt, err)
	}
	if lt, err := templateLess(int64(-1), uint64(0)); err != nil || !lt {
		t.Fatalf("templateLess(-1, uint64(0)) = %v, %v; want true, nil", lt, err)
	}
	if gt, err := templateGreater(uint64(0), int64(-1)); err != nil || !gt {
		t.Fatalf("templateGreater(uint64(0), -1) = %v, %v; want true, nil", gt, err)
	}
}
